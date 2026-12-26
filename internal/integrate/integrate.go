package integrate

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/store"
)

var loopbackClient = &http.Client{
	Timeout: 15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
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
				fmt.Fprintf(&b, "![%s](images/%s)\n\n", h.QuoteZh, imgName)
			}
			if h.QuoteZh != "" {
				fmt.Fprintf(&b, "> %s\n", h.QuoteZh)
			}
			if h.QuoteEn != "" {
				fmt.Fprintf(&b, "> *%s*\n", h.QuoteEn)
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
	_, _ = mdFile.Write([]byte(md))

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

// PushToCurio posts a still or stitched strip over nas loopback when KINO_CURIO_URL is configured.
// Returns available=false when unconfigured or unreachable so callers degrade silently to local download.
func PushToCurio(ctx context.Context, cfg config.Config, absImgPath, title, sourceNote string) (ok bool, detail string) {
	base := strings.TrimRight(strings.TrimSpace(cfg.CurioURL), "/")
	if base == "" {
		return false, "未配置 KINO_CURIO_URL，已降级为本地下载"
	}
	raw, err := os.ReadFile(absImgPath)
	if err != nil {
		return false, "读取图片失败"
	}

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", filepath.Base(absImgPath))
	if err != nil {
		return false, err.Error()
	}
	_, _ = fw.Write(raw)
	_ = mw.WriteField("title", title)
	_ = mw.WriteField("source", sourceNote)
	_ = mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/integrations/kino", &body)
	if err != nil {
		return false, err.Error()
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := loopbackClient.Do(req)
	if err != nil {
		return false, "本机 Curio 不可达，已静默降级为本地下载"
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return true, "已通过 nas 回环转存至 Curio"
	}
	return false, fmt.Sprintf("本机 Curio 返回状态 %d，已静默降级为本地下载", resp.StatusCode)
}

// PushMarkdownToYuyan creates a draft note on local Yuyan over nas loopback when KINO_YUYAN_URL is configured.
func PushMarkdownToYuyan(ctx context.Context, cfg config.Config, st *store.Store, workID string) (ok bool, detail string, docURL string) {
	base := strings.TrimRight(strings.TrimSpace(cfg.YuyanURL), "/")
	if base == "" {
		return false, "未配置 KINO_YUYAN_URL，已降级为本地 Markdown 下载", ""
	}
	title, md, _, err := BuildWorkMarkdown(ctx, st, workID)
	if err != nil {
		return false, err.Error(), ""
	}
	payload, _ := json.Marshal(map[string]any{
		"title":   "观影笔记 · " + title,
		"content": md,
		"draft":   true,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/docs", bytes.NewReader(payload))
	if err != nil {
		return false, err.Error(), ""
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := loopbackClient.Do(req)
	if err != nil {
		return false, "本机 Yuyan 不可达，已静默降级为本地下载", ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var out struct {
			ID string `json:"id"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&out)
		if out.ID != "" {
			return true, "已通过 nas 回环发送到 Yuyan 草稿", "/yuyan/docs/" + out.ID
		}
		return true, "已通过 nas 回环发送到 Yuyan 草稿", "/yuyan/"
	}
	return false, fmt.Sprintf("本机 Yuyan 返回状态 %d，已静默降级为本地下载", resp.StatusCode), ""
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
