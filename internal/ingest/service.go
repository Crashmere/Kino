package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

type Service struct {
	cfg   config.Config
	store *store.Store
}

func NewService(cfg config.Config, st *store.Store) *Service {
	return &Service{cfg: cfg, store: st}
}

type LocalEntry struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	IsDir     bool   `json:"isDir"`
	SizeBytes int64  `json:"sizeBytes"`
	Kind      string `json:"kind"` // dir | video | subtitle | font | other
}

type LocalScanItem struct {
	ID                string   `json:"id"`
	Path              string   `json:"path"`
	Label             string   `json:"label"`
	Kind              string   `json:"kind"` // movie | series-dir
	FileCount         int      `json:"fileCount"`
	SizeBytes         int64    `json:"sizeBytes"`
	SizeGB            float64  `json:"sizeGB"`
	SameFS            bool     `json:"sameFs"`
	SubtitlesDetected []string `json:"subtitlesDetected"`
	FontsDetected     bool     `json:"fontsDetected"`
	MatchHint         string   `json:"matchHint"`
	TargetWorkID      string   `json:"targetWorkId,omitempty"`
	DetectedTitle     string   `json:"detectedTitle"`
	DetectedYear      int      `json:"detectedYear"`
}

func (s *Service) BrowseLocalPath(rawPath string) (string, []LocalEntry, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		if len(s.cfg.BrowseRoots) > 0 {
			p = s.cfg.BrowseRoots[0]
		} else {
			p = "/mnt"
		}
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", nil, store.ErrBadRequest("INVALID_PATH", "本地/外接盘导入必须使用绝对路径")
	}
	entries, err := os.ReadDir(clean)
	if err != nil {
		return clean, nil, store.ErrNotFound("无法访问目录 " + clean + "：" + err.Error())
	}
	out := make([]LocalEntry, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(clean, name)
		info, err := e.Info()
		if err != nil {
			continue
		}
		kind := "other"
		if e.IsDir() {
			kind = "dir"
		} else if media.IsVideoFile(name) {
			kind = "video"
		} else if media.IsSubtitleFile(name) {
			kind = "subtitle"
		} else if media.IsFontFile(name) {
			kind = "font"
		}
		out = append(out, LocalEntry{
			Name:      name,
			Path:      full,
			IsDir:     e.IsDir(),
			SizeBytes: info.Size(),
			Kind:      kind,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return clean, out, nil
}

// ScanLocalPath inspects a mounted directory or file and returns structured direct-import candidates
// (single movie files or multi-episode series directories with co-located subtitles and font packages).
func (s *Service) ScanLocalPath(ctx context.Context, rawPath string) ([]LocalScanItem, error) {
	clean := filepath.Clean(strings.TrimSpace(rawPath))
	if !filepath.IsAbs(clean) {
		return nil, store.ErrBadRequest("INVALID_PATH", "必须提供绝对路径")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return nil, store.ErrNotFound("路径不存在或不可读：" + clean)
	}

	works, _ := s.store.ListWorks(ctx, store.WorkFilter{Sort: "recent"})
	items := []LocalScanItem{}

	if !info.IsDir() {
		if !media.IsVideoFile(clean) {
			return nil, store.ErrBadRequest("NOT_VIDEO", "所选文件不是受支持的视频格式")
		}
		it := s.buildMovieScanItem(clean, info.Size(), filepath.Dir(clean), works)
		return []LocalScanItem{it}, nil
	}

	entries, err := os.ReadDir(clean)
	if err != nil {
		return nil, err
	}

	// Collect direct video files in this directory
	var directVideos []os.DirEntry
	var directSubs []string
	directFonts := false
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if e.IsDir() {
			low := strings.ToLower(name)
			if low == "fonts" || low == "font" || strings.Contains(low, "字体") {
				directFonts = true
			}
			continue
		}
		if media.IsVideoFile(name) {
			directVideos = append(directVideos, e)
		} else if media.IsSubtitleFile(name) {
			directSubs = append(directSubs, name)
		} else if media.IsFontFile(name) {
			directFonts = true
		}
	}

	// If this directory itself holds multiple episodic videos, treat it as a single series-dir item
	epMatches := 0
	for _, v := range directVideos {
		if _, _, ok := media.ParseEpisodeNumber(v.Name()); ok {
			epMatches++
		}
	}
	if len(directVideos) >= 2 && epMatches >= 2 {
		items = append(items, s.buildSeriesScanItem(clean, directVideos, directSubs, directFonts, works))
		return items, nil
	}

	// Otherwise list each direct video file AND inspect immediate subdirectories
	for _, v := range directVideos {
		fi, err := v.Info()
		if err != nil {
			continue
		}
		items = append(items, s.buildMovieScanItem(filepath.Join(clean, v.Name()), fi.Size(), clean, works))
	}

	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		subDir := filepath.Join(clean, e.Name())
		subEntries, err := os.ReadDir(subDir)
		if err != nil {
			continue
		}
		var subVids []os.DirEntry
		var subSubs []string
		subFonts := false
		for _, se := range subEntries {
			sn := se.Name()
			if strings.HasPrefix(sn, ".") {
				continue
			}
			if se.IsDir() {
				low := strings.ToLower(sn)
				if low == "fonts" || low == "font" || strings.Contains(low, "字体") {
					subFonts = true
				}
				continue
			}
			if media.IsVideoFile(sn) {
				subVids = append(subVids, se)
			} else if media.IsSubtitleFile(sn) {
				subSubs = append(subSubs, sn)
			} else if media.IsFontFile(sn) {
				subFonts = true
			}
		}
		if len(subVids) == 1 {
			fi, err := subVids[0].Info()
			if err == nil {
				it := s.buildMovieScanItem(filepath.Join(subDir, subVids[0].Name()), fi.Size(), subDir, works)
				it.SubtitlesDetected = subSubs
				it.FontsDetected = subFonts
				items = append(items, it)
			}
		} else if len(subVids) >= 2 {
			items = append(items, s.buildSeriesScanItem(subDir, subVids, subSubs, subFonts, works))
		}
	}
	return items, nil
}

