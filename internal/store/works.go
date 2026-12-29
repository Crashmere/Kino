package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type WorkFilter struct {
	Kind         string
	Preset       string
	Status       string
	Quality      string
	Genre        string
	Region       string
	Tag          string
	CollectionID string
	PersonID     string
	Query        string
	Sort         string
}

type CreditInput struct {
	PersonID     string `json:"personId,omitempty"`
	Name         string `json:"name"`
	OriginalName string `json:"originalName,omitempty"`
	TMDBPersonID string `json:"tmdbPersonId,omitempty"`
	Role         string `json:"role"`
	Character    string `json:"character,omitempty"`
}

type CreateWorkInput struct {
	Kind             string         `json:"kind"`
	Title            string         `json:"title"`
	OriginalTitle    string         `json:"originalTitle"`
	SortTitle        string         `json:"sortTitle"`
	Aliases          []string       `json:"aliases"`
	Year             int            `json:"year"`
	Region           string         `json:"region"`
	Genres           []string       `json:"genres"`
	RuntimeMin       int            `json:"runtimeMin"`
	Synopsis         string         `json:"synopsis"`
	PosterTone       *[3]string     `json:"posterTone,omitempty"`
	PosterAccent     string         `json:"posterAccent,omitempty"`
	Status           string         `json:"status"`
	Rating           *float64       `json:"rating"`
	ShortReview      string         `json:"shortReview"`
	Tags             []string       `json:"tags"`
	ExternalIDs      ExternalIDsDTO `json:"externalIds"`
	Credits          []CreditInput  `json:"credits"`
	DefaultAudioPref string         `json:"defaultAudioPref"`
	DefaultSubPref   string         `json:"defaultSubPref"`
	Seasons          []SeasonInput  `json:"seasons,omitempty"`
}

type SeasonInput struct {
	SeasonNumber   int            `json:"seasonNumber"`
	Title          string         `json:"title"`
	Synopsis       string         `json:"synopsis"`
	Year           int            `json:"year"`
	Status         string         `json:"status"`
	Rating         *float64       `json:"rating"`
	Episodes       []EpisodeInput `json:"episodes,omitempty"`
	FillEmptyOnly  bool           `json:"fillEmptyOnly,omitempty"`
	ForceOverwrite bool           `json:"forceOverwrite,omitempty"`
}

type EpisodeInput struct {
	EpisodeNumber int             `json:"episodeNumber"`
	Title         string          `json:"title"`
	Synopsis      string          `json:"synopsis"`
	AirDate       string          `json:"airDate"`
	RuntimeMin    int             `json:"runtimeMin"`
	Watched       bool            `json:"watched"`
	Rating        *float64        `json:"rating"`
	ShortNote     string          `json:"shortNote"`
	InsertAfter   *InsertAfterDTO `json:"insertAfter,omitempty"`
}

type ExternalIDsPatch struct {
	TMDB    *string `json:"tmdb,omitempty"`
	IMDb    *string `json:"imdb,omitempty"`
	Douban  *string `json:"douban,omitempty"`
	Bangumi *string `json:"bangumi,omitempty"`
}

type PatchWorkInput struct {
	Title              *string           `json:"title,omitempty"`
	OriginalTitle      *string           `json:"originalTitle,omitempty"`
	SortTitle          *string           `json:"sortTitle,omitempty"`
	Aliases            *[]string         `json:"aliases,omitempty"`
	Year               *int              `json:"year,omitempty"`
	Region             *string           `json:"region,omitempty"`
	Genres             *[]string         `json:"genres,omitempty"`
	RuntimeMin         *int              `json:"runtimeMin,omitempty"`
	Synopsis           *string           `json:"synopsis,omitempty"`
	PosterTone         *[3]string        `json:"posterTone,omitempty"`
	PosterAccent       *string           `json:"posterAccent,omitempty"`
	Status             *string           `json:"status,omitempty"`
	Rating             *float64          `json:"rating,omitempty"`
	ClearRating        bool              `json:"clearRating,omitempty"`
	ShortReview        *string           `json:"shortReview,omitempty"`
	Tags               *[]string         `json:"tags,omitempty"`
	ExternalIDs        *ExternalIDsPatch `json:"externalIds,omitempty"`
	Credits            *[]CreditInput    `json:"credits,omitempty"`
	DefaultAudioPref   *string           `json:"defaultAudioPref,omitempty"`
	DefaultSubPref     *string           `json:"defaultSubPref,omitempty"`
	HiddenFromContinue *bool             `json:"hiddenFromContinue,omitempty"`
	FillEmptyOnly      bool              `json:"fillEmptyOnly,omitempty"`
	ForceOverwrite     bool              `json:"forceOverwrite,omitempty"`
}

type PatchSeasonInput struct {
	Title            *string  `json:"title,omitempty"`
	Synopsis         *string  `json:"synopsis,omitempty"`
	Year             *int     `json:"year,omitempty"`
	Status           *string  `json:"status,omitempty"`
	Rating           *float64 `json:"rating,omitempty"`
	ClearRating      bool     `json:"clearRating,omitempty"`
	ShortReview      *string  `json:"shortReview,omitempty"`
	DefaultAudioLang *string  `json:"defaultAudioLang,omitempty"`
	DefaultSubLang   *string  `json:"defaultSubLang,omitempty"`
	FillEmptyOnly    bool     `json:"fillEmptyOnly,omitempty"`
	ForceOverwrite   bool     `json:"forceOverwrite,omitempty"`
}

type PatchEpisodeInput struct {
	Title            *string         `json:"title,omitempty"`
	Synopsis         *string         `json:"synopsis,omitempty"`
	AirDate          *string         `json:"airDate,omitempty"`
	RuntimeMin       *int            `json:"runtimeMin,omitempty"`
	Watched          *bool           `json:"watched,omitempty"`
	Rating           *float64        `json:"rating,omitempty"`
	ClearRating      bool            `json:"clearRating,omitempty"`
	ShortNote        *string         `json:"shortNote,omitempty"`
	InsertAfter      *InsertAfterDTO `json:"insertAfter,omitempty"`
	ClearInsertAfter bool            `json:"clearInsertAfter,omitempty"`
	FillEmptyOnly    bool            `json:"fillEmptyOnly,omitempty"`
	ForceOverwrite   bool            `json:"forceOverwrite,omitempty"`
}

func isPlaceholderSeasonTitle(title string, seaNum int) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return true
	}
	if seaNum == 0 && (t == "特别篇 · Season 0" || strings.EqualFold(t, "Season 0") || t == "特别篇") {
		return true
	}
	return t == fmt.Sprintf("第 %d 季", seaNum) || strings.EqualFold(t, fmt.Sprintf("Season %d", seaNum))
}

func isPlaceholderEpisodeTitle(title string, seaNum, epNum int) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return true
	}
	if seaNum == 0 && (strings.EqualFold(t, fmt.Sprintf("SP%02d", epNum)) || strings.EqualFold(t, fmt.Sprintf("SP%d", epNum))) {
		return true
	}
	return t == fmt.Sprintf("第 %d 集", epNum) || strings.EqualFold(t, fmt.Sprintf("E%02d", epNum)) || strings.EqualFold(t, fmt.Sprintf("Episode %d", epNum))
}

func (s *Store) CreateWork(ctx context.Context, in CreateWorkInput) (*WorkDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "movie"
	}
	if kind != "movie" && kind != "series" {
		return nil, ErrBadRequest("INVALID_KIND", "作品类型必须为 movie 或 series")
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return nil, ErrBadRequest("INVALID_TITLE", "作品标题不能为空")
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "want"
	}
	if status != "want" && status != "watching" && status != "watched" && status != "dropped" {
		return nil, ErrBadRequest("INVALID_STATUS", "无效的观影状态")
	}
	ratingDB, err := StarsToDB(in.Rating)
	if err != nil {
		return nil, err
	}
	sortTitle := strings.TrimSpace(in.SortTitle)
	if sortTitle == "" {
		sortTitle = ComputeSortTitle(title, in.OriginalTitle)
	}
	tone := [3]string{"#1c202c", "#3a4259", "#0f1118"}
	if in.PosterTone != nil && in.PosterTone[0] != "" {
		tone = *in.PosterTone
	}
	accent := strings.TrimSpace(in.PosterAccent)
	if accent == "" {
		accent = "#d96846"
	}

	now := NowUTC()
	workID := NewID("work_", 6)
	watchCount := 0
	if status == "watched" {
		watchCount = 1
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO works (
			id, kind, title, original_title, sort_title, aliases_json, year, region, genres_json,
			runtime_min, synopsis, poster_tone_json, poster_accent, status, rating, short_review,
			tags_json, tmdb_id, imdb_id, douban_id, bangumi_id, watch_count,
			default_audio_lang, default_sub_lang, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		workID, kind, title, strings.TrimSpace(in.OriginalTitle), sortTitle,
		marshalJSON(nonNilSlice(in.Aliases)), in.Year, strings.TrimSpace(in.Region),
		marshalJSON(nonNilSlice(in.Genres)), in.RuntimeMin, strings.TrimSpace(in.Synopsis),
		marshalJSON(tone), accent, status, ratingDB, strings.TrimSpace(in.ShortReview),
		marshalJSON(nonNilSlice(in.Tags)), strings.TrimSpace(in.ExternalIDs.TMDB),
		strings.TrimSpace(in.ExternalIDs.IMDb), strings.TrimSpace(in.ExternalIDs.Douban),
		strings.TrimSpace(in.ExternalIDs.Bangumi), watchCount,
		strings.TrimSpace(in.DefaultAudioPref), strings.TrimSpace(in.DefaultSubPref), now, now,
	)
	if err != nil {
		return nil, err
	}

	if err := s.replaceCreditsTx(ctx, tx, workID, in.Credits, now); err != nil {
		return nil, err
	}

	if kind == "series" {
		for _, sea := range in.Seasons {
			if _, err := s.upsertSeasonTx(ctx, tx, workID, sea, now); err != nil {
				return nil, err
			}
		}
	}

	if err := s.rebuildWorkFTSTx(ctx, tx, workID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, workID)
}

