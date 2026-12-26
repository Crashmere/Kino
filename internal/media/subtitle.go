package media

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	encunicode "golang.org/x/text/encoding/unicode"
)

type SubtitleCue struct {
	ID       string  `json:"id"`
	Sec      float64 `json:"sec"`
	EndSec   float64 `json:"endSec"`
	Zh       string  `json:"zh"`
	En       string  `json:"en"`
	FullText string  `json:"text"`
}

func IsVideoFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mkv", ".mp4", ".m4v", ".mov", ".webm", ".avi", ".ts", ".m2ts", ".flv", ".wmv", ".mpg", ".mpeg":
		return true
	default:
		return false
	}
}

func IsSubtitleFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ass", ".ssa", ".srt", ".vtt":
		return true
	default:
		return false
	}
}

func IsFontFile(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".ttf", ".otf", ".ttc", ".woff2", ".woff":
		return true
	default:
		return false
	}
}

func DetectSubtitleFormat(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".ass":
		return "ASS"
	case ".ssa":
		return "SSA"
	case ".vtt":
		return "VTT"
	default:
		return "SRT"
	}
}

func DetectSubtitleLang(filename string) (lang, label string, forced bool) {
	lower := strings.ToLower(filename)
	forced = strings.Contains(lower, "forced") || strings.Contains(lower, "sign") || strings.Contains(lower, "注释")
	switch {
	case strings.Contains(lower, "chs&eng") || strings.Contains(lower, "sc&en") || strings.Contains(lower, "双语") || strings.Contains(lower, "双字") || strings.Contains(lower, "bilingual"):
		lang, label = "zh", "中英双字"
	case strings.Contains(lower, ".chs") || strings.Contains(lower, ".sc.") || strings.Contains(lower, ".zh-cn") || strings.Contains(lower, ".zh.") || strings.Contains(lower, "简体") || strings.Contains(lower, "中字"):
		lang, label = "zh", "简体中文"
	case strings.Contains(lower, ".cht") || strings.Contains(lower, ".tc.") || strings.Contains(lower, ".zh-tw") || strings.Contains(lower, ".zh-hk") || strings.Contains(lower, "繁体"):
		lang, label = "zh-Hant", "繁体中文"
	case strings.Contains(lower, ".en.") || strings.Contains(lower, ".eng") || strings.Contains(lower, "english"):
		lang, label = "en", "English"
	case strings.Contains(lower, ".ja.") || strings.Contains(lower, ".jpn") || strings.Contains(lower, "日字"):
		lang, label = "ja", "日本語"
	default:
		lang, label = "zh", strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	}
	if forced {
		label += " · 强制注释"
	}
	return lang, label, forced
}

// NormalizeToUTF8 detects UTF-8/UTF-16/GB18030/Big5/Shift_JIS/Windows-1252 and converts to BOM-less UTF-8 with LF newlines.
func NormalizeToUTF8(raw []byte) ([]byte, string, error) {
	if len(raw) == 0 {
		return []byte{}, "UTF-8", nil
	}
	// UTF-8 BOM
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		clean := normalizeLF(raw[3:])
		return clean, "UTF-8-BOM", nil
	}
	// UTF-16 LE / BE BOM
	if bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) {
		dec, err := encunicode.UTF16(encunicode.LittleEndian, encunicode.UseBOM).NewDecoder().Bytes(raw)
		if err == nil {
			return normalizeLF(dec), "UTF-16LE", nil
		}
	}
	if bytes.HasPrefix(raw, []byte{0xFE, 0xFF}) {
		dec, err := encunicode.UTF16(encunicode.BigEndian, encunicode.UseBOM).NewDecoder().Bytes(raw)
		if err == nil {
			return normalizeLF(dec), "UTF-16BE", nil
		}
	}
	if utf8.Valid(raw) {
		return normalizeLF(raw), "UTF-8", nil
	}

	candidates := []struct {
		name  string
		enc   encoding.Encoding
		bonus int
	}{
		{"GB18030", simplifiedchinese.GB18030, 6},
		{"Big5", traditionalchinese.Big5, 2},
		{"Shift_JIS", japanese.ShiftJIS, 0},
		{"Windows-1252", charmap.Windows1252, -2},
	}

	bestScore := -1_000_000
	var bestBytes []byte
	bestName := "GB18030"
	for _, c := range candidates {
		dec, err := c.enc.NewDecoder().Bytes(raw)
		if err != nil {
			continue
		}
		score := scoreDecodedSubtitle(string(dec)) + c.bonus
		if score > bestScore {
			bestScore = score
			bestBytes = dec
			bestName = c.name
		}
	}
	if bestBytes == nil {
		return normalizeLF(bytes.ToValidUTF8(raw, []byte{})), "UTF-8-RECOVERED", nil
	}
	return normalizeLF(bestBytes), bestName, nil
}

