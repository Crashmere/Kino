package integrate

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/store"
)

func sanitizeMarkdownAlt(s string) string {
	r := strings.NewReplacer("[", "(", "]", ")", "\r\n", " ", "\n", " ", "\r", " ")
	return strings.TrimSpace(r.Replace(s))
}

func formatBlockquote(s string, italic bool) string {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"), "\n")
	var b strings.Builder
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if italic {
			fmt.Fprintf(&b, "> *%s*\n", l)
		} else {
			fmt.Fprintf(&b, "> %s\n", l)
		}
	}
	return b.String()
}

func BuildWorkMarkdown(ctx context.Context, st *store.Store, workID string) (title string, md string, images map[string]string, err error) {
	w, err := st.GetWorkDetail(ctx, workID)
	if err != nil {
		return "", "", nil, err
	}
	logs, _ := st.ListWatchLogs(ctx, workID, 0)
	hls, _ := st.ListHighlights(ctx, "", "", false, workID)

	images = map[string]string{}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s", w.Title)
	if w.Year > 0 {
		fmt.Fprintf(&b, " (%d)", w.Year)
	}
	b.WriteString("\n\n")
	if w.OriginalTitle != "" && w.OriginalTitle != w.Title {
		fmt.Fprintf(&b, "- **原名**：%s\n", w.OriginalTitle)
	}
	if w.Region != "" || len(w.Genres) > 0 {
		fmt.Fprintf(&b, "- **地区 / 类型**：%s · %s\n", w.Region, strings.Join(w.Genres, " / "))
	}
	if len(w.Credits) > 0 {
		var cs []string
		for _, c := range w.Credits {
			cs = append(cs, fmt.Sprintf("%s（%s）", c.Name, c.Role))
		}
		fmt.Fprintf(&b, "- **主创**：%s\n", strings.Join(cs, "、"))
	}
	if w.Rating != nil {
		fmt.Fprintf(&b, "- **个人评分**：★ %.1f / 5.0\n", *w.Rating)
	}
	if w.ShortReview != "" {
		fmt.Fprintf(&b, "- **总短评**：%s\n", w.ShortReview)
	}
	if w.Synopsis != "" {
		fmt.Fprintf(&b, "\n## 简介\n\n%s\n", w.Synopsis)
	}

	if len(logs) > 0 {
		b.WriteString("\n## 观影与多刷日志\n\n")
		for _, l := range logs {
			rStr := ""
			if l.Rating != nil {
				rStr = fmt.Sprintf(" · ★ %.1f", *l.Rating)
			}
			fmt.Fprintf(&b, "- **%s** · %s（%s%s）：%s\n", l.Date, l.RoundLabel, l.SourceLabel, rStr, l.Note)
		}
	}

	if len(hls) > 0 {
		b.WriteString("\n## 高光时刻与台词笔记\n\n")
		for i, h := range hls {
			_, rawRel, burnedRel, gErr := st.GetHighlightRecord(ctx, h.ID)
			imgName := fmt.Sprintf("still_%02d_%s.jpg", i+1, h.ID)
			if gErr == nil {
				chosen := rawRel
				if h.BurnSubtitle && burnedRel != "" {
					chosen = burnedRel
				}
				if chosen != "" {
					images[imgName] = filepath.Join(st.Config().HighlightsDir(), filepath.FromSlash(chosen))
				}
			}
			ts := fmtClock(int(h.TimestampSec))
			epPart := ""
			if h.EpisodeLabel != "" {
				epPart = " · " + h.EpisodeLabel
			}
			fmt.Fprintf(&b, "### %s%s\n\n", ts, epPart)
			if _, ok := images[imgName]; ok {
				alt := sanitizeMarkdownAlt(h.QuoteZh)
				if alt == "" {
					alt = ts
				}
				fmt.Fprintf(&b, "![%s](images/%s)\n\n", alt, imgName)
			}
			if h.QuoteZh != "" {
				b.WriteString(formatBlockquote(h.QuoteZh, false))
			}
			if h.QuoteEn != "" {
				b.WriteString(formatBlockquote(h.QuoteEn, true))
			}
			if h.Note != "" {
				fmt.Fprintf(&b, "\n%s\n", h.Note)
			}
			b.WriteString("\n")
		}
	}

	return w.Title, b.String(), images, nil
}

func WriteWorkMarkdownZIP(ctx context.Context, st *store.Store, workID string, w io.Writer) (string, error) {
	title, md, images, err := BuildWorkMarkdown(ctx, st, workID)
	if err != nil {
		return "", err
	}
	zw := zip.NewWriter(w)
	mdFile, err := zw.Create("README.md")
	if err != nil {
		return "", err
	}
	if _, err := mdFile.Write([]byte(md)); err != nil {
		return "", err
	}

	for name, absPath := range images {
		raw, err := os.ReadFile(absPath)
		if err != nil {
			continue
		}
		f, err := zw.Create("images/" + name)
		if err != nil {
			continue
		}
		_, _ = f.Write(raw)
	}
	if err := zw.Close(); err != nil {
		return "", err
	}
	return title, nil
}

// PushToCurio is intentionally disabled until Curio's chunked upload protocol is wired;
// callers degrade cleanly to local image download.
func PushToCurio(_ context.Context, _ config.Config, _, _, _ string) (ok bool, detail string) {
	return false, "当前版本暂未接入 Curio 推送协议，已降级为本地下载"
}

// PushMarkdownToYuyan is intentionally disabled until Yuyan's structured AST doc protocol is wired;
// callers degrade cleanly to local Markdown ZIP download.
func PushMarkdownToYuyan(ctx context.Context, _ config.Config, st *store.Store, workID string) (ok bool, detail string, docURL string) {
	if _, err := st.GetWorkDetail(ctx, workID); err != nil {
		return false, err.Error(), ""
	}
	return false, "当前版本暂未接入 Yuyan 文档推送协议，已降级为本地 Markdown ZIP 下载", ""
}

func fmtClock(sec int) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	return fmt.Sprintf("%02d:%02d:%02d", h, m, s)
}