func (s *Store) upsertSeasonTx(ctx context.Context, tx *sql.Tx, workID string, in SeasonInput, now string) (string, error) {
	if in.SeasonNumber < 0 {
		return "", ErrBadRequest("INVALID_SEASON", "季号不能为负数")
	}
	var seasonID, curTitle, curSynopsis, curStatus string
	var curYear, curWatchCount int
	var curRating sql.NullInt64
	err := tx.QueryRowContext(ctx, `
		SELECT id, title, synopsis, year, status, rating, watch_count
		FROM seasons WHERE work_id=? AND season_number=?`, workID, in.SeasonNumber,
	).Scan(&seasonID, &curTitle, &curSynopsis, &curYear, &curStatus, &curRating, &curWatchCount)

	seaStatus := strings.TrimSpace(in.Status)
	if seaStatus != "" && seaStatus != "want" && seaStatus != "watching" && seaStatus != "watched" && seaStatus != "dropped" {
		return "", ErrBadRequest("INVALID_STATUS", "无效的分季状态")
	}
	ratingDB, errR := StarsToDB(in.Rating)
	if errR != nil {
		return "", errR
	}
	protect := in.FillEmptyOnly && !in.ForceOverwrite

	if err == sql.ErrNoRows {
		seaTitle := strings.TrimSpace(in.Title)
		if seaTitle == "" {
			if in.SeasonNumber == 0 {
				seaTitle = "特别篇 · Season 0"
			} else {
				seaTitle = fmt.Sprintf("第 %d 季", in.SeasonNumber)
			}
		}
		if seaStatus == "" {
			seaStatus = "want"
		}
		wc := 0
		if seaStatus == "watched" {
			wc = 1
		}
		seasonID = NewID("sea_", 6)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO seasons (id, work_id, season_number, title, synopsis, year, status, rating, watch_count, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			seasonID, workID, in.SeasonNumber, seaTitle, strings.TrimSpace(in.Synopsis), in.Year, seaStatus, ratingDB, wc, now, now,
		)
		if err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	} else {
		explicitTitle := strings.TrimSpace(in.Title)
		if explicitTitle != "" && (!protect || isPlaceholderSeasonTitle(curTitle, in.SeasonNumber)) {
			curTitle = explicitTitle
		}
		if syn := strings.TrimSpace(in.Synopsis); syn != "" && (!protect || strings.TrimSpace(curSynopsis) == "") {
			curSynopsis = syn
		}
		if in.Year > 0 && (!protect || curYear == 0) {
			curYear = in.Year
		}
		if seaStatus != "" && !protect {
			curStatus = seaStatus
			if seaStatus == "watched" && curWatchCount < 1 {
				curWatchCount = 1
			}
		}
		var ratingParam any
		if curRating.Valid {
			ratingParam = curRating.Int64
		}
		if ratingDB != nil && (!protect || !curRating.Valid) {
			ratingParam = *ratingDB
		}
		_, err = tx.ExecContext(ctx, `
			UPDATE seasons SET title=?, synopsis=?, year=?, status=?, rating=?, watch_count=?, deleted_at=NULL, updated_at=? WHERE id=?`,
			curTitle, curSynopsis, curYear, curStatus, ratingParam, curWatchCount, now, seasonID,
		)
		if err != nil {
			return "", err
		}
	}

	for _, ep := range in.Episodes {
		if _, err := s.upsertEpisodeTx(ctx, tx, workID, seasonID, in.SeasonNumber, ep, protect, now); err != nil {
			return "", err
		}
	}
	return seasonID, nil
}

