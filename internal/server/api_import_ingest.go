package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Crashmere/Kino/internal/ingest"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

func (s *Server) registerImportRoutes(mux *http.ServeMux) {
	// Chunked resumable upload (64-128 MiB per chunk)
	mux.HandleFunc("POST /api/uploads", s.apiCreateUpload)
	mux.HandleFunc("HEAD /api/uploads/{id}", s.apiHeadUpload)
	mux.HandleFunc("PATCH /api/uploads/{id}", s.apiPatchUpload)
	mux.HandleFunc("POST /api/uploads/{id}/complete", s.apiCompleteUpload)
	mux.HandleFunc("DELETE /api/uploads/{id}", s.apiDeleteUpload)

	// Direct nas local / external USB drive import
	mux.HandleFunc("GET /api/import/local/browse", s.apiBrowseLocal)
	mux.HandleFunc("POST /api/import/local/scan", s.apiScanLocal)
	mux.HandleFunc("POST /api/import/local/commit", s.apiCommitLocalImport)

	// External subtitles & batch season subtitle matching
	mux.HandleFunc("POST /api/targets/{workId}/subtitles", s.apiUploadSubtitle)
	mux.HandleFunc("POST /api/seasons/{id}/subtitles/batch", s.apiBatchSeasonSubtitles)

	// Global & work external fonts repository
	mux.HandleFunc("GET /api/fonts", s.apiListFonts)
	mux.HandleFunc("POST /api/fonts", s.apiUploadFont)
	mux.HandleFunc("GET /api/fonts/file/{id}", s.apiServeFontFile)
	mux.HandleFunc("DELETE /api/fonts/{id}", s.apiDeleteFont)

	// Parity helpers for loopback CLI clients
	mux.HandleFunc("GET /api/healthz", s.handleHealthz)
	mux.HandleFunc("GET /api/diagnostics", s.ingestDiagnostics)
	mux.HandleFunc("GET /api/lookup", s.ingestLookup)
	mux.HandleFunc("POST /api/series/{id}/seasons/{num}/batch", s.ingestSeriesSeasonBatch)
	mux.HandleFunc("POST /api/targets/{id}/artwork/{kind}", s.ingestUploadArtwork)
}

func (s *Server) registerIngestV1Routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /ingest/v1/healthz", s.handleHealthz)
	mux.HandleFunc("GET /ingest/v1/system/telemetry", s.apiSystemTelemetry)
	mux.HandleFunc("GET /ingest/v1/diagnostics", s.ingestDiagnostics)
	mux.HandleFunc("GET /ingest/v1/lookup", s.ingestLookup)

	// Same chunked upload protocol under /ingest/v1/
	mux.HandleFunc("POST /ingest/v1/uploads", s.apiCreateUpload)
	mux.HandleFunc("HEAD /ingest/v1/uploads/{id}", s.apiHeadUpload)
	mux.HandleFunc("PATCH /ingest/v1/uploads/{id}", s.apiPatchUpload)
	mux.HandleFunc("POST /ingest/v1/uploads/{id}/complete", s.apiCompleteUpload)
	mux.HandleFunc("DELETE /ingest/v1/uploads/{id}", s.apiDeleteUpload)

	// Local / USB drive inspection and direct import
	mux.HandleFunc("GET /ingest/v1/import/local/browse", s.apiBrowseLocal)
	mux.HandleFunc("POST /ingest/v1/import/local/scan", s.apiScanLocal)
	mux.HandleFunc("POST /ingest/v1/import/local/commit", s.apiCommitLocalImport)

	// Background jobs polling
	mux.HandleFunc("GET /ingest/v1/jobs", s.apiListJobs)
	mux.HandleFunc("GET /ingest/v1/jobs/{id}", s.apiGetJob)

	// Declarative idempotent metadata + asset import
	mux.HandleFunc("GET /ingest/v1/works", s.apiListWorks)
	mux.HandleFunc("POST /ingest/v1/works", s.ingestCreateOrBindWork)
	mux.HandleFunc("GET /ingest/v1/works/{id}", s.apiGetWork)
	mux.HandleFunc("PATCH /ingest/v1/works/{id}", s.ingestPatchWork)
	mux.HandleFunc("POST /ingest/v1/series/{id}/seasons/{num}/batch", s.ingestSeriesSeasonBatch)
	mux.HandleFunc("PATCH /ingest/v1/seasons/{id}", s.ingestPatchSeason)
	mux.HandleFunc("PATCH /ingest/v1/episodes/{id}", s.ingestPatchEpisode)
	mux.HandleFunc("POST /ingest/v1/episodes/{id}/still", s.apiUploadEpisodeStill)
	mux.HandleFunc("POST /ingest/v1/targets/{workId}/subtitles", s.apiUploadSubtitle)
	mux.HandleFunc("POST /ingest/v1/seasons/{id}/subtitles/batch", s.apiBatchSeasonSubtitles)
	mux.HandleFunc("POST /ingest/v1/targets/{id}/artwork/{kind}", s.ingestUploadArtwork)
	mux.HandleFunc("GET /ingest/v1/fonts", s.apiListFonts)
	mux.HandleFunc("POST /ingest/v1/fonts", s.apiUploadFont)

	// Collections, persons, and watch diary migration
	mux.HandleFunc("GET /ingest/v1/collections", s.apiListCollections)
	mux.HandleFunc("POST /ingest/v1/collections", s.apiCreateCollection)
	mux.HandleFunc("GET /ingest/v1/collections/{id}", s.apiGetCollection)
	mux.HandleFunc("PATCH /ingest/v1/collections/{id}", s.apiPatchCollection)
	mux.HandleFunc("PUT /ingest/v1/collections/{id}/order", s.apiReorderCollection)
	mux.HandleFunc("GET /ingest/v1/persons", s.apiListPersons)
	mux.HandleFunc("GET /ingest/v1/persons/{id}", s.apiGetPerson)
	mux.HandleFunc("POST /ingest/v1/persons/{id}/merge", s.apiMergePerson)
	mux.HandleFunc("GET /ingest/v1/diary/logs", s.apiListLogs)
	mux.HandleFunc("POST /ingest/v1/diary/logs", s.apiCreateLog)
}

