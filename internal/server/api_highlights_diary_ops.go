package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Crashmere/Kino/internal/integrate"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

func (s *Server) registerHighlightsDiaryOpsRoutes(mux *http.ServeMux) {
	// Highlights, 5-frame filmstrip, dialogue stitching, Markdown/Curio/Yuyan
	mux.HandleFunc("GET /api/media/{mediaId}/frame-strip", s.apiFrameStrip)
	mux.HandleFunc("GET /api/media/{mediaId}/frame-strip/{file}", s.apiServeFrameStripFile)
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
	mux.HandleFunc("GET /ext/v1/{token}/sub/{subId}", s.extServeSub)
	mux.HandleFunc("HEAD /ext/v1/{token}/sub/{subId}", s.extServeSub)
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
	file := filepath.Base(r.PathValue("file"))
	abs := filepath.Join(s.cfg.TmpDir(), "strip_"+mediaID, file)
	if _, err := os.Stat(abs); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "public, max-age=300")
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
	tsMs := in.TimestampMs
	if tsMs <= 0 && in.TimestampSec > 0 {
		tsMs = int64(in.TimestampSec * 1000)
	}
	rec, err := s.store.GetActiveMediaForTarget(r.Context(), in.WorkID, in.EpisodeID)
	if err != nil {
		handleErr(w, err)
		return
	}

	rawRel := filepath.ToSlash(filepath.Join(in.WorkID, store.NewID("still_", 6)+".jpg"))
	rawAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(rawRel))
	if err := media.ExtractStill(r.Context(), rec.AbsPath, rec.HDRType, tsMs, rawAbs, 0); err != nil {
		handleErr(w, err)
		return
	}

	burnedRel := ""
	if in.BurnSubtitle && (strings.TrimSpace(in.QuoteZh) != "" || strings.TrimSpace(in.QuoteEn) != "") {
		burnedRel = filepath.ToSlash(filepath.Join(in.WorkID, store.NewID("still_sub_", 6)+".jpg"))
		burnedAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(burnedRel))
		if err := media.BurnSubtitleOnStill(r.Context(), rawAbs, burnedAbs, in.QuoteZh, in.QuoteEn, s.cfg.FontsDir()); err != nil {
			burnedRel = ""
		}
	}

	hl, err := s.store.CreateHighlight(r.Context(), store.CreateHighlightInput{
		WorkID:          in.WorkID,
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
		BurnSubtitle:    in.BurnSubtitle,
	})
	if err != nil {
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
	if _, err := os.Stat(abs); err != nil {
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
	if wantBurn && (burnedRel == "" || in.QuoteZh != nil || in.QuoteEn != nil) {
		bRel := filepath.ToSlash(filepath.Join(cur.WorkID, store.NewID("still_sub_", 6)+".jpg"))
		rawAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(rawRel))
		bAbs := filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(bRel))
		if err := media.BurnSubtitleOnStill(r.Context(), rawAbs, bAbs, zh, en, s.cfg.FontsDir()); err == nil {
			newBurned = &bRel
		}
	}
	hl, err := s.store.UpdateHighlight(r.Context(), id, in.Note, in.QuoteZh, in.QuoteEn, in.Tags, in.Starred, in.BurnSubtitle, newBurned)
	if err != nil {
		handleErr(w, err)
		return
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
	if err := media.StitchDialogueStrip(r.Context(), items, outPNG, workDir, s.cfg.FontsDir()); err != nil {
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
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safe))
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
	var title string
	_ = s.store.DB().QueryRowContext(r.Context(), `SELECT title FROM works WHERE id=?`, workID).Scan(&title)
	if title == "" {
		title = workID
	}
	safe := media.SanitizeFilename(title + "_kino_notes.zip")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, safe))
	if _, err := integrate.WriteWorkMarkdownZIP(r.Context(), s.store, workID, w); err != nil {
		handleErr(w, err)
	}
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
	mediaURL := fmt.Sprintf("%s/ext/v1/%s/media", base, rawToken)
	m3uURL := fmt.Sprintf("%s/ext/v1/%s/playlist.m3u", base, rawToken)
	subURL := ""
	if in.SubtitleID != "" {
		subURL = fmt.Sprintf("%s/ext/v1/%s/sub/%s", base, rawToken, in.SubtitleID)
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
	setVideoContentType(w, rec.OrigFilename)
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
	// Ensure requested subtitle belongs to the same work/media as the token
	rec, err := s.store.GetMediaRecord(r.Context(), mediaID)
	if err != nil || sub.WorkID != rec.WorkID {
		http.Error(w, "forbidden subtitle scope", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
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
	mediaURL := fmt.Sprintf("%s/ext/v1/%s/media", base, tok)
	m3u := fmt.Sprintf("#EXTM3U\n#EXTINF:-1,%s\n%s\n", rec.OrigFilename, mediaURL)
	w.Header().Set("Content-Type", "audio/x-mpegurl; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.m3u"`, media.SanitizeFilename(rec.OrigFilename)))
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
	job, err := s.store.EnqueueJob(r.Context(), "export_mp4", "media", rec.ID, string(payloadBytes))
	if err != nil {
		handleErr(w, err)
		return
	}

	now := store.NowUTC()
	days := s.store.GetIntSetting(r.Context(), "export_retention_days", 7)
	expAt := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
	reusable := 1
	if subMode == "burn" {
		reusable = 0
	}
	_, err = s.store.DB().ExecContext(r.Context(), `
		INSERT INTO export_artifacts(
			id, media_file_id, job_id, profile_label, target_height, target_kbps,
			audio_track_id, sub_mode, subtitle_id, public_reusable, rel_path, size_bytes,
			status, expires_at, last_accessed_at, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,0,'encoding',?,?,?)`,
		expID, rec.ID, job.ID, profileLabel, height, kbps, in.AudioTrackID, subMode, in.SubtitleID, reusable, expID+".mp4", expAt, now, now,
	)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"exportId": expID, "jobId": job.ID, "profile": profileLabel, "publicReusable": reusable == 1})
}

func (s *Server) apiDownloadExport(w http.ResponseWriter, r *http.Request) {
	abs, fname, err := s.store.GetExportFile(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, fname))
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
	list, err := s.store.ListJobs(r.Context(), r.URL.Query().Get("kind"), 50)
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

func (s *Server) apiPatchSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]any
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	for k, v := range in {
		_ = s.store.SetSetting(r.Context(), k, v)
	}
	writeJSON(w, http.StatusOK, s.store.GetAllSettings(r.Context()))
}