func (s *Store) upsertEpisodeTx(ctx context.Context, tx *sql.Tx, workID, seasonID string, seasonNum int, ep EpisodeInput, protect bool, now string) (string, error) {
	if ep.EpisodeNumber < 0 {
		return "", ErrBadRequest("INVALID_EPISODE", "集号不能为负数")
	}
	var epID, curTitle, curSynopsis, curAirDate, curShortNote, curIaLabel string
	var curRuntime, curWatched, curWatchCount int
	var curRating, curIaS, curIaE sql.NullInt64
	err := tx.QueryRowContext(ctx, `
		SELECT id, title, synopsis, air_date, runtime_min, watched, watch_count, rating, short_note,
		       insert_after_season, insert_after_episode, insert_after_label
		FROM episodes WHERE season_id=? AND episode_number=?`, seasonID, ep.EpisodeNumber,
	).Scan(&epID, &curTitle, &curSynopsis, &curAirDate, &curRuntime, &curWatched, &curWatchCount,
		&curRating, &curShortNote, &curIaS, &curIaE, &curIaLabel)

	ratingDB, errR := StarsToDB(ep.Rating)
	if errR != nil {
		return "", errR
	}

	if err == sql.ErrNoRows {
		title := strings.TrimSpace(ep.Title)
		if title == "" {
			if seasonNum == 0 {
				title = fmt.Sprintf("SP%02d", ep.EpisodeNumber)
			} else {
				title = fmt.Sprintf("第 %d 集", ep.EpisodeNumber)
			}
		}
		var iaS, iaE any
		var iaLabel string
		if ep.InsertAfter != nil {
			iaS = ep.InsertAfter.Season
			iaE = ep.InsertAfter.Episode
			iaLabel = strings.TrimSpace(ep.InsertAfter.Label)
		}
		watchedInt, watchCount := 0, 0
		if ep.Watched {
			watchedInt = 1
			watchCount = 1
		}
		epID = NewID("ep_", 6)
		_, err = tx.ExecContext(ctx, `
			INSERT INTO episodes (
				id, work_id, season_id, season_number, episode_number, title, synopsis, air_date,
				runtime_min, watched, watch_count, rating, short_note,
				insert_after_season, insert_after_episode, insert_after_label, created_at, updated_at
			) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			epID, workID, seasonID, seasonNum, ep.EpisodeNumber, title, strings.TrimSpace(ep.Synopsis),
			strings.TrimSpace(ep.AirDate), ep.RuntimeMin, watchedInt, watchCount, ratingDB,
			strings.TrimSpace(ep.ShortNote), iaS, iaE, iaLabel, now, now,
		)
		return epID, err
	}
	if err != nil {
		return "", err
	}

	if explicitEpTitle := strings.TrimSpace(ep.Title); explicitEpTitle != "" && (!protect || isPlaceholderEpisodeTitle(curTitle, seasonNum, ep.EpisodeNumber)) {
		curTitle = explicitEpTitle
	}
	if syn := strings.TrimSpace(ep.Synopsis); syn != "" && (!protect || strings.TrimSpace(curSynopsis) == "") {
		curSynopsis = syn
	}
	if ad := strings.TrimSpace(ep.AirDate); ad != "" && (!protect || strings.TrimSpace(curAirDate) == "") {
		curAirDate = ad
	}
	if ep.RuntimeMin > 0 && (!protect || curRuntime == 0) {
		curRuntime = ep.RuntimeMin
	}
	if ep.Watched && (!protect || curWatched == 0) {
		curWatched = 1
		if curWatchCount < 1 {
			curWatchCount = 1
		}
	}
	var ratingParam any
	if curRating.Valid {
		ratingParam = curRating.Int64
	}
	if ratingDB != nil && (!protect || !curRating.Valid) {
		ratingParam = *ratingDB
	}
	if sn := strings.TrimSpace(ep.ShortNote); sn != "" && (!protect || strings.TrimSpace(curShortNote) == "") {
		curShortNote = sn
	}
	var pIaS, pIaE any
	if curIaS.Valid {
		pIaS = curIaS.Int64
	}
	if curIaE.Valid {
		pIaE = curIaE.Int64
	}
	if ep.InsertAfter != nil {
		if !protect || (!curIaS.Valid && !curIaE.Valid) {
			pIaS = ep.InsertAfter.Season
			pIaE = ep.InsertAfter.Episode
			curIaLabel = strings.TrimSpace(ep.InsertAfter.Label)
		} else if strings.TrimSpace(curIaLabel) == "" && strings.TrimSpace(ep.InsertAfter.Label) != "" {
			curIaLabel = strings.TrimSpace(ep.InsertAfter.Label)
		}
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE episodes SET title=?, synopsis=?, air_date=?, runtime_min=?, watched=?, watch_count=?,
		rating=?, short_note=?, insert_after_season=?, insert_after_episode=?, insert_after_label=?,
		deleted_at=NULL, updated_at=? WHERE id=?`,
		curTitle, curSynopsis, curAirDate, curRuntime, curWatched, curWatchCount,
		ratingParam, curShortNote, pIaS, pIaE, curIaLabel, now, epID,
	)
	return epID, err
}

func (s *Store) UpsertSeasonBatch(ctx context.Context, workID string, in SeasonInput) (*SeasonDTO, map[int]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := NowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()

	var kind string
	if err := tx.QueryRowContext(ctx, `SELECT kind FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&kind); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil, ErrNotFound("作品不存在")
		}
		return nil, nil, err
	}
	if kind != "series" {
		return nil, nil, ErrBadRequest("NOT_SERIES", "只有剧集支持季与分集编排")
	}
	seasonID, err := s.upsertSeasonTx(ctx, tx, workID, in, now)
	if err != nil {
		return nil, nil, err
	}
	epMap := map[int]string{}
	rows, err := tx.QueryContext(ctx, `SELECT id, episode_number FROM episodes WHERE season_id=? AND deleted_at IS NULL`, seasonID)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var eid string
		var num int
		if err := rows.Scan(&eid, &num); err == nil {
			epMap[num] = eid
		}
	}
	rows.Close()

	if err := s.rebuildWorkFTSTx(ctx, tx, workID); err != nil {
		return nil, nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, err
	}
	w, err := s.GetWorkDetail(ctx, workID)
	if err != nil {
		return nil, nil, err
	}
	for i := range w.Seasons {
		if w.Seasons[i].ID == seasonID {
			return &w.Seasons[i], epMap, nil
		}
	}
	return nil, epMap, ErrNotFound("季不存在")
}

func (s *Store) PatchWork(ctx context.Context, workID string, in PatchWorkInput) (*WorkDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var workKind, title, origTitle, sortTitle, aliasesJSON, region, genresJSON, synopsis, status, shortReview, tagsJSON string
	var posterToneJSON, posterAccent, activeEpID string
	var tmdbID, imdbID, doubanID, bangumiID, defAud, defSub string
	var year, runtimeMin, watchCount int
	var rating sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT kind, title, original_title, sort_title, aliases_json, year, region, genres_json,
		       runtime_min, synopsis, poster_tone_json, poster_accent, status, rating, short_review, tags_json,
		       tmdb_id, imdb_id, douban_id, bangumi_id, watch_count, default_audio_lang, default_sub_lang, COALESCE(active_episode_id,'')
		FROM works WHERE id=? AND deleted_at IS NULL`, workID,
	).Scan(
		&workKind, &title, &origTitle, &sortTitle, &aliasesJSON, &year, &region, &genresJSON,
		&runtimeMin, &synopsis, &posterToneJSON, &posterAccent, &status, &rating, &shortReview, &tagsJSON,
		&tmdbID, &imdbID, &doubanID, &bangumiID, &watchCount, &defAud, &defSub, &activeEpID,
	)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("作品不存在")
	}
	if err != nil {
		return nil, err
	}

	protect := in.FillEmptyOnly && !in.ForceOverwrite

	titleChanged := false
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" && (!protect || strings.TrimSpace(title) == "") {
		title = strings.TrimSpace(*in.Title)
		titleChanged = true
	}
	if in.OriginalTitle != nil && (!protect || strings.TrimSpace(origTitle) == "") {
		origTitle = strings.TrimSpace(*in.OriginalTitle)
	}
	if in.SortTitle != nil && strings.TrimSpace(*in.SortTitle) != "" && (!protect || strings.TrimSpace(sortTitle) == "") {
		sortTitle = strings.TrimSpace(*in.SortTitle)
	} else if titleChanged {
		sortTitle = ComputeSortTitle(title, origTitle)
	}
	if in.Aliases != nil && (!protect || len(unmarshalStringSlice(aliasesJSON)) == 0) {
		aliasesJSON = marshalJSON(nonNilSlice(*in.Aliases))
	}
	if in.Year != nil && (!protect || year == 0) {
		year = *in.Year
	}
	if in.Region != nil && (!protect || strings.TrimSpace(region) == "") {
		region = strings.TrimSpace(*in.Region)
	}
	if in.Genres != nil && (!protect || len(unmarshalStringSlice(genresJSON)) == 0) {
		genresJSON = marshalJSON(nonNilSlice(*in.Genres))
	}
	if in.RuntimeMin != nil && (!protect || runtimeMin == 0) {
		runtimeMin = *in.RuntimeMin
	}
	if in.Synopsis != nil && (!protect || strings.TrimSpace(synopsis) == "") {
		synopsis = strings.TrimSpace(*in.Synopsis)
	}
	if in.PosterTone != nil && (*in.PosterTone)[0] != "" && (!protect || posterToneJSON == "" || posterToneJSON == `["#1c202c","#3a4259","#0f1118"]`) {
		posterToneJSON = marshalJSON(*in.PosterTone)
	}
	if in.PosterAccent != nil && strings.TrimSpace(*in.PosterAccent) != "" && (!protect || posterAccent == "" || posterAccent == "#d96846") {
		posterAccent = strings.TrimSpace(*in.PosterAccent)
	}
	if in.Status != nil && !protect {
		st := strings.TrimSpace(*in.Status)
		if st != "want" && st != "watching" && st != "watched" && st != "dropped" {
			return nil, ErrBadRequest("INVALID_STATUS", "无效状态")
		}
		status = st
		if st == "watched" && watchCount == 0 {
			watchCount = 1
		}
	}
	var ratingParam any
	if rating.Valid {
		ratingParam = rating.Int64
	}
	if in.ClearRating && !protect {
		ratingParam = nil
	} else if in.Rating != nil && (!protect || !rating.Valid) {
		rDB, err := StarsToDB(in.Rating)
		if err != nil {
			return nil, err
		}
		ratingParam = *rDB
	}
	if in.ShortReview != nil && (!protect || strings.TrimSpace(shortReview) == "") {
		shortReview = strings.TrimSpace(*in.ShortReview)
	}
	if in.Tags != nil && (!protect || len(unmarshalStringSlice(tagsJSON)) == 0) {
		tagsJSON = marshalJSON(nonNilSlice(*in.Tags))
	}
	if in.ExternalIDs != nil {
		applyExt := func(cur string, ptr *string) string {
			if ptr == nil {
				return cur
			}
			v := strings.TrimSpace(*ptr)
			if protect {
				if cur == "" && v != "" {
					return v
				}
				return cur
			}
			return v
		}
		tmdbID = applyExt(tmdbID, in.ExternalIDs.TMDB)
		imdbID = applyExt(imdbID, in.ExternalIDs.IMDb)
		doubanID = applyExt(doubanID, in.ExternalIDs.Douban)
		bangumiID = applyExt(bangumiID, in.ExternalIDs.Bangumi)
	}
	if in.DefaultAudioPref != nil && (!protect || strings.TrimSpace(defAud) == "") {
		defAud = strings.TrimSpace(*in.DefaultAudioPref)
	}
	if in.DefaultSubPref != nil && (!protect || strings.TrimSpace(defSub) == "") {
		defSub = strings.TrimSpace(*in.DefaultSubPref)
	}

	now := NowUTC()
	_, err = tx.ExecContext(ctx, `
		UPDATE works SET
			title=?, original_title=?, sort_title=?, aliases_json=?, year=?, region=?, genres_json=?,
			runtime_min=?, synopsis=?, poster_tone_json=?, poster_accent=?, status=?, rating=?, short_review=?, tags_json=?,
			tmdb_id=?, imdb_id=?, douban_id=?, bangumi_id=?, watch_count=?,
			default_audio_lang=?, default_sub_lang=?, updated_at=?
		WHERE id=?`,
		title, origTitle, sortTitle, aliasesJSON, year, region, genresJSON,
		runtimeMin, synopsis, posterToneJSON, posterAccent, status, ratingParam, shortReview, tagsJSON,
		tmdbID, imdbID, doubanID, bangumiID, watchCount, defAud, defSub, now, workID,
	)
	if err != nil {
		return nil, err
	}

	if in.Credits != nil {
		allowCredits := true
		if protect {
			var cnt int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM work_credits WHERE work_id=?`, workID).Scan(&cnt); err == nil && cnt > 0 {
				allowCredits = false
			}
		}
		if allowCredits {
			if err := s.replaceCreditsTx(ctx, tx, workID, *in.Credits, now); err != nil {
				return nil, err
			}
		}
	}
	if in.HiddenFromContinue != nil && !protect {
		hv := 0
		if *in.HiddenFromContinue {
			hv = 1
		}
		res, _ := tx.ExecContext(ctx, `UPDATE playback_states SET hidden_from_continue=?, updated_at=? WHERE work_id=?`, hv, now, workID)
		if n, _ := res.RowsAffected(); n == 0 && hv == 1 {
			if workKind == "movie" {
				_, _ = tx.ExecContext(ctx, `INSERT INTO playback_states(id, work_id, hidden_from_continue, updated_at) VALUES (?,?,1,?)`, NewID("pbs_", 6), workID, now)
			} else if activeEpID != "" {
				_, _ = tx.ExecContext(ctx, `INSERT INTO playback_states(id, work_id, episode_id, hidden_from_continue, updated_at) VALUES (?,?,?,1,?)`, NewID("pbs_", 6), workID, activeEpID, now)
			}
		}
	}

	if err := s.rebuildWorkFTSTx(ctx, tx, workID); err != nil {
		return nil, err
	}
	if titleChanged {
		if err := s.rebuildHighlightsFTSForWorkTx(ctx, tx, workID, title); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, workID)
}

func (s *Store) UpdateWorkArtwork(ctx context.Context, workID, kind, relPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	col := "poster_path"
	if kind == "backdrop" {
		col = "backdrop_path"
	} else if kind != "poster" {
		return ErrBadRequest("INVALID_ARTWORK", "封面类型须为 poster 或 backdrop")
	}
	res, err := s.db.ExecContext(ctx, fmt.Sprintf(`UPDATE works SET %s=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, col), relPath, NowUTC(), workID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound("作品不存在")
	}
	return nil
}

