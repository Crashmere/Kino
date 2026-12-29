package media

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/Crashmere/Kino/internal/store"
)

func TestMergeBilingualASSCues(t *testing.T) {
	ass := `[Script Info]
ScriptType: v4.00+

[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:01:48.00,0:01:51.00,Chs,,0,0,0,,若不结合我的生活与工作
Dialogue: 0,0:01:48.02,0:01:51.05,Eng,,0,0,0,,cannot be fairly understood,
Dialogue: 0,0:01:55.00,0:01:57.00,Chs,,0,0,0,,独立中文台词
`
	cues := ParseCues([]byte(ass), "ASS")
	if len(cues) != 2 {
		t.Fatalf("expected 2 merged cues, got %d: %+v", len(cues), cues)
	}
	if cues[0].Zh != "若不结合我的生活与工作" || cues[0].En != "cannot be fairly understood," {
		t.Fatalf("unexpected merged cue[0]: %+v", cues[0])
	}
	if cues[1].Zh != "独立中文台词" || cues[1].En != "" {
		t.Fatalf("unexpected cue[1]: %+v", cues[1])
	}
}

func TestPickSubtitleTrackPGSOnlyFallback(t *testing.T) {
	work := &store.WorkDTO{}
	// When both ASS and PGS exist, prefer ASS over PGS
	mixed := []store.SubtitleDTO{
		{ID: "pgs_zh", Lang: "chi", Label: "简体 PGS", Format: "PGS"},
		{ID: "ass_zh", Lang: "zh", Label: "简体 ASS", Format: "ASS"},
	}
	if got := pickSubtitleTrack(mixed, "", work, ""); got == nil || got.ID != "ass_zh" {
		t.Fatalf("expected text subtitle ass_zh, got %+v", got)
	}
	// When ONLY PGS tracks exist (e.g. Silent Hill), auto-select Chinese PGS instead of nil
	pgsOnly := []store.SubtitleDTO{
		{ID: "pgs_en", Lang: "eng", Label: "Eng/SUP", Format: "PGS"},
		{ID: "pgs_zh", Lang: "chi", Label: "Chs/SUP 简体", Format: "PGS"},
	}
	if got := pickSubtitleTrack(pgsOnly, "", work, ""); got == nil || got.ID != "pgs_zh" {
		t.Fatalf("expected fallback Chinese PGS pgs_zh, got %+v", got)
	}
}

func TestIsBrowserNativeContainerAndSpecLabel(t *testing.T) {
	if store.IsBrowserNativeContainer("matroska,webm", "movie.mkv") {
		t.Fatal("MKV reporting matroska,webm must NOT be treated as browser-native")
	}
	if !store.IsBrowserNativeContainer("matroska,webm", "clip.webm") {
		t.Fatal("WebM reporting matroska,webm should be browser-native")
	}
	if !store.IsBrowserNativeContainer("mov,mp4,m4a,3gp,3g2,mj2", "movie.mp4") {
		t.Fatal("MP4 should be browser-native")
	}
	if got := store.BuildSpecLabel(3840, 1600, "hdr10"); got != "4K HDR10" {
		t.Fatalf("cinemascope 4K HDR10 expected '4K HDR10', got %q", got)
	}
	if got := store.BuildSpecLabel(1920, 800, "sdr"); got != "1080p" {
		t.Fatalf("cinemascope 1080p expected '1080p', got %q", got)
	}
}

func TestCheckMP4FastStart(t *testing.T) {
	writeBox := func(tag string, payloadLen uint32) []byte {
		b := make([]byte, 8+payloadLen)
		binary.BigEndian.PutUint32(b[0:4], 8+payloadLen)
		copy(b[4:8], tag)
		return b
	}
	dir := t.TempDir()
	fast := filepath.Join(dir, "fast.mp4")
	slow := filepath.Join(dir, "slow.mp4")
	var b1, b2 []byte
	b1 = append(b1, writeBox("ftyp", 16)...)
	b1 = append(b1, writeBox("moov", 24)...)
	b1 = append(b1, writeBox("mdat", 32)...)
	b2 = append(b2, writeBox("ftyp", 16)...)
	b2 = append(b2, writeBox("mdat", 32)...)
	b2 = append(b2, writeBox("moov", 24)...)
	if err := os.WriteFile(fast, b1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(slow, b2, 0o644); err != nil {
		t.Fatal(err)
	}
	if !CheckMP4FastStart(fast) {
		t.Fatal("expected fast.mp4 (moov before mdat) to return true")
	}
	if CheckMP4FastStart(slow) {
		t.Fatal("expected slow.mp4 (mdat before moov) to return false")
	}
}

func TestInspectNormalizationModes(t *testing.T) {
	canonical := &ProbeResult{
		Container:        "mov,mp4,m4a,3gp,3g2,mj2",
		VideoCodec:       "h264",
		PixFmt:           "yuv420p",
		BitDepth:         8,
		Width:            1920,
		Height:           1080,
		FPSNum:           24000,
		FPSDen:           1001,
		HDRType:          "sdr",
		SARNum:           1,
		SARDen:           1,
		VideoStreamCount: 1,
		FastStart:        true,
		AudioTracks:      []ProbeAudio{{StreamIndex: 1, Codec: "aac", Channels: 2, IsDefault: true}},
	}
	if plan := InspectNormalization(canonical, "/tmp/a.mp4"); plan.Mode != "skip" {
		t.Fatalf("expected skip for canonical mp4, got %+v", plan)
	}

	mkvRemux := *canonical
	mkvRemux.Container = "matroska,webm"
	mkvRemux.FastStart = false
	if plan := InspectNormalization(&mkvRemux, "/tmp/a.mkv"); plan.Mode != "remux" {
		t.Fatalf("expected remux for H.264 8-bit MKV, got %+v", plan)
	}

	hevc10 := *canonical
	hevc10.VideoCodec = "hevc"
	hevc10.PixFmt = "yuv420p10le"
	hevc10.BitDepth = 10
	if plan := InspectNormalization(&hevc10, "/tmp/a.mp4"); plan.Mode != "transcode" {
		t.Fatalf("expected transcode for HEVC 10-bit, got %+v", plan)
	}

	highFPS := *canonical
	highFPS.FPSNum = 120
	highFPS.FPSDen = 1
	if plan := InspectNormalization(&highFPS, "/tmp/a.mp4"); plan.Mode != "transcode" {
		t.Fatalf("expected transcode for 120fps, got %+v", plan)
	}
}
