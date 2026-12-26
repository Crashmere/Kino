package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/ingest"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

func newTestServerWithRoots(t *testing.T, roots []string) (http.Handler, *store.Store, *ingest.Service, config.Config) {
	t.Helper()
	cfg := config.Config{
		Addr:        "127.0.0.1:0",
		DataDir:     t.TempDir(),
		Prefix:      "/kino/",
		IngestToken: "test-secret-token",
		BrowseRoots: roots,
		Version:     "test",
	}
	st, err := store.Open(cfg)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gpuMgr := media.NewGPUManager(2)
	hlsMgr := media.NewHLSManager(cfg, st, gpuMgr)
	t.Cleanup(hlsMgr.Shutdown)
	ingSvc := ingest.NewService(cfg, st)
	assets := fstest.MapFS{"index.html": {Data: []byte("<html></html>")}}
	return NewHandler(cfg, st, ingSvc, hlsMgr, gpuMgr, assets), st, ingSvc, cfg
}

func TestP0_LocalReimportPreservesLiveFileAndMoveRollback(t *testing.T) {
	srcRoot := t.TempDir()
	_, st, ingSvc, _ := newTestServerWithRoots(t, []string{srcRoot})
	ctx := context.Background()

	// Create two dummy video files
	vid1 := filepath.Join(srcRoot, "Dune.2021.mkv")
	if err := os.WriteFile(vid1, []byte("dummy-movie-bytes-version-1"), 0o644); err != nil {
		t.Fatal(err)
	}
	vid2 := filepath.Join(srcRoot, "Dune.2021.Remux.mkv")
	if err := os.WriteFile(vid2, []byte("dummy-movie-bytes-version-2-remux"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Initial copy import
	res, err := ingSvc.RunLocalImportJob(ctx, "", ingest.LocalImportPayload{
		Path:         vid1,
		Title:        "沙丘",
		Year:         2021,
		TransferMode: "copy",
	})
	if err != nil {
		t.Fatalf("initial import failed: %v", err)
	}
	workID := res["workId"].(string)
	mediaID := res["mediaFileIds"].([]string)[0]
	liveRec, err := st.GetMediaRecord(ctx, mediaID)
	if err != nil {
		t.Fatalf("GetMediaRecord: %v", err)
	}
	if _, err := os.Stat(liveRec.AbsPath); err != nil {
		t.Fatalf("live file missing after import: %v", err)
	}

	// 2. Re-importing same file MUST fail DUPLICATE_SHA256 and MUST NOT delete live file!
	_, err = ingSvc.RunLocalImportJob(ctx, "", ingest.LocalImportPayload{
		Path:         vid1,
		TargetWorkID: workID,
		TransferMode: "copy",
		Replace:      true,
	})
	if err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("expected DUPLICATE_SHA256 error, got %v", err)
	}
	if _, err := os.Stat(liveRec.AbsPath); err != nil {
		t.Fatalf("P0-1 REGRESSION: live file was deleted on duplicate re-import: %v", err)
	}

	// 3. Importing vid2 with move & replace=false MUST fail MEDIA_EXISTS and MUST preserve source vid2!
	_, err = ingSvc.RunLocalImportJob(ctx, "", ingest.LocalImportPayload{
		Path:         vid2,
		TargetWorkID: workID,
		TransferMode: "move",
		Replace:      false,
	})
	if err == nil {
		t.Fatalf("expected MEDIA_EXISTS error when replace=false")
	}
	if _, err := os.Stat(vid2); err != nil {
		t.Fatalf("P0-1 REGRESSION: user source file destroyed on failed move: %v", err)
	}
	if _, err := os.Stat(liveRec.AbsPath); err != nil {
		t.Fatalf("live file affected on failed move: %v", err)
	}

	// 4. Single-movie folder targeting movie work works without NOT_SERIES error
	movieDir := filepath.Join(srcRoot, "Interstellar 2014")
	_ = os.MkdirAll(movieDir, 0o755)
	_ = os.WriteFile(filepath.Join(movieDir, "Interstellar.2014.mkv"), []byte("interstellar-bytes"), 0o644)
	_ = os.WriteFile(filepath.Join(movieDir, "Interstellar.2014.chs.srt"), []byte("1\n00:00:01,000 --> 00:00:03,000\n你好\n"), 0o644)
	mWork, err := st.CreateWork(ctx, store.CreateWorkInput{Kind: "movie", Title: "星际穿越", Year: 2014})
	if err != nil {
		t.Fatal(err)
	}
	dirRes, err := ingSvc.RunLocalImportJob(ctx, "", ingest.LocalImportPayload{
		Path:         movieDir,
		TargetWorkID: mWork.ID,
		TransferMode: "copy",
	})
	if err != nil {
		t.Fatalf("single-movie folder import failed: %v", err)
	}
	if len(dirRes["mediaFileIds"].([]string)) != 1 {
		t.Fatalf("expected 1 imported movie media, got %+v", dirRes)
	}

	// 5. Season 0 (OVA) directory import with SeasonNumber = &0
	ovaDir := filepath.Join(srcRoot, "Show_OVA")
	_ = os.MkdirAll(ovaDir, 0o755)
	_ = os.WriteFile(filepath.Join(ovaDir, "Episode_01.mkv"), []byte("ova-ep1-bytes"), 0o644)
	_ = os.WriteFile(filepath.Join(ovaDir, "Episode_02.mkv"), []byte("ova-ep2-bytes"), 0o644)
	sWork, err := st.CreateWork(ctx, store.CreateWorkInput{Kind: "series", Title: "测试动画", Year: 2024})
	if err != nil {
		t.Fatal(err)
	}
	zero := 0
	if _, err := ingSvc.RunLocalImportJob(ctx, "", ingest.LocalImportPayload{
		Path:         ovaDir,
		TargetWorkID: sWork.ID,
		SeasonNumber: &zero,
		TransferMode: "copy",
	}); err != nil {
		t.Fatalf("Season 0 import failed: %v", err)
	}
	detail, err := st.GetWorkDetail(ctx, sWork.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Seasons) != 1 || detail.Seasons[0].SeasonNumber != 0 || len(detail.Seasons[0].Episodes) != 2 {
		t.Fatalf("Season 0 not imported cleanly: %+v", detail.Seasons)
	}
}

func TestP0_DetectDuplicatePersonNoDeadlockAndMerge(t *testing.T) {
	h, st, _, _ := newTestServerWithRoots(t, nil)
	ctx := context.Background()

	_, err := st.CreateWork(ctx, store.CreateWorkInput{
		Kind:    "movie",
		Title:   "盗梦空间",
		Year:    2010,
		Credits: []store.CreditInput{{Name: "克里斯托弗·诺兰", OriginalName: "Christopher Nolan", Role: "导演"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateWork(ctx, store.CreateWorkInput{
		Kind:    "movie",
		Title:   "奥本海默",
		Year:    2023,
		Credits: []store.CreditInput{{Name: "诺兰", Role: "导演"}},
	})
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan struct{})
	var persons []store.PersonDTO
	go func() {
		defer close(done)
		var lErr error
		persons, lErr = st.ListPersons(ctx)
		if lErr != nil {
			t.Errorf("ListPersons failed: %v", lErr)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("P0-2 DEADLOCK: ListPersons hung in detectDuplicatePerson")
	}
	if len(persons) != 2 {
		t.Fatalf("expected 2 persons before merge, got %d", len(persons))
	}

	// Verify JSON sampleTitles is non-null
	rec := doJSONReq(t, h, http.MethodGet, "/kino/api/persons", "", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"sampleTitles":null`) {
		t.Fatalf("unexpected /api/persons output: %d %s", rec.Code, rec.Body.String())
	}

	// Merge without deadlock
	merged, err := st.MergePerson(ctx, persons[0].ID, persons[1].ID)
	if err != nil {
		t.Fatalf("MergePerson failed: %v", err)
	}
	if merged.TotalWorks != 2 {
		t.Fatalf("expected merged work count 2, got %d", merged.TotalWorks)
	}
	// Search by 2-char Chinese director name finds both works
	sr, err := st.GlobalSearch(ctx, "诺兰")
	if err != nil {
		t.Fatalf("GlobalSearch failed: %v", err)
	}
	if len(sr.Works) < 2 {
		t.Fatalf("expected 2-char credit search to find 2 works, got %d", len(sr.Works))
	}
}

func TestP0_SecurityPathTraversalAndBrowseRoots(t *testing.T) {
	allowedRoot := t.TempDir()
	outsideRoot := t.TempDir()
	outsideFile := filepath.Join(outsideRoot, "secret.mkv")
	_ = os.WriteFile(outsideFile, []byte("secret"), 0o644)

	h, _, ingSvc, _ := newTestServerWithRoots(t, []string{allowedRoot})
	ctx := context.Background()

	// Browse / Scan / Import outside BrowseRoots MUST be rejected with 403
	if _, _, err := ingSvc.BrowseLocalPath(outsideRoot); err == nil {
		t.Fatalf("expected BrowseLocalPath outside BrowseRoots to fail")
	}
	if _, err := ingSvc.ScanLocalPath(ctx, outsideRoot); err == nil {
		t.Fatalf("expected ScanLocalPath outside BrowseRoots to fail")
	}
	if _, err := ingSvc.RunLocalImportJob(ctx, "", ingest.LocalImportPayload{Path: outsideFile}); err == nil {
		t.Fatalf("expected RunLocalImportJob outside BrowseRoots to fail")
	}

	// Traversal workId on font upload MUST be rejected 400
	var mb bytes.Buffer
	mw := multipart.NewWriter(&mb)
	_ = mw.WriteField("scope", "work")
	_ = mw.WriteField("workId", "../../etc")
	fw, _ := mw.CreateFormFile("files", "evil.ttf")
	_, _ = fw.Write([]byte("fake-font"))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/kino/api/fonts", &mb)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for traversal workId on font upload, got %d %s", rec.Code, rec.Body.String())
	}

	// Encoded traversal & bad IDs on sprites, frame-strip, and artwork MUST NEVER return 200
	for _, badPath := range []string{
		"/api/media/..%2F..%2Fetc/sprites/passwd",
		"/api/media/..%2F..%2Fetc/frame-strip/passwd",
		"/api/media/bad.id/sprites/passwd",
		"/api/media/med_123/sprites/.",
		"/api/artwork/.",
	} {
		r2 := httptest.NewRequest(http.MethodGet, badPath, nil)
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, r2)
		if w2.Code != http.StatusNotFound && w2.Code != http.StatusTemporaryRedirect && w2.Code != http.StatusMovedPermanently {
			t.Fatalf("expected 404/redirect (never 200) for %s, got %d", badPath, w2.Code)
		}
		if w2.Code == http.StatusOK {
			t.Fatalf("P0-3 REGRESSION: %s returned 200 OK", badPath)
		}
	}
}

func TestP0_NonNilSlicesAndDefaultEpisode(t *testing.T) {
	srcRoot := t.TempDir()
	h, st, ingSvc, _ := newTestServerWithRoots(t, []string{srcRoot})
	ctx := context.Background()

	// Empty collections -> []
	rec := doJSONReq(t, h, http.MethodGet, "/kino/api/collections", "", nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"collections":null`) {
		t.Fatalf("collections should not be null: %s", rec.Body.String())
	}

	// Empty-episode season -> episodes: []
	sw, err := st.CreateWork(ctx, store.CreateWorkInput{
		Kind:    "series",
		Title:   "空季测试剧",
		Year:    2025,
		Seasons: []store.SeasonInput{{SeasonNumber: 1, Title: "第一季"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rec = doJSONReq(t, h, http.MethodGet, "/kino/api/works/"+sw.ID, "", nil)
	if strings.Contains(rec.Body.String(), `"episodes":null`) || strings.Contains(rec.Body.String(), `"seasons":null`) {
		t.Fatalf("P0-4 REGRESSION: null episodes/seasons in work detail: %s", rec.Body.String())
	}

	// ScanLocalPath without subtitles -> subtitlesDetected: []
	vid := filepath.Join(srcRoot, "Solo.2025.mkv")
	_ = os.WriteFile(vid, []byte("solo"), 0o644)
	items, err := ingSvc.ScanLocalPath(ctx, srcRoot)
	if err != nil || len(items) != 1 {
		t.Fatalf("ScanLocalPath failed: %v %+v", err, items)
	}
	rawJSON, _ := json.Marshal(items)
	if strings.Contains(string(rawJSON), `"subtitlesDetected":null`) {
		t.Fatalf("P0-4 REGRESSION: subtitlesDetected is null: %s", rawJSON)
	}
}

func TestP0_MediaParsingUTF16SameFSAndBurnStill(t *testing.T) {
	// Episode number regex fixes
	if _, _, ok := media.ParseEpisodeNumber("Dune 2021.mkv"); ok {
		t.Fatalf("Dune 2021.mkv must not match episode number")
	}
	if s, e, ok := media.ParseEpisodeNumber("One Piece 1080p [05].ass"); !ok || s != 1 || e != 5 {
		t.Fatalf("One Piece [05] mismatch: s=%d e=%d ok=%v", s, e, ok)
	}
	if s, e, exp, ok := media.ParseEpisodeNumberWithExplicitSeason("Show.S02E03.mkv"); !ok || !exp || s != 2 || e != 3 {
		t.Fatalf("S02E03 mismatch: s=%d e=%d exp=%v ok=%v", s, e, exp, ok)
	}
	if s, e, exp, ok := media.ParseEpisodeNumberWithExplicitSeason("Show.OVA01.mkv"); !ok || !exp || s != 0 || e != 1 {
		t.Fatalf("OVA01 mismatch: s=%d e=%d exp=%v ok=%v", s, e, exp, ok)
	}

	// Subtitle lang detection fixes
	if lang, _, forced := media.DetectSubtitleLang("movie.srt"); lang != "und" || forced {
		t.Fatalf("movie.srt expected und/false, got %s/%v", lang, forced)
	}
	if lang, _, forced := media.DetectSubtitleLang("Signs.2002.en.srt"); lang != "en" || forced {
		t.Fatalf("Signs.2002.en.srt expected en/false, got %s/%v", lang, forced)
	}
	if _, _, forced := media.DetectSubtitleLang("Anime.Signs&Songs.ass"); !forced {
		t.Fatalf("Anime.Signs&Songs.ass expected forced=true")
	}

	// BOM-less UTF-16LE detection
	utf16le := []byte{'1', 0, '\n', 0, '0', 0, '0', 0, ':', 0, '0', 0, '0', 0, ':', 0, '0', 0, '1', 0, '\n', 0, 0x60, 0x4F, 0x7D, 0x59}
	dec, enc, err := media.NormalizeToUTF8(utf16le)
	if err != nil || enc != "UTF-16LE" || !strings.Contains(string(dec), "你好") {
		t.Fatalf("BOM-less UTF-16LE decode failed: enc=%s dec=%q err=%v", enc, string(dec), err)
	}

	// SameFilesystem on non-existent target subdirectory
	td := t.TempDir()
	f1 := filepath.Join(td, "a.mkv")
	_ = os.WriteFile(f1, []byte("x"), 0o644)
	if !media.SameFilesystem(f1, filepath.Join(td, "nonexistent", "nested", "b.mkv")) {
		t.Fatalf("SameFilesystem should resolve nearest existing ancestor")
	}

	// Real FFmpeg BurnSubtitleOnStill with Chinese text + single-quote filename + flat fontsdir
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		rawJPG := filepath.Join(td, "it's a raw frame.jpg")
		outJPG := filepath.Join(td, "it's a burned frame.jpg")
		genCmd := exec.Command("ffmpeg", "-y", "-v", "error", "-f", "lavfi", "-i", "color=c=black:s=640x360:d=1", "-frames:v", "1", rawJPG)
		if out, err := genCmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg generate dummy frame: %s (%v)", string(out), err)
		}
		if err := media.BurnSubtitleOnStill(context.Background(), rawJPG, outJPG, "你好世界 · 电影截图测试", "Hello Cinema World", td, "work_test"); err != nil {
			t.Fatalf("BurnSubtitleOnStill failed with CJK + single-quote path: %v", err)
		}
		if fi, err := os.Stat(outJPG); err != nil || fi.Size() == 0 {
			t.Fatalf("burned output image missing/empty: %v", err)
		}
	}
}

func TestP0_CompletionNoBounceAndWatchCountNoDouble(t *testing.T) {
	_, st, _, cfg := newTestServerWithRoots(t, nil)
	ctx := context.Background()

	// Creating watched movie should NOT double-count watch_count when adding initial log
	w1, err := st.CreateWork(ctx, store.CreateWorkInput{Kind: "movie", Title: "归档影片", Year: 2020, Status: "watched"})
	if err != nil {
		t.Fatal(err)
	}
	if w1.WatchCount != 1 {
		t.Fatalf("expected watchCount=1 on watched archive work, got %d", w1.WatchCount)
	}

	// Playback completion must NOT bounce back into continue watching on tail heartbeats
	w2, err := st.CreateWork(ctx, store.CreateWorkInput{Kind: "movie", Title: "完播测试片", Year: 2022, Status: "want"})
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.ToSlash(filepath.Join("movies", w2.ID, "abc_test.mkv"))
	abs := filepath.Join(cfg.MediaDir(), filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(abs), 0o755)
	_ = os.WriteFile(abs, []byte("movie2"), 0o644)
	sum := sha256.Sum256([]byte("movie2"))
	if _, err := st.BindMediaFile(ctx, w2.ID, "", rel, "test.mkv", hex.EncodeToString(sum[:]), 6, false); err != nil {
		t.Fatal(err)
	}

	res, err := st.SavePlaybackProgress(ctx, store.PlaybackProgressInput{
		WorkID:         w2.ID,
		PositionMs:     960_000,
		DurationMs:     1_000_000,
		PlayedDeltaSec: 120,
	})
	if err != nil || !res.Completed {
		t.Fatalf("expected completion: res=%+v err=%v", res, err)
	}

	// Simulate tail heartbeat at 99% right after completion
	res2, err := st.SavePlaybackProgress(ctx, store.PlaybackProgressInput{
		WorkID:         w2.ID,
		PositionMs:     990_000,
		DurationMs:     1_000_000,
		PlayedDeltaSec: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2.IsRewatching {
		t.Fatalf("P0-7 REGRESSION: tail heartbeat bounced completed work into isRewatching=true")
	}
	home, err := st.GetHome(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, cw := range home.ContinueQueue {
		if cw.ID == w2.ID {
			t.Fatalf("P0-7 REGRESSION: completed work reappeared in ContinueQueue")
		}
	}
}

func TestP1_UploadLifecyclePartialUniqueCollectionsFontsAndVTT(t *testing.T) {
	h, st, ingSvc, _ := newTestServerWithRoots(t, nil)
	ctx := context.Background()

	// 1. Aborted upload -> HEAD returns 410 Gone
	rec := doJSONReq(t, h, http.MethodPost, "/kino/api/uploads", "", map[string]any{
		"filename": "test.mkv", "expectedSize": 10, "purpose": "media_import",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create upload: %d %s", rec.Code, rec.Body.String())
	}
	var upResp struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &upResp)

	// Exceeding expectedSize on PATCH -> 400 and file truncated cleanly back to 0
	pReq := httptest.NewRequest(http.MethodPatch, "/kino/api/uploads/"+upResp.UploadID, bytes.NewReader([]byte("0123456789EXTRA")))
	pReq.Header.Set("Upload-Offset", "0")
	pRec := httptest.NewRecorder()
	h.ServeHTTP(pRec, pReq)
	if pRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on size exceeded, got %d %s", pRec.Code, pRec.Body.String())
	}

	// Abort and check HEAD -> 410
	delRec := doJSONReq(t, h, http.MethodDelete, "/kino/api/uploads/"+upResp.UploadID, "", nil)
	if delRec.Code != http.StatusOK {
		t.Fatalf("delete upload: %d", delRec.Code)
	}
	hReq := httptest.NewRequest(http.MethodHead, "/kino/api/uploads/"+upResp.UploadID, nil)
	hRec := httptest.NewRecorder()
	h.ServeHTTP(hRec, hReq)
	if hRec.Code != http.StatusGone {
		t.Fatalf("expected 410 Gone on aborted upload HEAD, got %d", hRec.Code)
	}

	// 2. Partial unique SHA-256 + LookupWork ignoring soft-deleted work
	wA, _ := st.CreateWork(ctx, store.CreateWorkInput{Kind: "movie", Title: "原片A", Year: 2021, ExternalIDs: store.ExternalIDsDTO{TMDB: "111"}})
	wB, _ := st.CreateWork(ctx, store.CreateWorkInput{Kind: "movie", Title: "原片B", Year: 2022})
	data := []byte("shared-video-bytes-for-trash-test")
	sum := sha256.Sum256(data)
	shaHex := hex.EncodeToString(sum[:])

	// Upload and bind to wA
	u1 := doJSONReq(t, h, http.MethodPost, "/kino/api/uploads", "", map[string]any{
		"filename": "a.mkv", "expectedSize": len(data), "expectedSha256": shaHex, "targetWorkId": wA.ID,
	})
	var u1r struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.Unmarshal(u1.Body.Bytes(), &u1r)
	pr1 := httptest.NewRequest(http.MethodPatch, "/kino/api/uploads/"+u1r.UploadID, bytes.NewReader(data))
	pr1.Header.Set("Upload-Offset", "0")
	pw1 := httptest.NewRecorder()
	h.ServeHTTP(pw1, pr1)
	if pw1.Code != http.StatusOK {
		t.Fatalf("patch upload 1: %d %s", pw1.Code, pw1.Body.String())
	}
	c1 := doJSONReq(t, h, http.MethodPost, "/kino/api/uploads/"+u1r.UploadID+"/complete", "", map[string]any{"sha256": shaHex})
	if c1.Code != http.StatusOK {
		t.Fatalf("complete upload 1: %d %s", c1.Code, c1.Body.String())
	}

	// Soft-delete wA (moves media to trash) -> LookupWork returns not found (not 404 error), and same SHA can bind to wB!
	if err := st.SoftDeleteWork(ctx, wA.ID); err != nil {
		t.Fatalf("SoftDeleteWork: %v", err)
	}
	lk := doJSONReq(t, h, http.MethodGet, "/kino/ingest/v1/lookup?tmdb_id=111", "test-secret-token", nil)
	if lk.Code != http.StatusOK || !strings.Contains(lk.Body.String(), `"found":false`) {
		t.Fatalf("LookupWork on soft-deleted work should return 200 found:false, got %d %s", lk.Code, lk.Body.String())
	}

	u2 := doJSONReq(t, h, http.MethodPost, "/kino/api/uploads", "", map[string]any{
		"filename": "b.mkv", "expectedSize": len(data), "expectedSha256": shaHex, "targetWorkId": wB.ID,
	})
	var u2r struct {
		UploadID string `json:"uploadId"`
	}
	_ = json.Unmarshal(u2.Body.Bytes(), &u2r)
	pr2 := httptest.NewRequest(http.MethodPatch, "/kino/api/uploads/"+u2r.UploadID, bytes.NewReader(data))
	pr2.Header.Set("Upload-Offset", "0")
	pw2 := httptest.NewRecorder()
	h.ServeHTTP(pw2, pr2)
	c2 := doJSONReq(t, h, http.MethodPost, "/kino/api/uploads/"+u2r.UploadID+"/complete", "", map[string]any{"sha256": shaHex})
	if c2.Code != http.StatusOK {
		t.Fatalf("re-importing trashed SHA256 into wB failed: %d %s", c2.Code, c2.Body.String())
	}

	// 3. ReorderCollectionItems syncs additions & removals + /ingest/v1/collections/{id}/items
	wC, _ := st.CreateWork(ctx, store.CreateWorkInput{Kind: "movie", Title: "合集片C", Year: 2023})
	colRec := doJSONReq(t, h, http.MethodPost, "/kino/ingest/v1/collections", "test-secret-token", map[string]any{
		"name": "测试合集", "kind": "ordered", "workIds": []string{wB.ID},
	})
	if colRec.Code != http.StatusCreated {
		t.Fatalf("create collection: %d %s", colRec.Code, colRec.Body.String())
	}
	var col store.CollectionDTO
	_ = json.Unmarshal(colRec.Body.Bytes(), &col)

	// Reorder adds wC and places it first
	roRec := doJSONReq(t, h, http.MethodPut, "/kino/ingest/v1/collections/"+col.ID+"/order", "test-secret-token", map[string]any{
		"workIds": []string{wC.ID, wB.ID},
	})
	if roRec.Code != http.StatusOK {
		t.Fatalf("reorder collection: %d %s", roRec.Code, roRec.Body.String())
	}
	_ = json.Unmarshal(roRec.Body.Bytes(), &col)
	if len(col.WorkIDs) != 2 || col.WorkIDs[0] != wC.ID || col.WorkIDs[1] != wB.ID {
		t.Fatalf("P0-11 REGRESSION: reorder did not sync membership/order: %+v", col.WorkIDs)
	}

	// Remove wB via DELETE /items/{workId}
	rmRec := doJSONReq(t, h, http.MethodDelete, "/kino/ingest/v1/collections/"+col.ID+"/items/"+wB.ID, "test-secret-token", nil)
	if rmRec.Code != http.StatusOK {
		t.Fatalf("remove collection item: %d %s", rmRec.Code, rmRec.Body.String())
	}
	_ = json.Unmarshal(rmRec.Body.Bytes(), &col)
	if len(col.WorkIDs) != 1 || col.WorkIDs[0] != wC.ID {
		t.Fatalf("remove item mismatch: %+v", col.WorkIDs)
	}

	// 4. VTT ?offsetSec shifting for HLS iOS <track>
	subDTO, err := ingSvc.AttachExternalSubtitleBytes(ctx, wB.ID, "", "", "test.zh.srt", []byte("1\n00:10:05,000 --> 00:10:08,000\n测试字幕\n"), "", "", nil)
	if err != nil {
		t.Fatalf("AttachExternalSubtitleBytes: %v", err)
	}
	vttReq := httptest.NewRequest(http.MethodGet, "/kino/api/media/any/subtitles/"+subDTO.ID+"?format=vtt&offsetSec=600", nil)
	vttRec := httptest.NewRecorder()
	h.ServeHTTP(vttRec, vttReq)
	if vttRec.Code != http.StatusOK || !strings.Contains(vttRec.Body.String(), "00:00:05.000 --> 00:00:08.000") {
		t.Fatalf("VTT offsetSec shift failed: %d %s", vttRec.Code, vttRec.Body.String())
	}

	// 5. Fallback CJK font endpoint returns 200 on nas (where fonts-noto-cjk is installed)
	if _, err := os.Stat("/usr/share/fonts/opentype/noto/NotoSansCJK-Regular.ttc"); err == nil {
		fReq := httptest.NewRequest(http.MethodGet, "/kino/api/fonts/fallback-cjk", nil)
		fRec := httptest.NewRecorder()
		h.ServeHTTP(fRec, fReq)
		if fRec.Code != http.StatusOK || fRec.Body.Len() < 10000 {
			t.Fatalf("fallback-cjk failed: %d len=%d", fRec.Code, fRec.Body.Len())
		}
	}

	// 6. forceOverwrite with partial externalIds preserves omitted externalIds
	pExt := doJSONReq(t, h, http.MethodPatch, "/kino/ingest/v1/works/"+wC.ID, "test-secret-token", map[string]any{
		"externalIds": map[string]string{"tmdb": "555", "imdb": "tt555"},
	})
	if pExt.Code != http.StatusOK {
		t.Fatalf("set ext ids: %d", pExt.Code)
	}
	pExt2 := doJSONReq(t, h, http.MethodPatch, "/kino/ingest/v1/works/"+wC.ID, "test-secret-token", map[string]any{
		"forceOverwrite": true,
		"externalIds":    map[string]string{"douban": "888"},
	})
	if pExt2.Code != http.StatusOK {
		t.Fatalf("partial force ext ids: %d %s", pExt2.Code, pExt2.Body.String())
	}
	var wCAfter store.WorkDTO
	_ = json.Unmarshal(pExt2.Body.Bytes(), &wCAfter)
	if wCAfter.ExternalIDs.TMDB != "555" || wCAfter.ExternalIDs.IMDb != "tt555" || wCAfter.ExternalIDs.Douban != "888" {
		t.Fatalf("partial forceOverwrite wiped omitted externalIds: %+v", wCAfter.ExternalIDs)
	}
}
