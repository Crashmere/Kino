package server

import (
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

func (s *Server) registerPlaybackRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/playback/plan", s.apiPlaybackPlan)
	mux.HandleFunc("POST /api/playback/sessions/{sid}/heartbeat", s.apiSessionHeartbeat)
	mux.HandleFunc("POST /api/playback/sessions/{sid}/seek", s.apiSessionSeek)
	mux.HandleFunc("DELETE /api/playback/sessions/{sid}", s.apiSessionClose)
	mux.HandleFunc("GET /api/playback/hls/{sid}/{file}", s.apiServeHLS)
	mux.HandleFunc("GET /api/playback/direct/{mediaId}", s.apiDirectStream)
	mux.HandleFunc("HEAD /api/playback/direct/{mediaId}", s.apiDirectStream)
	mux.HandleFunc("PUT /api/playback/progress", s.apiSaveProgress)

	mux.HandleFunc("GET /api/media/{mediaId}/subtitles/{subId}", s.apiServeSubtitle)
	mux.HandleFunc("GET /api/media/{mediaId}/subtitles/{subId}/cues", s.apiSubtitleCues)
	mux.HandleFunc("PATCH /api/subtitles/{subId}", s.apiPatchSubtitle)
	mux.HandleFunc("DELETE /api/subtitles/{subId}", s.apiDeleteSubtitle)
	mux.HandleFunc("GET /api/media/{mediaId}/sprites/{file}", s.apiServeSprite)
}