func normalizeLF(b []byte) []byte {
	b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
	b = bytes.ReplaceAll(b, []byte("\r"), []byte("\n"))
	return b
}

func scoreDecodedSubtitle(s string) int {
	score := 0
	n := 0
	for _, r := range s {
		n++
		if n > 8000 {
			break
		}
		switch {
		case r == unicode.ReplacementChar:
			score -= 80
		case r >= 0xFF61 && r <= 0xFF9F: // Halfwidth katakana (common GBK-as-Shift_JIS mojibake)
			score -= 25
		case r < 32 && r != '\n' && r != '\r' && r != '\t':
			score -= 30
		case strings.ContainsRune("，。！？：；、“”‘’（）《》—…", r):
			score += 8
		case r >= 0x4E00 && r <= 0x9FFF:
			score += 5
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			score += 3
		case r >= 32 && r < 127 || r == '\n' || r == '\t':
			score += 1
		}
	}
	return score
}

var (
	reSxxExx    = regexp.MustCompile(`(?i)S(\d{1,2})\s*E(\d{1,3})`)
	reNxNN      = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{1,3})\b`)
	reSP        = regexp.MustCompile(`(?i)\b(?:SP|OVA|OAD)\s*(\d{1,2})\b`)
	reEpTag     = regexp.MustCompile(`(?i)(?:EP|E|第)\s*(\d{1,3})\s*(?:集|话|話)?`)
	reBracketEp = regexp.MustCompile(`\[(\d{1,3})(?:v\d)?\]`)
	reDashEp    = regexp.MustCompile(`\s-\s(\d{1,3})(?:\s|\[|\.)`)
)

// ParseEpisodeNumber extracts (season, episode) from filenames for unified local scan and batch subtitle matching.
func ParseEpisodeNumber(filename string) (season int, episode int, ok bool) {
	base := filepath.Base(filename)
	if m := reSxxExx.FindStringSubmatch(base); len(m) == 3 {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		return s, e, true
	}
	if m := reNxNN.FindStringSubmatch(base); len(m) == 3 {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		return s, e, true
	}
	if m := reSP.FindStringSubmatch(base); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		return 0, e, true
	}
	if m := reEpTag.FindStringSubmatch(base); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		return 1, e, true
	}
	if m := reBracketEp.FindStringSubmatch(base); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		if e > 0 && e < 400 {
			return 1, e, true
		}
	}
	if m := reDashEp.FindStringSubmatch(base); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		if e > 0 && e < 400 {
			return 1, e, true
		}
	}
	return 0, 0, false
}

var (
	reSRTTime = regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})`)
	reVTTTime = regexp.MustCompile(`(?:(\d{1,2}):)?(\d{2}):(\d{2})\.(\d{1,3})\s*-->\s*(?:(\d{1,2}):)?(\d{2}):(\d{2})\.(\d{1,3})`)
	reASSTag  = regexp.MustCompile(`\{[^}]*\}`)
	reHTMLTag = regexp.MustCompile(`<[^>]*>`)
)

func ParseCues(raw []byte, format string) []SubtitleCue {
	text := string(normalizeLF(raw))
	f := strings.ToUpper(format)
	if f == "ASS" || f == "SSA" {
		return parseASSCues(text)
	}
	return parseSRTVTTCues(text)
}

