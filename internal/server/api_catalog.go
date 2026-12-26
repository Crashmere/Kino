package server

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Crashmere/Kino/internal/store"
)

func (s *Server) registerCatalogRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/home", s.apiHome)

	mux.HandleFunc("GET /api/works", s.apiListWorks)
	mux.HandleFunc("POST /api/works", s.apiCreateWork)
	mux.HandleFunc("POST /api/works/batch", s.apiBatchWorks)
	mux.HandleFunc("GET /api/works/{id}", s.apiGetWork)
	mux.HandleFunc("PATCH /api/works/{id}", s.apiPatchWork)
	mux.HandleFunc("DELETE /api/works/{id}", s.apiDeleteWork)
	mux.HandleFunc("POST /api/works/{id}/artwork/{kind}", s.apiUploadWorkArtwork)
	mux.HandleFunc("GET /api/artwork/{path...}", s.apiServeArtwork)

	mux.HandleFunc("POST /api/works/{id}/seasons", s.apiUpsertSeason)
	mux.HandleFunc("PATCH /api/seasons/{id}", s.apiPatchSeason)
	mux.HandleFunc("POST /api/seasons/{id}/mark-watched", s.apiMarkSeasonWatched)
	mux.HandleFunc("POST /api/seasons/{id}/mark-up-to/{epNum}", s.apiMarkEpisodesUpTo)
	mux.HandleFunc("PATCH /api/episodes/{id}", s.apiPatchEpisode)
	mux.HandleFunc("POST /api/episodes/{id}/still", s.apiUploadEpisodeStill)

	mux.HandleFunc("GET /api/persons", s.apiListPersons)
	mux.HandleFunc("GET /api/persons/{id}", s.apiGetPerson)
	mux.HandleFunc("POST /api/persons/{id}/merge", s.apiMergePerson)

	mux.HandleFunc("GET /api/collections", s.apiListCollections)
	mux.HandleFunc("POST /api/collections", s.apiCreateCollection)
	mux.HandleFunc("GET /api/collections/{id}", s.apiGetCollection)
	mux.HandleFunc("PATCH /api/collections/{id}", s.apiPatchCollection)
	mux.HandleFunc("DELETE /api/collections/{id}", s.apiDeleteCollection)
	mux.HandleFunc("PUT /api/collections/{id}/order", s.apiReorderCollection)
	mux.HandleFunc("POST /api/collections/{id}/items", s.apiAddCollectionItems)
	mux.HandleFunc("DELETE /api/collections/{id}/items/{workId}", s.apiRemoveCollectionItem)

	mux.HandleFunc("GET /api/search", s.apiSearch)
	mux.HandleFunc("POST /api/roll", s.apiRoll)
}

func (s *Server) apiHome(w http.ResponseWriter, r *http.Request) {
	home, err := s.store.GetHome(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, home)
}

func (s *Server) apiListWorks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.store.ListWorks(r.Context(), store.WorkFilter{
		Kind:         q.Get("kind"),
		Preset:       q.Get("preset"),
		Status:       q.Get("status"),
		Quality:      q.Get("quality"),
		Genre:        q.Get("genre"),
		Region:       q.Get("region"),
		Tag:          q.Get("tag"),
		CollectionID: q.Get("collectionId"),
		PersonID:     q.Get("personId"),
		Query:        q.Get("q"),
		Sort:         q.Get("sort"),
	})
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"works": list})
}

func (s *Server) apiCreateWork(w http.ResponseWriter, r *http.Request) {
	var in store.CreateWorkInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	work, err := s.store.CreateWork(r.Context(), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, work)
}

func (s *Server) apiGetWork(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	work, err := s.store.GetWorkDetail(r.Context(), id)
	if err != nil {
		handleErr(w, err)
		return
	}
	logs, _ := s.store.ListWatchLogs(r.Context(), id, 0)
	hls, _ := s.store.ListHighlights(r.Context(), "", "", false, id)
	writeJSON(w, http.StatusOK, map[string]any{
		"work":       work,
		"logs":       logs,
		"highlights": hls,
	})
}