var reYear = regexp.MustCompile(`\b((?:19|20)\d{2})\b`)

func guessTitleYear(name string) (string, int) {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	year := 0
	if m := reYear.FindStringSubmatch(base); len(m) == 2 {
		year, _ = strconv.Atoi(m[1])
		idx := strings.Index(base, m[1])
		if idx > 0 {
			base = base[:idx]
		}
	}
	base = strings.NewReplacer(".", " ", "_", " ", "[", " ", "]", " ", "(", " ", ")", " ").Replace(base)
	base = strings.Join(strings.Fields(base), " ")
	return strings.TrimSpace(base), year
}

func matchExistingWork(title string, year int, kind string, works []store.WorkDTO) (*store.WorkDTO, string) {
	tLow := strings.ToLower(strings.TrimSpace(title))
	if tLow == "" {
		return nil, "将新建档案并直接导入"
	}
	for i := range works {
		w := &works[i]
		if kind != "" && w.Kind != kind {
			continue
		}
		hit := strings.Contains(strings.ToLower(w.Title), tLow) ||
			strings.Contains(tLow, strings.ToLower(w.Title)) ||
			(w.OriginalTitle != "" && (strings.Contains(strings.ToLower(w.OriginalTitle), tLow) || strings.Contains(tLow, strings.ToLower(w.OriginalTitle))))
		if !hit {
			continue
		}
		if year > 0 && w.Year > 0 && w.Year != year {
			continue
		}
		if !w.HasMedia {
			return w, fmt.Sprintf("命中「仅档案」条目《%s》，导入后自动补绑视频原件", w.Title)
		}
		return w, fmt.Sprintf("命中已有条目《%s》（如继续将执行显式替换或按集补全）", w.Title)
	}
	return nil, "将新建档案并直接导入"
}