func (s *Store) UpdateEpisodeStill(ctx context.Context, episodeID, relPath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `UPDATE episodes SET still_path=?, updated_at=? WHERE id=? AND deleted_at IS NULL`, relPath, NowUTC(), episodeID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound("单集不存在")
	}
	return nil
}

func (s *Store) PatchSeason(ctx context.Context, seasonID string, in PatchSeasonInput) (*WorkDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var workID, title, synopsis, status, shortReview, defAud, defSub string
	var seasonNum, year, watchCount int
	var rating sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT work_id, season_number, title, synopsis, year, status, rating, short_review, watch_count, default_audio_lang, default_sub_lang
		FROM seasons WHERE id=? AND deleted_at IS NULL`, seasonID,
	).Scan(&workID, &seasonNum, &title, &synopsis, &year, &status, &rating, &shortReview, &watchCount, &defAud, &defSub)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("季不存在")
	}
	if err != nil {
		return nil, err
	}
	protect := in.FillEmptyOnly && !in.ForceOverwrite
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" && (!protect || isPlaceholderSeasonTitle(title, seasonNum)) {
		title = strings.TrimSpace(*in.Title)
	}
	if in.Synopsis != nil && (!protect || strings.TrimSpace(synopsis) == "") {
		synopsis = strings.TrimSpace(*in.Synopsis)
	}
	if in.Year != nil && (!protect || year == 0) {
		year = *in.Year
	}
	if in.Status != nil && !protect {
		st := strings.TrimSpace(*in.Status)
		if st != "want" && st != "watching" && st != "watched" && st != "dropped" {
			return nil, ErrBadRequest("INVALID_STATUS", "无效的分季状态")
		}
		status = st
		if st == "watched" && watchCount < 1 {
			watchCount = 1
		}
	}
	var ratingParam any
	if rating.Valid {
		ratingParam = rating.Int64
	}
	if in.ClearRating && !protect {
		ratingParam = nil
	} else if in.Rating != nil && (!protect || !rating.Valid) {
		rDB, err := StarsToDB(in.Rating)
		if err != nil {
			return nil, err
		}
		ratingParam = *rDB
	}
	if in.ShortReview != nil && (!protect || strings.TrimSpace(shortReview) == "") {
		shortReview = strings.TrimSpace(*in.ShortReview)
	}
	if in.DefaultAudioLang != nil && (!protect || strings.TrimSpace(defAud) == "") {
		defAud = strings.TrimSpace(*in.DefaultAudioLang)
	}
	if in.DefaultSubLang != nil && (!protect || strings.TrimSpace(defSub) == "") {
		defSub = strings.TrimSpace(*in.DefaultSubLang)
	}
	_, err = s.db.ExecContext(ctx, `
		UPDATE seasons SET title=?, synopsis=?, year=?, status=?, rating=?, short_review=?, watch_count=?,
		default_audio_lang=?, default_sub_lang=?, updated_at=? WHERE id=?`,
		title, synopsis, year, status, ratingParam, shortReview, watchCount, defAud, defSub, NowUTC(), seasonID,
	)
	if err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, workID)
}

func (s *Store) PatchEpisode(ctx context.Context, episodeID string, in PatchEpisodeInput) (*WorkDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var workID, seasonID, title, synopsis, airDate, shortNote, iaLabel string
	var seasonNum, epNum, runtimeMin, watched, watchCount int
	var rating, iaS, iaE sql.NullInt64
	err = tx.QueryRowContext(ctx, `
		SELECT work_id, season_id, season_number, episode_number, title, synopsis, air_date, runtime_min,
		       watched, watch_count, rating, short_note, insert_after_season, insert_after_episode, insert_after_label
		FROM episodes WHERE id=? AND deleted_at IS NULL`, episodeID,
	).Scan(&workID, &seasonID, &seasonNum, &epNum, &title, &synopsis, &airDate, &runtimeMin,
		&watched, &watchCount, &rating, &shortNote, &iaS, &iaE, &iaLabel)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("单集不存在")
	}
	if err != nil {
		return nil, err
	}

	protect := in.FillEmptyOnly && !in.ForceOverwrite
	if in.Title != nil && strings.TrimSpace(*in.Title) != "" && (!protect || isPlaceholderEpisodeTitle(title, seasonNum, epNum)) {
		title = strings.TrimSpace(*in.Title)
	}
	if in.Synopsis != nil && (!protect || strings.TrimSpace(synopsis) == "") {
		synopsis = strings.TrimSpace(*in.Synopsis)
	}
	if in.AirDate != nil && (!protect || strings.TrimSpace(airDate) == "") {
		airDate = strings.TrimSpace(*in.AirDate)
	}
	if in.RuntimeMin != nil && (!protect || runtimeMin == 0) {
		runtimeMin = *in.RuntimeMin
	}
	if in.Watched != nil && !protect {
		if *in.Watched {
			watched = 1
			if watchCount < 1 {
				watchCount = 1
			}
		} else {
			watched = 0
		}
	}
	var ratingParam any
	if rating.Valid {
		ratingParam = rating.Int64
	}
	if in.ClearRating && !protect {
		ratingParam = nil
	} else if in.Rating != nil && (!protect || !rating.Valid) {
		rDB, err := StarsToDB(in.Rating)
		if err != nil {
			return nil, err
		}
		ratingParam = *rDB
	}
	if in.ShortNote != nil && (!protect || strings.TrimSpace(shortNote) == "") {
		shortNote = strings.TrimSpace(*in.ShortNote)
	}
	var pIaS, pIaE any
	if iaS.Valid {
		pIaS = iaS.Int64
	}
	if iaE.Valid {
		pIaE = iaE.Int64
	}
	if in.ClearInsertAfter && !protect {
		pIaS = nil
		pIaE = nil
		iaLabel = ""
	} else if in.InsertAfter != nil {
		if !protect || (!iaS.Valid && !iaE.Valid) {
			pIaS = in.InsertAfter.Season
			pIaE = in.InsertAfter.Episode
			iaLabel = strings.TrimSpace(in.InsertAfter.Label)
		} else if strings.TrimSpace(iaLabel) == "" && strings.TrimSpace(in.InsertAfter.Label) != "" {
			iaLabel = strings.TrimSpace(in.InsertAfter.Label)
		}
	}

	now := NowUTC()
	_, err = tx.ExecContext(ctx, `
		UPDATE episodes SET title=?, synopsis=?, air_date=?, runtime_min=?, watched=?, watch_count=?,
		rating=?, short_note=?, insert_after_season=?, insert_after_episode=?, insert_after_label=?, updated_at=?
		WHERE id=?`,
		title, synopsis, airDate, runtimeMin, watched, watchCount, ratingParam, shortNote, pIaS, pIaE, iaLabel, now, episodeID,
	)
	if err != nil {
		return nil, err
	}
	if in.Watched != nil {
		if err := s.recomputeSeriesStatusTx(ctx, tx, workID, seasonID, seasonNum, now); err != nil {
			return nil, err
		}
	}
	if err := s.rebuildWorkFTSTx(ctx, tx, workID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, workID)
}

func (s *Store) MarkEpisodesUpTo(ctx context.Context, seasonID string, epNum int) (*WorkDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var workID string
	var seasonNum int
	if err := tx.QueryRowContext(ctx, `SELECT work_id, season_number FROM seasons WHERE id=? AND deleted_at IS NULL`, seasonID).Scan(&workID, &seasonNum); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("季不存在")
		}
		return nil, err
	}
	now := NowUTC()
	_, err = tx.ExecContext(ctx, `
		UPDATE episodes SET watched=1, watch_count=CASE WHEN watch_count<1 THEN 1 ELSE watch_count END, updated_at=?
		WHERE season_id=? AND episode_number <= ? AND deleted_at IS NULL`, now, seasonID, epNum)
	if err != nil {
		return nil, err
	}
	if err := s.recomputeSeriesStatusTx(ctx, tx, workID, seasonID, seasonNum, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, workID)
}

func (s *Store) MarkSeasonWatched(ctx context.Context, seasonID string, watched bool) (*WorkDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var workID string
	var seasonNum int
	if err := tx.QueryRowContext(ctx, `SELECT work_id, season_number FROM seasons WHERE id=? AND deleted_at IS NULL`, seasonID).Scan(&workID, &seasonNum); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("季不存在")
		}
		return nil, err
	}
	now := NowUTC()
	if watched {
		_, err = tx.ExecContext(ctx, `
			UPDATE episodes SET watched=1, watch_count=CASE WHEN watch_count<1 THEN 1 ELSE watch_count END, updated_at=?
			WHERE season_id=? AND deleted_at IS NULL`, now, seasonID)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE seasons SET status='watched', watch_count=CASE WHEN watch_count<1 THEN 1 ELSE watch_count END, updated_at=? WHERE id=?`, now, seasonID)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE episodes SET watched=0, updated_at=? WHERE season_id=? AND deleted_at IS NULL`, now, seasonID)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `UPDATE seasons SET status='want', updated_at=? WHERE id=?`, now, seasonID)
	}
	if err != nil {
		return nil, err
	}
	if err := s.recomputeSeriesStatusTx(ctx, tx, workID, seasonID, seasonNum, now); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetWorkDetail(ctx, workID)
}

// recomputeSeriesStatusTx rolls up episode watch states to season status (all seasons incl. Season 0)
// and regular episodes (season_number >= 1) to parent series status (including demotion back to 'want').
func (s *Store) recomputeSeriesStatusTx(ctx context.Context, tx *sql.Tx, workID, seasonID string, seasonNum int, now string) error {
	var total, watched int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(watched),0) FROM episodes WHERE season_id=? AND deleted_at IS NULL`, seasonID).Scan(&total, &watched)
	if total > 0 {
		newSeaStatus := "want"
		if watched == total {
			newSeaStatus = "watched"
		} else if watched > 0 {
			newSeaStatus = "watching"
		}
		_, _ = tx.ExecContext(ctx, `UPDATE seasons SET status=?, watch_count=CASE WHEN ?='watched' AND watch_count<1 THEN 1 ELSE watch_count END, updated_at=? WHERE id=?`, newSeaStatus, newSeaStatus, now, seasonID)
	}

	if seasonNum <= 0 {
		return nil
	}
	var regTotal, regWatched int
	_ = tx.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(watched),0) FROM episodes WHERE work_id=? AND season_number>=1 AND deleted_at IS NULL`, workID).Scan(&regTotal, &regWatched)
	if regTotal > 0 {
		var curStatus string
		_ = tx.QueryRowContext(ctx, `SELECT status FROM works WHERE id=?`, workID).Scan(&curStatus)
		if regWatched == regTotal {
			_, _ = tx.ExecContext(ctx, `UPDATE works SET status='watched', watch_count=CASE WHEN watch_count<1 THEN 1 ELSE watch_count END, updated_at=? WHERE id=?`, now, workID)
		} else if regWatched > 0 && curStatus != "dropped" {
			_, _ = tx.ExecContext(ctx, `UPDATE works SET status='watching', updated_at=? WHERE id=?`, now, workID)
		} else if regWatched == 0 && curStatus != "dropped" {
			_, _ = tx.ExecContext(ctx, `UPDATE works SET status='want', updated_at=? WHERE id=?`, now, workID)
		}
	}
	return nil
}

func (s *Store) ListWorks(ctx context.Context, f WorkFilter) ([]WorkDTO, error) {
	where := []string{"w.deleted_at IS NULL"}
	args := []any{}

	if f.Kind == "movie" || f.Kind == "series" {
		where = append(where, "w.kind = ?")
		args = append(args, f.Kind)
	}
	if f.Status != "" && f.Status != "all" {
		where = append(where, "w.status = ?")
		args = append(args, f.Status)
	}
	if f.Region != "" {
		where = append(where, "w.region = ?")
		args = append(args, f.Region)
	}
	if f.CollectionID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM collection_items ci WHERE ci.work_id = w.id AND ci.collection_id = ?)")
		args = append(args, f.CollectionID)
	}
	if f.PersonID != "" {
		where = append(where, "EXISTS (SELECT 1 FROM work_credits wc WHERE wc.work_id = w.id AND wc.person_id = ?)")
		args = append(args, f.PersonID)
	}

	querySQL := `SELECT w.id FROM works w WHERE ` + strings.Join(where, " AND ") + ` ORDER BY w.created_at DESC`
	rows, err := s.db.QueryContext(ctx, querySQL, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	// Optional keyword filter via FTS5 / LIKE
	var qSet map[string]bool
	if q := strings.TrimSpace(f.Query); q != "" {
		matched, err := s.searchWorkIDs(ctx, q, 2000)
		if err != nil {
			return nil, err
		}
		qSet = map[string]bool{}
		for _, id := range matched {
			qSet[id] = true
		}
	}

	out := make([]WorkDTO, 0, len(ids))
	for _, id := range ids {
		if qSet != nil && !qSet[id] {
			continue
		}
		w, err := s.loadWork(ctx, id, false)
		if err != nil || w == nil {
			continue
		}
		if !matchesWorkPostFilter(w, f) {
			continue
		}
		out = append(out, *w)
	}

	sortWorks(out, f.Sort)
	return out, nil
}

func matchesWorkPostFilter(w *WorkDTO, f WorkFilter) bool {
	if f.Genre != "" && !containsString(w.Genres, f.Genre) {
		return false
	}
	if f.Tag != "" && !containsString(w.Tags, f.Tag) {
		return false
	}
	switch f.Preset {
	case "under120":
		if !(w.Status == "want" && w.RuntimeMin > 0 && w.RuntimeMin <= 120 && w.HasMedia) {
			return false
		}
	case "archiveWant":
		if !(!w.HasMedia && w.Status == "want") {
			return false
		}
	case "noSub":
		if !(w.HasMedia && !w.HasZhSub) {
			return false
		}
	case "releasable":
		if !(w.Status == "watched" && w.HasMedia && w.TotalSizeGB >= 10) {
			return false
		}
	}
	switch f.Quality {
	case "4k":
		if w.Media == nil || !strings.Contains(strings.ToUpper(w.Media.Resolution), "4K") {
			return false
		}
	case "hdr":
		if w.Media == nil || w.Media.HDRType == "sdr" {
			return false
		}
	case "archive":
		if w.HasMedia {
			return false
		}
	}
	return true
}

func sortWorks(list []WorkDTO, sortKey string) {
	switch sortKey {
	case "rating":
		sort.SliceStable(list, func(i, j int) bool {
			ri, rj := 0.0, 0.0
			if list[i].Rating != nil {
				ri = *list[i].Rating
			}
			if list[j].Rating != nil {
				rj = *list[j].Rating
			}
			if ri != rj {
				return ri > rj
			}
			return list[i].SortTitle < list[j].SortTitle
		})
	case "year":
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].Year != list[j].Year {
				return list[i].Year > list[j].Year
			}
			return list[i].SortTitle < list[j].SortTitle
		})
	case "size":
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].TotalSizeGB != list[j].TotalSizeGB {
				return list[i].TotalSizeGB > list[j].TotalSizeGB
			}
			return list[i].SortTitle < list[j].SortTitle
		})
	case "recent":
		sort.SliceStable(list, func(i, j int) bool {
			return list[i].CreatedAt > list[j].CreatedAt
		})
	default: // sort_title
		sort.SliceStable(list, func(i, j int) bool {
			return strings.ToLower(list[i].SortTitle) < strings.ToLower(list[j].SortTitle)
		})
	}
}

func (s *Store) GetWorkDetail(ctx context.Context, workID string) (*WorkDTO, error) {
	w, err := s.loadWork(ctx, workID, true)
	if err != nil {
		return nil, err
	}
	if w == nil {
		return nil, ErrNotFound("作品不存在")
	}
	return w, nil
}

func (s *Store) loadWork(ctx context.Context, workID string, includeSeasons bool) (*WorkDTO, error) {
	var w WorkDTO
	var aliasesJSON, genresJSON, tagsJSON, toneJSON string
	var posterPath, backdropPath string
	var rating sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, kind, title, original_title, sort_title, aliases_json, year, region, genres_json,
		       runtime_min, synopsis, poster_path, backdrop_path, poster_tone_json, poster_accent,
		       status, rating, short_review, tags_json, tmdb_id, imdb_id, douban_id, bangumi_id,
		       watch_count, default_audio_lang, default_sub_lang, active_episode_id, created_at, updated_at
		FROM works WHERE id=? AND deleted_at IS NULL`, workID,
	).Scan(
		&w.ID, &w.Kind, &w.Title, &w.OriginalTitle, &w.SortTitle, &aliasesJSON, &w.Year, &w.Region, &genresJSON,
		&w.RuntimeMin, &w.Synopsis, &posterPath, &backdropPath, &toneJSON, &w.PosterAccent,
		&w.Status, &rating, &w.ShortReview, &tagsJSON, &w.ExternalIDs.TMDB, &w.ExternalIDs.IMDb,
		&w.ExternalIDs.Douban, &w.ExternalIDs.Bangumi, &w.WatchCount,
		&w.DefaultAudioPref, &w.DefaultSubPref, &w.ActiveEpisodeID, &w.CreatedAt, &w.UpdatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	w.Aliases = unmarshalStringSlice(aliasesJSON)
	w.Genres = unmarshalStringSlice(genresJSON)
	w.Tags = unmarshalStringSlice(tagsJSON)
	w.PosterTone = unmarshalTone(toneJSON)
	if rating.Valid {
		v := int(rating.Int64)
		w.Rating = DBToStars(&v)
	}
	if posterPath != "" {
		w.PosterURL = s.prefixURL("/api/artwork/" + posterPath)
	}
	if backdropPath != "" {
		w.BackdropURL = s.prefixURL("/api/artwork/" + backdropPath)
	} else if w.PosterURL != "" {
		w.BackdropURL = w.PosterURL
	}

	// Credits
	w.Credits = s.loadWorkCredits(ctx, w.ID)

	if w.Kind == "movie" {
		if mf, _ := s.loadMediaInfo(ctx, w.ID, ""); mf != nil {
			w.HasMedia = true
			w.Media = mf
			w.TotalSizeGB = mf.FileSizeGB
			w.HasZhSub = mf.HasZhSub
		}
		var posMs int64
		var rew, hid int
		if err := s.db.QueryRowContext(ctx, `SELECT position_ms, is_rewatching, hidden_from_continue FROM playback_states WHERE work_id=? AND episode_id IS NULL`, w.ID).Scan(&posMs, &rew, &hid); err == nil {
			w.ActiveProgressSec = int(posMs / 1000)
			w.IsRewatching = rew == 1
			w.HiddenFromContinue = hid == 1
		}
	} else {
		// Aggregate media size & presence across active episodes
		var totalBytes int64
		var mfCount int
		_ = s.db.QueryRowContext(ctx, `
			SELECT COUNT(*), COALESCE(SUM(m.size_bytes),0)
			FROM media_files m JOIN episodes e ON e.id = m.episode_id AND e.deleted_at IS NULL
			WHERE m.work_id=? AND m.status='active'`, w.ID).Scan(&mfCount, &totalBytes)
		w.HasMedia = mfCount > 0
		w.TotalSizeGB = FormatGB(totalBytes)

		// Best sample media spec for series card display
		var sampleEpID string
		_ = s.db.QueryRowContext(ctx, `
			SELECT m.episode_id FROM media_files m JOIN episodes e ON e.id = m.episode_id AND e.deleted_at IS NULL
			WHERE m.work_id=? AND m.status='active'
			ORDER BY m.height DESC, m.size_bytes DESC LIMIT 1`, w.ID).Scan(&sampleEpID)
		if sampleEpID != "" {
			if mf, _ := s.loadMediaInfo(ctx, w.ID, sampleEpID); mf != nil {
				mfCopy := *mf
				mfCopy.FileSizeGB = w.TotalSizeGB
				mfCopy.SizeBytes = totalBytes
				w.Media = &mfCopy
				w.HasZhSub = s.seriesHasZhSub(ctx, w.ID)
				w.Media.HasZhSub = w.HasZhSub
			}
		}

		// Latest episode playback state
		var posMs int64
		var epID string
		var rew, hid int
		if err := s.db.QueryRowContext(ctx, `
			SELECT COALESCE(episode_id,''), position_ms, is_rewatching, hidden_from_continue
			FROM playback_states WHERE work_id=? ORDER BY updated_at DESC LIMIT 1`, w.ID,
		).Scan(&epID, &posMs, &rew, &hid); err == nil {
			if epID != "" {
				w.ActiveEpisodeID = epID
			}
			w.ActiveProgressSec = int(posMs / 1000)
			w.IsRewatching = rew == 1
			w.HiddenFromContinue = hid == 1
		}

		if includeSeasons {
			w.Seasons = s.loadSeasons(ctx, w.ID)
		}
	}
	return &w, nil
}

