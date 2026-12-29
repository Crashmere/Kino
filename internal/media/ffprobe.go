package media

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

type ProbeAudio struct {
	StreamIndex   int
	Codec         string
	Language      string
	Title         string
	Channels      int
	ChannelLayout string
	BitrateBps    int64
	IsDefault     bool
}

type ProbeSubtitle struct {
	StreamIndex int
	Codec       string
	Format      string // ASS / SSA / SRT / VTT / PGS / VOBSUB
	Language    string
	Title       string
	IsDefault   bool
	IsForced    bool
	IsText      bool
}

type ProbeFont struct {
	StreamIndex int
	Filename    string
	MimeType    string
}

type ProbeChapter struct {
	Index   int
	Title   string
	StartMs int64
	EndMs   int64
	Kind    string // chapter | op | ed
}

type ProbeResult struct {
	Container            string
	DurationMs           int64
	BitrateBps           int64
	Width                int
	Height               int
	VideoCodec           string
	VideoProfile         string
	PixFmt               string
	CodecTag             string
	BitDepth             int
	HDRType              string // sdr | hdr10 | hlg | dv
	DVProfile            int
	FPSNum               int
	FPSDen               int
	SARNum               int
	SARDen               int
	Rotation             int
	MainVideoStreamIndex int
	VideoStreamCount     int
	FastStart            bool
	AudioTracks          []ProbeAudio
	Subtitles            []ProbeSubtitle
	Fonts                []ProbeFont
	Chapters             []ProbeChapter
}

type ffprobeJSON struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		BitRate    string `json:"bit_rate"`
	} `json:"format"`
	Streams []struct {
		Index             int               `json:"index"`
		CodecType         string            `json:"codec_type"`
		CodecName         string            `json:"codec_name"`
		CodecTagString    string            `json:"codec_tag_string"`
		Profile           string            `json:"profile"`
		Width             int               `json:"width"`
		Height            int               `json:"height"`
		SampleAspectRatio string            `json:"sample_aspect_ratio"`
		PixFmt            string            `json:"pix_fmt"`
		BitsPerRaw        string            `json:"bits_per_raw_sample"`
		ColorTransfer     string            `json:"color_transfer"`
		ColorPrimaries    string            `json:"color_primaries"`
		AvgFrameRate      string            `json:"avg_frame_rate"`
		RFrameRate        string            `json:"r_frame_rate"`
		BitRate           string            `json:"bit_rate"`
		Channels          int               `json:"channels"`
		ChannelLayout     string            `json:"channel_layout"`
		Tags              map[string]string `json:"tags"`
		Disposition       struct {
			Default     int `json:"default"`
			Forced      int `json:"forced"`
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
		SideDataList []struct {
			SideDataType string `json:"side_data_type"`
			Rotation     int    `json:"rotation"`
			DVProfile    int    `json:"dv_profile"`
		} `json:"side_data_list"`
	} `json:"streams"`
	Chapters []struct {
		ID        int               `json:"id"`
		StartTime string            `json:"start_time"`
		EndTime   string            `json:"end_time"`
		Tags      map[string]string `json:"tags"`
	} `json:"chapters"`
}

// CheckMP4FastStart inspects top-level ISO BMFF atoms to verify whether moov appears before mdat.
func CheckMP4FastStart(absPath string) bool {
	f, err := os.Open(absPath)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	fileSize := fi.Size()
	var offset int64
	var hdr [16]byte
	for steps := 0; steps < 64 && offset+8 <= fileSize; steps++ {
		if _, err := f.ReadAt(hdr[:8], offset); err != nil && err != io.EOF {
			return false
		}
		boxSize := int64(binary.BigEndian.Uint32(hdr[0:4]))
		boxType := string(hdr[4:8])
		if boxType == "moov" {
			return true
		}
		if boxType == "mdat" {
			return false
		}
		if boxSize == 1 {
			if offset+16 > fileSize {
				return false
			}
			if _, err := f.ReadAt(hdr[8:16], offset+8); err != nil {
				return false
			}
			boxSize = int64(binary.BigEndian.Uint64(hdr[8:16]))
		} else if boxSize == 0 {
			return false
		}
		if boxSize < 8 {
			return false
		}
		offset += boxSize
	}
	return false
}