func (s *Service) buildMovieScanItem(filePath string, sizeBytes int64, dir string, works []store.WorkDTO) LocalScanItem {
	title, year := guessTitleYear(filePath)
	matched, hint := matchExistingWork(title, year, "movie", works)
	var subs []string
	fonts := false
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				low := strings.ToLower(e.Name())
				if low == "fonts" || low == "font" || strings.Contains(low, "字体") {
					fonts = true
				}
				continue
			}
			if media.IsSubtitleFile(e.Name()) {
				subs = append(subs, e.Name())
			} else if media.IsFontFile(e.Name()) {
				fonts = true
			}
		}
	}
	it := LocalScanItem{
		ID:                "lm_" + shortHash(filePath),
		Path:              filePath,
		Label:             filepath.Base(filePath),
		Kind:              "movie",
		FileCount:         1,
		SizeBytes:         sizeBytes,
		SizeGB:            store.FormatGB(sizeBytes),
		SameFS:            media.SameFilesystem(filePath, s.cfg.MediaDir()),
		SubtitlesDetected: subs,
		FontsDetected:     fonts,
		MatchHint:         hint,
		DetectedTitle:     title,
		DetectedYear:      year,
	}
	if matched != nil {
		it.TargetWorkID = matched.ID
	}
	return it
}

func (s *Service) buildSeriesScanItem(dirPath string, vids []os.DirEntry, subs []string, fonts bool, works []store.WorkDTO) LocalScanItem {
	var total int64
	for _, v := range vids {
		if fi, err := v.Info(); err == nil {
			total += fi.Size()
		}
	}
	title, year := guessTitleYear(filepath.Base(dirPath))
	matched, hint := matchExistingWork(title, year, "series", works)
	it := LocalScanItem{
		ID:                "lm_" + shortHash(dirPath),
		Path:              dirPath,
		Label:             fmt.Sprintf("%s（%d 集）", filepath.Base(dirPath), len(vids)),
		Kind:              "series-dir",
		FileCount:         len(vids),
		SizeBytes:         total,
		SizeGB:            store.FormatGB(total),
		SameFS:            media.SameFilesystem(dirPath, s.cfg.MediaDir()),
		SubtitlesDetected: subs,
		FontsDetected:     fonts,
		MatchHint:         hint,
		DetectedTitle:     title,
		DetectedYear:      year,
	}
	if matched != nil {
		it.TargetWorkID = matched.ID
	}
	return it
}

func shortHash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:6])
}

type LocalImportPayload struct {
	Path         string `json:"path"`
	TargetWorkID string `json:"targetWorkId,omitempty"`
	EpisodeID    string `json:"episodeId,omitempty"`
	Title        string `json:"title,omitempty"`
	Year         int    `json:"year,omitempty"`
	Kind         string `json:"kind,omitempty"` // movie | series
	SeasonNumber int    `json:"seasonNumber,omitempty"`
	TransferMode string `json:"transferMode,omitempty"` // copy (default) | move | hardlink
	Replace      bool   `json:"replace,omitempty"`
}

