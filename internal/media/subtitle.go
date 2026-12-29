package media

import (
	"bytes"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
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

var reForcedSubTag = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(])(?:forced|signs?\s*&\s*songs?|songs?\s*&\s*signs?)(?:$|[\s._\-\]\)])|[\s._\-\[\(]signs(?:$|[\s._\-\]\)])|注释|特效`)

func DetectSubtitleLang(filename string) (lang, label string, forced bool) {
	base := filepath.Base(filename)
	lower := strings.ToLower(base)
	forced = reForcedSubTag.MatchString(lower)
	switch {
	case strings.Contains(lower, "chs&eng") || strings.Contains(lower, "sc&en") || strings.Contains(lower, "chs_eng") || strings.Contains(lower, "双语") || strings.Contains(lower, "双字") || strings.Contains(lower, "bilingual"):
		lang, label = "zh", "中英双字"
	case strings.Contains(lower, ".chs") || strings.Contains(lower, "_chs") || strings.Contains(lower, ".sc.") || strings.Contains(lower, "_sc.") || strings.Contains(lower, "[sc]") || strings.Contains(lower, ".zh-cn") || strings.Contains(lower, ".zh-hans") || strings.Contains(lower, ".zh.") || strings.Contains(lower, "_zh.") || strings.Contains(lower, ".chi.") || strings.Contains(lower, "简体") || strings.Contains(lower, "中字"):
		lang, label = "zh", "简体中文"
	case strings.Contains(lower, ".cht") || strings.Contains(lower, "_cht") || strings.Contains(lower, ".tc.") || strings.Contains(lower, "_tc.") || strings.Contains(lower, "[tc]") || strings.Contains(lower, ".zh-tw") || strings.Contains(lower, ".zh-hk") || strings.Contains(lower, ".zh-hant") || strings.Contains(lower, "繁体"):
		lang, label = "zh-Hant", "繁体中文"
	case strings.Contains(lower, ".en.") || strings.Contains(lower, "_en.") || strings.Contains(lower, "-en.") || strings.Contains(lower, ".eng") || strings.Contains(lower, "_eng") || strings.Contains(lower, "english"):
		lang, label = "en", "English"
	case strings.Contains(lower, ".ja.") || strings.Contains(lower, "_ja.") || strings.Contains(lower, ".jp.") || strings.Contains(lower, ".jpn") || strings.Contains(lower, "_jpn") || strings.Contains(lower, "日字") || strings.Contains(lower, "日语"):
		lang, label = "ja", "日本語"
	case strings.Contains(lower, ".ko.") || strings.Contains(lower, ".kor") || strings.Contains(lower, "韩字"):
		lang, label = "ko", "한국어"
	case strings.Contains(lower, ".fr.") || strings.Contains(lower, ".fra") || strings.Contains(lower, ".fre"):
		lang, label = "fr", "Français"
	default:
		lang, label = "und", strings.TrimSuffix(base, filepath.Ext(base))
	}
	if forced {
		label += " · 强制注释"
	}
	return lang, label, forced
}

func detectBOMlessUTF16(raw []byte) (endian encunicode.Endianness, ok bool) {
	sample := raw
	if len(sample) > 2048 {
		sample = sample[:2048]
	}
	sample = sample[:len(sample)-(len(sample)%2)]
	if len(sample) < 4 {
		return encunicode.LittleEndian, false
	}
	evenNull, oddNull := 0, 0
	pairs := len(sample) / 2
	for i := 0; i < len(sample); i += 2 {
		if sample[i] == 0 {
			evenNull++
		}
		if sample[i+1] == 0 {
			oddNull++
		}
	}
	if oddNull > pairs/4 && evenNull < pairs/10 {
		return encunicode.LittleEndian, true
	}
	if evenNull > pairs/4 && oddNull < pairs/10 {
		return encunicode.BigEndian, true
	}
	return encunicode.LittleEndian, false
}

// NormalizeToUTF8 detects UTF-8/UTF-16/GB18030/Big5/Shift_JIS/Windows-1252 and converts to BOM-less UTF-8 with LF newlines.
func NormalizeToUTF8(raw []byte) ([]byte, string, error) {
	if len(raw) == 0 {
		return []byte{}, "UTF-8", nil
	}
	if bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		clean := normalizeLF(raw[3:])
		return clean, "UTF-8-BOM", nil
	}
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
	// Detect BOM-less UTF-16 BEFORE utf8.Valid (since 0x00 is valid ASCII UTF-8)
	if end, ok := detectBOMlessUTF16(raw); ok {
		dec, err := encunicode.UTF16(end, encunicode.IgnoreBOM).NewDecoder().Bytes(raw)
		if err == nil && utf8.Valid(dec) {
			name := "UTF-16LE"
			if end == encunicode.BigEndian {
				name = "UTF-16BE"
			}
			return normalizeLF(dec), name, nil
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
		{"GB18030", simplifiedchinese.GB18030, 2},
		{"Big5", traditionalchinese.Big5, 1},
		{"Shift_JIS", japanese.ShiftJIS, 0},
		{"EUC-JP", japanese.EUCJP, -1},
		{"EUC-KR", korean.EUCKR, 0},
		{"Windows-1251", charmap.Windows1251, -2},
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

const commonZhChars = "的一是不了人在我有他这为之大来以个中上们到说国和地也子时道出而要于就下得可你年生自会那后能对着事其里所去行过家十用发天如然作方成者多日都三小军二无同么经法当起与好看学进种将还分此心前面又定见只主没公从我你他她它們這為國時會對進種還從見沒說開點經現麼當給聽讓問話頭實樣東車書長門飛風馬魚鳥龍體學愛"

func scoreDecodedSubtitle(s string) int {
	// For ASS/SSA files with large ASCII headers or embedded [Fonts], score starting from [Events]
	if idx := strings.Index(strings.ToLower(s), "[events]"); idx >= 0 {
		s = s[idx:]
	}
	score := 0
	n := 0
	for _, r := range s {
		n++
		if n > 24000 {
			break
		}
		switch {
		case r == unicode.ReplacementChar:
			score -= 80
		case r >= 0xFF61 && r <= 0xFF9F: // Halfwidth katakana (common GBK-as-Shift_JIS mojibake)
			score -= 25
		case r >= 0xE000 && r <= 0xF8FF: // Private Use Area
			score -= 30
		case r < 32 && r != '\n' && r != '\r' && r != '\t':
			score -= 30
		case strings.ContainsRune("，。！？：；、“”‘’（）《》「」『』—…", r):
			score += 10
		case strings.ContainsRune(commonZhChars, r):
			score += 9
		case r >= 0x4E00 && r <= 0x9FFF:
			score += 3
		case unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			score += 5
		case unicode.Is(unicode.Hangul, r):
			score += 6
		case unicode.Is(unicode.Cyrillic, r):
			score += 4
		case r >= 32 && r < 127 || r == '\n' || r == '\t':
			score += 1
		}
	}
	return score
}

var (
	reSxxExx    = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(])S(\d{1,2})\s*E(\d{1,3})(?:$|[^0-9])`)
	reNxNN      = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{1,3})\b`)
	reSP        = regexp.MustCompile(`(?i)\b(?:SP|OVA|OAD)\s*(\d{1,2})\b`)
	reZhEp      = regexp.MustCompile(`第\s*(\d{1,3})\s*[集话話]`)
	reBracketEp = regexp.MustCompile(`\[(\d{1,3})(?:v\d)?\]`)
	reDashEp    = regexp.MustCompile(`\s-\s(\d{1,3})(?:\s|\[|\.|v\d)`)
	reEpTag     = regexp.MustCompile(`(?i)(?:^|[\s._\-\[\(])(?:EP|E)\s*(\d{1,3})(?:$|[^0-9A-Za-z])`)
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
	if m := reZhEp.FindStringSubmatch(base); len(m) == 2 {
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
	if m := reEpTag.FindStringSubmatch(base); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		if e > 0 && e < 400 {
			return 1, e, true
		}
	}
	return 0, 0, false
}

// ParseEpisodeNumberWithExplicitSeason also reports whether the filename explicitly carried a season indicator (SxxExx, NxNN, or SP/OVA/OAD).
func ParseEpisodeNumberWithExplicitSeason(filename string) (season int, episode int, explicitSeason bool, ok bool) {
	base := filepath.Base(filename)
	if m := reSxxExx.FindStringSubmatch(base); len(m) == 3 {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		return s, e, true, true
	}
	if m := reNxNN.FindStringSubmatch(base); len(m) == 3 {
		s, _ := strconv.Atoi(m[1])
		e, _ := strconv.Atoi(m[2])
		return s, e, true, true
	}
	if m := reSP.FindStringSubmatch(base); len(m) == 2 {
		e, _ := strconv.Atoi(m[1])
		return 0, e, true, true
	}
	s, e, ok := ParseEpisodeNumber(filename)
	return s, e, false, ok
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

var (
	reASSDraw   = regexp.MustCompile(`\\p[1-9]`)
	reBlankLine = regexp.MustCompile(`\n[ \t]*\n+`)
)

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
		maxIdx := textIdx
		if startIdx > maxIdx {
			maxIdx = startIdx
		}
		if endIdx > maxIdx {
			maxIdx = endIdx
		}
		parts := strings.SplitN(rest, ",", maxIdx+1)
		if len(parts) <= maxIdx {
			continue
		}
		st := parseASSTimestamp(parts[startIdx])
		et := parseASSTimestamp(parts[endIdx])
		rawText := parts[textIdx]
		if reASSDraw.MatchString(rawText) {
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
	sort.SliceStable(cues, func(i, j int) bool {
		if cues[i].Sec != cues[j].Sec {
			return cues[i].Sec < cues[j].Sec
		}
		return cues[i].EndSec < cues[j].EndSec
	})
	return mergeBilingualCues(cues)
}

func mergeBilingualCues(cues []SubtitleCue) []SubtitleCue {
	if len(cues) < 2 {
		return cues
	}
	out := make([]SubtitleCue, 0, len(cues))
	for i := 0; i < len(cues); i++ {
		cur := cues[i]
		if i+1 < len(cues) {
			nxt := cues[i+1]
			startDiff := cur.Sec - nxt.Sec
			if startDiff < 0 {
				startDiff = -startDiff
			}
			endDiff := cur.EndSec - nxt.EndSec
			if endDiff < 0 {
				endDiff = -endDiff
			}
			if startDiff <= 0.15 && endDiff <= 0.35 && cur.En == "" && nxt.En == "" {
				curCJK := hasCJK(cur.FullText)
				nxtCJK := hasCJK(nxt.FullText)
				if curCJK != nxtCJK {
					zh, en := cur.FullText, nxt.FullText
					if !curCJK {
						zh, en = nxt.FullText, cur.FullText
					}
					merged := cur
					if nxt.Sec < merged.Sec {
						merged.Sec = nxt.Sec
					}
					if nxt.EndSec > merged.EndSec {
						merged.EndSec = nxt.EndSec
					}
					merged.Zh = zh
					merged.En = en
					merged.FullText = zh + "\n" + en
					out = append(out, merged)
					i++
					continue
				}
			}
		}
		out = append(out, cur)
	}
	return out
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
	blocks := reBlankLine.Split(text, -1)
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
