package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

type uploadLockEntry struct {
	mu   sync.Mutex
	refs int
}

type Service struct {
	cfg     config.Config
	store   *store.Store
	upMu    sync.Mutex
	upLocks map[string]*uploadLockEntry
}

func NewService(cfg config.Config, st *store.Store) *Service {
	return &Service{
		cfg:     cfg,
		store:   st,
		upLocks: map[string]*uploadLockEntry{},
	}
}

// LockUpload serializes PATCH / Complete operations per upload session ID so concurrent retries
// cannot interleave O_APPEND writes or race completion.
func (s *Service) LockUpload(id string) func() {
	s.upMu.Lock()
	e := s.upLocks[id]
	if e == nil {
		e = &uploadLockEntry{}
		s.upLocks[id] = e
	}
	e.refs++
	s.upMu.Unlock()

	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		s.upMu.Lock()
		e.refs--
		if e.refs <= 0 {
			delete(s.upLocks, id)
		}
		s.upMu.Unlock()
	}
}

func resolvePathWithSymlinks(p string) string {
	clean := filepath.Clean(p)
	if real, err := filepath.EvalSymlinks(clean); err == nil {
		return real
	}
	// Resolve nearest existing ancestor and re-attach remaining components
	cur := clean
	var tail []string
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{real}, tail...)
			return filepath.Join(parts...)
		}
	}
}