// RunLocalImportJob executes a direct local/USB import (single movie or full series directory)
// with SHA-256 verification, co-located subtitle UTF-8 normalization, episode pairing, and font archival.
func (s *Service) RunLocalImportJob(ctx context.Context, jobID string, p LocalImportPayload) (map[string]any, error) {
	clean := filepath.Clean(strings.TrimSpace(p.Path))
	info, err := os.Stat(clean)
	if err != nil {
		return nil, fmt.Errorf("source path unreachable: %w", err)
	}
	mode := strings.TrimSpace(p.TransferMode)
	if mode == "" {
		mode = "copy"
	}

	if !info.IsDir() {
		workID := p.TargetWorkID
		if workID == "" {
			title, year := p.Title, p.Year
			if title == "" {
				title, year = guessTitleYear(clean)
			}
			w, err := s.store.CreateWork(ctx, store.CreateWorkInput{
				Kind:  "movie",
				Title: title,
				Year:  year,
			})
			if err != nil {
				return nil, err
			}
			workID = w.ID
		}

		mediaID, err := s.importSingleVideoFile(ctx, jobID, clean, workID, p.EpisodeID, mode, p.Replace)
		if err != nil {
			return nil, err
		}
		// Import co-located subtitles & fonts from same directory
		s.importColocatedAssets(ctx, filepath.Dir(clean), filepath.Base(clean), workID, p.EpisodeID, mediaID)
		_, _ = s.store.EnqueueJob(ctx, "preprocess", "media", mediaID, fmt.Sprintf(`{"mediaFileId":%q}`, mediaID))
		return map[string]any{"workId": workID, "mediaFileIds": []string{mediaID}}, nil
	}

	// Series directory batch import
	entries, err := os.ReadDir(clean)
	if err != nil {
		return nil, err
	}
	var vids []string
	var subs []string
	var fontFiles []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(clean, name)
		if e.IsDir() {
			low := strings.ToLower(name)
			if low == "fonts" || low == "font" || strings.Contains(low, "字体") {
				if fEntries, err := os.ReadDir(full); err == nil {
					for _, fe := range fEntries {
						if !fe.IsDir() && media.IsFontFile(fe.Name()) {
							fontFiles = append(fontFiles, filepath.Join(full, fe.Name()))
						}
					}
				}
			}
			continue
		}
		if media.IsVideoFile(name) {
			vids = append(vids, full)
		} else if media.IsSubtitleFile(name) {
			subs = append(subs, full)
		} else if media.IsFontFile(name) {
			fontFiles = append(fontFiles, full)
		}
	}
	if len(vids) == 0 {
		return nil, store.ErrBadRequest("NO_VIDEOS", "目录中未检测到视频文件")
	}
	sort.Strings(vids)

	workID := p.TargetWorkID
	if workID == "" {
		title, year := p.Title, p.Year
		if title == "" {
			title, year = guessTitleYear(filepath.Base(clean))
		}
		w, err := s.store.CreateWork(ctx, store.CreateWorkInput{
			Kind:  "series",
			Title: title,
			Year:  year,
		})
		if err != nil {
			return nil, err
		}
		workID = w.ID
	}

	// Group videos by season/episode
	type epFile struct {
		season int
		ep     int
		path   string
	}
	var grouped []epFile
	seasonsMap := map[int][]store.EpisodeInput{}
	for idx, vp := range vids {
		sea, ep, ok := media.ParseEpisodeNumber(vp)
		if !ok {
			sea = p.SeasonNumber
			if sea == 0 {
				sea = 1
			}
			ep = idx + 1
		}
		if p.SeasonNumber > 0 && sea == 1 && !strings.Contains(strings.ToLower(filepath.Base(vp)), "s01") {
			sea = p.SeasonNumber
		}
		grouped = append(grouped, epFile{season: sea, ep: ep, path: vp})
		seasonsMap[sea] = append(seasonsMap[sea], store.EpisodeInput{
			EpisodeNumber: ep,
			Title:         fmt.Sprintf("第 %d 集", ep),
		})
	}

	// Ensure all seasons and episodes exist
	epIDLookup := map[string]string{} // "S:E" -> episodeID
	for seaNum, eps := range seasonsMap {
		_, epMap, err := s.store.UpsertSeasonBatch(ctx, workID, store.SeasonInput{
			SeasonNumber: seaNum,
			Episodes:     eps,
		})
		if err != nil {
			return nil, err
		}
		for epNum, eid := range epMap {
			epIDLookup[fmt.Sprintf("%d:%d", seaNum, epNum)] = eid
		}
	}

	// Import fonts for the work
	for _, fp := range fontFiles {
		if raw, err := os.ReadFile(fp); err == nil {
			_, _ = s.AttachFontBytes(ctx, "work", workID, "", filepath.Base(fp), raw)
		}
	}

	// Import each episode video
	var mediaIDs []string
	for i, ef := range grouped {
		eid := epIDLookup[fmt.Sprintf("%d:%d", ef.season, ef.ep)]
		if jobID != "" {
			pct := int(float64(i) / float64(len(grouped)) * 90)
			s.store.UpdateJobProgress(ctx, jobID, pct, fmt.Sprintf("正在导入 S%02dE%02d (%d/%d)", ef.season, ef.ep, i+1, len(grouped)))
		}
		mid, err := s.importSingleVideoFile(ctx, "", ef.path, workID, eid, mode, p.Replace)
		if err != nil {
			// Skip duplicate files cleanly during folder re-import
			if ae, ok := err.(*store.AppError); ok && ae.Code == "DUPLICATE_SHA256" {
				continue
			}
			return nil, err
		}
		mediaIDs = append(mediaIDs, mid)
		_, _ = s.store.EnqueueJob(ctx, "preprocess", "media", mid, fmt.Sprintf(`{"mediaFileId":%q}`, mid))
	}

	// Auto-pair co-located subtitles by episode number
	for _, sp := range subs {
		sea, ep, ok := media.ParseEpisodeNumber(sp)
		if !ok {
			continue
		}
		eid := epIDLookup[fmt.Sprintf("%d:%d", sea, ep)]
		if eid == "" {
			eid = epIDLookup[fmt.Sprintf("1:%d", ep)]
		}
		if eid == "" {
			continue
		}
		var mid string
		if mRec, err := s.store.GetActiveMediaForTarget(ctx, workID, eid); err == nil {
			mid = mRec.ID
		}
		if raw, err := os.ReadFile(sp); err == nil {
			_, _ = s.AttachExternalSubtitleBytes(ctx, workID, eid, mid, filepath.Base(sp), raw, "", "", nil)
		}
	}

	return map[string]any{"workId": workID, "mediaFileIds": mediaIDs, "importedCount": len(mediaIDs)}, nil
}

