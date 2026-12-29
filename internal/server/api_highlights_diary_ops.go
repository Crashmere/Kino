package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/integrate"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

func (s *Server) registerHighlightsDiaryOpsRoutes(mux *http.ServeMux) {
	// Highlights, 5-frame filmstrip, dialogue stitching, Markdown/Curio/Yuyan
	mux.HandleFunc("GET /api/media/{mediaId}/frame-strip", s.apiFrameStrip)
	mux.HandleFunc("GET /api/media/{mediaId}/frame-strip/{file}", s.apiServeFrameStripFile)
	mux.HandleFunc("GET /api/media/{mediaId}/frame", s.apiSingleFramePreview)
	mux.HandleFunc("GET /api/highlights", s.apiListHighlights)
	mux.HandleFunc("POST /api/highlights", s.apiCreateHighlight)
	mux.HandleFunc("GET /api/highlights/{id}/image", s.apiServeHighlightImage)
	mux.HandleFunc("PATCH /api/highlights/{id}", s.apiPatchHighlight)
	mux.HandleFunc("DELETE /api/highlights/{id}", s.apiDeleteHighlight)
	mux.HandleFunc("POST /api/highlights/stitch", s.apiStitchDialogue)
	mux.HandleFunc("POST /api/highlights/{id}/curio", s.apiPushHighlightCurio)
	mux.HandleFunc("GET /api/works/{id}/export/markdown", s.apiExportWorkMarkdown)
	mux.HandleFunc("POST /api/works/{id}/yuyan", s.apiPushWorkYuyan)

	// Diary & Annual Review
	mux.HandleFunc("GET /api/diary/logs", s.apiListLogs)
	mux.HandleFunc("POST /api/diary/logs", s.apiCreateLog)
	mux.HandleFunc("DELETE /api/diary/logs/{id}", s.apiDeleteLog)
	mux.HandleFunc("GET /api/diary/annual", s.apiAnnualReport)

	// External player 12h signed tokens
	mux.HandleFunc("GET /api/external-tokens", s.apiListExternalTokens)
	mux.HandleFunc("POST /api/external-tokens", s.apiCreateExternalToken)
	mux.HandleFunc("DELETE /api/external-tokens", s.apiRevokeAllExternalTokens)
	mux.HandleFunc("DELETE /api/external-tokens/{id}", s.apiRevokeExternalToken)

	// RTX 3070 offline exports
	mux.HandleFunc("GET /api/exports", s.apiListExports)
	mux.HandleFunc("POST /api/exports", s.apiCreateExport)
	mux.HandleFunc("GET /api/exports/{id}/download", s.apiDownloadExport)
	mux.HandleFunc("GET /api/exports/{id}/stream", s.apiStreamExport)
	mux.HandleFunc("DELETE /api/exports/{id}", s.apiDeleteExport)

	// Jobs, SHA-256 audit, Trash, Telemetry, Settings
	mux.HandleFunc("GET /api/jobs", s.apiListJobs)
	mux.HandleFunc("GET /api/jobs/{id}", s.apiGetJob)
	mux.HandleFunc("POST /api/jobs/{id}/retry", s.apiRetryJob)
	mux.HandleFunc("POST /api/audit/sha256", s.apiStartSHA256Audit)
	mux.HandleFunc("POST /api/ops/normalize-library", s.apiNormalizeLibrary)
	mux.HandleFunc("GET /api/audit/sha256", s.apiLatestSHA256Audit)
	mux.HandleFunc("GET /api/trash", s.apiListTrash)
	mux.HandleFunc("POST /api/trash/{id}/restore", s.apiRestoreTrash)
	mux.HandleFunc("DELETE /api/trash", s.apiEmptyTrash)
	mux.HandleFunc("GET /api/system/telemetry", s.apiSystemTelemetry)
	mux.HandleFunc("GET /api/settings", s.apiGetSettings)
	mux.HandleFunc("PATCH /api/settings", s.apiPatchSettings)
}