func ProbeMedia(ctx context.Context, absPath string) (*ProbeResult, error) {
	cmd := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		"-show_chapters",
		absPath,
	)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed: %s (%w)", strings.TrimSpace(stderr.String()), err)
	}
	var raw ffprobeJSON
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parse ffprobe json: %w", err)
	}

	res := &ProbeResult{
		Container:            raw.Format.FormatName,
		BitDepth:             8,
		HDRType:              "sdr",
		FPSDen:               1,
		SARNum:               1,
		SARDen:               1,
		MainVideoStreamIndex: -1,
	}
	if d, err := strconv.ParseFloat(raw.Format.Duration, 64); err == nil && d > 0 {
		res.DurationMs = int64(d * 1000)
	}
	if br, err := strconv.ParseInt(raw.Format.BitRate, 10, 64); err == nil {
		res.BitrateBps = br
	}
	if strings.Contains(strings.ToLower(res.Container), "mp4") && !strings.Contains(strings.ToLower(res.Container), "matroska") {
		res.FastStart = CheckMP4FastStart(absPath)
	}

	videoFound := false
	for _, st := range raw.Streams {
		switch st.CodecType {
		case "video":
			res.VideoStreamCount++
			if videoFound || st.Disposition.AttachedPic == 1 || st.CodecName == "mjpeg" || st.CodecName == "png" || st.CodecName == "bmp" || st.CodecName == "webp" {
				continue
			}
			videoFound = true
			res.MainVideoStreamIndex = st.Index
			res.Width = st.Width
			res.Height = st.Height
			res.VideoCodec = st.CodecName
			res.VideoProfile = st.Profile
			res.PixFmt = st.PixFmt
			res.CodecTag = st.CodecTagString
			res.BitDepth = parseBitDepth(st.BitsPerRaw, st.PixFmt)
			res.HDRType, res.DVProfile = detectHDR(st.ColorTransfer, st.ColorPrimaries, st.SideDataList)
			res.FPSNum, res.FPSDen = parseFraction(st.AvgFrameRate, st.RFrameRate)
			res.SARNum, res.SARDen = parseSAR(st.SampleAspectRatio)
			for _, sd := range st.SideDataList {
				if sd.Rotation != 0 {
					res.Rotation = sd.Rotation
				}
			}
			if rotStr := tagFold(st.Tags, "rotate"); rotStr != "" {
				if rot, err := strconv.Atoi(rotStr); err == nil && rot != 0 {
					res.Rotation = rot
				}
			}

		case "audio":
			lang := tagFold(st.Tags, "language")
			if lang == "" {
				lang = "und"
			}
			br, _ := strconv.ParseInt(st.BitRate, 10, 64)
			res.AudioTracks = append(res.AudioTracks, ProbeAudio{
				StreamIndex:   st.Index,
				Codec:         st.CodecName,
				Language:      lang,
				Title:         tagFold(st.Tags, "title"),
				Channels:      st.Channels,
				ChannelLayout: st.ChannelLayout,
				BitrateBps:    br,
				IsDefault:     st.Disposition.Default == 1,
			})

		case "subtitle":
			format, isText := mapSubCodec(st.CodecName)
			if format == "" {
				continue
			}
			lang := tagFold(st.Tags, "language")
			if lang == "" {
				lang = "und"
			}
			res.Subtitles = append(res.Subtitles, ProbeSubtitle{
				StreamIndex: st.Index,
				Codec:       st.CodecName,
				Format:      format,
				Language:    lang,
				Title:       tagFold(st.Tags, "title"),
				IsDefault:   st.Disposition.Default == 1,
				IsForced:    st.Disposition.Forced == 1,
				IsText:      isText,
			})

		case "attachment":
			fname := tagFold(st.Tags, "filename")
			mime := strings.ToLower(tagFold(st.Tags, "mimetype"))
			if IsFontFile(fname) || strings.Contains(mime, "font") || strings.Contains(mime, "truetype") || strings.Contains(mime, "opentype") {
				res.Fonts = append(res.Fonts, ProbeFont{
					StreamIndex: st.Index,
					Filename:    fname,
					MimeType:    mime,
				})
			}
		}
	}

	for idx, ch := range raw.Chapters {
		st, _ := strconv.ParseFloat(ch.StartTime, 64)
		et, _ := strconv.ParseFloat(ch.EndTime, 64)
		title := tagFold(ch.Tags, "title")
		res.Chapters = append(res.Chapters, ProbeChapter{
			Index:   idx,
			Title:   title,
			StartMs: int64(st * 1000),
			EndMs:   int64(et * 1000),
			Kind:    classifyChapter(title),
		})
	}
	return res, nil
}