func (s *Service) importSingleVideoFile(ctx context.Context, jobID, srcPath, workID, episodeID, mode string, replace bool) (string, error) {
	safeName := media.SanitizeFilename(filepath.Base(srcPath))
	tmpName := store.NewID("tmp_", 6) + "_" + safeName
	var subDir string
	if episodeID != "" {
		subDir = filepath.Join("series", workID)
	} else {
		subDir = filepath.Join("movies", workID)
	}
	tmpDst := filepath.Join(s.cfg.MediaDir(), subDir, tmpName)

	shaHex, sizeBytes, _, err := media.TransferFile(ctx, srcPath, tmpDst, mode, func(copied, total int64) {
		if jobID != "" && total > 0 {
			pct := int(copied * 95 / total)
			s.store.UpdateJobProgress(ctx, jobID, pct, fmt.Sprintf("只读流式拷入并计算 SHA-256 (%d%%)", pct))
		}
	})
	if err != nil {
		_ = os.Remove(tmpDst)
		return "", err
	}

	// Final deterministic path with sha12 prefix
	finalName := shaHex[:12] + "_" + safeName
	if episodeID != "" {
		finalName = episodeID + "_" + finalName
	}
	relPath := filepath.ToSlash(filepath.Join(subDir, finalName))
	finalDst := filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(relPath))
	if err := os.Rename(tmpDst, finalDst); err != nil {
		_ = os.Remove(tmpDst)
		return "", err
	}

	mediaID, err := s.store.BindMediaFile(ctx, workID, episodeID, relPath, filepath.Base(srcPath), shaHex, sizeBytes, replace)
	if err != nil {
		_ = os.Remove(finalDst)
		return "", err
	}
	return mediaID, nil
}

func (s *Service) importColocatedAssets(ctx context.Context, dir, videoBase, workID, episodeID, mediaID string) {
	stem := strings.ToLower(strings.TrimSuffix(videoBase, filepath.Ext(videoBase)))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		full := filepath.Join(dir, name)
		if e.IsDir() {
			low := strings.ToLower(name)
			if low == "fonts" || low == "font" || strings.Contains(low, "字体") {
				if fEntries, err := os.ReadDir(full); err == nil {
					for _, fe := range fEntries {
						if !fe.IsDir() && media.IsFontFile(fe.Name()) {
							if raw, err := os.ReadFile(filepath.Join(full, fe.Name())); err == nil {
								_, _ = s.AttachFontBytes(ctx, "work", workID, "", fe.Name(), raw)
							}
						}
					}
				}
			}
			continue
		}
		if media.IsSubtitleFile(name) {
			if strings.HasPrefix(strings.ToLower(name), stem) || len(entries) <= 8 {
				if raw, err := os.ReadFile(full); err == nil {
					_, _ = s.AttachExternalSubtitleBytes(ctx, workID, episodeID, mediaID, name, raw, "", "", nil)
				}
			}
		} else if media.IsFontFile(name) {
			if raw, err := os.ReadFile(full); err == nil {
				_, _ = s.AttachFontBytes(ctx, "work", workID, "", name, raw)
			}
		}
	}
}

