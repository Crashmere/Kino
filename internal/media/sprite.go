package media

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// GenerateSprites creates seekbar preview mosaic JPEG sheets and a standard WebVTT file.
// Automatically applies HDR->SDR tone mapping when hdrType != "sdr" and uses CUDA decode when available.
func GenerateSprites(ctx context.Context, mediaPath, hdrType, outDir string, durationSec float64) (vttName string, err error) {
	if durationSec <= 0 {
		return "", fmt.Errorf("invalid media duration for sprites")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}

	interval := 10
	switch {
	case durationSec <= 600:
		interval = 5
	case durationSec <= 2400:
		interval = 10
	case durationSec <= 7200:
		interval = 20
	default:
		interval = 30
	}

	const (
		thumbW = 160
		thumbH = 90
		cols   = 5
		rows   = 5
	)

	if entries, err := os.ReadDir(outDir); err == nil {
		for _, e := range entries {
			_ = os.Remove(filepath.Join(outDir, e.Name()))
		}
	}

	isHDR := hdrType != "" && hdrType != "sdr"
	scalePad := fmt.Sprintf("fps=1/%d,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black",
		interval, thumbW, thumbH, thumbW, thumbH)
	buildVF := func(withHDR, hdrFallback bool) string {
		if withHDR {
			return fmt.Sprintf("fps=1/%d,scale=%d:%d:force_original_aspect_ratio=decrease,%s,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,tile=%dx%d",
				interval, thumbW, thumbH, HDRToneMapFilter(hdrType, hdrFallback), thumbW, thumbH, cols, rows)
		}
		return fmt.Sprintf("%s,tile=%dx%d", scalePad, cols, rows)
	}

	sheetPattern := filepath.Join(outDir, "sheet_%03d.jpg")
	runSprite := func(skipNoKey, useCUDA, withHDR, hdrFallback bool) error {
		args := []string{"-nostdin", "-y", "-v", "error", "-threads", "4"}
		if skipNoKey {
			args = append(args, "-skip_frame", "nokey")
		}
		if useCUDA {
			args = append(args, "-hwaccel", "cuda")
		}
		args = append(args, "-i", mediaPath, "-map", "0:v:0", "-vf", buildVF(withHDR, hdrFallback), "-q:v", "6", sheetPattern)
		out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s (%w)", strings.TrimSpace(string(out)), err)
		}
		return nil
	}

	var lastErr error
	attempts := []struct{ skip, cuda, hdr, fb bool }{
		{true, true, isHDR, false},
		{true, false, isHDR, false},
	}
	if isHDR {
		attempts = append(attempts,
			struct{ skip, cuda, hdr, fb bool }{true, false, true, true},
			struct{ skip, cuda, hdr, fb bool }{false, false, true, true},
		)
	}
	attempts = append(attempts, struct{ skip, cuda, hdr, fb bool }{false, false, false, false})

	ok := false
	for _, a := range attempts {
		if err := runSprite(a.skip, a.cuda, a.hdr, a.fb); err == nil {
			ok = true
			break
		} else {
			lastErr = err
		}
	}
	if !ok {
		return "", fmt.Errorf("sprite ffmpeg failed: %v", lastErr)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		return "", err
	}
	var sheets []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sheet_") && strings.HasSuffix(e.Name(), ".jpg") {
			sheets = append(sheets, e.Name())
		}
	}
	sort.Strings(sheets)
	if len(sheets) == 0 {
		return "", fmt.Errorf("no sprite sheets generated")
	}

	var vtt strings.Builder
	vtt.WriteString("WEBVTT\n\n")
	frameIdx := 0
	perSheet := cols * rows
	for _, sheet := range sheets {
		for cell := 0; cell < perSheet; cell++ {
			start := float64(frameIdx * interval)
			if start >= durationSec {
				break
			}
			end := float64((frameIdx + 1) * interval)
			if end > durationSec {
				end = durationSec
			}
			x := (cell % cols) * thumbW
			y := (cell / cols) * thumbH
			fmt.Fprintf(&vtt, "%s --> %s\n%s#xywh=%d,%d,%d,%d\n\n",
				fmtVTTTime(start), fmtVTTTime(end), sheet, x, y, thumbW, thumbH)
			frameIdx++
		}
	}
	vttPath := filepath.Join(outDir, "thumbs.vtt")
	if err := os.WriteFile(vttPath, []byte(vtt.String()), 0o644); err != nil {
		return "", err
	}
	return "thumbs.vtt", nil
}