func (s *Server) registerExtV1Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ext/v1/{token}/media", s.extServeMedia)
	mux.HandleFunc("HEAD /ext/v1/{token}/media", s.extServeMedia)
	mux.HandleFunc("GET /ext/v1/{token}/media/{filename}", s.extServeMedia)
	mux.HandleFunc("HEAD /ext/v1/{token}/media/{filename}", s.extServeMedia)
	mux.HandleFunc("GET /ext/v1/{token}/sub/{subId}", s.extServeSub)
	mux.HandleFunc("HEAD /ext/v1/{token}/sub/{subId}", s.extServeSub)
	mux.HandleFunc("GET /ext/v1/{token}/sub/{subId}/{filename}", s.extServeSub)
	mux.HandleFunc("HEAD /ext/v1/{token}/sub/{subId}/{filename}", s.extServeSub)
	mux.HandleFunc("GET /ext/v1/{token}/playlist.m3u", s.extServeM3U)
}

// --- Highlights & Filmstrip & Stitch ---

func (s *Server) apiFrameStrip(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetMediaRecord(r.Context(), r.PathValue("mediaId"))
	if err != nil {
		handleErr(w, err)
		return
	}
	tsMs, _ := strconv.ParseInt(r.URL.Query().Get("tsMs"), 10, 64)
	if tsMs == 0 {
		if sec, err := strconv.ParseFloat(r.URL.Query().Get("sec"), 64); err == nil {
			tsMs = int64(sec * 1000)
		}
	}
	fps := 23.976
	if rec.FPSDen > 0 && rec.FPSNum > 0 {
		fps = float64(rec.FPSNum) / float64(rec.FPSDen)
	}
	outDir := filepath.Join(s.cfg.TmpDir(), "strip_"+rec.ID)
	frames, err := media.ExtractFrameStrip(r.Context(), rec.AbsPath, rec.HDRType, fps, tsMs, outDir)
	if err != nil {
		handleErr(w, err)
		return
	}
	prefix := strings.TrimSuffix(s.cfg.Prefix, "/")
	respFrames := make([]map[string]any, 0, len(frames))
	for _, f := range frames {
		respFrames = append(respFrames, map[string]any{
			"delta": f.Delta,
			"tsMs":  f.TsMs,
			"url":   fmt.Sprintf("%s/api/media/%s/frame-strip/%s", prefix, rec.ID, f.File),
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"frames": respFrames, "hdrType": rec.HDRType})
}

func (s *Server) apiServeFrameStripFile(w http.ResponseWriter, r *http.Request) {
	mediaID := r.PathValue("mediaId")
	rawFile := r.PathValue("file")
	file := filepath.Base(rawFile)
	if !config.IsSafeID(mediaID) || rawFile == "" || rawFile != file || file == "." || file == ".." {
		http.NotFound(w, r)
		return
	}
	abs := filepath.Join(s.cfg.TmpDir(), "strip_"+mediaID, file)
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=300")
	http.ServeFile(w, r, abs)
}

func (s *Server) apiSingleFramePreview(w http.ResponseWriter, r *http.Request) {
	mediaID := r.PathValue("mediaId")
	if !config.IsSafeID(mediaID) {
		http.NotFound(w, r)
		return
	}
	rec, err := s.store.GetMediaRecord(r.Context(), mediaID)
	if err != nil {
		handleErr(w, err)
		return
	}
	tsMs, _ := strconv.ParseInt(r.URL.Query().Get("tsMs"), 10, 64)
	if tsMs == 0 {
		if sec, err := strconv.ParseFloat(r.URL.Query().Get("sec"), 64); err == nil {
			tsMs = int64(sec * 1000)
		}
	}
	if tsMs < 0 {
		tsMs = 0
	}
	// Bucket to 100ms for cache reuse
	bucket := (tsMs / 100) * 100
	outDir := filepath.Join(s.cfg.TmpDir(), "preview_"+rec.ID)
	abs := filepath.Join(outDir, fmt.Sprintf("p_%d.jpg", bucket))
	if info, err := os.Stat(abs); err != nil || info.Size() == 0 {
		if err := media.ExtractStill(r.Context(), rec.AbsPath, rec.HDRType, tsMs, abs, 640); err != nil {
			handleErr(w, err)
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=600")
	http.ServeFile(w, r, abs)
}

func (s *Server) apiListHighlights(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.store.ListHighlights(r.Context(), q.Get("q"), q.Get("tag"), q.Get("starred") == "1" || q.Get("starred") == "true", q.Get("workId"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"highlights": list})
}

func (s *Server) apiCreateHighlight(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkID       string   `json:"workId"`
		EpisodeID    string   `json:"episodeId"`
		EpisodeLabel string   `json:"episodeLabel"`
		TimestampMs  int64    `json:"timestampMs"`
		TimestampSec float64  `json:"timestampSec"`
		QuoteZh      string   `json:"quoteZh"`
		QuoteEn      string   `json:"quoteEn"`
		Note         string   `json:"note"`
		Tags         []string `json:"tags"`
		Starred      bool     `json:"starred"`
		BurnSubtitle bool     `json:"burnSubtitle"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	if !config.IsSafeID(in.WorkID) {
		handleErr(w, store.ErrBadRequest("INVALID_WORK_ID", "无效的 workId"))
		return
	}
	if in.EpisodeID != "" && !config.IsSafeID(in.EpisodeID) {
		handleErr(w, store.ErrBadRequest("INVALID_EPISODE_ID", "无效的 episodeId"))
		return
	}
	tsMs := in.TimestampMs
	if tsMs <= 0 && in.TimestampSec > 0 {
		tsMs = int64(in.TimestampSec * 1000)
	}
	rec, err := s.store.GetActiveMediaForTarget(r.Context(), in.WorkID, in.EpisodeID)
	if err != nil {
		handleErr(w, err)
		return
	}

	rawRel := filepath.ToSlash(filepath.Join(rec.WorkID, store.NewID("still_", 6)+".jpg"))
	rawAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(rawRel))
	if err := media.ExtractStill(r.Context(), rec.AbsPath, rec.HDRType, tsMs, rawAbs, 0); err != nil {
		handleErr(w, err)
		return
	}

	burnedRel := ""
	burnFlag := in.BurnSubtitle
	if in.BurnSubtitle && (strings.TrimSpace(in.QuoteZh) != "" || strings.TrimSpace(in.QuoteEn) != "") {
		burnedRel = filepath.ToSlash(filepath.Join(rec.WorkID, store.NewID("still_sub_", 6)+".jpg"))
		burnedAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(burnedRel))
		if err := media.BurnSubtitleOnStill(r.Context(), rawAbs, burnedAbs, in.QuoteZh, in.QuoteEn, s.cfg.FontsDir(), rec.WorkID); err != nil {
			log.Printf("[kino/highlights] burn subtitle failed for work=%s: %v", rec.WorkID, err)
			burnedRel = ""
			burnFlag = false
		}
	}

	hl, err := s.store.CreateHighlight(r.Context(), store.CreateHighlightInput{
		WorkID:          rec.WorkID,
		EpisodeID:       in.EpisodeID,
		EpisodeLabel:    in.EpisodeLabel,
		TimestampMs:     tsMs,
		RawStillPath:    rawRel,
		BurnedStillPath: burnedRel,
		QuoteZh:         in.QuoteZh,
		QuoteEn:         in.QuoteEn,
		Note:            in.Note,
		Tags:            in.Tags,
		Starred:         in.Starred,
		BurnSubtitle:    burnFlag,
	})
	if err != nil {
		_ = os.Remove(rawAbs)
		if burnedRel != "" {
			_ = os.Remove(filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(burnedRel)))
		}
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, hl)
}

func (s *Server) apiServeHighlightImage(w http.ResponseWriter, r *http.Request) {
	hl, rawRel, burnedRel, err := s.store.GetHighlightRecord(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	chosen := rawRel
	if r.URL.Query().Get("variant") == "burned" && burnedRel != "" {
		chosen = burnedRel
	} else if r.URL.Query().Get("variant") == "" && hl.BurnSubtitle && burnedRel != "" {
		chosen = burnedRel
	}
	abs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(chosen))
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, abs)
}

func (s *Server) apiPatchHighlight(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Note         *string   `json:"note"`
		QuoteZh      *string   `json:"quoteZh"`
		QuoteEn      *string   `json:"quoteEn"`
		Tags         *[]string `json:"tags"`
		Starred      *bool     `json:"starred"`
		BurnSubtitle *bool     `json:"burnSubtitle"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	cur, rawRel, burnedRel, err := s.store.GetHighlightRecord(r.Context(), id)
	if err != nil {
		handleErr(w, err)
		return
	}
	var newBurned *string
	wantBurn := cur.BurnSubtitle
	if in.BurnSubtitle != nil {
		wantBurn = *in.BurnSubtitle
	}
	zh, en := cur.QuoteZh, cur.QuoteEn
	if in.QuoteZh != nil {
		zh = *in.QuoteZh
	}
	if in.QuoteEn != nil {
		en = *in.QuoteEn
	}
	if wantBurn && (strings.TrimSpace(zh) != "" || strings.TrimSpace(en) != "") && (burnedRel == "" || in.QuoteZh != nil || in.QuoteEn != nil) {
		bRel := filepath.ToSlash(filepath.Join(cur.WorkID, store.NewID("still_sub_", 6)+".jpg"))
		rawAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(rawRel))
		bAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(bRel))
		if err := media.BurnSubtitleOnStill(r.Context(), rawAbs, bAbs, zh, en, s.cfg.FontsDir(), cur.WorkID); err != nil {
			handleErr(w, fmt.Errorf("字幕烧录失败: %w", err))
			return
		}
		newBurned = &bRel
	}
	hl, err := s.store.UpdateHighlight(r.Context(), id, in.Note, in.QuoteZh, in.QuoteEn, in.Tags, in.Starred, in.BurnSubtitle, newBurned)
	if err != nil {
		if newBurned != nil {
			_ = os.Remove(filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(*newBurned)))
		}
		handleErr(w, err)
		return
	}
	if newBurned != nil && burnedRel != "" && burnedRel != *newBurned {
		_ = os.Remove(filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(burnedRel)))
	}
	writeJSON(w, http.StatusOK, hl)
}

