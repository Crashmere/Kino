package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/ingest"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

func newTestServer(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()
	cfg := config.Config{
		Addr:        "127.0.0.1:0",
		DataDir:     t.TempDir(),
		Prefix:      "/kino/",
		IngestToken: "test-secret-token",
		Version:     "test",
	}
	st, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gpuMgr := media.NewGPUManager(1)
	hlsMgr := media.NewHLSManager(cfg, st, gpuMgr)
	t.Cleanup(hlsMgr.Shutdown)
	ingSvc := ingest.NewService(cfg, st)
	assets := fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}
	return NewHandler(cfg, st, ingSvc, hlsMgr, gpuMgr, assets), st
}

func doJSONReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestIngestPatchFillEmptyProtectionAndParityRoutes(t *testing.T) {
	h, st := newTestServer(t)

	// 1. Auth required on /ingest/v1/*
	rec := doJSONReq(t, h, http.MethodGet, "/kino/ingest/v1/diagnostics", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token, got %d", rec.Code)
	}

	// 2. Create a movie with initial user-edited fields
	rating := 4.5
	rec = doJSONReq(t, h, http.MethodPost, "/kino/ingest/v1/works", "test-secret-token", map[string]any{
		"kind":        "movie",
		"title":       "沙丘",
		"year":        2021,
		"status":      "watched",
		"rating":      rating,
		"shortReview": "用户手写短评",
		"externalIds": map[string]string{"tmdb": "438631"},
		"credits":     []map[string]string{{"name": "丹尼斯·维伦纽瓦", "role": "导演"}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create work failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Work store.WorkDTO `json:"work"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	wid := created.Work.ID

	// 3. Default /ingest/v1/ PATCH protects existing fields while filling empty ones
	rec = doJSONReq(t, h, http.MethodPatch, "/kino/ingest/v1/works/"+wid, "test-secret-token", map[string]any{
		"title":       "错误覆盖标题",
		"synopsis":    "补全简介",
		"region":      "美国",
		"status":      "want",
		"rating":      1.0,
		"shortReview": "不应覆盖用户短评",
		"externalIds": map[string]string{"tmdb": "999999", "imdb": "tt1160419"},
		"credits":     []map[string]string{{"name": "错误导演", "role": "导演"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest patch failed: %d %s", rec.Code, rec.Body.String())
	}
	var patched store.WorkDTO
	_ = json.Unmarshal(rec.Body.Bytes(), &patched)
	if patched.Title != "沙丘" || patched.Status != "watched" || patched.ShortReview != "用户手写短评" {
		t.Fatalf("existing user fields were overwritten: %+v", patched)
	}
	if patched.Rating == nil || *patched.Rating != 4.5 {
		t.Fatalf("existing rating overwritten: %v", patched.Rating)
	}
	if patched.Synopsis != "补全简介" || patched.Region != "美国" {
		t.Fatalf("empty fields not filled: synopsis=%q region=%q", patched.Synopsis, patched.Region)
	}
	if patched.ExternalIDs.TMDB != "438631" || patched.ExternalIDs.IMDb != "tt1160419" {
		t.Fatalf("externalIds merge wrong: %+v", patched.ExternalIDs)
	}
	if len(patched.Credits) != 1 || patched.Credits[0].Name != "丹尼斯·维伦纽瓦" {
		t.Fatalf("existing credits overwritten: %+v", patched.Credits)
	}

	// 4. Explicit forceOverwrite=true overrides existing fields
	rec = doJSONReq(t, h, http.MethodPatch, "/kino/ingest/v1/works/"+wid, "test-secret-token", map[string]any{
		"title":          "沙丘：第一部",
		"forceOverwrite": true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("force patch failed: %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &patched)
	if patched.Title != "沙丘：第一部" {
		t.Fatalf("forceOverwrite did not update title: %q", patched.Title)
	}

	// 5. Web UI /api/works/{id} still overwrites normally without forceOverwrite
	rec = doJSONReq(t, h, http.MethodPatch, "/kino/api/works/"+wid, "", map[string]any{
		"title": "沙丘 (Web改)",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("web api patch failed: %d", rec.Code)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &patched)
	if patched.Title != "沙丘 (Web改)" {
		t.Fatalf("web api patch failed to update title: %q", patched.Title)
	}

	// 6. Series batch preserves curated episode titles when re-upserted with empty title
	rec = doJSONReq(t, h, http.MethodPost, "/kino/ingest/v1/works", "test-secret-token", map[string]any{
		"kind":  "series",
		"title": "测试番剧",
		"year":  2024,
	})
	var seriesCreated struct {
		Work store.WorkDTO `json:"work"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &seriesCreated)
	sid := seriesCreated.Work.ID

	rec = doJSONReq(t, h, http.MethodPost, "/kino/ingest/v1/series/"+sid+"/seasons/1/batch", "test-secret-token", map[string]any{
		"title":    "第一季",
		"episodes": []map[string]any{{"episodeNumber": 1, "title": "命运的开端", "airDate": "2024-04-01"}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("season batch 1 failed: %d %s", rec.Code, rec.Body.String())
	}
	var batchResp struct {
		EpisodeMap map[string]string `json:"episodeMap"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &batchResp)
	epID := batchResp.EpisodeMap["1"]
	if epID == "" {
		t.Fatalf("missing episodeId in batch response: %s", rec.Body.String())
	}

	// Simulate local_import re-upserting with empty title
	rec = doJSONReq(t, h, http.MethodPost, "/kino/api/series/"+sid+"/seasons/1/batch", "", map[string]any{
		"episodes": []map[string]any{{"episodeNumber": 1}},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("season batch 2 failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSONReq(t, h, http.MethodGet, "/kino/ingest/v1/works/"+sid, "test-secret-token", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest get work failed: %d", rec.Code)
	}
	var detail struct {
		Work store.WorkDTO `json:"work"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &detail)
	if len(detail.Work.Seasons) != 1 || detail.Work.Seasons[0].Episodes[0].Title != "命运的开端" {
		t.Fatalf("curated episode title was clobbered: %+v", detail.Work.Seasons)
	}

	// 7. Episode still upload via /ingest/v1/targets/{epId}/artwork/still
	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	fw, _ := mw.CreateFormFile("file", "ep1.jpg")
	_, _ = fw.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/kino/ingest/v1/targets/"+epID+"/artwork/still", &mb)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer test-secret-token")
	stillRec := httptest.NewRecorder()
	h.ServeHTTP(stillRec, req)
	if stillRec.Code != http.StatusOK {
		t.Fatalf("episode still upload failed: %d %s", stillRec.Code, stillRec.Body.String())
	}

	// 8. Job lookup via /ingest/v1/jobs/{id}
	job, err := st.EnqueueJob(req.Context(), "sha256_audit", "system", "test", "{}")
	if err != nil {
		t.Fatalf("EnqueueJob: %v", err)
	}
	jobRec := doJSONReq(t, h, http.MethodGet, "/kino/ingest/v1/jobs/"+job.ID, "test-secret-token", nil)
	if jobRec.Code != http.StatusOK {
		t.Fatalf("ingest get job failed: %d %s", jobRec.Code, jobRec.Body.String())
	}
}
