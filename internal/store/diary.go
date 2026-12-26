package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

type CreateWatchLogInput struct {
	WorkID             string   `json:"workId"`
	SeasonID           string   `json:"seasonId,omitempty"`
	EpisodeID          string   `json:"episodeId,omitempty"`
	Scope              string   `json:"scope,omitempty"`
	Date               string   `json:"date"`
	RoundLabel         string   `json:"roundLabel"`
	SourceType         string   `json:"sourceType"`
	SourceLabel        string   `json:"sourceLabel"`
	Rating             *float64 `json:"rating"`
	Note               string   `json:"note"`
	DurationMin        int      `json:"durationMin,omitempty"`
	CreateArchiveWork  *struct {
		Title      string `json:"title"`
		Year       int    `json:"year"`
		RuntimeMin int    `json:"runtimeMin,omitempty"`
	} `json:"createArchiveWork,omitempty"`
}

func (s *Store) ListWatchLogs(ctx context.Context, workID string, year int) ([]WatchLogDTO, error) {
	where := []string{"w.deleted_at IS NULL"}
	args := []any{}
	if workID != "" {
		where = append(where, "l.work_id = ?")
		args = append(args, workID)
	}
	if year > 0 {
		where = append(where, "substr(l.watched_date, 1, 4) = ?")
		args = append(args, strconv.Itoa(year))
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT l.id, l.work_id, COALESCE(l.season_id,''), COALESCE(l.episode_id,''), l.scope,
		       w.title, w.year, l.watched_date, l.round_number, l.round_label, l.source_type,
		       l.source_label, l.rating, l.note, l.archive_only, l.duration_min, l.is_estimated_runtime, l.created_at
		FROM watch_logs l
		JOIN works w ON w.id = l.work_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY l.watched_date DESC, l.created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WatchLogDTO{}
	for rows.Next() {
		var l WatchLogDTO
		var rating sql.NullInt64
		var arch, est int
		if rows.Scan(&l.ID, &l.WorkID, &l.SeasonID, &l.EpisodeID, &l.Scope,
			&l.WorkTitle, &l.WorkYear, &l.Date, &l.RoundNumber, &l.RoundLabel, &l.SourceType,
			&l.SourceLabel, &rating, &l.Note, &arch, &l.DurationMin, &est, &l.CreatedAt) == nil {
			if rating.Valid {
				v := int(rating.Int64)
				l.Rating = DBToStars(&v)
			}
			l.ArchiveOnly = arch == 1
			l.IsEstimatedRuntime = est == 1
			out = append(out, l)
		}
	}
	return out, nil
}

func (s *Store) AddWatchLog(ctx context.Context, in CreateWatchLogInput) (*WatchLogDTO, error) {
	workID := strings.TrimSpace(in.WorkID)
	if workID == "" && in.CreateArchiveWork != nil {
		title := strings.TrimSpace(in.CreateArchiveWork.Title)
		if title == "" {
			return nil, ErrBadRequest("INVALID_TITLE", "补录作品标题不能为空")
		}
		rt := in.CreateArchiveWork.RuntimeMin
		if rt <= 0 {
			rt = in.DurationMin
		}
		if rt <= 0 {
			rt = 120
		}
		yr := in.CreateArchiveWork.Year
		if yr <= 0 {
			yr = time.Now().Year()
		}
		created, err := s.CreateWork(ctx, CreateWorkInput{
			Kind:        "movie",
			Title:       title,
			Year:        yr,
			RuntimeMin:  rt,
			Synopsis:    "通过观影补录创建的「仅档案」条目，后续接入视频原件后可随时直接绑定。",
			Status:      "watched",
			Rating:      in.Rating,
			ShortReview: in.Note,
			Tags:        []string{"影院补录"},
		})
		if err != nil {
			return nil, err
		}
		workID = created.ID
	}
	if workID == "" {
		return nil, ErrBadRequest("MISSING_WORK", "请指定关联作品或选择新建仅档案条目")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	var workKind, workTitle string
	var workYear, workRuntime, workWatchCount int
	if err := s.db.QueryRowContext(ctx, `SELECT kind, title, year, runtime_min, watch_count FROM works WHERE id=? AND deleted_at IS NULL`, workID).
		Scan(&workKind, &workTitle, &workYear, &workRuntime, &workWatchCount); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("作品不存在")
		}
		return nil, err
	}

	// Determine whether media exists and real measured duration
	var mfDurMs int64
	hasMedia := false
	if in.EpisodeID != "" {
		if s.db.QueryRowContext(ctx, `SELECT duration_ms FROM media_files WHERE episode_id=? AND status='active'`, in.EpisodeID).Scan(&mfDurMs) == nil {
			hasMedia = true
		}
	} else {
		if s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(duration_ms),0) FROM media_files WHERE work_id=? AND status='active'`, workID).Scan(&mfDurMs) == nil && mfDurMs > 0 {
			hasMedia = true
		}
	}

	durMin := in.DurationMin
	isEst := !hasMedia
	if hasMedia && mfDurMs > 0 {
		durMin = int(math.Round(float64(mfDurMs) / 60000.0))
		isEst = false
	} else if durMin <= 0 {
		durMin = workRuntime
		if durMin <= 0 {
			durMin = 120
		}
	}

	date := strings.TrimSpace(in.Date)
	if date == "" {
		date = TodayLocal()
	}
	scope := strings.TrimSpace(in.Scope)
	if scope == "" {
		if in.EpisodeID != "" {
			scope = "episode"
		} else if in.SeasonID != "" {
			scope = "season"
		} else {
			scope = workKind
		}
	}
	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType != "online" && sourceType != "external" && sourceType != "cinema" && sourceType != "manual" {
		sourceType = "manual"
	}
	sourceLabel := strings.TrimSpace(in.SourceLabel)
	if sourceLabel == "" {
		switch sourceType {
		case "online":
			sourceLabel = "在线播放"
		case "external":
			sourceLabel = "外部播放器回填"
		case "cinema":
			sourceLabel = "影院观影补录"
		default:
			sourceLabel = "手动补录"
		}
	}

	var prevLogs int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM watch_logs WHERE work_id=? AND scope=?`, workID, scope).Scan(&prevLogs)
	roundNum := prevLogs + 1
	roundLabel := strings.TrimSpace(in.RoundLabel)
	if roundLabel == "" {
		if roundNum == 1 {
			roundLabel = "首刷"
		} else {
			roundLabel = fmt.Sprintf("第 %d 刷", roundNum)
		}
	}

	ratingDB, err := StarsToDB(in.Rating)
	if err != nil {
		return nil, err
	}
	now := NowUTC()
	id := NewID("log_", 6)
	var seaParam, epParam any
	if in.SeasonID != "" {
		seaParam = in.SeasonID
	}
	if in.EpisodeID != "" {
		epParam = in.EpisodeID
	}
	archInt, estInt := 0, 0
	if !hasMedia {
		archInt = 1
	}
	if isEst {
		estInt = 1
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO watch_logs(
			id, work_id, season_id, episode_id, scope, watched_date, round_number, round_label,
			source_type, source_label, rating, note, archive_only, duration_min, is_estimated_runtime, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, workID, seaParam, epParam, scope, date, roundNum, roundLabel,
		sourceType, sourceLabel, ratingDB, strings.TrimSpace(in.Note), archInt, durMin, estInt, now,
	)
	if err != nil {
		return nil, err
	}

	// Keep work status & watch_count in sync for movie/series completion logs
	if scope == "movie" || scope == "series" {
		newCount := workWatchCount + 1
		if newCount < roundNum {
			newCount = roundNum
		}
		_, _ = tx.ExecContext(ctx, `UPDATE works SET status='watched', watch_count=?, rating=COALESCE(?, rating), updated_at=? WHERE id=?`, newCount, ratingDB, now, workID)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return &WatchLogDTO{
		ID:                 id,
		WorkID:             workID,
		SeasonID:           in.SeasonID,
		EpisodeID:          in.EpisodeID,
		Scope:              scope,
		WorkTitle:          workTitle,
		WorkYear:           workYear,
		Date:               date,
		RoundNumber:        roundNum,
		RoundLabel:         roundLabel,
		SourceType:         sourceType,
		SourceLabel:        sourceLabel,
		Rating:             in.Rating,
		Note:               strings.TrimSpace(in.Note),
		ArchiveOnly:        !hasMedia,
		DurationMin:        durMin,
		IsEstimatedRuntime: isEst,
		CreatedAt:          now,
	}, nil
}

func (s *Store) DeleteWatchLog(ctx context.Context, logID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM watch_logs WHERE id=?`, logID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound("观影日志不存在")
	}
	return nil
}

func (s *Store) GetAnnualReport(ctx context.Context, year int) (*AnnualReportDTO, error) {
	if year <= 0 {
		year = time.Now().Year()
	}
	yearStr := strconv.Itoa(year)

	// Available years
	yrSet := map[int]bool{time.Now().Year(): true, year: true}
	if rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT substr(watched_date,1,4) FROM watch_logs`); err == nil {
		for rows.Next() {
			var ys string
			if rows.Scan(&ys) == nil {
				if y, err := strconv.Atoi(ys); err == nil && y > 1900 {
					yrSet[y] = true
				}
			}
		}
		rows.Close()
	}
	var availYears []int
	for y := range yrSet {
		availYears = append(availYears, y)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(availYears)))

	rep := &AnnualReportDTO{
		Year:              year,
		AvailableYears:    availYears,
		TopDirectors:      []AnnualDirectorDTO{},
		Genres:            []AnnualGenreDTO{},
		StarredHighlights: []HighlightDTO{},
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT l.work_id, l.scope, l.round_number, l.rating, l.duration_min, l.is_estimated_runtime, w.genres_json
		FROM watch_logs l
		JOIN works w ON w.id = l.work_id
		WHERE substr(l.watched_date, 1, 4) = ? AND w.deleted_at IS NULL`, yearStr)
	if err != nil {
		return nil, err
	}
	var ratingSum float64
	var ratingCnt int
	genreCounts := map[string]int{}
	genreTotal := 0
	workIDsForDirectors := map[string]*float64{}

	for rows.Next() {
		var wid, scope, genresJSON string
		var roundNum, durMin, isEst int
		var rating sql.NullInt64
		if rows.Scan(&wid, &scope, &roundNum, &rating, &durMin, &isEst, &genresJSON) != nil {
			continue
		}
		switch scope {
		case "movie":
			rep.MoviesWatched++
			if roundNum > 1 {
				rep.RewatchCount++
			}
		case "season":
			rep.SeasonsCompleted++
		case "episode":
			rep.EpisodesWatched++
		case "series":
			if roundNum > 1 {
				rep.RewatchCount++
			}
		}
		if isEst == 1 {
			rep.EstimatedMin += durMin
		} else {
			rep.MeasuredMin += durMin
		}
		var rPtr *float64
		if rating.Valid && rating.Int64 >= 1 && rating.Int64 <= 10 {
			rep.RatingHistogram[rating.Int64-1]++
			f := float64(rating.Int64) / 2.0
			ratingSum += f
			ratingCnt++
			rPtr = &f
		}
		if _, seen := workIDsForDirectors[wid]; !seen || rPtr != nil {
			workIDsForDirectors[wid] = rPtr
		}
		for _, g := range unmarshalStringSlice(genresJSON) {
			genreCounts[g]++
			genreTotal++
		}
	}
	rows.Close()

	// Also count watched episodes updated in this year if not already logged per-episode
	if rep.EpisodesWatched == 0 {
		_ = s.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM episodes
			WHERE watched=1 AND deleted_at IS NULL AND substr(updated_at,1,4)=?`, yearStr).Scan(&rep.EpisodesWatched)
	}

	rep.TotalHours = int(math.Round(float64(rep.MeasuredMin+rep.EstimatedMin) / 60.0))
	if ratingCnt > 0 {
		rep.AvgRating = math.Round((ratingSum/float64(ratingCnt))*100) / 100
	}

	// Highlights count & starred highlights in year
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM highlights WHERE deleted_at IS NULL AND substr(created_at,1,4)=?`, yearStr).Scan(&rep.HighlightsCount)
	allHl, _ := s.ListHighlights(ctx, "", "", true, "")
	for _, h := range allHl {
		if strings.HasPrefix(h.CreatedAt, yearStr) {
			rep.StarredHighlights = append(rep.StarredHighlights, h)
		}
	}
	if len(rep.StarredHighlights) == 0 && len(allHl) > 0 {
		if len(allHl) > 6 {
			rep.StarredHighlights = allHl[:6]
		} else {
			rep.StarredHighlights = allHl
		}
	}

	// Top directors across watched works this year
	type dirAgg struct {
		id    string
		name  string
		count int
		rSum  float64
		rCnt  int
	}
	dirMap := map[string]*dirAgg{}
	for wid, rPtr := range workIDsForDirectors {
		dRows, err := s.db.QueryContext(ctx, `
			SELECT p.id, p.name FROM work_credits wc JOIN persons p ON p.id=wc.person_id
			WHERE wc.work_id=? AND (wc.role='导演' OR LOWER(wc.role)='director')`, wid)
		if err != nil {
			continue
		}
		for dRows.Next() {
			var pid, pname string
			if dRows.Scan(&pid, &pname) == nil {
				d, ok := dirMap[pid]
				if !ok {
					d = &dirAgg{id: pid, name: pname}
					dirMap[pid] = d
				}
				d.count++
				if rPtr != nil {
					d.rSum += *rPtr
					d.rCnt++
				}
			}
		}
		dRows.Close()
	}
	for _, d := range dirMap {
		avg := 0.0
		if d.rCnt > 0 {
			avg = math.Round((d.rSum/float64(d.rCnt))*10) / 10
		}
		rep.TopDirectors = append(rep.TopDirectors, AnnualDirectorDTO{
			PersonID:  d.id,
			Name:      d.name,
			Count:     d.count,
			AvgRating: avg,
		})
	}
	sort.Slice(rep.TopDirectors, func(i, j int) bool {
		if rep.TopDirectors[i].Count != rep.TopDirectors[j].Count {
			return rep.TopDirectors[i].Count > rep.TopDirectors[j].Count
		}
		return rep.TopDirectors[i].AvgRating > rep.TopDirectors[j].AvgRating
	})
	if len(rep.TopDirectors) > 5 {
		rep.TopDirectors = rep.TopDirectors[:5]
	}

	// Genre breakdown
	for g, c := range genreCounts {
		pct := 0
		if genreTotal > 0 {
			pct = int(math.Round(float64(c) * 100 / float64(genreTotal)))
		}
		rep.Genres = append(rep.Genres, AnnualGenreDTO{Name: g, Count: c, Pct: pct})
	}
	sort.Slice(rep.Genres, func(i, j int) bool { return rep.Genres[i].Count > rep.Genres[j].Count })
	if len(rep.Genres) > 6 {
		rep.Genres = rep.Genres[:6]
	}

	return rep, nil
}