type CompleteUploadInput struct {
	SHA256       string                 `json:"sha256"`
	Mode         string                 `json:"mode"` // bind | replace | create
	WorkID       string                 `json:"workId,omitempty"`
	EpisodeID    string                 `json:"episodeId,omitempty"`
	WorkPayload  *store.CreateWorkInput `json:"workPayload,omitempty"`
}

// CompleteChunkedUpload verifies final size and SHA-256 on an upload session, atomically publishes into data/media/,
// binds the MediaFile, and queues async preprocess.
func (s *Service) CompleteChunkedUpload(ctx context.Context, uploadID string, in CompleteUploadInput) (map[string]any, error) {
	sess, err := s.store.GetUploadSession(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	if sess.Status != "uploading" {
		return nil, store.ErrConflict("UPLOAD_NOT_OPEN", "上传会话已结束或被取消")
	}
	tempAbs := filepath.Join(s.cfg.UploadsDir(), sess.TempPath)
	fi, err := os.Stat(tempAbs)
	if err != nil {
		return nil, store.ErrNotFound("临时分片文件缺失")
	}
	if sess.ExpectedSize > 0 && fi.Size() != sess.ExpectedSize {
		return nil, store.ErrBadRequest("SIZE_MISMATCH", fmt.Sprintf("文件大小不完整：已收 %d / 期望 %d", fi.Size(), sess.ExpectedSize))
	}

	_ = s.store.UpdateUploadOffset(ctx, uploadID, fi.Size(), "verifying")
	actualSHA, actualSize, err := media.HashFile(ctx, tempAbs)
	if err != nil {
		return nil, err
	}
	wantSHA := strings.ToLower(strings.TrimSpace(in.SHA256))
	if wantSHA == "" {
		wantSHA = sess.ExpectedSHA256
	}
	if wantSHA != "" && actualSHA != wantSHA {
		_ = s.store.UpdateUploadOffset(ctx, uploadID, fi.Size(), "uploading")
		return nil, store.ErrBadRequest("SHA256_MISMATCH", "SHA-256 校验不匹配，请核对文件完整性")
	}
	if _, title, st, dup := s.store.CheckDuplicateSHA256(ctx, actualSHA); dup {
		_ = s.store.AbortUploadSession(ctx, uploadID)
		return nil, store.ErrConflict("DUPLICATE_SHA256", fmt.Sprintf("相同 SHA-256 的原件已存在于《%s》（%s）", title, st))
	}

	// Merge session meta fallback
	var meta struct {
		WorkID    string `json:"targetWorkId"`
		EpisodeID string `json:"targetEpisodeId"`
	}
	_ = json.Unmarshal([]byte(sess.MetaJSON), &meta)
	workID := in.WorkID
	if workID == "" {
		workID = meta.WorkID
	}
	epID := in.EpisodeID
	if epID == "" {
		epID = meta.EpisodeID
	}

	if workID == "" {
		var wp store.CreateWorkInput
		if in.WorkPayload != nil {
			wp = *in.WorkPayload
		} else {
			t, y := guessTitleYear(sess.Filename)
			wp = store.CreateWorkInput{Kind: "movie", Title: t, Year: y}
		}
		w, err := s.store.CreateWork(ctx, wp)
		if err != nil {
			return nil, err
		}
		workID = w.ID
	}

	safeName := media.SanitizeFilename(sess.Filename)
	subDir := filepath.Join("movies", workID)
	finalName := actualSHA[:12] + "_" + safeName
	if epID != "" {
		subDir = filepath.Join("series", workID)
		finalName = epID + "_" + finalName
	}
	relPath := filepath.ToSlash(filepath.Join(subDir, finalName))
	finalAbs := filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(finalAbs), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(tempAbs, finalAbs); err != nil {
		// Cross-device fallback
		if _, _, copyErr := media.CopyAndHash(ctx, tempAbs, finalAbs, nil); copyErr != nil {
			return nil, copyErr
		}
		_ = os.Remove(tempAbs)
	}

	replace := in.Mode == "replace" || sess.Purpose == "media_replace"
	mediaID, err := s.store.BindMediaFile(ctx, workID, epID, relPath, sess.Filename, actualSHA, actualSize, replace)
	if err != nil {
		_ = os.Remove(finalAbs)
		return nil, err
	}
	_ = s.store.UpdateUploadOffset(ctx, uploadID, actualSize, "completed")
	job, _ := s.store.EnqueueJob(ctx, "preprocess", "media", mediaID, fmt.Sprintf(`{"mediaFileId":%q}`, mediaID))
	jobID := ""
	if job != nil {
		jobID = job.ID
	}
	return map[string]any{
		"workId":      workID,
		"episodeId":   epID,
		"mediaFileId": mediaID,
		"sha256":      actualSHA,
		"jobId":       jobID,
	}, nil
}

func (s *Service) AttachExternalSubtitleBytes(ctx context.Context, workID, episodeID, mediaFileID, filename string, raw []byte, label, lang string, forcedOverride *bool) (*store.SubtitleDTO, error) {
	norm, enc, err := media.NormalizeToUTF8(raw)
	if err != nil {
		return nil, err
	}
	format := media.DetectSubtitleFormat(filename)
	autoLang, autoLabel, autoForced := media.DetectSubtitleLang(filename)
	if strings.TrimSpace(lang) == "" {
		lang = autoLang
	}
	if strings.TrimSpace(label) == "" {
		label = autoLabel
	}
	forced := autoForced
	if forcedOverride != nil {
		forced = *forcedOverride
	}

	ext := strings.ToLower(filepath.Ext(filename))
	if ext == "" {
		ext = "." + strings.ToLower(format)
	}
	relPath := filepath.ToSlash(filepath.Join(workID, store.NewID("sub_", 6)+ext))
	abs := filepath.Join(s.cfg.SubtitlesDir(), filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(abs, norm, 0o644); err != nil {
		return nil, err
	}

	if mediaFileID == "" {
		if mr, err := s.store.GetActiveMediaForTarget(ctx, workID, episodeID); err == nil {
			mediaFileID = mr.ID
		}
	}
	subID, err := s.store.InsertSubtitle(ctx, store.SubtitleRecord{
		WorkID:       workID,
		EpisodeID:    episodeID,
		MediaFileID:  mediaFileID,
		Source:       "external",
		Format:       format,
		Language:     lang,
		DisplayLabel: label,
		RelPath:      relPath,
		OrigEncoding: enc,
		IsForced:     forced,
	})
	if err != nil {
		_ = os.Remove(abs)
		return nil, err
	}
	return &store.SubtitleDTO{
		ID:       subID,
		Label:    label,
		Lang:     lang,
		Format:   format,
		External: true,
		Forced:   forced,
		OrigEnc:  enc,
	}, nil
}

func (s *Service) AttachFontBytes(ctx context.Context, scope, workID, mediaFileID, filename string, raw []byte) (*store.FontDTO, error) {
	if scope != "global" && scope != "work" && scope != "embedded" {
		scope = "global"
	}
	safe := media.SanitizeFilename(filename)
	sum := sha256.Sum256(raw)
	hashHex := hex.EncodeToString(sum[:])

	var relPath string
	if scope == "global" {
		relPath = filepath.ToSlash(filepath.Join("global", hashHex[:10]+"_"+safe))
	} else {
		relPath = filepath.ToSlash(filepath.Join("works", workID, hashHex[:10]+"_"+safe))
	}
	abs := filepath.Join(s.cfg.FontsDir(), filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(abs, raw, 0o644); err != nil {
		return nil, err
	}
	family := strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename))
	return s.store.AddFont(ctx, scope, workID, mediaFileID, family, filepath.Base(filename), relPath, hashHex, int64(len(raw)))
}

func (s *Service) AttachArtworkBytes(ctx context.Context, workID, episodeID, kind, filename string, raw []byte) (string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	if ext != ".jpg" && ext != ".jpeg" && ext != ".png" && ext != ".webp" {
		ext = ".jpg"
	}
	name := store.NewID("art_", 6) + ext
	relPath := filepath.ToSlash(filepath.Join(workID, name))
	abs := filepath.Join(s.cfg.ArtworkDir(), filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(abs, raw, 0o644); err != nil {
		return "", err
	}
	if episodeID != "" {
		return relPath, s.store.UpdateEpisodeStill(ctx, episodeID, relPath)
	}
	return relPath, s.store.UpdateWorkArtwork(ctx, workID, kind, relPath)
}