func (s *Server) apiCreateUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filename        string `json:"filename"`
		ExpectedSize    int64  `json:"expectedSize"`
		ChunkSize       int64  `json:"chunkSize"`
		ExpectedSHA256  string `json:"expectedSha256"`
		Purpose         string `json:"purpose"`
		TargetWorkID    string `json:"targetWorkId"`
		TargetEpisodeID string `json:"targetEpisodeId"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	if strings.TrimSpace(in.Filename) == "" {
		handleErr(w, store.ErrBadRequest("INVALID_FILENAME", "文件名不能为空"))
		return
	}
	if in.Purpose == "" {
		in.Purpose = "media_import"
	}
	meta, _ := json.Marshal(map[string]string{
		"targetWorkId":    in.TargetWorkID,
		"targetEpisodeId": in.TargetEpisodeID,
	})
	sess, err := s.store.CreateUploadSession(r.Context(), in.Filename, in.ExpectedSize, in.ChunkSize, in.ExpectedSHA256, in.Purpose, string(meta))
	if err != nil {
		handleErr(w, err)
		return
	}
	w.Header().Set("Upload-Offset", "0")
	writeJSON(w, http.StatusCreated, map[string]any{
		"uploadId":     sess.ID,
		"offset":       sess.ReceivedBytes,
		"chunkSize":    sess.ChunkSize,
		"expectedSize": sess.ExpectedSize,
		"expiresAt":    sess.ExpiresAt,
	})
}

func (s *Server) apiHeadUpload(w http.ResponseWriter, r *http.Request) {
	sess, err := s.store.GetUploadSession(r.Context(), r.PathValue("id"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	abs := filepath.Join(s.cfg.UploadsDir(), sess.TempPath)
	var offset int64
	if fi, err := os.Stat(abs); err == nil {
		offset = fi.Size()
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(offset, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(sess.ExpectedSize, 10))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

func (s *Server) apiPatchUpload(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sess, err := s.store.GetUploadSession(r.Context(), id)
	if err != nil {
		handleErr(w, err)
		return
	}
	if sess.Status != "uploading" {
		handleErr(w, store.ErrConflict("UPLOAD_CLOSED", "上传会话不可继续写入"))
		return
	}
	reqOffset, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("Upload-Offset")), 10, 64)
	if err != nil || reqOffset < 0 {
		handleErr(w, store.ErrBadRequest("MISSING_OFFSET", "缺少有效的 Upload-Offset 请求头"))
		return
	}

	abs := filepath.Join(s.cfg.UploadsDir(), sess.TempPath)
	fi, err := os.Stat(abs)
	if err != nil {
		handleErr(w, store.ErrNotFound("分片临时文件不存在"))
		return
	}
	if fi.Size() != reqOffset {
		w.Header().Set("Upload-Offset", strconv.FormatInt(fi.Size(), 10))
		handleErr(w, store.ErrConflict("OFFSET_MISMATCH", fmt.Sprintf("分片偏移不一致：服务端权威偏移 %d，请求偏移 %d", fi.Size(), reqOffset)))
		return
	}

	f, err := os.OpenFile(abs, os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		handleErr(w, err)
		return
	}
	// Enforce 128 MiB per-chunk cap
	n, copyErr := io.Copy(f, io.LimitReader(r.Body, 128*1024*1024+1))
	closeErr := f.Close()
	if copyErr != nil || closeErr != nil {
		handleErr(w, fmt.Errorf("write chunk failed: %v / %v", copyErr, closeErr))
		return
	}
	newOffset := reqOffset + n
	_ = s.store.UpdateUploadOffset(r.Context(), id, newOffset, "uploading")

	w.Header().Set("Upload-Offset", strconv.FormatInt(newOffset, 10))
	writeJSON(w, http.StatusOK, map[string]any{
		"uploadId": id,
		"offset":   newOffset,
	})
}

func (s *Server) apiCompleteUpload(w http.ResponseWriter, r *http.Request) {
	var in ingest.CompleteUploadInput
	_ = decodeJSON(r, &in)
	res, err := s.ingest.CompleteChunkedUpload(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) apiDeleteUpload(w http.ResponseWriter, r *http.Request) {
	if err := s.store.AbortUploadSession(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiBrowseLocal(w http.ResponseWriter, r *http.Request) {
	cur, entries, err := s.ingest.BrowseLocalPath(r.URL.Query().Get("path"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":    cur,
		"roots":   s.cfg.BrowseRoots,
		"entries": entries,
	})
}

func (s *Server) apiScanLocal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	items, err := s.ingest.ScanLocalPath(r.Context(), in.Path)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": in.Path, "items": items})
}

func (s *Server) apiCommitLocalImport(w http.ResponseWriter, r *http.Request) {
	var in ingest.LocalImportPayload
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	if strings.TrimSpace(in.Path) == "" {
		handleErr(w, store.ErrBadRequest("MISSING_PATH", "请指定本地或外接盘路径"))
		return
	}
	payloadBytes, _ := json.Marshal(in)
	job, err := s.store.EnqueueJob(r.Context(), "local_import", "path", in.Path, string(payloadBytes))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) apiUploadSubtitle(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("workId")
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		handleErr(w, store.ErrBadRequest("INVALID_UPLOAD", "无法解析字幕上传表单"))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		handleErr(w, store.ErrBadRequest("MISSING_FILE", "缺少字幕文件 file"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 20<<20))
	if err != nil {
		handleErr(w, err)
		return
	}
	epID := strings.TrimSpace(r.FormValue("episodeId"))
	label := strings.TrimSpace(r.FormValue("label"))
	lang := strings.TrimSpace(r.FormValue("lang"))
	var forcedPtr *bool
	if r.FormValue("forced") == "true" || r.FormValue("forced") == "1" {
		t := true
		forcedPtr = &t
	}
	sub, err := s.ingest.AttachExternalSubtitleBytes(r.Context(), workID, epID, "", hdr.Filename, raw, label, lang, forcedPtr)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sub)
}

func (s *Server) apiBatchSeasonSubtitles(w http.ResponseWriter, r *http.Request) {
	seasonID := r.PathValue("id")
	var workID string
	var seasonNum int
	if err := s.store.DB().QueryRowContext(r.Context(), `SELECT work_id, season_number FROM seasons WHERE id=? AND deleted_at IS NULL`, seasonID).Scan(&workID, &seasonNum); err != nil {
		handleErr(w, store.ErrNotFound("季不存在"))
		return
	}
	// Map episode_number -> episodeID
	epMap := map[int]string{}
	rows, err := s.store.DB().QueryContext(r.Context(), `SELECT id, episode_number FROM episodes WHERE season_id=? AND deleted_at IS NULL`, seasonID)
	if err == nil {
		for rows.Next() {
			var eid string
			var epNum int
			if rows.Scan(&eid, &epNum) == nil {
				epMap[epNum] = eid
			}
		}
		rows.Close()
	}

	if err := r.ParseMultipartForm(80 << 20); err != nil {
		handleErr(w, store.ErrBadRequest("INVALID_UPLOAD", "无法解析批量字幕表单"))
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	type pairResult struct {
		Filename      string `json:"filename"`
		Matched       bool   `json:"matched"`
		EpisodeNumber int    `json:"episodeNumber,omitempty"`
		OrigEncoding  string `json:"origEncoding,omitempty"`
		SubtitleID    string `json:"subtitleId,omitempty"`
		Reason        string `json:"reason,omitempty"`
	}
	var results []pairResult
	matchedCnt := 0
	for _, fh := range files {
		if !media.IsSubtitleFile(fh.Filename) {
			results = append(results, pairResult{Filename: fh.Filename, Matched: false, Reason: "非字幕文件"})
			continue
		}
		_, epNum, ok := media.ParseEpisodeNumber(fh.Filename)
		if !ok {
			results = append(results, pairResult{Filename: fh.Filename, Matched: false, Reason: "未识别出集号"})
			continue
		}
		eid := epMap[epNum]
		if eid == "" {
			results = append(results, pairResult{Filename: fh.Filename, Matched: false, EpisodeNumber: epNum, Reason: fmt.Sprintf("本季不存在 E%02d", epNum)})
			continue
		}
		f, err := fh.Open()
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(f, 20<<20))
		f.Close()
		sub, err := s.ingest.AttachExternalSubtitleBytes(r.Context(), workID, eid, "", fh.Filename, raw, "", "", nil)
		if err != nil {
			results = append(results, pairResult{Filename: fh.Filename, Matched: false, EpisodeNumber: epNum, Reason: err.Error()})
			continue
		}
		matchedCnt++
		results = append(results, pairResult{
			Filename:      fh.Filename,
			Matched:       true,
			EpisodeNumber: epNum,
			OrigEncoding:  sub.OrigEnc,
			SubtitleID:    sub.ID,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"matched": matchedCnt,
		"total":   len(files),
		"results": results,
	})
}

func (s *Server) apiListFonts(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListFonts(r.Context(), r.URL.Query().Get("workId"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fonts": list})
}

func (s *Server) apiUploadFont(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(100 << 20); err != nil {
		handleErr(w, store.ErrBadRequest("INVALID_UPLOAD", "无法解析字体上传表单"))
		return
	}
	scope := strings.TrimSpace(r.FormValue("scope"))
	if scope == "" {
		scope = "global"
	}
	workID := strings.TrimSpace(r.FormValue("workId"))
	if workID != "" {
		scope = "work"
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	var added []store.FontDTO
	for _, fh := range files {
		if !media.IsFontFile(fh.Filename) {
			continue
		}
		f, err := fh.Open()
		if err != nil {
			continue
		}
		raw, _ := io.ReadAll(io.LimitReader(f, 50<<20))
		f.Close()
		dto, err := s.ingest.AttachFontBytes(r.Context(), scope, workID, "", fh.Filename, raw)
		if err == nil && dto != nil {
			added = append(added, *dto)
		}
	}
	writeJSON(w, http.StatusCreated, map[string]any{"added": added})
}

func (s *Server) apiServeFontFile(w http.ResponseWriter, r *http.Request) {
	abs, fname, err := s.store.GetFontFile(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	switch strings.ToLower(filepath.Ext(fname)) {
	case ".otf":
		w.Header().Set("Content-Type", "font/otf")
	case ".woff2":
		w.Header().Set("Content-Type", "font/woff2")
	default:
		w.Header().Set("Content-Type", "font/ttf")
	}
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeFile(w, r, abs)
}

func (s *Server) apiDeleteFont(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteFont(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// Agent /ingest/v1/ handlers
func (s *Server) ingestDiagnostics(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.Diagnostics(r.Context(), r.URL.Query().Get("filter"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"works": list, "count": len(list)})
}

func (s *Server) ingestLookup(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	yr, _ := strconv.Atoi(q.Get("year"))
	work, err := s.store.LookupWork(r.Context(), q.Get("tmdb_id"), q.Get("imdb_id"), q.Get("douban_id"), q.Get("bangumi_id"), q.Get("sha256"), q.Get("title"), yr)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"found": work != nil, "work": work})
}

func (s *Server) ingestPatchWork(w http.ResponseWriter, r *http.Request) {
	var in store.PatchWorkInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	if !in.ForceOverwrite {
		in.FillEmptyOnly = true
	}
	work, err := s.store.PatchWork(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) ingestPatchSeason(w http.ResponseWriter, r *http.Request) {
	var in store.PatchSeasonInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	if !in.ForceOverwrite {
		in.FillEmptyOnly = true
	}
	work, err := s.store.PatchSeason(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) ingestPatchEpisode(w http.ResponseWriter, r *http.Request) {
	var in store.PatchEpisodeInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	if !in.ForceOverwrite {
		in.FillEmptyOnly = true
	}
	work, err := s.store.PatchEpisode(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) ingestUploadArtwork(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(strings.TrimSpace(r.PathValue("kind")), "still") {
		s.apiUploadEpisodeStill(w, r)
		return
	}
	s.apiUploadWorkArtwork(w, r)
}

func (s *Server) ingestCreateOrBindWork(w http.ResponseWriter, r *http.Request) {
	var in struct {
		store.CreateWorkInput
		WorkID       string `json:"workId,omitempty"`
		EpisodeID    string `json:"episodeId,omitempty"`
		UploadID     string `json:"uploadId,omitempty"`
		SHA256       string `json:"sha256,omitempty"`
		LocalPath    string `json:"localPath,omitempty"`
		TransferMode string `json:"transferMode,omitempty"` // copy | move | hardlink
		Replace      bool   `json:"replace,omitempty"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}

	workID := strings.TrimSpace(in.WorkID)
	if workID == "" {
		// Idempotent lookup by external IDs before creating
		if existing, _ := s.store.LookupWork(r.Context(), in.ExternalIDs.TMDB, in.ExternalIDs.IMDb, in.ExternalIDs.Douban, in.ExternalIDs.Bangumi, "", "", 0); existing != nil {
			workID = existing.ID
		} else {
			created, err := s.store.CreateWork(r.Context(), in.CreateWorkInput)
			if err != nil {
				handleErr(w, err)
				return
			}
			workID = created.ID
		}
	}

	if in.UploadID != "" {
		mode := "bind"
		if in.Replace {
			mode = "replace"
		}
		res, err := s.ingest.CompleteChunkedUpload(r.Context(), in.UploadID, ingest.CompleteUploadInput{
			SHA256:    in.SHA256,
			Mode:      mode,
			WorkID:    workID,
			EpisodeID: strings.TrimSpace(in.EpisodeID),
		})
		if err != nil {
			handleErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, res)
		return
	}

	if in.LocalPath != "" {
		payload, _ := json.Marshal(ingest.LocalImportPayload{
			Path:         in.LocalPath,
			TargetWorkID: workID,
			EpisodeID:    strings.TrimSpace(in.EpisodeID),
			TransferMode: in.TransferMode,
			Replace:      in.Replace,
		})
		job, err := s.store.EnqueueJob(r.Context(), "local_import", "work", workID, string(payload))
		if err != nil {
			handleErr(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"workId": workID, "job": job})
		return
	}

	work, err := s.store.GetWorkDetail(r.Context(), workID)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"work": work})
}

