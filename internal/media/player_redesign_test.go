package media

import (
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