func (s *Server) apiDeleteHighlight(w http.ResponseWriter, r *http.Request) {
	if err := s.store.SoftDeleteHighlight(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiStitchDialogue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		HighlightIDs []string `json:"highlightIds"`
		MediaID      string   `json:"mediaId"`
		WorkTitle    string   `json:"workTitle"`
		Lines        []struct {
			Sec float64 `json:"sec"`
			Zh  string  `json:"zh"`
			En  string  `json:"en"`
		} `json:"lines"`
		PushCurio bool `json:"pushCurio"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}

	workDir := filepath.Join(s.cfg.TmpDir(), "stitch_"+store.NewID("s_", 5))
	defer os.RemoveAll(workDir)
	_ = os.MkdirAll(workDir, 0o755)

	var items []media.StitchItem
	title := in.WorkTitle
	workID := ""
	if len(in.HighlightIDs) >= 2 {
		if len(in.HighlightIDs) > 12 {
			in.HighlightIDs = in.HighlightIDs[:12]
		}
		for _, hid := range in.HighlightIDs {
			hl, rawRel, _, err := s.store.GetHighlightRecord(r.Context(), hid)
			if err != nil {
				continue
			}
			if title == "" {
				title = hl.WorkTitle
			}
			if workID == "" {
				workID = hl.WorkID
			}
			items = append(items, media.StitchItem{
				RawImagePath: filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(rawRel)),
				QuoteZh:      hl.QuoteZh,
				QuoteEn:      hl.QuoteEn,
			})
		}
	} else if in.MediaID != "" && len(in.Lines) >= 2 {
		if len(in.Lines) > 6 {
			in.Lines = in.Lines[:6]
		}
		rec, err := s.store.GetMediaRecord(r.Context(), in.MediaID)
		if err != nil {
			handleErr(w, err)
			return
		}
		workID = rec.WorkID
		for i, line := range in.Lines {
			rawPath := filepath.Join(workDir, fmt.Sprintf("raw_%d.jpg", i))
			if err := media.ExtractStill(r.Context(), rec.AbsPath, rec.HDRType, int64(line.Sec*1000), rawPath, 1920); err != nil {
				handleErr(w, err)
				return
			}
			items = append(items, media.StitchItem{
				RawImagePath: rawPath,
				QuoteZh:      line.Zh,
				QuoteEn:      line.En,
			})
		}
	}

	if len(items) < 2 {
		handleErr(w, store.ErrBadRequest("TOO_FEW_FRAMES", "请至少选择 2 张高光或 2 句台词进行拼接"))
		return
	}

	outPNG := filepath.Join(workDir, "dialogue_strip.png")
	if err := media.StitchDialogueStrip(r.Context(), items, outPNG, workDir, s.cfg.FontsDir(), workID); err != nil {
		handleErr(w, err)
		return
	}

	if in.PushCurio {
		ok, msg := integrate.PushToCurio(r.Context(), s.cfg, outPNG, title+" · 台词长图", "Kino 台词拼接长图")
		writeJSON(w, http.StatusOK, map[string]any{"pushed": ok, "message": msg})
		return
	}

	safe := media.SanitizeFilename(title + "_dialogue_strip.png")
	w.Header().Set("Content-Type", "image/png")
	setAttachmentDisposition(w, safe)
	http.ServeFile(w, r, outPNG)
}

func (s *Server) apiPushHighlightCurio(w http.ResponseWriter, r *http.Request) {
	hl, rawRel, burnedRel, err := s.store.GetHighlightRecord(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	chosen := rawRel
	if hl.BurnSubtitle && burnedRel != "" {
		chosen = burnedRel
	}
	abs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(chosen))
	ok, msg := integrate.PushToCurio(r.Context(), s.cfg, abs, fmt.Sprintf("%s · %s", hl.WorkTitle, hl.QuoteZh), "Kino 原画高光")
	writeJSON(w, http.StatusOK, map[string]any{"pushed": ok, "message": msg, "downloadUrl": hl.StillURL})
}

func (s *Server) apiExportWorkMarkdown(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	var buf bytes.Buffer
	title, err := integrate.WriteWorkMarkdownZIP(r.Context(), s.store, workID, &buf)
	if err != nil {
		handleErr(w, err)
		return
	}
	if title == "" {
		title = workID
	}
	safe := media.SanitizeFilename(title + "_kino_notes.zip")
	w.Header().Set("Content-Type", "application/zip")
	setAttachmentDisposition(w, safe)
	w.Header().Set("Content-Length", strconv.Itoa(buf.Len()))
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) apiPushWorkYuyan(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	ok, msg, docURL := integrate.PushMarkdownToYuyan(r.Context(), s.cfg, s.store, workID)
	writeJSON(w, http.StatusOK, map[string]any{
		"pushed":      ok,
		"message":     msg,
		"docUrl":      docURL,
		"downloadUrl": strings.TrimSuffix(s.cfg.Prefix, "/") + "/api/works/" + workID + "/export/markdown",
	})
}

// --- Diary & Annual Review ---

func (s *Server) apiListLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	yr, _ := strconv.Atoi(q.Get("year"))
	logs, err := s.store.ListWatchLogs(r.Context(), q.Get("workId"), yr)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": logs})
}

func (s *Server) apiCreateLog(w http.ResponseWriter, r *http.Request) {
	var in store.CreateWatchLogInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	logEntry, err := s.store.AddWatchLog(r.Context(), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, logEntry)
}

func (s *Server) apiDeleteLog(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteWatchLog(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiAnnualReport(w http.ResponseWriter, r *http.Request) {
	yr, _ := strconv.Atoi(r.URL.Query().Get("year"))
	rep, err := s.store.GetAnnualReport(r.Context(), yr)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// --- 12h External Player Signed Links ---

func (s *Server) apiListExternalTokens(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListExternalTokens(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tokens": list})
}

func (s *Server) apiCreateExternalToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkID      string `json:"workId"`
		EpisodeID   string `json:"episodeId"`
		MediaFileID string `json:"mediaFileId"`
		SubtitleID  string `json:"subtitleId"`
		PlayerHint  string `json:"playerHint"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	mediaID := in.MediaFileID
	var rec *store.MediaRecord
	var err error
	if mediaID != "" {
		rec, err = s.store.GetMediaRecord(r.Context(), mediaID)
	} else {
		rec, err = s.store.GetActiveMediaForTarget(r.Context(), in.WorkID, in.EpisodeID)
	}
	if err != nil {
		handleErr(w, err)
		return
	}

	gw, isPub := detectGateway(r)
	rawToken, dto, err := s.store.CreateExternalToken(r.Context(), rec.ID, in.SubtitleID, gw, in.PlayerHint)
	if err != nil {
		handleErr(w, err)
		return
	}

	base := requestBaseURL(r, s.cfg.Prefix)
	safeMediaName := url.PathEscape(media.SanitizeFilename(rec.OrigFilename))
	mediaURL := fmt.Sprintf("%s/ext/v1/%s/media/%s", base, rawToken, safeMediaName)
	m3uURL := fmt.Sprintf("%s/ext/v1/%s/playlist.m3u", base, rawToken)
	subURL := ""
	if in.SubtitleID != "" {
		if subRec, sErr := s.store.GetSubtitleRecord(r.Context(), in.SubtitleID); sErr == nil && subRec.AbsPath != "" {
			subExt := strings.ToLower(filepath.Ext(subRec.RelPath))
			if subExt == "" {
				subExt = "." + strings.ToLower(subRec.Format)
			}
			subURL = fmt.Sprintf("%s/ext/v1/%s/sub/%s/sub%s", base, rawToken, in.SubtitleID, subExt)
		}
	}

	iinaURL := "iina://weblink?url=" + url.QueryEscape(mediaURL)
	if subURL != "" {
		iinaURL += "&mpv_sub-files=" + url.QueryEscape(subURL)
	}
	infuseURL := "infuse://x-callback-url/play?url=" + url.QueryEscape(mediaURL)
	if subURL != "" {
		infuseURL += "&sub=" + url.QueryEscape(subURL)
	}
	potURL := "potplayer://" + mediaURL
	if subURL != "" {
		potURL += " /sub=" + subURL
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"token":       dto,
		"mediaUrl":    mediaURL,
		"subtitleUrl": subURL,
		"m3uUrl":      m3uURL,
		"gateway":     gw,
		"isPublic":    isPub,
		"bitrateMbps": float64(rec.BitrateBps) / 1_000_000.0,
		"protocols": map[string]string{
			"iina":      iinaURL,
			"infuse":    infuseURL,
			"potplayer": potURL,
		},
	})
}