func tagFold(tags map[string]string, key string) string {
	for k, v := range tags {
		if strings.EqualFold(k, key) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func parseBitDepth(rawBits, pixFmt string) int {
	if b, err := strconv.Atoi(rawBits); err == nil && b >= 8 {
		return b
	}
	pf := strings.ToLower(pixFmt)
	if strings.Contains(pf, "12le") || strings.Contains(pf, "12be") || strings.Contains(pf, "p12") {
		return 12
	}
	if strings.Contains(pf, "10le") || strings.Contains(pf, "10be") || strings.Contains(pf, "p010") || strings.Contains(pf, "10") {
		return 10
	}
	return 8
}

func parseSAR(raw string) (int, int) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) == 2 {
		n, err1 := strconv.Atoi(parts[0])
		d, err2 := strconv.Atoi(parts[1])
		if err1 == nil && err2 == nil && n > 0 && d > 0 {
			return n, d
		}
	}
	return 1, 1
}

func detectHDR(transfer, primaries string, sideData []struct {
	SideDataType string `json:"side_data_type"`
	Rotation     int    `json:"rotation"`
	DVProfile    int    `json:"dv_profile"`
}) (string, int) {
	for _, sd := range sideData {
		low := strings.ToLower(sd.SideDataType)
		if strings.Contains(low, "dovi") || strings.Contains(low, "dolby vision") {
			return "dv", sd.DVProfile
		}
	}
	tr := strings.ToLower(strings.TrimSpace(transfer))
	if tr == "smpte2084" {
		return "hdr10", 0
	}
	if tr == "arib-std-b67" {
		return "hlg", 0
	}
	return "sdr", 0
}

func parseFraction(primary, fallback string) (int, int) {
	for _, raw := range []string{primary, fallback} {
		parts := strings.Split(raw, "/")
		if len(parts) == 2 {
			n, err1 := strconv.Atoi(parts[0])
			d, err2 := strconv.Atoi(parts[1])
			if err1 == nil && err2 == nil && n > 0 && d > 0 {
				return n, d
			}
		}
	}
	return 24000, 1001
}

func mapSubCodec(codec string) (string, bool) {
	switch strings.ToLower(codec) {
	case "ass":
		return "ASS", true
	case "ssa":
		return "SSA", true
	case "subrip", "srt", "mov_text", "text":
		return "SRT", true
	case "webvtt":
		return "VTT", true
	case "hdmv_pgs_subtitle", "pgssub":
		return "PGS", false
	case "dvd_subtitle", "vobsub":
		return "VOBSUB", false
	default:
		return "", false
	}
}

