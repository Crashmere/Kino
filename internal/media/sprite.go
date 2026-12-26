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
func GenerateSprites(ctx context.Context, mediaPath, outDir string, durationSec float64) (vttName string, err error) {
	if durationSec <= 0 {
		return "", fmt.Errorf("invalid media duration for sprites")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}

	// Keep thumbnail count responsive (~80 to 220 thumbnails regardless of runtime)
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

	// Clean previous sprite sheets
	if entries, err := os.ReadDir(outDir); err == nil {
		for _, e := range entries {
			_ = os.Remove(filepath.Join(outDir, e.Name()))
		}
	}

	vf := fmt.Sprintf("fps=1/%d,scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2:black,tile=%dx%d",
		interval, thumbW, thumbH, thumbW, thumbH, cols, rows)

	sheetPattern := filepath.Join(outDir, "sheet_%03d.jpg")
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-v", "error",
		"-skip_frame", "nokey",
		"-i", mediaPath,
		"-vf", vf,
		"-q:v", "6",
		sheetPattern,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		// Retry without -skip_frame nokey for short/all-intra streams
		cmd2 := exec.CommandContext(ctx, "ffmpeg",
			"-y", "-v", "error",
			"-i", mediaPath,
			"-vf", vf,
			"-q:v", "6",
			sheetPattern,
		)
		if out2, err2 := cmd2.CombinedOutput(); err2 != nil {
			return "", fmt.Errorf("sprite ffmpeg failed: %s / %s", strings.TrimSpace(string(out)), strings.TrimSpace(string(out2)))
		}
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
	for sIdx, sheet := range sheets {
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
		_ = sIdx
	}
	vttPath := filepath.Join(outDir, "thumbs.vtt")
	if err := os.WriteFile(vttPath, []byte(vtt.String()), 0o644); err != nil {
		return "", err
	}
	return "thumbs.vtt", nil
}