func (s *Server) apiPatchWork(w http.ResponseWriter, r *http.Request) {
	var in store.PatchWorkInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	work, err := s.store.PatchWork(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) apiDeleteWork(w http.ResponseWriter, r *http.Request) {
	if err := s.store.SoftDeleteWork(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiBatchWorks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkIDs []string `json:"workIds"`
		Action  string   `json:"action"`
		Value   string   `json:"value"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	res, err := s.store.BatchWorks(r.Context(), in.WorkIDs, in.Action, in.Value)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) apiUploadWorkArtwork(w http.ResponseWriter, r *http.Request) {
	workID := r.PathValue("id")
	kind := r.PathValue("kind")
	const maxBytes = 30 << 20
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		handleErr(w, store.ErrBadRequest("INVALID_UPLOAD", "无法解析封面上传表单"))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		handleErr(w, store.ErrBadRequest("MISSING_FILE", "缺少上传文件 file"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		handleErr(w, err)
		return
	}
	if int64(len(raw)) > maxBytes {
		handleErr(w, store.ErrPayloadTooLarge("ARTWORK_TOO_LARGE", "封面图片超过 30 MiB 限制"))
		return
	}
	rel, err := s.ingest.AttachArtworkBytes(r.Context(), workID, "", kind, hdr.Filename, raw)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"path": rel,
		"url":  strings.TrimSuffix(s.cfg.Prefix, "/") + "/api/artwork/" + rel,
	})
}

func (s *Server) apiUploadEpisodeStill(w http.ResponseWriter, r *http.Request) {
	epID := r.PathValue("id")
	var workID string
	if err := s.store.DB().QueryRowContext(r.Context(), `
		SELECT e.work_id FROM episodes e
		JOIN works w ON w.id = e.work_id
		WHERE e.id=? AND e.deleted_at IS NULL AND w.deleted_at IS NULL`, epID).Scan(&workID); err != nil {
		handleErr(w, store.ErrNotFound("单集不存在"))
		return
	}
	const maxBytes = 20 << 20
	if err := r.ParseMultipartForm(22 << 20); err != nil {
		handleErr(w, store.ErrBadRequest("INVALID_UPLOAD", "无法解析剧照表单"))
		return
	}
	f, hdr, err := r.FormFile("file")
	if err != nil {
		handleErr(w, store.ErrBadRequest("MISSING_FILE", "缺少剧照文件"))
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		handleErr(w, err)
		return
	}
	if int64(len(raw)) > maxBytes {
		handleErr(w, store.ErrPayloadTooLarge("STILL_TOO_LARGE", "单集剧照超过 20 MiB 限制"))
		return
	}
	rel, err := s.ingest.AttachArtworkBytes(r.Context(), workID, epID, "still", hdr.Filename, raw)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"path": rel,
		"url":  strings.TrimSuffix(s.cfg.Prefix, "/") + "/api/artwork/" + rel,
	})
}

func (s *Server) apiServeArtwork(w http.ResponseWriter, r *http.Request) {
	rel := filepath.Clean(r.PathValue("path"))
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		http.NotFound(w, r)
		return
	}
	abs := filepath.Join(s.cfg.ArtworkDir(), rel)
	fi, err := os.Stat(abs)
	if err != nil || fi.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, abs)
}

func (s *Server) apiUpsertSeason(w http.ResponseWriter, r *http.Request) {
	var in store.SeasonInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	sea, _, err := s.store.UpsertSeasonBatch(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sea)
}

func (s *Server) apiPatchSeason(w http.ResponseWriter, r *http.Request) {
	var in store.PatchSeasonInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	work, err := s.store.PatchSeason(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) apiMarkSeasonWatched(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Watched *bool `json:"watched"`
	}
	if err := decodeOptionalJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	watched := true
	if in.Watched != nil {
		watched = *in.Watched
	}
	work, err := s.store.MarkSeasonWatched(r.Context(), r.PathValue("id"), watched)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) apiMarkEpisodesUpTo(w http.ResponseWriter, r *http.Request) {
	epNum, err := strconv.Atoi(r.PathValue("epNum"))
	if err != nil || epNum < 0 {
		handleErr(w, store.ErrBadRequest("INVALID_EPISODE", "无效的集号"))
		return
	}
	work, err := s.store.MarkEpisodesUpTo(r.Context(), r.PathValue("id"), epNum)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) apiPatchEpisode(w http.ResponseWriter, r *http.Request) {
	var in store.PatchEpisodeInput
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	work, err := s.store.PatchEpisode(r.Context(), r.PathValue("id"), in)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, work)
}

func (s *Server) apiListPersons(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListPersons(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"persons": list})
}

func (s *Server) apiGetPerson(w http.ResponseWriter, r *http.Request) {
	pid := r.PathValue("id")
	person, err := s.store.GetPerson(r.Context(), pid)
	if err != nil {
		handleErr(w, err)
		return
	}
	works, err := s.store.ListWorks(r.Context(), store.WorkFilter{PersonID: pid, Sort: "year"})
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"person": person, "works": works})
}

func (s *Server) apiMergePerson(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SourcePersonID string `json:"sourcePersonId"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	person, err := s.store.MergePerson(r.Context(), r.PathValue("id"), in.SourcePersonID)
	if err != nil {
		handleErr(w, err)
		return
	}
	works, _ := s.store.ListWorks(r.Context(), store.WorkFilter{PersonID: person.ID, Sort: "year"})
	writeJSON(w, http.StatusOK, map[string]any{"person": person, "works": works})
}

func (s *Server) apiListCollections(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListCollections(r.Context())
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"collections": list})
}