func (s *Server) ingestSeriesSeasonBatch(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	seaNum, err := strconv.Atoi(r.PathValue("num"))
	if err != nil || seaNum < 0 {
		handleErr(w, store.ErrBadRequest("INVALID_SEASON", "季号无效"))
		return
	}
	var in struct {
		Title        string               `json:"title"`
		Synopsis     string               `json:"synopsis"`
		Year         int                  `json:"year"`
		Episodes     []store.EpisodeInput `json:"episodes"`
		LocalDir     string               `json:"localDir,omitempty"`
		TransferMode string               `json:"transferMode,omitempty"`
		Replace      bool                 `json:"replace,omitempty"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	sea, epMap, err := s.store.UpsertSeasonBatch(r.Context(), workID, store.SeasonInput{
		SeasonNumber: seaNum,
		Title:        in.Title,
		Synopsis:     in.Synopsis,
		Year:         in.Year,
		Episodes:     in.Episodes,
	})
	if err != nil {
		handleErr(w, err)
		return
	}
	var job *store.BackgroundJobDTO
	if in.LocalDir != "" {
		payload, _ := json.Marshal(ingest.LocalImportPayload{
			Path:         in.LocalDir,
			TargetWorkID: workID,
			SeasonNumber: seaNum,
			TransferMode: in.TransferMode,
			Replace:      in.Replace,
		})
		job, _ = s.store.EnqueueJob(r.Context(), "local_import", "work", workID, string(payload))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"season":     sea,
		"episodeMap": epMap,
		"job":        job,
	})
}
