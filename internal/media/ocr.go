package media

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Crashmere/Kino/internal/store"
)

//go:embed sub_ocr.py
var subOCRScript []byte

const DefaultOCRPython = "/opt/kino/bin/sub-ocr/bin/python"

type OCRResult struct {
	Cues       int     `json:"cues"`
	ElapsedSec float64 `json:"elapsedSec"`
}

func ResolveOCRPython() string {
	if p := strings.TrimSpace(os.Getenv("KINO_OCR_PYTHON")); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if _, err := os.Stat(DefaultOCRPython); err == nil {
		return DefaultOCRPython
	}
	return ""
}

// ShouldOCRGraphicSub decides whether a bitmap subtitle track (PGS/VOBSUB) should be OCR'd into SRT.
// Prioritizes Chinese, English, Japanese, default, and undetermined tracks (or the sole track) so
// 24-language Blu-rays don't waste hours OCRing irrelevant European languages.
func ShouldOCRGraphicSub(sub ProbeSubtitle, allSubs []ProbeSubtitle) bool {
	if sub.IsText {
		return false
	}
	if store.IsZhLang(sub.Language, sub.Title) {
		return true
	}
	lang := canonicalLang(sub.Language)
	if lang == "en" || lang == "ja" || lang == "und" || lang == "" {
		return true
	}
	if sub.IsDefault {
		return true
	}
	// If no other graphic/text subtitle exists in zh/en/ja/default, OCR the first graphic track
	hasPriority := false
	firstGraphicIdx := -1
	for _, s := range allSubs {
		if !s.IsText && firstGraphicIdx < 0 {
			firstGraphicIdx = s.StreamIndex
		}
		if store.IsZhLang(s.Language, s.Title) {
			hasPriority = true
		}
		cl := canonicalLang(s.Language)
		if cl == "en" || cl == "ja" || s.IsDefault {
			hasPriority = true
		}
	}
	return !hasPriority && sub.StreamIndex == firstGraphicIdx
}

// RunSubtitleOCR invokes the isolated RapidOCR + PyAV helper to turn a PGS .sup or VOBSUB .mks/container stream into BOM-less UTF-8 SRT.
func RunSubtitleOCR(ctx context.Context, inputPath string, streamIndex int, format, outSRTPath string) (*OCRResult, error) {
	py := ResolveOCRPython()
	if py == "" {
		return nil, fmt.Errorf("本地 OCR 环境不可用 (%s)", DefaultOCRPython)
	}
	if err := os.MkdirAll(filepath.Dir(outSRTPath), 0o755); err != nil {
		return nil, err
	}
	scriptTmp, err := os.CreateTemp("", "kino-sub-ocr-*.py")
	if err != nil {
		return nil, err
	}
	scriptPath := scriptTmp.Name()
	defer os.Remove(scriptPath)
	if _, err := scriptTmp.Write(subOCRScript); err != nil {
		scriptTmp.Close()
		return nil, err
	}
	_ = scriptTmp.Close()

	cmd := exec.CommandContext(ctx, py, scriptPath, inputPath, strconv.Itoa(streamIndex), strings.ToUpper(format), outSRTPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return nil, fmt.Errorf("OCR failed (%s): %s (%w)", format, msg, err)
	}
	var res OCRResult
	lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if len(lines) > 0 {
		_ = json.Unmarshal([]byte(lines[len(lines)-1]), &res)
	}
	info, err := os.Stat(outSRTPath)
	if err != nil || info.Size() == 0 {
		return &res, fmt.Errorf("OCR produced empty SRT")
	}
	return &res, nil
}