func classifyChapter(title string) string {
	t := strings.ToLower(strings.TrimSpace(title))
	if t == "" {
		return "chapter"
	}
	for _, kw := range []string{"opening", "intro", "片头", "主题曲"} {
		if strings.Contains(t, kw) {
			return "op"
		}
	}
	if t == "op" || strings.HasPrefix(t, "op ") || strings.HasSuffix(t, " op") {
		return "op"
	}
	for _, kw := range []string{"ending", "credits", "outro", "片尾", "演职员"} {
		if strings.Contains(t, kw) {
			return "ed"
		}
	}
	if t == "ed" || strings.HasPrefix(t, "ed ") || strings.HasSuffix(t, " ed") {
		return "ed"
	}
	return "chapter"
}

// ExtractEmbeddedSubtitle dumps a single text subtitle stream and normalizes it to BOM-less UTF-8.
func ExtractEmbeddedSubtitle(ctx context.Context, mediaPath string, streamIndex int, format, outPath string) (origEnc string, err error) {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return "", err
	}
	codec := "srt"
	muxFmt := "srt"
	switch strings.ToUpper(format) {
	case "ASS", "SSA":
		codec = "ass"
		muxFmt = "ass"
	case "VTT":
		codec = "webvtt"
		muxFmt = "webvtt"
	}
	tmp := outPath + ".raw"
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-nostdin", "-y", "-v", "error",
		"-i", mediaPath,
		"-map", fmt.Sprintf("0:%d", streamIndex),
		"-c:s", codec,
		"-f", muxFmt,
		tmp,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("extract subtitle stream %d: %s (%w)", streamIndex, strings.TrimSpace(string(out)), err)
	}
	raw, err := os.ReadFile(tmp)
	_ = os.Remove(tmp)
	if err != nil {
		return "", err
	}
	norm, enc, err := NormalizeToUTF8(raw)
	if err != nil {
		return "", err
	}
	return enc, os.WriteFile(outPath, norm, 0o644)
}

// ExtractGraphicSubtitleBackup losslessly archives a PGS (.sup) or VOBSUB (.mks) subtitle stream before normalization.
func ExtractGraphicSubtitleBackup(ctx context.Context, mediaPath string, streamIndex int, format, outPath string) error {
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	muxFmt := "sup"
	if strings.EqualFold(format, "VOBSUB") {
		muxFmt = "matroska"
	}
	tmp := outPath + ".tmp"
	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-nostdin", "-y", "-v", "error",
		"-i", mediaPath,
		"-map", fmt.Sprintf("0:%d", streamIndex),
		"-c:s", "copy",
		"-f", muxFmt,
		tmp,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("backup %s stream %d: %s (%w)", format, streamIndex, strings.TrimSpace(string(out)), err)
	}
	info, err := os.Stat(tmp)
	if err != nil || info.Size() == 0 {
		_ = os.Remove(tmp)
		return fmt.Errorf("empty graphic subtitle backup for stream %d", streamIndex)
	}
	return os.Rename(tmp, outPath)
}

// ExtractEmbeddedFonts extracts MKV font attachments to outDir using ffmpeg -dump_attachment.
func ExtractEmbeddedFonts(ctx context.Context, mediaPath, outDir string, fonts []ProbeFont) ([]string, error) {
	if len(fonts) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, err
	}
	var extracted []string
	for _, f := range fonts {
		safe := SanitizeFilename(f.Filename)
		if safe == "" {
			safe = fmt.Sprintf("font_%d.ttf", f.StreamIndex)
		}
		dst := filepath.Join(outDir, safe)
		cmd := exec.CommandContext(ctx, "ffmpeg",
			"-nostdin", "-y", "-v", "error",
			fmt.Sprintf("-dump_attachment:%d", f.StreamIndex), dst,
			"-i", mediaPath,
		)
		// ffmpeg exits non-zero when no output file is specified even though dump_attachment succeeds.
		_ = cmd.Run()
		if info, err := os.Stat(dst); err == nil && info.Size() > 0 {
			extracted = append(extracted, dst)
		}
	}
	return extracted, nil
}