func pathWithinRoot(realTarget, root string) bool {
	realRoot := resolvePathWithSymlinks(root)
	rel, err := filepath.Rel(realRoot, realTarget)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (s *Service) validateLocalPath(rawPath string) (string, error) {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return "", store.ErrBadRequest("INVALID_PATH", "本地/外接盘导入必须提供绝对路径")
	}
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) {
		return "", store.ErrBadRequest("INVALID_PATH", "本地/外接盘导入必须使用绝对路径")
	}
	if len(s.cfg.BrowseRoots) > 0 {
		realTarget := resolvePathWithSymlinks(clean)
		allowed := false
		for _, root := range s.cfg.BrowseRoots {
			if strings.TrimSpace(root) == "" {
				continue
			}
			if pathWithinRoot(realTarget, root) {
				allowed = true
				break
			}
		}
		if !allowed {
			return "", store.ErrForbidden("PATH_OUTSIDE_ROOTS", fmt.Sprintf("路径 %s 不在允许的本地导入根目录 (%s) 内", clean, strings.Join(s.cfg.BrowseRoots, ", ")))
		}
	}
	return clean, nil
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
	clean, err := s.validateLocalPath(p)
	if err != nil {
		return "", nil, err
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
	clean, err := s.validateLocalPath(rawPath)
	if err != nil {
		return nil, err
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

	var directVideos []os.DirEntry
	directSubs := []string{}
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
		subSubs := []string{}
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
	subs := []string{}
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
	if subs == nil {
		subs = []string{}
	}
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
	SeasonNumber *int   `json:"seasonNumber,omitempty"`
	TransferMode string `json:"transferMode,omitempty"` // copy (default) | move | hardlink
	Replace      bool   `json:"replace,omitempty"`
}

// RunLocalImportJob executes a direct local/USB import (single movie or full series directory)
// with SHA-256 verification, co-located subtitle UTF-8 normalization, episode pairing, and font archival.
func (s *Service) RunLocalImportJob(ctx context.Context, jobID string, p LocalImportPayload) (map[string]any, error) {
	clean, err := s.validateLocalPath(p.Path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(clean)
	if err != nil {
		return nil, fmt.Errorf("source path unreachable: %w", err)
	}
	mode := strings.TrimSpace(p.TransferMode)
	if mode == "" {
		mode = "copy"
	}
	if mode != "copy" && mode != "move" && mode != "hardlink" {
		return nil, store.ErrBadRequest("INVALID_TRANSFER_MODE", "transferMode 仅支持 copy / move / hardlink")
	}
	if p.TargetWorkID != "" && !config.IsSafeID(p.TargetWorkID) {
		return nil, store.ErrBadRequest("INVALID_WORK_ID", "无效的 targetWorkId")
	}
	if p.EpisodeID != "" && !config.IsSafeID(p.EpisodeID) {
		return nil, store.ErrBadRequest("INVALID_EPISODE_ID", "无效的 episodeId")
	}

	if !info.IsDir() {
		if !media.IsVideoFile(clean) {
			return nil, store.ErrBadRequest("NOT_VIDEO", "所选文件不是受支持的视频格式")
		}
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
		s.importColocatedAssets(ctx, filepath.Dir(clean), filepath.Base(clean), workID, p.EpisodeID, mediaID)
		_, _ = s.store.EnqueueJob(ctx, "preprocess", "media", mediaID, fmt.Sprintf(`{"mediaFileId":%q}`, mediaID))
		return map[string]any{"workId": workID, "mediaFileIds": []string{mediaID}}, nil
	}

	// Directory import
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

	// Check if this is a single-movie folder (1 video targeting a movie work, or kind=movie, or no episode tag)
	targetKind := strings.TrimSpace(p.Kind)
	if p.TargetWorkID != "" {
		var dbKind string
		if err := s.store.DB().QueryRowContext(ctx, `SELECT kind FROM works WHERE id=? AND deleted_at IS NULL`, p.TargetWorkID).Scan(&dbKind); err == nil {
			targetKind = dbKind
		}
	}
	if len(vids) == 1 && p.EpisodeID == "" && (targetKind == "movie" || (targetKind == "" && p.SeasonNumber == nil && func() bool { _, _, ok := media.ParseEpisodeNumber(vids[0]); return !ok }())) {
		workID := p.TargetWorkID
		if workID == "" {
			title, year := p.Title, p.Year
			if title == "" {
				title, year = guessTitleYear(filepath.Base(clean))
			}
			if title == "" {
				title, year = guessTitleYear(vids[0])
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
		mediaID, err := s.importSingleVideoFile(ctx, jobID, vids[0], workID, "", mode, p.Replace)
		if err != nil {
			return nil, err
		}
		for _, fp := range fontFiles {
			if raw, err := os.ReadFile(fp); err == nil {
				_, _ = s.AttachFontBytes(ctx, "work", workID, "", filepath.Base(fp), raw)
			}
		}
		for _, sp := range subs {
			if raw, err := os.ReadFile(sp); err == nil {
				s.attachExternalSubDedup(ctx, workID, "", mediaID, filepath.Base(sp), raw)
			}
		}
		_, _ = s.store.EnqueueJob(ctx, "preprocess", "media", mediaID, fmt.Sprintf(`{"mediaFileId":%q}`, mediaID))
		return map[string]any{"workId": workID, "mediaFileIds": []string{mediaID}}, nil
	}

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
		sea, ep, explicitSeason, ok := media.ParseEpisodeNumberWithExplicitSeason(vp)
		if !ok {
			if p.SeasonNumber != nil {
				sea = *p.SeasonNumber
			} else {
				sea = 1
			}
			ep = idx + 1
		} else if !explicitSeason && p.SeasonNumber != nil {
			sea = *p.SeasonNumber
		}
		grouped = append(grouped, epFile{season: sea, ep: ep, path: vp})
		seasonsMap[sea] = append(seasonsMap[sea], store.EpisodeInput{
			EpisodeNumber: ep,
		})
	}

	// Ensure all seasons and episodes exist without overwriting curated titles
	epIDLookup := map[string]string{} // "S:E" -> episodeID
	for seaNum, eps := range seasonsMap {
		_, epMap, err := s.store.UpsertSeasonBatch(ctx, workID, store.SeasonInput{
			SeasonNumber:  seaNum,
			Episodes:      eps,
			FillEmptyOnly: true,
		})
		if err != nil {
			return nil, err
		}
		for epNum, eid := range epMap {
			epIDLookup[fmt.Sprintf("%d:%d", seaNum, epNum)] = eid
		}
	}

	// Import fonts for the work (deduplicated by sha256)
	for _, fp := range fontFiles {
		if raw, err := os.ReadFile(fp); err == nil {
			_, _ = s.AttachFontBytes(ctx, "work", workID, "", filepath.Base(fp), raw)
		}
	}

	// Import each episode video
	mediaIDs := []string{}
	skippedDup := 0
	for i, ef := range grouped {
		eid := epIDLookup[fmt.Sprintf("%d:%d", ef.season, ef.ep)]
		if jobID != "" {
			pct := int(float64(i) / float64(len(grouped)) * 90)
			s.store.UpdateJobProgress(ctx, jobID, pct, fmt.Sprintf("正在导入 S%02dE%02d (%d/%d)", ef.season, ef.ep, i+1, len(grouped)))
		}
		mid, err := s.importSingleVideoFile(ctx, "", ef.path, workID, eid, mode, p.Replace)
		if err != nil {
			if ae, ok := err.(*store.AppError); ok && ae.Code == "DUPLICATE_SHA256" {
				skippedDup++
				continue
			}
			return nil, err
		}
		mediaIDs = append(mediaIDs, mid)
		_, _ = s.store.EnqueueJob(ctx, "preprocess", "media", mid, fmt.Sprintf(`{"mediaFileId":%q}`, mid))
	}

	// Auto-pair co-located subtitles by season/episode number
	onlySeason := -1
	if len(seasonsMap) == 1 {
		for sn := range seasonsMap {
			onlySeason = sn
		}
	}
	for _, sp := range subs {
		sea, ep, explicitSeason, ok := media.ParseEpisodeNumberWithExplicitSeason(sp)
		if !ok {
			continue
		}
		if !explicitSeason && p.SeasonNumber != nil {
			sea = *p.SeasonNumber
		}
		eid := epIDLookup[fmt.Sprintf("%d:%d", sea, ep)]
		if eid == "" && !explicitSeason && onlySeason >= 0 {
			eid = epIDLookup[fmt.Sprintf("%d:%d", onlySeason, ep)]
		}
		if eid == "" {
			continue
		}
		var mid string
		if mRec, err := s.store.GetActiveMediaForTarget(ctx, workID, eid); err == nil {
			mid = mRec.ID
		}
		if raw, err := os.ReadFile(sp); err == nil {
			s.attachExternalSubDedup(ctx, workID, eid, mid, filepath.Base(sp), raw)
		}
	}

	return map[string]any{
		"workId":        workID,
		"mediaFileIds":  mediaIDs,
		"importedCount": len(mediaIDs),
		"skippedDup":    skippedDup,
	}, nil
}

func (s *Service) attachExternalSubDedup(ctx context.Context, workID, episodeID, mediaID, filename string, raw []byte) {
	norm, _, err := media.NormalizeToUTF8(raw)
	if err != nil {
		return
	}
	newSum := sha256.Sum256(norm)
	// Check if an identical external subtitle already exists for this target
	q := `SELECT rel_path FROM media_subtitles WHERE work_id=? AND source='external'`
	var args []any
	args = append(args, workID)
	if episodeID == "" {
		q += ` AND episode_id IS NULL`
	} else {
		q += ` AND episode_id=?`
		args = append(args, episodeID)
	}
	if rows, err := s.store.DB().QueryContext(ctx, q, args...); err == nil {
		var rels []string
		for rows.Next() {
			var rel string
			if rows.Scan(&rel) == nil && rel != "" {
				rels = append(rels, rel)
			}
		}
		rows.Close()
		for _, rel := range rels {
			abs := filepath.Join(s.cfg.SubtitlesDir(), filepath.FromSlash(rel))
			if cur, rErr := os.ReadFile(abs); rErr == nil {
				if sha256.Sum256(cur) == newSum {
					return
				}
			}
		}
	}
	_, _ = s.AttachExternalSubtitleBytes(ctx, workID, episodeID, mediaID, filename, raw, "", "", nil)
}

func (s *Service) importSingleVideoFile(ctx context.Context, jobID, srcPath, workID, episodeID, mode string, replace bool) (string, error) {
	if !config.IsSafeID(workID) {
		return "", store.ErrBadRequest("INVALID_WORK_ID", "无效的作品 ID")
	}
	if episodeID != "" && !config.IsSafeID(episodeID) {
		return "", store.ErrBadRequest("INVALID_EPISODE_ID", "无效的单集 ID")
	}
	// Fail fast on invalid target work/episode or occupied slot BEFORE touching/copying multi-GB source file
	if err := s.store.ValidateBindSlot(ctx, workID, episodeID, "", replace); err != nil {
		return "", err
	}

	safeName := media.SanitizeFilename(filepath.Base(srcPath))
	tmpName := store.NewID("tmp_", 6) + "_" + safeName
	var subDir string
	if episodeID != "" {
		subDir = filepath.Join("series", workID)
	} else {
		subDir = filepath.Join("movies", workID)
	}
	tmpDst := filepath.Join(s.cfg.MediaDir(), subDir, tmpName)

	shaHex, sizeBytes, usedMode, err := media.TransferFile(ctx, srcPath, tmpDst, mode, func(copied, total int64) {
		if jobID != "" && total > 0 {
			pct := int(copied * 95 / total)
			s.store.UpdateJobProgress(ctx, jobID, pct, fmt.Sprintf("只读流式拷入并计算 SHA-256 (%d%%)", pct))
		}
	})
	if err != nil {
		if usedMode == "move" {
			_ = os.Rename(tmpDst, srcPath)
		} else {
			_ = os.Remove(tmpDst)
		}
		return "", err
	}

	rollbackTemp := func(p string) {
		if usedMode == "move" {
			_ = os.Rename(p, srcPath)
		} else {
			_ = os.Remove(p)
		}
	}

	// Validate duplicate SHA-256 and target slot BEFORE renaming over any existing media file
	if err := s.store.ValidateBindSlot(ctx, workID, episodeID, shaHex, replace); err != nil {
		rollbackTemp(tmpDst)
		return "", err
	}

	finalName := shaHex[:12] + "_" + safeName
	if episodeID != "" {
		finalName = episodeID + "_" + finalName
	}
	relPath := filepath.ToSlash(filepath.Join(subDir, finalName))
	finalDst := filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(relPath))
	if _, statErr := os.Stat(finalDst); statErr == nil {
		// Never clobber an existing file on disk; pick a unique filename
		finalName = store.NewID("m_", 3) + "_" + finalName
		relPath = filepath.ToSlash(filepath.Join(subDir, finalName))
		finalDst = filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(relPath))
	}

	if err := os.Rename(tmpDst, finalDst); err != nil {
		rollbackTemp(tmpDst)
		return "", err
	}

	mediaID, err := s.store.BindMediaFile(ctx, workID, episodeID, relPath, filepath.Base(srcPath), shaHex, sizeBytes, replace)
	if err != nil {
		rollbackTemp(finalDst)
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
	videoCount := 0
	for _, e := range entries {
		if !e.IsDir() && media.IsVideoFile(e.Name()) {
			videoCount++
		}
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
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
			if strings.HasPrefix(strings.ToLower(name), stem) || videoCount == 1 {
				if raw, err := os.ReadFile(full); err == nil {
					s.attachExternalSubDedup(ctx, workID, episodeID, mediaID, name, raw)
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
	SHA256      string                 `json:"sha256"`
	Mode        string                 `json:"mode"` // bind | replace | create
	WorkID      string                 `json:"workId,omitempty"`
	EpisodeID   string                 `json:"episodeId,omitempty"`
	WorkPayload *store.CreateWorkInput `json:"workPayload,omitempty"`
}

// CompleteChunkedUpload verifies final size and SHA-256 on an upload session, atomically publishes into data/media/,
// binds the MediaFile, and queues async preprocess.
func (s *Service) CompleteChunkedUpload(ctx context.Context, uploadID string, in CompleteUploadInput) (map[string]any, error) {
	unlock := s.LockUpload(uploadID)
	defer unlock()

	sess, err := s.store.GetUploadSession(ctx, uploadID)
	if err != nil {
		return nil, err
	}
	if sess.Status != "uploading" {
		return nil, store.ErrConflict("UPLOAD_NOT_OPEN", "上传会话已结束或被取消")
	}
	if sess.ExpiresAt != "" && sess.ExpiresAt <= store.NowUTC() {
		return nil, store.ErrGone("UPLOAD_EXPIRED", "上传会话已过期，请重新发起上传")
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
	revertOnErr := true
	defer func() {
		if revertOnErr {
			finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_ = s.store.UpdateUploadOffset(finCtx, uploadID, fi.Size(), "uploading")
		}
	}()

	actualSHA, actualSize, err := media.HashFile(ctx, tempAbs)
	if err != nil {
		return nil, err
	}
	wantSHA := strings.ToLower(strings.TrimSpace(in.SHA256))
	if wantSHA == "" {
		wantSHA = sess.ExpectedSHA256
	}
	if wantSHA != "" && actualSHA != wantSHA {
		return nil, store.ErrBadRequest("SHA256_MISMATCH", "SHA-256 校验不匹配，请核对文件完整性")
	}
	if _, title, st, dup := s.store.CheckDuplicateSHA256(ctx, actualSHA); dup {
		revertOnErr = false
		_ = s.store.AbortUploadSession(ctx, uploadID)
		return nil, store.ErrConflict("DUPLICATE_SHA256", fmt.Sprintf("相同 SHA-256 的原件已存在于《%s》（%s）", title, st))
	}

	var meta struct {
		WorkID    string `json:"targetWorkId"`
		EpisodeID string `json:"targetEpisodeId"`
	}
	_ = json.Unmarshal([]byte(sess.MetaJSON), &meta)
	workID := strings.TrimSpace(in.WorkID)
	if workID == "" {
		workID = strings.TrimSpace(meta.WorkID)
	}
	epID := strings.TrimSpace(in.EpisodeID)
	if epID == "" {
		epID = strings.TrimSpace(meta.EpisodeID)
	}
	if workID != "" && !config.IsSafeID(workID) {
		return nil, store.ErrBadRequest("INVALID_WORK_ID", "无效的 workId")
	}
	if epID != "" && !config.IsSafeID(epID) {
		return nil, store.ErrBadRequest("INVALID_EPISODE_ID", "无效的 episodeId")
	}

	replace := in.Mode == "replace" || sess.Purpose == "media_replace"

	// Validate target work/episode/slot BEFORE moving tempAbs so MEDIA_EXISTS keeps the uploaded .part intact!
	if workID != "" {
		if err := s.store.ValidateBindSlot(ctx, workID, epID, actualSHA, replace); err != nil {
			return nil, err
		}
	} else {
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
	if _, statErr := os.Stat(finalAbs); statErr == nil {
		finalName = store.NewID("m_", 3) + "_" + finalName
		relPath = filepath.ToSlash(filepath.Join(subDir, finalName))
		finalAbs = filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(relPath))
	}

	renamed := false
	if err := os.Rename(tempAbs, finalAbs); err == nil {
		renamed = true
	} else {
		if _, _, copyErr := media.CopyAndHash(ctx, tempAbs, finalAbs, nil); copyErr != nil {
			_ = os.Remove(finalAbs)
			return nil, copyErr
		}
	}

	mediaID, err := s.store.BindMediaFile(ctx, workID, epID, relPath, sess.Filename, actualSHA, actualSize, replace)
	if err != nil {
		if renamed {
			_ = os.Rename(finalAbs, tempAbs)
		} else {
			_ = os.Remove(finalAbs)
		}
		return nil, err
	}
	if !renamed {
		_ = os.Remove(tempAbs)
	}
	revertOnErr = false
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
	if !config.IsSafeID(workID) {
		return nil, store.ErrBadRequest("INVALID_WORK_ID", "无效的作品 ID")
	}
	if episodeID != "" && !config.IsSafeID(episodeID) {
		return nil, store.ErrBadRequest("INVALID_EPISODE_ID", "无效的单集 ID")
	}
	var cnt int
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&cnt); err != nil || cnt == 0 {
		return nil, store.ErrNotFound("目标作品不存在")
	}
	if episodeID != "" {
		var epCnt int
		if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE id=? AND work_id=? AND deleted_at IS NULL`, episodeID, workID).Scan(&epCnt); err != nil || epCnt == 0 {
			return nil, store.ErrNotFound("目标单集不存在或不属于该作品")
		}
	}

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
	if scope != "global" {
		if !config.IsSafeID(workID) {
			return nil, store.ErrBadRequest("INVALID_WORK_ID", "无效的作品 ID")
		}
		var cnt int
		if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&cnt); err != nil || cnt == 0 {
			return nil, store.ErrNotFound("目标作品不存在")
		}
	}

	safe := media.SanitizeFilename(filename)
	sum := sha256.Sum256(raw)
	hashHex := hex.EncodeToString(sum[:])

	// Deduplicate font by (scope, work_id, sha256) before writing to disk
	var existing store.FontDTO
	err := s.store.DB().QueryRowContext(ctx, `
		SELECT id, scope, COALESCE(work_id,''), family_name, filename, size_bytes, created_at
		FROM fonts WHERE scope=? AND COALESCE(work_id,'')=? AND sha256=? LIMIT 1`,
		scope, workID, hashHex,
	).Scan(&existing.ID, &existing.Scope, &existing.WorkID, &existing.FamilyName, &existing.Filename, &existing.SizeBytes, &existing.CreatedAt)
	if err == nil && existing.ID != "" {
		existing.DownloadURL = strings.TrimSuffix(s.cfg.Prefix, "/") + "/api/fonts/file/" + existing.ID
		return &existing, nil
	}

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
	dto, err := s.store.AddFont(ctx, scope, workID, mediaFileID, family, filepath.Base(filename), relPath, hashHex, int64(len(raw)))
	if err != nil {
		_ = os.Remove(abs)
		return nil, err
	}
	return dto, nil
}

func (s *Service) AttachArtworkBytes(ctx context.Context, workID, episodeID, kind, filename string, raw []byte) (string, error) {
	if !config.IsSafeID(workID) {
		return "", store.ErrBadRequest("INVALID_WORK_ID", "无效的作品 ID")
	}
	if episodeID != "" && !config.IsSafeID(episodeID) {
		return "", store.ErrBadRequest("INVALID_EPISODE_ID", "无效的单集 ID")
	}
	var cnt int
	if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&cnt); err != nil || cnt == 0 {
		return "", store.ErrNotFound("目标作品不存在")
	}
	if episodeID != "" {
		var epCnt int
		if err := s.store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE id=? AND work_id=? AND deleted_at IS NULL`, episodeID, workID).Scan(&epCnt); err != nil || epCnt == 0 {
			return "", store.ErrNotFound("目标单集不存在或不属于该作品")
		}
	}

	mimeType := http.DetectContentType(raw)
	ext := ""
	needConvert := false
	switch {
	case mimeType == "image/jpeg":
		ext = ".jpg"
	case mimeType == "image/png":
		ext = ".png"
	case mimeType == "image/webp":
		ext = ".webp"
	case mimeType == "image/gif":
		ext = ".gif"
	case len(raw) >= 12 && string(raw[4:8]) == "ftyp" && (strings.Contains(string(raw[8:12]), "avif") || strings.Contains(string(raw[8:12]), "avis")):
		ext = ".avif"
	case mimeType == "image/bmp" || (len(raw) >= 12 && string(raw[4:8]) == "ftyp"):
		ext = ".jpg"
		needConvert = true
	default:
		return "", store.ErrBadRequest("INVALID_IMAGE", "仅支持 JPG / PNG / WebP / GIF / AVIF / HEIC 图片文件")
	}
	name := store.NewID("art_", 6) + ext
	relPath := filepath.ToSlash(filepath.Join(workID, name))
	abs := filepath.Join(s.cfg.ArtworkDir(), filepath.FromSlash(relPath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return "", err
	}
	if needConvert {
		tmpIn := abs + ".src"
		if err := os.WriteFile(tmpIn, raw, 0o644); err != nil {
			return "", err
		}
		defer os.Remove(tmpIn)
		if out, err := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-y", "-v", "error", "-i", tmpIn, "-frames:v", "1", "-q:v", "2", abs).CombinedOutput(); err != nil {
			return "", store.ErrBadRequest("INVALID_IMAGE", "无法解析该图片格式: "+strings.TrimSpace(string(out)))
		}
	} else if err := os.WriteFile(abs, raw, 0o644); err != nil {
		return "", err
	}
	if episodeID != "" {
		if err := s.store.UpdateEpisodeStill(ctx, episodeID, relPath); err != nil {
			_ = os.Remove(abs)
			return "", err
		}
		return relPath, nil
	}
	if err := s.store.UpdateWorkArtwork(ctx, workID, kind, relPath); err != nil {
		_ = os.Remove(abs)
		return "", err
	}
	return relPath, nil
}