func parseASSCues(text string) []SubtitleCue {
	lines := strings.Split(text, "\n")
	cues := make([]SubtitleCue, 0, 256)
	startIdx, endIdx, textIdx := 1, 2, 9
	inEvents := false
	idx := 0
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.EqualFold(trim, "[Events]") {
			inEvents = true
			continue
		}
		if strings.HasPrefix(trim, "[") && strings.HasSuffix(trim, "]") {
			inEvents = false
			continue
		}
		if !inEvents {
			continue
		}
		if strings.HasPrefix(trim, "Format:") {
			cols := strings.Split(strings.TrimPrefix(trim, "Format:"), ",")
			for i, col := range cols {
				switch strings.ToLower(strings.TrimSpace(col)) {
				case "start":
					startIdx = i
				case "end":
					endIdx = i
				case "text":
					textIdx = i
				}
			}
			continue
		}
		if !strings.HasPrefix(trim, "Dialogue:") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(trim, "Dialogue:"))
		parts := strings.SplitN(rest, ",", textIdx+1)
		if len(parts) <= textIdx {
			continue
		}
		st := parseASSTimestamp(parts[startIdx])
		et := parseASSTimestamp(parts[endIdx])
		rawText := parts[textIdx]
		// Skip vector drawing commands {\p1}...
		if strings.Contains(rawText, `\p1`) || strings.Contains(rawText, `\p2`) {
			continue
		}
		clean := reASSTag.ReplaceAllString(rawText, "")
		clean = strings.ReplaceAll(clean, `\N`, "\n")
		clean = strings.ReplaceAll(clean, `\n`, "\n")
		clean = strings.ReplaceAll(clean, `\h`, " ")
		clean = strings.TrimSpace(clean)
		if clean == "" {
			continue
		}
		idx++
		zh, en := splitBilingual(clean)
		cues = append(cues, SubtitleCue{
			ID:       fmt.Sprintf("c%d", idx),
			Sec:      st,
			EndSec:   et,
			Zh:       zh,
			En:       en,
			FullText: clean,
		})
	}
	return cues
}

func parseASSTimestamp(s string) float64 {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 3 {
		return 0
	}
	h, _ := strconv.Atoi(parts[0])
	m, _ := strconv.Atoi(parts[1])
	sec, _ := strconv.ParseFloat(parts[2], 64)
	return float64(h*3600+m*60) + sec
}

func parseSRTVTTCues(text string) []SubtitleCue {
	blocks := strings.Split(text, "\n\n")
	cues := make([]SubtitleCue, 0, len(blocks))
	idx := 0
	for _, blk := range blocks {
		lines := strings.Split(strings.TrimSpace(blk), "\n")
		timeLine := -1
		var st, et float64
		for i, l := range lines {
			if m := reSRTTime.FindStringSubmatch(l); len(m) == 9 {
				st = hmsMs(m[1], m[2], m[3], m[4])
				et = hmsMs(m[5], m[6], m[7], m[8])
				timeLine = i
				break
			}
			if m := reVTTTime.FindStringSubmatch(l); len(m) == 9 {
				st = hmsMs(m[1], m[2], m[3], m[4])
				et = hmsMs(m[5], m[6], m[7], m[8])
				timeLine = i
				break
			}
		}
		if timeLine < 0 || timeLine+1 >= len(lines) {
			continue
		}
		body := strings.Join(lines[timeLine+1:], "\n")
		body = reHTMLTag.ReplaceAllString(body, "")
		body = reASSTag.ReplaceAllString(body, "")
		body = strings.TrimSpace(body)
		if body == "" {
			continue
		}
		idx++
		zh, en := splitBilingual(body)
		cues = append(cues, SubtitleCue{
			ID:       fmt.Sprintf("c%d", idx),
			Sec:      st,
			EndSec:   et,
			Zh:       zh,
			En:       en,
			FullText: body,
		})
	}
	return cues
}

func hmsMs(hs, ms, ss, mss string) float64 {
	h, _ := strconv.Atoi(hs)
	m, _ := strconv.Atoi(ms)
	s, _ := strconv.Atoi(ss)
	for len(mss) < 3 {
		mss += "0"
	}
	mil, _ := strconv.Atoi(mss[:3])
	return float64(h*3600+m*60+s) + float64(mil)/1000.0
}

func splitBilingual(body string) (zh, en string) {
	lines := strings.Split(body, "\n")
	var zhLines, enLines []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if hasCJK(l) {
			zhLines = append(zhLines, l)
		} else {
			enLines = append(enLines, l)
		}
	}
	if len(zhLines) == 0 && len(enLines) > 0 {
		return strings.Join(enLines, " "), ""
	}
	return strings.Join(zhLines, " "), strings.Join(enLines, " ")
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			return true
		}
	}
	return false
}

// ToWebVTT outputs standard WebVTT with optional offset applied (used for iOS native fullscreen compatibility).
func ToWebVTT(cues []SubtitleCue, offsetSec float64) string {
	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for _, c := range cues {
		st := c.Sec + offsetSec
		et := c.EndSec + offsetSec
		if et <= 0 {
			continue
		}
		if st < 0 {
			st = 0
		}
		fmt.Fprintf(&b, "%s --> %s\n%s\n\n", fmtVTTTime(st), fmtVTTTime(et), c.FullText)
	}
	return b.String()
}

func fmtVTTTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}
	ms := int64(sec * 1000)
	h := ms / 3600000
	m := (ms % 3600000) / 60000
	s := (ms % 60000) / 1000
	rem := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, s, rem)
}
