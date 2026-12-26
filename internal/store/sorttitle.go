package store

import (
	"strings"
	"unicode"

	"github.com/mozillazg/go-pinyin"
)

var pinyinArgs = func() pinyin.Args {
	a := pinyin.NewArgs()
	a.Style = pinyin.Normal
	return a
}()

// ComputeSortTitle strips leading English articles (The/A/An) and transliterates
// CJK characters to lowercase space-separated pinyin for natural sorting.
func ComputeSortTitle(title, originalTitle string) string {
	src := strings.TrimSpace(title)
	if src == "" {
		src = strings.TrimSpace(originalTitle)
	}
	if src == "" {
		return ""
	}
	lower := strings.ToLower(src)
	for _, art := range []string{"the ", "an ", "a "} {
		if strings.HasPrefix(lower, art) && len(src) > len(art) {
			src = strings.TrimSpace(src[len(art):])
			break
		}
	}

	var b strings.Builder
	var pendingASCII strings.Builder
	flushASCII := func() {
		if pendingASCII.Len() > 0 {
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(strings.ToLower(pendingASCII.String()))
			pendingASCII.Reset()
		}
	}
	for _, r := range src {
		if unicode.Is(unicode.Han, r) {
			flushASCII()
			py := pinyin.SinglePinyin(r, pinyinArgs)
			if len(py) > 0 && py[0] != "" {
				if b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(strings.ToLower(py[0]))
			}
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			pendingASCII.WriteRune(r)
		} else {
			flushASCII()
		}
	}
	flushASCII()
	out := strings.TrimSpace(b.String())
	if out == "" {
		return strings.ToLower(src)
	}
	return out
}
