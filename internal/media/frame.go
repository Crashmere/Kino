package media

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// HDRToneMapFilter builds a deterministic zscale+tonemap HDR->SDR filter chain.
// When withInputFallback is true, explicit BT.2020/PQ (or HLG) input primaries/transfer/matrix are
// supplied to avoid zscale error 3074 on MKVs missing color metadata tags.
func HDRToneMapFilter(hdrType string, withInputFallback bool) string {
	if !withInputFallback {
		return "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"
	}
	tin := "smpte2084"
	if strings.EqualFold(hdrType, "hlg") {
		tin = "arib-std-b67"
	}
	return fmt.Sprintf("zscale=pin=bt2020:tin=%s:min=bt2020nc:t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p", tin)
}

// StageFlatFontDir collects fonts from fontsRoot/global/* and fontsRoot/works/<workID>/* into a
// single flat temporary directory of symlinks because libass fontsdir does NOT recurse subdirectories.
func StageFlatFontDir(fontsRoot, workID string) (string, func(), error) {
	if strings.TrimSpace(fontsRoot) == "" {
		return "", func() {}, nil
	}
	tmpDir, err := os.MkdirTemp("", "kino-fonts-*")
	if err != nil {
		return "", func() {}, err
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }

	srcDirs := []string{filepath.Join(fontsRoot, "global")}
	if workID != "" {
		srcDirs = append(srcDirs, filepath.Join(fontsRoot, "works", workID))
	}
	idx := 0
	for _, d := range srcDirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !IsFontFile(e.Name()) {
				continue
			}
			idx++
			src := filepath.Join(d, e.Name())
			dst := filepath.Join(tmpDir, fmt.Sprintf("%04d_%s", idx, e.Name()))
			_ = os.Symlink(src, dst)
		}
	}
	if idx == 0 {
		cleanup()
		return "", func() {}, nil
	}
	return tmpDir, cleanup, nil
}

// escapeFFmpegFilterPath escapes a filesystem path for FFmpeg filtergraph option values
// across both filtergraph-level and filter-option-level unescaping (handles `'`, `:`, `,`, `;`, `[`, `]`, spaces).
func escapeFFmpegFilterPath(p string) string {
	p = strings.ReplaceAll(p, `\`, `/`)
	r := strings.NewReplacer(
		`:`, `\\:`,
		`'`, `\\\'`,
		`,`, `\,`,
		`;`, `\;`,
		`[`, `\[`,
		`]`, `\]`,
		` `, `\ `,
	)
	return r.Replace(p)
}

// ExtractStill extracts an original-resolution frame from the source media at tsMs,
// automatically applying HDR->SDR tone mapping for HDR10/HLG/Dolby Vision sources.
func ExtractStill(ctx context.Context, mediaPath, hdrType string, tsMs int64, outPath string, maxWidth int) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	if tsMs < 0 {
		tsMs = 0
	}
	tsStr := fmt.Sprintf("%.3f", float64(tsMs)/1000.0)

	runExtract := func(vf string) error {
		args := []string{"-nostdin", "-y", "-v", "error", "-ss", tsStr, "-i", mediaPath, "-map", "0:v:0", "-frames:v", "1"}
		if vf != "" {
			args = append(args, "-vf", vf)
		}
		args = append(args, "-q:v", "2", outPath)
		out, err := exec.CommandContext(ctx, "ffmpeg", args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%s (%w)", strings.TrimSpace(string(out)), err)
		}
		return nil
	}

	scalePre := "scale=trunc(iw*sar/2)*2:ih,setsar=1,"
	if maxWidth > 0 {
		scalePre = fmt.Sprintf("scale='min(trunc(iw*sar/2)*2,%d)':-2,setsar=1,", maxWidth)
	}

	if hdrType != "" && hdrType != "sdr" {
		if err := runExtract(scalePre + HDRToneMapFilter(hdrType, false)); err == nil {
			return nil
		}
		if err := runExtract(scalePre + HDRToneMapFilter(hdrType, true)); err == nil {
			return nil
		}
	}

	vf := "scale=trunc(iw*sar/2)*2:ih,setsar=1"
	if maxWidth > 0 {
		vf = fmt.Sprintf("scale='min(trunc(iw*sar/2)*2,%d)':-2,setsar=1", maxWidth)
	}
	return runExtract(vf)
}