// seriesHasZhSub returns true only when every active episode with media has at least one non-forced Chinese subtitle.
func (s *Store) seriesHasZhSub(ctx context.Context, workID string) bool {
	type epMedia struct {
		epID, mfID string
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.episode_id, m.id
		FROM media_files m
		JOIN episodes e ON e.id = m.episode_id AND e.deleted_at IS NULL
		WHERE m.work_id=? AND m.status='active'`, workID)
	if err != nil {
		return false
	}
	var list []epMedia
	for rows.Next() {
		var item epMedia
		if rows.Scan(&item.epID, &item.mfID) == nil {
			list = append(list, item)
		}
	}
	rows.Close()
	if len(list) == 0 {
		return false
	}
	for _, item := range list {
		subRows, err := s.db.QueryContext(ctx, `
			SELECT language, display_label FROM media_subtitles
			WHERE work_id=? AND episode_id=? AND is_forced=0 AND (source='external' OR media_file_id=?)`,
			workID, item.epID, item.mfID)
		if err != nil {
			return false
		}
		foundZh := false
		for subRows.Next() {
			var lang, label string
			if subRows.Scan(&lang, &label) == nil && IsZhLang(lang, label) {
				foundZh = true
				break
			}
		}
		subRows.Close()
		if !foundZh {
			return false
		}
	}
	return true
}

// ResolveDefaultEpisode picks the best playable episode for a series when episodeId is omitted:
// active_episode_id (if playable) -> first unwatched playable regular episode -> first playable episode.
func (s *Store) ResolveDefaultEpisode(ctx context.Context, workID string) (string, error) {
	var activeEp string
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(active_episode_id,'') FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&activeEp)
	if activeEp != "" {
		var cnt int
		if s.db.QueryRowContext(ctx, `
			SELECT COUNT(*) FROM media_files m JOIN episodes e ON e.id = m.episode_id AND e.deleted_at IS NULL
			WHERE m.work_id=? AND m.episode_id=? AND m.status='active'`, workID, activeEp).Scan(&cnt) == nil && cnt > 0 {
			return activeEp, nil
		}
	}
	var epID string
	if err := s.db.QueryRowContext(ctx, `
		SELECT e.id FROM episodes e
		JOIN media_files m ON m.episode_id = e.id AND m.status='active'
		WHERE e.work_id=? AND e.deleted_at IS NULL AND e.watched=0
		ORDER BY CASE WHEN e.season_number=0 THEN 999999 ELSE e.season_number END ASC, e.episode_number ASC
		LIMIT 1`, workID).Scan(&epID); err == nil && epID != "" {
		return epID, nil
	}
	if err := s.db.QueryRowContext(ctx, `
		SELECT e.id FROM episodes e
		JOIN media_files m ON m.episode_id = e.id AND m.status='active'
		WHERE e.work_id=? AND e.deleted_at IS NULL
		ORDER BY CASE WHEN e.season_number=0 THEN 999999 ELSE e.season_number END ASC, e.episode_number ASC
		LIMIT 1`, workID).Scan(&epID); err == nil && epID != "" {
		return epID, nil
	}
	return "", ErrNotFound("该剧集当前为「仅档案」态，尚未绑定可播分集原件")
}

func (s *Store) loadWorkCredits(ctx context.Context, workID string) []WorkCreditDTO {
	rows, err := s.db.QueryContext(ctx, `
		SELECT wc.person_id, p.name, p.original_name, wc.role, wc.character
		FROM work_credits wc
		JOIN persons p ON p.id = wc.person_id
		WHERE wc.work_id = ?
		ORDER BY wc.sort_order ASC, wc.id ASC`, workID)
	if err != nil {
		return []WorkCreditDTO{}
	}
	defer rows.Close()
	out := []WorkCreditDTO{}
	for rows.Next() {
		var c WorkCreditDTO
		if rows.Scan(&c.PersonID, &c.Name, &c.OriginalName, &c.Role, &c.Character) == nil {
			out = append(out, c)
		}
	}
	return out
}

func (s *Store) loadSeasons(ctx context.Context, workID string) []SeasonDTO {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, season_number, title, synopsis, year, poster_path, status, rating, short_review,
		       watch_count, default_audio_lang, default_sub_lang
		FROM seasons WHERE work_id=? AND deleted_at IS NULL
		ORDER BY CASE WHEN season_number = 0 THEN 999999 ELSE season_number END ASC`, workID)
	if err != nil {
		return []SeasonDTO{}
	}
	seasons := []SeasonDTO{}
	for rows.Next() {
		var sea SeasonDTO
		var posterPath string
		var rating sql.NullInt64
		if rows.Scan(&sea.ID, &sea.SeasonNumber, &sea.Title, &sea.Synopsis, &sea.Year, &posterPath,
			&sea.Status, &rating, &sea.ShortReview, &sea.WatchCount, &sea.DefaultAudioLang, &sea.DefaultSubLang) == nil {
			if rating.Valid {
				v := int(rating.Int64)
				sea.Rating = DBToStars(&v)
			}
			if posterPath != "" {
				sea.PosterURL = s.prefixURL("/api/artwork/" + posterPath)
			}
			sea.Episodes = []EpisodeDTO{}
			seasons = append(seasons, sea)
		}
	}
	rows.Close()

	for i := range seasons {
		epRows, err := s.db.QueryContext(ctx, `
			SELECT id, season_id, season_number, episode_number, title, synopsis, air_date, runtime_min,
			       still_path, watched, watch_count, rating, short_note,
			       insert_after_season, insert_after_episode, insert_after_label
			FROM episodes WHERE season_id=? AND deleted_at IS NULL
			ORDER BY episode_number ASC`, seasons[i].ID)
		if err != nil {
			continue
		}
		eps := []EpisodeDTO{}
		for epRows.Next() {
			var ep EpisodeDTO
			var stillPath string
			var watched int
			var rating, iaS, iaE sql.NullInt64
			var iaLabel string
			if epRows.Scan(&ep.ID, &ep.SeasonID, &ep.SeasonNumber, &ep.EpisodeNumber, &ep.Title,
				&ep.Synopsis, &ep.AirDate, &ep.RuntimeMin, &stillPath, &watched, &ep.WatchCount,
				&rating, &ep.ShortNote, &iaS, &iaE, &iaLabel) == nil {
				ep.Watched = watched == 1
				if rating.Valid {
					v := int(rating.Int64)
					ep.Rating = DBToStars(&v)
				}
				if stillPath != "" {
					ep.StillURL = s.prefixURL("/api/artwork/" + stillPath)
				}
				if iaS.Valid && iaE.Valid {
					ep.InsertAfter = &InsertAfterDTO{
						Season:  int(iaS.Int64),
						Episode: int(iaE.Int64),
						Label:   iaLabel,
					}
				}
				eps = append(eps, ep)
			}
		}
		epRows.Close()

		for j := range eps {
			var posMs int64
			if s.db.QueryRowContext(ctx, `SELECT position_ms FROM playback_states WHERE episode_id=?`, eps[j].ID).Scan(&posMs) == nil {
				eps[j].ProgressSec = int(posMs / 1000)
			}
			if mf, _ := s.loadMediaInfo(ctx, workID, eps[j].ID); mf != nil {
				eps[j].HasMedia = true
				eps[j].SpecLabel = mf.Resolution
				eps[j].Media = mf
				if eps[j].RuntimeMin == 0 && mf.DurationSec > 0 {
					eps[j].RuntimeMin = int(math.Round(mf.DurationSec / 60))
				}
			} else {
				eps[j].SpecLabel = "仅档案"
			}
		}
		seasons[i].Episodes = eps
	}
	return seasons
}

