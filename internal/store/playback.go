package store

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"time"
)

type PlaybackProgressInput struct {
	WorkID             string  `json:"workId"`
	EpisodeID          string  `json:"episodeId,omitempty"`
	PositionMs         int64   `json:"positionMs"`
	DurationMs         int64   `json:"durationMs"`
	PlayedDeltaSec     int     `json:"playedDeltaSec"`
	AudioTrackID       string  `json:"audioTrackId,omitempty"`
	PrimarySubID       string  `json:"primarySubId,omitempty"`
	SecondarySubID     *string `json:"secondarySubId,omitempty"`
	HiddenFromContinue *bool   `json:"hiddenFromContinue,omitempty"`
	AudioLang          string  `json:"audioLang,omitempty"`
	SubLang            string  `json:"subLang,omitempty"`
}

type PlaybackProgressResult struct {
	Completed    bool  `json:"completed"`
	AutoLogged   bool  `json:"autoLogged"`
	PositionMs   int64 `json:"positionMs"`
	IsRewatching bool  `json:"isRewatching"`
}

func (s *Store) SavePlaybackProgress(ctx context.Context, in PlaybackProgressInput) (*PlaybackProgressResult, error) {
	if in.WorkID == "" {
		return nil, ErrBadRequest("MISSING_WORK", "缺少 workId")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := NowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var workKind, workStatus string
	var workWatchCount, workRuntime int
	if err := tx.QueryRowContext(ctx, `SELECT kind, status, watch_count, runtime_min FROM works WHERE id=? AND deleted_at IS NULL`, in.WorkID).
		Scan(&workKind, &workStatus, &workWatchCount, &workRuntime); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("作品不存在")
		}
		return nil, err
	}

	var seasonID string
	var seasonNum, epWatched, epWatchCount int
	var epIDParam any
	if in.EpisodeID != "" {
		epIDParam = in.EpisodeID
		if err := tx.QueryRowContext(ctx, `SELECT season_id, season_number, watched, watch_count FROM episodes WHERE id=? AND work_id=? AND deleted_at IS NULL`, in.EpisodeID, in.WorkID).
			Scan(&seasonID, &seasonNum, &epWatched, &epWatchCount); err != nil {
			if err == sql.ErrNoRows {
				return nil, ErrNotFound("单集不存在或不属于目标作品")
			}
			return nil, err
		}
	}

	var mediaID string
	var mediaDurMs int64
	if in.EpisodeID != "" {
		_ = tx.QueryRowContext(ctx, `SELECT id, duration_ms FROM media_files WHERE episode_id=? AND status='active'`, in.EpisodeID).Scan(&mediaID, &mediaDurMs)
	} else {
		_ = tx.QueryRowContext(ctx, `SELECT id, duration_ms FROM media_files WHERE work_id=? AND episode_id IS NULL AND status='active'`, in.WorkID).Scan(&mediaID, &mediaDurMs)
	}
	durMs := in.DurationMs
	if mediaDurMs > 0 {
		durMs = mediaDurMs
	}

	var edStartMs int64
	if mediaID != "" {
		_ = tx.QueryRowContext(ctx, `SELECT start_ms FROM media_chapters WHERE media_file_id=? AND kind='ed' ORDER BY start_ms ASC LIMIT 1`, mediaID).Scan(&edStartMs)
	}

	isRewatching := false
	if in.EpisodeID != "" {
		isRewatching = epWatched == 1 || workStatus == "watched"
	} else {
		isRewatching = workStatus == "watched" || workWatchCount >= 1
	}

	minContinuousSec := 60
	if durMs > 0 && durMs <= 15*60*1000 {
		minContinuousSec = 20
	}
	nearEnd := false
	if durMs > 0 {
		if edStartMs > 0 && in.PositionMs >= edStartMs {
			nearEnd = true
		} else {
			ratio := float64(in.PositionMs) / float64(durMs)
			remainSec := float64(durMs-in.PositionMs) / 1000.0
			if durMs <= 15*60*1000 {
				nearEnd = ratio >= 0.95 || remainSec <= 30
			} else {
				nearEnd = (ratio >= 0.90 && remainSec <= 180) || ratio >= 0.95
			}
		}
	}
	hitCompletion := nearEnd && in.PlayedDeltaSec >= minContinuousSec
	ignoreTailBounce := isRewatching && nearEnd && !hitCompletion

	var existingPBID string
	var existingHid int
	var existingSecSub string
	if in.EpisodeID == "" {
		_ = tx.QueryRowContext(ctx, `SELECT id, hidden_from_continue, secondary_sub_id FROM playback_states WHERE work_id=? AND episode_id IS NULL`, in.WorkID).Scan(&existingPBID, &existingHid, &existingSecSub)
	} else {
		_ = tx.QueryRowContext(ctx, `SELECT id, hidden_from_continue, secondary_sub_id FROM playback_states WHERE episode_id=?`, in.EpisodeID).Scan(&existingPBID, &existingHid, &existingSecSub)
	}
	hidInt := existingHid
	if in.HiddenFromContinue != nil {
		if *in.HiddenFromContinue {
			hidInt = 1
		} else {
			hidInt = 0
		}
	}
	secSub := existingSecSub
	if in.SecondarySubID != nil {
		secSub = *in.SecondarySubID
	}

	rewInt := 0
	if isRewatching && !hitCompletion && !ignoreTailBounce {
		rewInt = 1
	}
	storePosMs := in.PositionMs
	if hitCompletion || ignoreTailBounce {
		storePosMs = 0
		rewInt = 0
	}

	if existingPBID == "" {
		_, err = tx.ExecContext(ctx, `
			INSERT INTO playback_states(id, work_id, episode_id, position_ms, duration_ms, is_rewatching, hidden_from_continue, audio_track_id, primary_sub_id, secondary_sub_id, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			NewID("pbs_", 6), in.WorkID, epIDParam, storePosMs, durMs, rewInt, hidInt,
			in.AudioTrackID, in.PrimarySubID, secSub, now,
		)
	} else {
		_, err = tx.ExecContext(ctx, `
			UPDATE playback_states SET position_ms=?, duration_ms=CASE WHEN ?>0 THEN ? ELSE duration_ms END,
			is_rewatching=?, hidden_from_continue=?,
			audio_track_id=CASE WHEN ?<>'' THEN ? ELSE audio_track_id END,
			primary_sub_id=CASE WHEN ?<>'' THEN ? ELSE primary_sub_id END,
			secondary_sub_id=?, updated_at=? WHERE id=?`,
			storePosMs, durMs, durMs, rewInt, hidInt,
			in.AudioTrackID, in.AudioTrackID, in.PrimarySubID, in.PrimarySubID, secSub, now, existingPBID,
		)
	}
	if err != nil {
		return nil, err
	}

	if workStatus == "want" && in.PositionMs >= 120_000 {
		_, _ = tx.ExecContext(ctx, `UPDATE works SET status='watching', updated_at=? WHERE id=?`, now, in.WorkID)
	}
	if in.EpisodeID != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE works SET active_episode_id=?, updated_at=? WHERE id=?`, in.EpisodeID, now, in.WorkID)
	}

	if in.AudioLang != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE works SET default_audio_lang=?, updated_at=? WHERE id=?`, in.AudioLang, now, in.WorkID)
		if seasonID != "" {
			_, _ = tx.ExecContext(ctx, `UPDATE seasons SET default_audio_lang=?, updated_at=? WHERE id=?`, in.AudioLang, now, seasonID)
		}
	}
	if in.SubLang != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE works SET default_sub_lang=?, updated_at=? WHERE id=?`, in.SubLang, now, in.WorkID)
		if seasonID != "" {
			_, _ = tx.ExecContext(ctx, `UPDATE seasons SET default_sub_lang=?, updated_at=? WHERE id=?`, in.SubLang, now, seasonID)
		}
	}

	autoLogged := false
	if hitCompletion {
		today := TodayLocal()
		durMin := int(math.Round(float64(durMs) / 60000.0))
		if durMin <= 0 {
			durMin = workRuntime
		}
		if in.EpisodeID != "" {
			var dup int
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM watch_logs WHERE work_id=? AND episode_id=? AND watched_date=?`, in.WorkID, in.EpisodeID, today).Scan(&dup)
			if dup == 0 {
				newEpCnt := epWatchCount + 1
				_, _ = tx.ExecContext(ctx, `UPDATE episodes SET watched=1, watch_count=?, updated_at=? WHERE id=?`, newEpCnt, now, in.EpisodeID)
				var epNum int
				_ = tx.QueryRowContext(ctx, `SELECT episode_number FROM episodes WHERE id=?`, in.EpisodeID).Scan(&epNum)
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO watch_logs(id, work_id, season_id, episode_id, scope, watched_date, round_number, round_label, source_type, source_label, note, archive_only, duration_min, is_estimated_runtime, created_at)
					VALUES (?,?,?,?,?,?,?,?,?,?,?,0,?,0,?)`,
					NewID("log_", 6), in.WorkID, seasonID, in.EpisodeID, "episode", today, newEpCnt,
					fmt.Sprintf("追剧 S%dE%02d", seasonNum, epNum), "online", "在线播放", "", durMin, now,
				)
				autoLogged = true
			} else {
				_, _ = tx.ExecContext(ctx, `UPDATE episodes SET watched=1, watch_count=CASE WHEN watch_count<1 THEN 1 ELSE watch_count END, updated_at=? WHERE id=?`, now, in.EpisodeID)
			}
			_ = s.recomputeSeriesStatusTx(ctx, tx, in.WorkID, seasonID, seasonNum, now)
		} else {
			var dup int
			_ = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM watch_logs WHERE work_id=? AND scope='movie' AND watched_date=?`, in.WorkID, today).Scan(&dup)
			if dup == 0 {
				newCnt := workWatchCount + 1
				_, _ = tx.ExecContext(ctx, `UPDATE works SET status='watched', watch_count=?, updated_at=? WHERE id=?`, newCnt, now, in.WorkID)
				rl := "首刷"
				if newCnt > 1 {
					rl = fmt.Sprintf("第 %d 刷", newCnt)
				}
				_, _ = tx.ExecContext(ctx, `
					INSERT INTO watch_logs(id, work_id, scope, watched_date, round_number, round_label, source_type, source_label, note, archive_only, duration_min, is_estimated_runtime, created_at)
					VALUES (?,?,?,?,?,?,?,?,?,?,?,0,?)`,
					NewID("log_", 6), in.WorkID, "movie", today, newCnt, rl, "online", "在线播放", "", durMin, now,
				)
				autoLogged = true
			} else {
				_, _ = tx.ExecContext(ctx, `UPDATE works SET status='watched', watch_count=CASE WHEN watch_count<1 THEN 1 ELSE watch_count END, updated_at=? WHERE id=?`, now, in.WorkID)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &PlaybackProgressResult{
		Completed:    hitCompletion,
		AutoLogged:   autoLogged,
		PositionMs:   storePosMs,
		IsRewatching: rewInt == 1,
	}, nil
}

func (s *Store) GetHome(ctx context.Context) (*HomeDTO, error) {
	allWorks, err := s.ListWorks(ctx, WorkFilter{Sort: "recent"})
	if err != nil {
		return nil, err
	}

	home := &HomeDTO{
		HeroSlides:    []WorkDTO{},
		ContinueQueue: []WorkDTO{},
		RecentWorks:   []WorkDTO{},
		RecentLogs:    []WatchLogDTO{},
		TotalWorks:    len(allWorks),
	}

	for _, w := range allWorks {
		if w.HasMedia && !w.HiddenFromContinue && (w.ActiveProgressSec > 0 || w.Status == "watching") {
			if w.Kind == "series" {
				if full, err := s.loadWork(ctx, w.ID, true); err == nil && full != nil {
					home.ContinueQueue = append(home.ContinueQueue, *full)
					continue
				}
			}
			home.ContinueQueue = append(home.ContinueQueue, w)
		}
	}

	seen := map[string]bool{}
	for _, w := range home.ContinueQueue {
		if len(home.HeroSlides) >= 3 {
			break
		}
		home.HeroSlides = append(home.HeroSlides, w)
		seen[w.ID] = true
	}
	for _, w := range allWorks {
		if len(home.HeroSlides) >= 3 {
			break
		}
		if !seen[w.ID] {
			home.HeroSlides = append(home.HeroSlides, w)
			seen[w.ID] = true
		}
	}

	if len(allWorks) > 6 {
		home.RecentWorks = allWorks[:6]
	} else {
		home.RecentWorks = allWorks
	}

	logs, _ := s.ListWatchLogs(ctx, "", 0)
	if len(logs) > 3 {
		home.RecentLogs = logs[:3]
	} else {
		home.RecentLogs = logs
	}

	if rep, err := s.GetAnnualReport(ctx, time.Now().Year()); err == nil && rep != nil {
		home.YearMovies = rep.MoviesWatched
		home.YearHours = rep.TotalHours
	}
	return home, nil
}