func (s *Server) apiPlaybackPlan(w http.ResponseWriter, r *http.Request) {
	var req media.PlanRequest
	if err := decodeJSON(r, &req); err != nil {
		handleErr(w, err)
		return
	}
	req.Gateway, req.IsPublic = detectGateway(r)
	plan, err := s.hls.PlanAndStart(r.Context(), req)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) apiSessionHeartbeat(w http.ResponseWriter, r *http.Request) {
	ok := s.hls.Heartbeat(r.PathValue("sid"))
	if !ok {
		writeJSONError(w, http.StatusNotFound, "SESSION_EXPIRED", "播放转码会话已结束")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiSessionSeek(w http.ResponseWriter, r *http.Request) {
	var in struct {
		StartSec float64 `json:"startSec"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	streamURL, actualStart, err := s.hls.SeekSession(r.PathValue("sid"), in.StartSec)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "startSec": actualStart, "streamUrl": streamURL})
}

func (s *Server) apiSessionClose(w http.ResponseWriter, r *http.Request) {
	s.hls.CloseSession(r.PathValue("sid"))
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiServeHLS(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("sid")
	rawFile := r.PathValue("file")
	file := filepath.Base(rawFile)
	if !config.IsSafeID(sid) || rawFile == "" || rawFile != file || file == "." || file == ".." {
		http.NotFound(w, r)
		return
	}
	sess := s.hls.GetSession(sid)
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	abs := filepath.Join(sess.Dir, file)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if sess.IsClosed() {
			http.NotFound(w, r)
			return
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() && info.Size() > 0 {
			break
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	switch strings.ToLower(filepath.Ext(file)) {
	case ".m3u8":
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
	case ".mp4":
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Cache-Control", "public, max-age=60")
	case ".m4s":
		w.Header().Set("Content-Type", "video/iso.segment")
		w.Header().Set("Cache-Control", "public, max-age=60")
		s.hls.NotifySegmentServed(sid, file)
	}
	http.ServeFile(w, r, abs)
}

func (s *Server) apiDirectStream(w http.ResponseWriter, r *http.Request) {
	rec, err := s.store.GetMediaRecord(r.Context(), r.PathValue("mediaId"))
	if err != nil {
		handleErr(w, err)
		return
	}
	f, err := os.Open(rec.AbsPath)
	if err != nil {
		handleErr(w, store.ErrNotFound("视频原件文件不可访问"))
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		handleErr(w, err)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		setAttachmentDisposition(w, rec.OrigFilename)
	}
	setVideoContentType(w, rec.OrigFilename, rec.Container)
	http.ServeContent(w, r, rec.OrigFilename, fi.ModTime(), f)
}

func setVideoContentType(w http.ResponseWriter, filename, container string) {
	c := strings.ToLower(container)
	ext := strings.ToLower(filepath.Ext(filename))
	if strings.Contains(c, "matroska") {
		if ext == ".webm" {
			w.Header().Set("Content-Type", "video/webm")
		} else {
			w.Header().Set("Content-Type", "video/x-matroska")
		}
		return
	}
	switch ext {
	case ".mp4", ".m4v":
		w.Header().Set("Content-Type", "video/mp4")
	case ".webm":
		w.Header().Set("Content-Type", "video/webm")
	case ".mkv":
		w.Header().Set("Content-Type", "video/x-matroska")
	case ".mov":
		w.Header().Set("Content-Type", "video/quicktime")
	case ".ts", ".m2ts":
		w.Header().Set("Content-Type", "video/mp2t")
	case ".avi":
		w.Header().Set("Content-Type", "video/x-msvideo")
	case ".flv":
		w.Header().Set("Content-Type", "video/x-flv")
	case ".wmv":
		w.Header().Set("Content-Type", "video/x-ms-wmv")
	case ".mpg", ".mpeg":
		w.Header().Set("Content-Type", "video/mpeg")
	}
}

func (s *Server) apiSaveProgress(w http.ResponseWriter, r *http.Request) {
	var in store.PlaybackProgressInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	res, err := s.store.SavePlaybackProgress(r.Context(), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) apiServeSubtitle(w http.ResponseWriter, r *http.Request) {
	sub, err := s.store.GetSubtitleRecord(r.Context(), r.PathValue("subId"))
	if err != nil {
		handleErr(w, err)
		return
	}
	if sub.AbsPath == "" {
		handleErr(w, store.ErrNotFound("该图形字幕无文本文件，需走 L3 烧录"))
		return
	}
	raw, err := os.ReadFile(sub.AbsPath)
	if err != nil {
		handleErr(w, store.ErrNotFound("字幕文件读取失败"))
		return
	}

	if strings.EqualFold(r.URL.Query().Get("format"), "vtt") {
		cues := media.ParseCues(raw, sub.Format)
		hlsBaseOffset := 0.0
		if rawOff := strings.TrimSpace(r.URL.Query().Get("offsetSec")); rawOff != "" {
			if parsed, pErr := strconv.ParseFloat(rawOff, 64); pErr == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
				hlsBaseOffset = parsed
			}
		}
		vtt := media.ToWebVTT(cues, float64(sub.OffsetMs)/1000.0-hlsBaseOffset)
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write([]byte(vtt))
		return
	}

	if sub.Format == "VTT" {
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(raw)
}

func (s *Server) apiSubtitleCues(w http.ResponseWriter, r *http.Request) {
	sub, err := s.store.GetSubtitleRecord(r.Context(), r.PathValue("subId"))
	if err != nil {
		handleErr(w, err)
		return
	}
	if sub.AbsPath == "" {
		writeJSON(w, http.StatusOK, map[string]any{"cues": []any{}, "offsetSec": 0})
		return
	}
	raw, err := os.ReadFile(sub.AbsPath)
	if err != nil {
		handleErr(w, err)
		return
	}
	cues := media.ParseCues(raw, sub.Format)
	writeJSON(w, http.StatusOK, map[string]any{
		"subtitleId": sub.ID,
		"format":     sub.Format,
		"offsetSec":  float64(sub.OffsetMs) / 1000.0,
		"cues":       cues,
	})
}

func (s *Server) apiPatchSubtitle(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OffsetSec *float64 `json:"offsetSec"`
		OffsetMs  *int64   `json:"offsetMs"`
		Label     *string  `json:"label"`
		IsDefault *bool    `json:"default"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	offsetMs := in.OffsetMs
	if offsetMs == nil && in.OffsetSec != nil {
		ms := int64(math.Round(*in.OffsetSec * 1000.0))
		offsetMs = &ms
	}
	sub, err := s.store.PatchSubtitle(r.Context(), r.PathValue("subId"), offsetMs, in.Label, in.IsDefault)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":        sub.ID,
		"label":     sub.DisplayLabel,
		"offsetSec": float64(sub.OffsetMs) / 1000.0,
		"default":   sub.IsDefault,
	})
}

func (s *Server) apiDeleteSubtitle(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteExternalSubtitle(r.Context(), r.PathValue("subId")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiServeSprite(w http.ResponseWriter, r *http.Request) {
	mediaID := r.PathValue("mediaId")
	rawFile := r.PathValue("file")
	file := filepath.Base(rawFile)
	if !config.IsSafeID(mediaID) || rawFile == "" || rawFile != file || file == "." || file == ".." {
		http.NotFound(w, r)
		return
	}
	abs := filepath.Join(s.cfg.SpritesDir(), mediaID, file)
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(file, ".vtt") {
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "public, max-age=86400")
	}
	http.ServeFile(w, r, abs)
}