func (s *Store) loadMediaInfo(ctx context.Context, workID, episodeID string) (*MediaInfoDTO, error) {
	var mf MediaInfoDTO
	var durationMs, bitrateBps int64
	var width, height, bitDepth, fpsNum, fpsDen, hasSprite, normalized int
	var videoProfile string
	var row *sql.Row
	if episodeID == "" {
		row = s.db.QueryRowContext(ctx, `
			SELECT id, orig_filename, container, size_bytes, sha256, duration_ms, width, height,
			       video_codec, video_profile, bit_depth, hdr_type, fps_num, fps_den, bitrate_bps,
			       spec_label, prep_status, prep_error, has_sprite, normalized
			FROM media_files WHERE work_id=? AND episode_id IS NULL AND status='active' LIMIT 1`, workID)
	} else {
		row = s.db.QueryRowContext(ctx, `
			SELECT id, orig_filename, container, size_bytes, sha256, duration_ms, width, height,
			       video_codec, video_profile, bit_depth, hdr_type, fps_num, fps_den, bitrate_bps,
			       spec_label, prep_status, prep_error, has_sprite, normalized
			FROM media_files WHERE episode_id=? AND status='active' LIMIT 1`, episodeID)
	}
	err := row.Scan(
		&mf.MediaID, &mf.OrigFilename, &mf.Container, &mf.SizeBytes, &mf.SHA256, &durationMs,
		&width, &height, &mf.VideoCodec, &videoProfile, &bitDepth, &mf.HDRType, &fpsNum, &fpsDen,
		&bitrateBps, &mf.Resolution, &mf.PrepStatus, &mf.PrepError, &hasSprite, &normalized,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	mf.FileSizeGB = FormatGB(mf.SizeBytes)
	mf.DurationSec = float64(durationMs) / 1000.0
	mf.BitrateMbps = math.Round((float64(bitrateBps)/1_000_000.0)*10) / 10
	mf.HasSprite = hasSprite == 1
	mf.Normalized = normalized == 1
	if fpsDen > 0 && fpsNum > 0 {
		mf.FPS = math.Round((float64(fpsNum)/float64(fpsDen))*1000) / 1000
	}
	if mf.Resolution == "" {
		mf.Resolution = BuildSpecLabel(width, height, mf.HDRType)
	}
	if mf.VideoCodec != "" {
		codec := strings.ToUpper(mf.VideoCodec)
		if bitDepth > 8 {
			codec += fmt.Sprintf(" %d-bit", bitDepth)
		}
		if mf.FPS > 0 {
			codec += fmt.Sprintf(" · %.3gfps", mf.FPS)
		}
		mf.VideoCodec = codec
	}

	// Audio tracks
	mf.AudioTracks = []AudioTrackDTO{}
	if aRows, err := s.db.QueryContext(ctx, `
		SELECT id, stream_index, codec, language, title, display_label, channels, channel_layout, is_default
		FROM media_audio_tracks WHERE media_file_id=? ORDER BY stream_index ASC`, mf.MediaID); err == nil {
		for aRows.Next() {
			var a AudioTrackDTO
			var title, label, layout string
			var ch, def int
			if aRows.Scan(&a.ID, &a.Stream, &a.Codec, &a.Lang, &title, &label, &ch, &layout, &def) == nil {
				a.Default = def == 1
				if label != "" {
					a.Label = strings.ReplaceAll(label, "@@", "@")
				} else if title != "" {
					a.Label = title
				} else {
					a.Label = fmt.Sprintf("%s · %s", strings.ToUpper(a.Lang), strings.ToUpper(a.Codec))
				}
				if layout != "" {
					a.Channels = layout
				} else {
					a.Channels = fmt.Sprintf("%dch", ch)
				}
				mf.AudioTracks = append(mf.AudioTracks, a)
			}
		}
		aRows.Close()
	}

	// Subtitles (embedded for this media_file + external belonging to work/episode)
	mf.Subtitles = []SubtitleDTO{}
	var subRows *sql.Rows
	if episodeID == "" {
		subRows, err = s.db.QueryContext(ctx, `
			SELECT id, source, format, language, display_label, orig_encoding, offset_ms, is_default, is_forced
			FROM media_subtitles
			WHERE work_id=? AND episode_id IS NULL AND (source='external' OR media_file_id=?)
			ORDER BY is_default DESC, CASE WHEN source='external' THEN 0 ELSE 1 END, id ASC`, workID, mf.MediaID)
	} else {
		subRows, err = s.db.QueryContext(ctx, `
			SELECT id, source, format, language, display_label, orig_encoding, offset_ms, is_default, is_forced
			FROM media_subtitles
			WHERE work_id=? AND episode_id=? AND (source='external' OR media_file_id=?)
			ORDER BY is_default DESC, CASE WHEN source='external' THEN 0 ELSE 1 END, id ASC`, workID, episodeID, mf.MediaID)
	}
	if err == nil {
		for subRows.Next() {
			var sub SubtitleDTO
			var source string
			var offsetMs int64
			var def, forced int
			if subRows.Scan(&sub.ID, &source, &sub.Format, &sub.Lang, &sub.Label, &sub.OrigEnc, &offsetMs, &def, &forced) == nil {
				sub.External = source == "external"
				sub.Default = def == 1
				sub.Forced = forced == 1
				sub.OffsetSec = float64(offsetMs) / 1000.0
				if sub.Label == "" {
					sub.Label = fmt.Sprintf("%s (%s)", strings.ToUpper(sub.Lang), sub.Format)
				}
				if sub.Format != "PGS" && sub.Format != "VOBSUB" {
					sub.DownloadURL = s.prefixURL(fmt.Sprintf("/api/media/%s/subtitles/%s", mf.MediaID, sub.ID))
				}
				if !sub.Forced && IsZhLang(sub.Lang, sub.Label) {
					mf.HasZhSub = true
				}
				mf.Subtitles = append(mf.Subtitles, sub)
			}
		}
		subRows.Close()
	}

	// Chapters
	mf.Chapters = []ChapterDTO{}
	if cRows, err := s.db.QueryContext(ctx, `
		SELECT chapter_index, title, start_ms, end_ms, kind FROM media_chapters WHERE media_file_id=? ORDER BY start_ms ASC`, mf.MediaID); err == nil {
		for cRows.Next() {
			var c ChapterDTO
			var startMs, endMs int64
			if cRows.Scan(&c.Index, &c.Title, &startMs, &endMs, &c.Kind) == nil {
				c.StartSec = float64(startMs) / 1000.0
				c.EndSec = float64(endMs) / 1000.0
				mf.Chapters = append(mf.Chapters, c)
			}
		}
		cRows.Close()
	}

	// Check reusable public offline export
	var expProfile string
	if s.db.QueryRowContext(ctx, `
		SELECT profile_label FROM export_artifacts
		WHERE media_file_id=? AND public_reusable=1 AND status='ready' AND expires_at > ?
		ORDER BY created_at DESC LIMIT 1`, mf.MediaID, NowUTC()).Scan(&expProfile) == nil && expProfile != "" {
		mf.ReusableExportLabel = expProfile + " 可 L1 复用"
	}

	// Estimate default play tier
	mf.PlayTier = EstimateDefaultTier(mf.Container, mf.OrigFilename, mf.VideoCodec, mf.HDRType, bitDepth, mf.AudioTracks)
	return &mf, nil
}

func BuildSpecLabel(width, height int, hdrType string) string {
	res := "SD"
	switch {
	case width >= 3000 || height >= 2000:
		res = "4K"
	case width >= 1800 || height >= 1000:
		res = "1080p"
	case width >= 1200 || height >= 700:
		res = "720p"
	case height > 0:
		res = fmt.Sprintf("%dp", height)
	}
	switch hdrType {
	case "dv":
		return res + " DV"
	case "hdr10":
		return res + " HDR10"
	case "hlg":
		return res + " HLG"
	default:
		return res
	}
}

func IsBrowserNativeContainer(container, filename string) bool {
	c := strings.ToLower(container)
	if strings.Contains(c, "matroska") {
		return strings.EqualFold(filepath.Ext(filename), ".webm")
	}
	return strings.Contains(c, "mp4") || strings.Contains(c, "mov") || strings.Contains(c, "webm")
}

func EstimateDefaultTier(container, origFilename, codec, hdr string, bitDepth int, audios []AudioTrackDTO) string {
	vc := strings.ToLower(codec)
	if hdr != "" && hdr != "sdr" {
		return "L3"
	}
	isH264 := strings.Contains(vc, "h264") || strings.Contains(vc, "avc")
	if isH264 && bitDepth > 8 {
		return "L3"
	}
	isNativeVideo := isH264 || strings.Contains(vc, "hevc") || strings.Contains(vc, "vp9") || strings.Contains(vc, "av1")
	if !isNativeVideo {
		return "L3"
	}
	audioNative := true
	if len(audios) > 0 {
		ac := strings.ToLower(audios[0].Codec)
		audioNative = ac == "aac" || ac == "mp3"
	}
	if IsBrowserNativeContainer(container, origFilename) && audioNative && isH264 {
		return "L1"
	}
	return "L2"
}

// BatchWorks handles compact-table multi-select governance actions.
func (s *Store) BatchWorks(ctx context.Context, workIDs []string, action, value string) (map[string]any, error) {
	if len(workIDs) == 0 {
		return nil, ErrBadRequest("EMPTY_SELECTION", "请至少选择一部作品")
	}
	switch action {
	case "set_status":
		for _, id := range workIDs {
			st := value
			if _, err := s.PatchWork(ctx, id, PatchWorkInput{Status: &st}); err != nil {
				return nil, err
			}
		}
		return map[string]any{"updated": len(workIDs)}, nil
	case "add_tag":
		tag := strings.TrimSpace(value)
		if tag == "" {
			return nil, ErrBadRequest("EMPTY_TAG", "标签不能为空")
		}
		for _, id := range workIDs {
			w, err := s.loadWork(ctx, id, false)
			if err != nil || w == nil {
				continue
			}
			if !containsString(w.Tags, tag) {
				next := append(w.Tags, tag)
				_, _ = s.PatchWork(ctx, id, PatchWorkInput{Tags: &next})
			}
		}
		return map[string]any{"updated": len(workIDs)}, nil
	case "add_collection":
		if err := s.AddWorksToCollection(ctx, value, workIDs); err != nil {
			return nil, err
		}
		return map[string]any{"updated": len(workIDs)}, nil
	case "remove_collection":
		for _, id := range workIDs {
			_ = s.RemoveWorkFromCollection(ctx, value, id)
		}
		return map[string]any{"updated": len(workIDs)}, nil
	case "release_media":
		freedBytes, count, err := s.ReleaseWorksMedia(ctx, workIDs)
		if err != nil {
			return nil, err
		}
		return map[string]any{"released": count, "freedBytes": freedBytes, "freedGB": FormatGB(freedBytes)}, nil
	case "retry_prep":
		queued := 0
		for _, id := range workIDs {
			mIDs := s.activeMediaIDsForWork(ctx, id)
			for _, mid := range mIDs {
				if _, err := s.EnqueueJob(ctx, "preprocess", "media", mid, fmt.Sprintf(`{"mediaFileId":%q}`, mid)); err == nil {
					queued++
				}
			}
		}
		return map[string]any{"queued": queued}, nil
	default:
		return nil, ErrBadRequest("UNKNOWN_ACTION", "不支持的批量动作: "+action)
	}
}

func (s *Store) activeMediaIDsForWork(ctx context.Context, workID string) []string {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM media_files WHERE work_id=? AND status='active'`, workID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}

// ReleaseWorksMedia moves active video originals to data/trash/ and converts works to archive-only,
// preserving all metadata, ratings, watch logs, highlights, and external subtitles.
func (s *Store) ReleaseWorksMedia(ctx context.Context, workIDs []string) (int64, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var totalFreed int64
	var released int
	now := NowUTC()
	retentionDays := s.GetIntSetting(ctx, "trash_retention_days", 14)
	expiresAt := time.Now().UTC().Add(time.Duration(retentionDays) * 24 * time.Hour).Format(time.RFC3339)

	for _, wid := range workIDs {
		var workTitle string
		if err := s.db.QueryRowContext(ctx, `SELECT title FROM works WHERE id=? AND deleted_at IS NULL`, wid).Scan(&workTitle); err != nil {
			continue
		}
		rows, err := s.db.QueryContext(ctx, `
			SELECT id, COALESCE(episode_id,''), rel_path, orig_filename, size_bytes, spec_label, sprite_vtt_path
			FROM media_files WHERE work_id=? AND status='active'`, wid)
		if err != nil {
			continue
		}
		type mRow struct {
			id, epID, relPath, origName, spec, spritePath string
			size                                          int64
		}
		var list []mRow
		for rows.Next() {
			var r mRow
			if rows.Scan(&r.id, &r.epID, &r.relPath, &r.origName, &r.size, &r.spec, &r.spritePath) == nil {
				list = append(list, r)
			}
		}
		rows.Close()
		if len(list) == 0 {
			continue
		}

		for _, r := range list {
			trashID := NewID("tr_", 6)
			srcAbs := filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(r.relPath))
			trashRel := filepath.ToSlash(filepath.Join(trashID, filepath.Base(r.relPath)))
			dstAbs := filepath.Join(s.cfg.TrashDir(), filepath.FromSlash(trashRel))
			if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
				return totalFreed, released, err
			}
			if _, err := os.Stat(srcAbs); err == nil {
				if err := os.Rename(srcAbs, dstAbs); err != nil {
					return totalFreed, released, fmt.Errorf("move media to trash: %w", err)
				}
			}

			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				return totalFreed, released, err
			}
			_, err = tx.ExecContext(ctx, `UPDATE media_files SET status='trashed', rel_path=?, updated_at=? WHERE id=?`, trashRel, now, r.id)
			if err != nil {
				tx.Rollback()
				return totalFreed, released, err
			}
			// Keep external subtitles & offsets intact; detach media_file_id only.
			_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET media_file_id=NULL WHERE media_file_id=? AND source='external'`, r.id)
			_, _ = tx.ExecContext(ctx, `DELETE FROM media_subtitles WHERE media_file_id=? AND source='embedded'`, r.id)
			_, _ = tx.ExecContext(ctx, `UPDATE playback_states SET position_ms=0, updated_at=? WHERE work_id=? AND COALESCE(episode_id,'')=?`, now, wid, r.epID)
			_, _ = tx.ExecContext(ctx, `UPDATE external_tokens SET revoked_at=? WHERE media_file_id=? AND revoked_at IS NULL`, now, r.id)

			label := fmt.Sprintf("%s · %s 原件（已转为仅档案）", workTitle, r.spec)
			originNote := fmt.Sprintf("原归属《%s》· 评分、多刷日志、原画高光与外挂字幕全部保留", workTitle)
			_, err = tx.ExecContext(ctx, `
				INSERT INTO trash_items(id, entity_type, entity_id, work_id, title, origin_note, trash_rel_path, original_rel_path, size_bytes, deleted_at, expires_at)
				VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
				trashID, "media_release", r.id, wid, label, originNote, trashRel, r.relPath, r.size, now, expiresAt,
			)
			if err != nil {
				tx.Rollback()
				return totalFreed, released, err
			}
			if err := tx.Commit(); err != nil {
				return totalFreed, released, err
			}
			// Clean derived sprite & export caches for released media
			_ = os.RemoveAll(filepath.Join(s.cfg.SpritesDir(), r.id))
			s.cleanupExportsForMedia(ctx, r.id)

			totalFreed += r.size
			released++
		}
	}
	return totalFreed, released, nil
}

func (s *Store) SoftDeleteWork(ctx context.Context, workID string) error {
	// First release any active media to trash, then soft-delete the work record.
	if _, _, err := s.ReleaseWorksMedia(ctx, []string{workID}); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	retentionDays := s.GetIntSetting(ctx, "trash_retention_days", 14)
	expiresAt := time.Now().UTC().Add(time.Duration(retentionDays) * 24 * time.Hour).Format(time.RFC3339)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var title string
	if err := tx.QueryRowContext(ctx, `SELECT title FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&title); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound("作品不存在")
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE works SET deleted_at=?, updated_at=? WHERE id=?`, now, now, workID); err != nil {
		return err
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM works_fts WHERE work_id=?`, workID)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO trash_items(id, entity_type, entity_id, work_id, title, origin_note, size_bytes, deleted_at, expires_at)
		VALUES (?,?,?,?,?,?,0,?,?)`,
		NewID("tr_", 6), "work", workID, workID, fmt.Sprintf("作品档案：《%s》", title), "已移入回收站，宽限期内可一键还原", now, expiresAt,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) rebuildWorkFTSTx(ctx context.Context, tx *sql.Tx, workID string) error {
	_, _ = tx.ExecContext(ctx, `DELETE FROM works_fts WHERE work_id=?`, workID)
	var title, origTitle, aliasesJSON, synopsis, tagsJSON, shortReview string
	err := tx.QueryRowContext(ctx, `
		SELECT title, original_title, aliases_json, synopsis, tags_json, short_review
		FROM works WHERE id=? AND deleted_at IS NULL`, workID,
	).Scan(&title, &origTitle, &aliasesJSON, &synopsis, &tagsJSON, &shortReview)
	if err != nil {
		return nil
	}

	var creditNames []string
	if rows, err := tx.QueryContext(ctx, `SELECT p.name, p.original_name, p.aliases_json FROM work_credits wc JOIN persons p ON p.id=wc.person_id WHERE wc.work_id=?`, workID); err == nil {
		for rows.Next() {
			var n, on, al string
			if rows.Scan(&n, &on, &al) == nil {
				creditNames = append(creditNames, n, on)
				creditNames = append(creditNames, unmarshalStringSlice(al)...)
			}
		}
		rows.Close()
	}

	var epTitles []string
	if rows, err := tx.QueryContext(ctx, `SELECT title FROM episodes WHERE work_id=? AND deleted_at IS NULL`, workID); err == nil {
		for rows.Next() {
			var t string
			if rows.Scan(&t) == nil {
				epTitles = append(epTitles, t)
			}
		}
		rows.Close()
	}

	_, err = tx.ExecContext(ctx, `
		INSERT INTO works_fts(work_id, title, original_title, aliases, credits_text, synopsis, tags, short_review, episode_titles)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		workID, title, origTitle,
		strings.Join(unmarshalStringSlice(aliasesJSON), " "),
		strings.Join(creditNames, " "),
		synopsis,
		strings.Join(unmarshalStringSlice(tagsJSON), " "),
		shortReview,
		strings.Join(epTitles, " "),
	)
	return err
}

func nonNilSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func containsString(slice []string, target string) bool {
	for _, s := range slice {
		if s == target {
			return true
		}
	}
	return false
}