func (s *Server) apiCreateCollection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string   `json:"name"`
		Kind        string   `json:"kind"`
		Description string   `json:"description"`
		WorkIDs     []string `json:"workIds"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	col, err := s.store.CreateCollection(r.Context(), in.Name, in.Kind, in.Description, in.WorkIDs)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, col)
}

func (s *Server) apiGetCollection(w http.ResponseWriter, r *http.Request) {
	col, err := s.store.GetCollection(r.Context(), r.PathValue("id"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) apiPatchCollection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        *string `json:"name"`
		Kind        *string `json:"kind"`
		Description *string `json:"description"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	col, err := s.store.UpdateCollection(r.Context(), r.PathValue("id"), in.Name, in.Kind, in.Description)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) apiDeleteCollection(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteCollection(r.Context(), r.PathValue("id")); err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) apiReorderCollection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkIDs []string `json:"workIds"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	col, err := s.store.ReorderCollectionItems(r.Context(), r.PathValue("id"), in.WorkIDs)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) apiAddCollectionItems(w http.ResponseWriter, r *http.Request) {
	var in struct {
		WorkIDs []string `json:"workIds"`
	}
	if err := decodeJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	colID := r.PathValue("id")
	if err := s.store.AddWorksToCollection(r.Context(), colID, in.WorkIDs); err != nil {
		handleErr(w, err)
		return
	}
	col, err := s.store.GetCollection(r.Context(), colID)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) apiRemoveCollectionItem(w http.ResponseWriter, r *http.Request) {
	colID := r.PathValue("id")
	workID := r.PathValue("workId")
	if err := s.store.RemoveWorkFromCollection(r.Context(), colID, workID); err != nil {
		handleErr(w, err)
		return
	}
	col, err := s.store.GetCollection(r.Context(), colID)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, col)
}

func (s *Server) apiSearch(w http.ResponseWriter, r *http.Request) {
	res, err := s.store.GlobalSearch(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) apiRoll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Filter     store.WorkFilter `json:"filter"`
		PoolIDs    []string         `json:"poolIds"`
		ExcludeIDs []string         `json:"excludeIds"`
	}
	if err := decodeOptionalJSON(r, &in); err != nil {
		handleErr(w, err)
		return
	}
	picked, poolCount, err := s.store.RollWork(r.Context(), in.Filter, in.PoolIDs, in.ExcludeIDs)
	if err != nil {
		handleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"work": picked, "poolCount": poolCount})
}