type FrameStripItem struct {
	Delta  int    `json:"delta"`
	TsMs   int64  `json:"tsMs"`
	DataID string `json:"id"`
	URL    string `json:"url"`
}

// ExtractFrameStrip extracts -2f, -1f, 0, +1f, +2f compact preview frames for the N-key filmstrip workbench.
func ExtractFrameStrip(ctx context.Context, mediaPath, hdrType string, fps float64, centerTsMs int64, outDir string) ([]struct {
	Delta int
	TsMs  int64
	File  string
}, error) {
	if fps <= 0 || fps > 240 {
		fps = 23.976
	}
	frameDurMs := int64(1000.0 / fps)
	if frameDurMs < 4 {
		frameDurMs = 4
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	startTs := centerTsMs - 2*frameDurMs
	if startTs < 0 {
		startTs = 0
	}
	pattern := filepath.Join(outDir, fmt.Sprintf("f_%d_%%d.jpg", centerTsMs))
	runBatch := func(vf string) bool {
		startSec := float64(startTs) / 1000.0
		args := []string{"-nostdin", "-y", "-v", "error"}
		if startSec > 2.5 {
			args = append(args, "-ss", fmt.Sprintf("%.3f", startSec-2.0), "-i", mediaPath, "-ss", "2.000")
		} else {
			args = append(args, "-ss", fmt.Sprintf("%.3f", startSec), "-i", mediaPath)
		}
		args = append(args, "-frames:v", "5", "-vf", vf, "-q:v", "3", "-start_number", "0", pattern)
		if exec.CommandContext(ctx, "ffmpeg", args...).Run() != nil {
			return false
		}
		for i := 0; i < 5; i++ {
			if info, err := os.Stat(filepath.Join(outDir, fmt.Sprintf("f_%d_%d.jpg", centerTsMs, i))); err != nil || info.Size() == 0 {
				return false
			}
		}
		return true
	}
	batchOK := false
	if hdrType != "" && hdrType != "sdr" {
		batchOK = runBatch("scale='min(iw,640)':-2," + HDRToneMapFilter(hdrType, false)) ||
			runBatch("scale='min(iw,640)':-2," + HDRToneMapFilter(hdrType, true))
	}
	if !batchOK {
		batchOK = runBatch("scale='min(iw,640)':-2")
	}

	var out []struct {
		Delta int
		TsMs  int64
		File  string
	}
	for i, d := range []int{-2, -1, 0, 1, 2} {
		ts := centerTsMs + int64(d)*frameDurMs
		if ts < 0 {
			ts = 0
		}
		fname := fmt.Sprintf("f_%d_%d.jpg", centerTsMs, i)
		abs := filepath.Join(outDir, fname)
		if !batchOK {
			if err := ExtractStill(ctx, mediaPath, hdrType, ts, abs, 640); err != nil {
				return nil, err
			}
		}
		out = append(out, struct {
			Delta int
			TsMs  int64
			File  string
		}{Delta: d, TsMs: ts, File: fname})
	}
	return out, nil
}

// BurnSubtitleOnStill composites clean bilingual cinema subtitles onto a raw still using FFmpeg libass.
func BurnSubtitleOnStill(ctx context.Context, rawImgPath, outImgPath, quoteZh, quoteEn, fontDir, workID string) error {
	if strings.TrimSpace(quoteZh) == "" && strings.TrimSpace(quoteEn) == "" {
		b, err := os.ReadFile(rawImgPath)
		if err != nil {
			return err
		}
		return os.WriteFile(outImgPath, b, 0o644)
	}
	if err := os.MkdirAll(filepath.Dir(outImgPath), 0o755); err != nil {
		return err
	}

	assPath := outImgPath + ".tmp.ass"
	defer os.Remove(assPath)
	if err := writeStillASS(assPath, quoteZh, quoteEn); err != nil {
		return err
	}

	flatFonts, cleanupFonts, _ := StageFlatFontDir(fontDir, workID)
	defer cleanupFonts()

	escAss := escapeFFmpegFilterPath(assPath)
	vf := fmt.Sprintf("ass=filename=%s", escAss)
	if flatFonts != "" {
		vf = fmt.Sprintf("ass=filename=%s:fontsdir=%s", escAss, escapeFFmpegFilterPath(flatFonts))
	}
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y", "-v", "error",
		"-i", rawImgPath,
		"-vf", vf,
		"-frames:v", "1",
		"-q:v", "2",
		outImgPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("burn subtitle on still: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func writeStillASS(path, zh, en string) error {
	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: 1920\nPlayResY: 1080\nWrapStyle: 0\n\n")
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	b.WriteString("Style: Zh,Noto Sans CJK SC,58,&H00ECFAFF,&H000000FF,&H000A0A0A,&H70000000,0,0,0,0,100,100,1,0,1,2.6,1.6,2,80,80,74,1\n")
	b.WriteString("Style: En,Noto Sans,34,&H00C4DCE8,&H000000FF,&H000A0A0A,&H70000000,0,0,0,0,100,100,0.4,0,1,2.0,1.2,2,80,80,30,1\n\n")
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	if strings.TrimSpace(zh) != "" {
		fmt.Fprintf(&b, "Dialogue: 0,0:00:00.00,0:00:10.00,Zh,,0,0,0,,%s\n", escapeASSText(zh))
	}
	if strings.TrimSpace(en) != "" {
		fmt.Fprintf(&b, "Dialogue: 0,0:00:00.00,0:00:10.00,En,,0,0,0,,%s\n", escapeASSText(en))
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

func escapeASSText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "\r\n", `\N`)
	s = strings.ReplaceAll(s, "\n", `\N`)
	s = strings.ReplaceAll(s, "{", "(")
	s = strings.ReplaceAll(s, "}", ")")
	return s
}

type StitchItem struct {
	RawImagePath string
	QuoteZh      string
	QuoteEn      string
}

// StitchDialogueStrip produces the classic cinema long-strip PNG:
// Frame 0 in full 16:9 with bilingual subtitle + Frames 1..N showing bottom subtitle strip only.
func StitchDialogueStrip(ctx context.Context, items []StitchItem, outPNGPath, tmpDir, fontDir, workID string) error {
	if len(items) < 2 {
		return fmt.Errorf("at least 2 frames required to stitch")
	}
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPNGPath), 0o755); err != nil {
		return err
	}

	const targetW = 1280
	var decoded []image.Image
	for i, it := range items {
		scaledPath := filepath.Join(tmpDir, fmt.Sprintf("norm_%d.jpg", i))
		burnedPath := filepath.Join(tmpDir, fmt.Sprintf("burn_%d.jpg", i))
		cmd := exec.CommandContext(ctx, "ffmpeg",
			"-y", "-v", "error",
			"-i", it.RawImagePath,
			"-vf", fmt.Sprintf("scale=%d:-2", targetW),
			"-frames:v", "1", "-q:v", "2", scaledPath,
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("normalize stitch frame %d: %s (%w)", i, strings.TrimSpace(string(out)), err)
		}
		if err := BurnSubtitleOnStill(ctx, scaledPath, burnedPath, it.QuoteZh, it.QuoteEn, fontDir, workID); err != nil {
			return err
		}
		f, err := os.Open(burnedPath)
		if err != nil {
			return err
		}
		img, _, err := image.Decode(f)
		f.Close()
		if err != nil {
			return err
		}
		decoded = append(decoded, img)
	}

	firstBounds := decoded[0].Bounds()
	w := firstBounds.Dx()
	firstH := firstBounds.Dy()
	stripH := firstH / 5
	if stripH < 116 {
		stripH = 116
	}
	if stripH > firstH {
		stripH = firstH
	}

	totalH := firstH + (len(decoded)-1)*stripH
	canvas := image.NewRGBA(image.Rect(0, 0, w, totalH))
	draw.Draw(canvas, image.Rect(0, 0, w, firstH), decoded[0], firstBounds.Min, draw.Src)

	y := firstH
	for i := 1; i < len(decoded); i++ {
		b := decoded[i].Bounds()
		srcY := b.Max.Y - stripH
		if srcY < b.Min.Y {
			srcY = b.Min.Y
		}
		draw.Draw(canvas, image.Rect(0, y, w, y+stripH), decoded[i], image.Pt(b.Min.X, srcY), draw.Src)
		y += stripH
	}

	outF, err := os.Create(outPNGPath)
	if err != nil {
		return err
	}
	defer outF.Close()
	return png.Encode(outF, canvas)
}