func (s *Server) apiRevokeAllExternalTokens(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RevokeExternalToken(r.Context(), "all"); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiRevokeExternalToken(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RevokeExternalToken(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) extServeMedia(w http.ResponseWriter, r *http.Request) {
	mediaID, _, err := s.store.VerifyExternalToken(r.Context(), r.PathValue("token"))
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}
	rec, err := s.store.GetMediaRecord(r.Context(), mediaID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(rec.AbsPath)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	setVideoContentType(w, rec.OrigFilename, rec.Container)
	http.ServeContent(w, r, rec.OrigFilename, fi.ModTime(), f)
}

func (s *Server) extServeSub(w http.ResponseWriter, r *http.Request) {
	mediaID, _, err := s.store.VerifyExternalToken(r.Context(), r.PathValue("token"))
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}
	sub, err := s.store.GetSubtitleRecord(r.Context(), r.PathValue("subId"))
	if err != nil || sub.AbsPath == "" {
		http.NotFound(w, r)
		return
	}
	rec, err := s.store.GetMediaRecord(r.Context(), mediaID)
	if err != nil || sub.WorkID != rec.WorkID {
		http.Error(w, "forbidden subtitle scope", http.StatusForbidden)
		return
	}
	switch strings.ToUpper(sub.Format) {
	case "VTT":
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	case "ASS", "SSA":
		w.Header().Set("Content-Type", "text/x-ssa; charset=utf-8")
	default:
		w.Header().Set("Content-Type", "application/x-subrip; charset=utf-8")
	}
	http.ServeFile(w, r, sub.AbsPath)
}

func (s *Server) extServeM3U(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	mediaID, _, err := s.store.VerifyExternalToken(r.Context(), tok)
	if err != nil {
		http.Error(w, "invalid or expired token", http.StatusUnauthorized)
		return
	}
	rec, err := s.store.GetMediaRecord(r.Context(), mediaID)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	base := requestBaseURL(r, s.cfg.Prefix)
	mediaURL := fmt.Sprintf("%s/ext/v1/%s/media/%s", base, tok, url.PathEscape(media.SanitizeFilename(rec.OrigFilename)))
	m3u := fmt.Sprintf("#EXTM3U\n#EXTINF:-1,%s\n%s\n", rec.OrigFilename, mediaURL)
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	setAttachmentDisposition(w, media.SanitizeFilename(rec.OrigFilename)+".m3u")
	_, _ = w.Write([]byte(m3u))
}

// --- RTX 3070 Offline Exports ---

func (s *Server) apiListExports(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListExports(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exports": list})
}

func (s *Server) apiCreateExport(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkID       string `json:"workId"`
		EpisodeID    string `json:"episodeId"`
		MediaFileID  string `json:"mediaFileId"`
		Profile      string `json:"profile"` // 1080p_5m | 720p_2.5m | custom
		TargetHeight int    `json:"targetHeight"`
		TargetKbps   int    `json:"targetKbps"`
		AudioTrackID string `json:"audioTrackId"`
		SubMode      string `json:"subMode"` // none | soft | burn
		SubtitleID   string `json:"subtitleId"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	var rec *store.MediaRecord
	var err error
	if in.MediaFileID != "" {
		rec, err = s.store.GetMediaRecord(r.Context(), in.MediaFileID)
	} else {
		rec, err = s.store.GetActiveMediaForTarget(r.Context(), in.WorkID, in.EpisodeID)
	}
	if err != nil {
		handleErr(w, err)
		return
	}

	height, kbps := in.TargetHeight, in.TargetKbps
	if height <= 0 {
		if strings.Contains(in.Profile, "720") {
			height, kbps = 720, 2500
		} else {
			height, kbps = 1080, 5000
		}
	}
	if kbps <= 0 {
		kbps = 5000
	}
	subMode := in.SubMode
	if subMode != "none" && subMode != "soft" && subMode != "burn" {
		subMode = "soft"
	}

	if in.SubtitleID != "" && subMode != "none" {
		subRec, sErr := s.store.GetSubtitleRecord(r.Context(), in.SubtitleID)
		if sErr != nil {
			handleErr(w, sErr)
			return
		}
		if subMode == "soft" && (subRec.Format == "PGS" || subRec.Format == "VOBSUB") {
			handleErr(w, store.ErrBadRequest("UNSUPPORTED_SUB_MODE", fmt.Sprintf("MP4 软字幕不支持图形字幕 (%s)，请改用硬烧字幕或选择文本字幕", subRec.Format)))
			return
		}
	}

	subLabel := "无字幕"
	if subMode == "soft" {
		subLabel = "软字幕"
	} else if subMode == "burn" {
		subLabel = "硬烧字幕"
	}
	profileLabel := fmt.Sprintf("%dp · %.1f Mbps · AAC · %s", height, float64(kbps)/1000.0, subLabel)

	audioStream := -1
	if in.AudioTrackID != "" {
		_ = s.store.DB().QueryRowContext(r.Context(), `SELECT stream_index FROM media_audio_tracks WHERE id=?`, in.AudioTrackID).Scan(&audioStream)
	}

	expID := store.NewID("exp_", 6)
	params := media.ExportParams{
		ExportID:     expID,
		MediaFileID:  rec.ID,
		TargetHeight: height,
		TargetKbps:   kbps,
		AudioStream:  audioStream,
		SubMode:      subMode,
		SubtitleID:   in.SubtitleID,
	}
	payloadBytes, _ := json.Marshal(params)
	reusable := subMode != "burn"

	job, err := s.store.CreateExportWithJob(r.Context(), store.CreateExportRecord{
		ExportID:       expID,
		MediaFileID:    rec.ID,
		ProfileLabel:   profileLabel,
		TargetHeight:   height,
		TargetKbps:     kbps,
		AudioTrackID:   in.AudioTrackID,
		SubMode:        subMode,
		SubtitleID:     in.SubtitleID,
		PublicReusable: reusable,
		PayloadJSON:    string(payloadBytes),
	})
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"exportId": expID, "jobId": job.ID, "profile": profileLabel, "publicReusable": reusable})
}

func (s *Server) apiDownloadExport(w http.ResponseWriter, r *http.Request) {
	abs, fname, err := s.store.GetExportFile(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	setAttachmentDisposition(w, fname)
	http.ServeFile(w, r, abs)
}

func (s *Server) apiStreamExport(w http.ResponseWriter, r *http.Request) {
	abs, fname, err := s.store.GetExportFile(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	f, err := os.Open(abs)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, fname, fi.ModTime(), f)
}

func (s *Server) apiDeleteExport(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteExport(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- Jobs, SHA-256 Audit, Trash, Telemetry, Settings ---

func (s *Server) apiListJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 150
	if lRaw := q.Get("limit"); lRaw != "" {
		if parsed, err := strconv.Atoi(lRaw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	list, err := s.store.ListJobsFiltered(r.Context(), q.Get("kind"), q.Get("targetId"), limit)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": list})
}

func (s *Server) apiGetJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.store.GetJob(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) apiRetryJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.store.RetryJob(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (s *Server) apiStartSHA256Audit(w http.ResponseWriter, r *http.Request) {
	job, err := s.store.EnqueueJob(r.Context(), "sha256_audit", "global", "media", "{}")
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) apiLatestSHA256Audit(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListJobs(r.Context(), "sha256_audit", 1)
	if err != nil {
		handleErr(w, err)
		return
	}
	if len(list) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"job": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"job": list[0]})
}

func (s *Server) apiListTrash(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListTrash(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) apiRestoreTrash(w http.ResponseWriter, r *http.Request) {
	if err := s.store.RestoreTrashItem(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiEmptyTrash(w http.ResponseWriter, r *http.Request) {
	freed, cnt, err := s.store.EmptyTrash(r.Context(), false)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted":    cnt,
		"freedBytes": freed,
		"freedGB":    store.FormatGB(freed),
	})
}

func (s *Server) apiSystemTelemetry(w http.ResponseWriter, r *http.Request) {
	gw, _ := detectGateway(r)
	liveUsed, liveMax, bgUsed, bgMax := s.gpu.Telemetry()
	tel, err := s.store.GetSystemTelemetry(r.Context(), gw, liveUsed, liveMax, bgUsed, bgMax)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tel)
}

func (s *Server) apiGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.GetAllSettings(r.Context()))
}

func parseSettingInt(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), true
	case int:
		return x, true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		return n, err == nil
	default:
		return 0, false
	}
}

func (s *Server) apiPatchSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	for k, v := range in {
		switch k {
		case "gpu_live_slots":
			n, ok := parseSettingInt(v)
			if !ok || n < 1 || n > 8 {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "gpu_live_slots 必须为 1..8 的整数"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, n); err != nil {
				handleErr(w, err)
				return
			}
			s.gpu.SetLiveMax(n)
		case "trash_retention_days":
			n, ok := parseSettingInt(v)
			if !ok || n < 1 || n > 365 {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "trash_retention_days 必须为 1..365 的整数"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, n); err != nil {
				handleErr(w, err)
				return
			}
		case "export_retention_days":
			n, ok := parseSettingInt(v)
			if !ok || n < 1 || n > 90 {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "export_retention_days 必须为 1..90 的整数"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, n); err != nil {
				handleErr(w, err)
				return
			}
		case "export_cache_quota_gb":
			n, ok := parseSettingInt(v)
			if !ok || n < 1 || n > 2000 {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "export_cache_quota_gb 必须为 1..2000 的整数"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, n); err != nil {
				handleErr(w, err)
				return
			}
		case "completion_threshold_pct":
			n, ok := parseSettingInt(v)
			if !ok || n < 50 || n > 100 {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "completion_threshold_pct 必须为 50..100 的整数"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, n); err != nil {
				handleErr(w, err)
				return
			}
		case "external_token_hours":
			n, ok := parseSettingInt(v)
			if !ok || n < 1 || n > 168 {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "external_token_hours 必须为 1..168 的整数"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, n); err != nil {
				handleErr(w, err)
				return
			}
		case "public_max_quality":
			str, ok := v.(string)
			if !ok {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "public_max_quality 必须为字符串"))
				return
			}
			valid := false
			for _, qp := range media.QualityProfiles {
				if qp.ID == str {
					valid = true
					break
				}
			}
			if !valid {
				handleErr(w, store.ErrBadRequest("INVALID_SETTING", "无效的 public_max_quality 清晰度档位"))
				return
			}
			if err := s.store.SetSetting(r.Context(), k, str); err != nil {
				handleErr(w, err)
				return
			}
		default:
			if err := s.store.SetSetting(r.Context(), k, v); err != nil {
				handleErr(w, err)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, s.store.GetAllSettings(r.Context()))
}


func (s *Server) apiNormalizeLibrary(w http.ResponseWriter, r *http.Request) {
	enqueued, already, skipped, err := s.store.EnqueueNormalizeAll(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"enqueued":          enqueued,
		"alreadyNormalized": already,
		"skippedActive":     skipped,
	})
}
