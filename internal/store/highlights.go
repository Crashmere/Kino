package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

type CreateHighlightInput struct {
	WorkID          string
	EpisodeID       string
	EpisodeLabel    string
	TimestampMs     int64
	RawStillPath    string
	BurnedStillPath string
	QuoteZh         string
	QuoteEn         string
	Note            string
	Tags            []string
	Starred         bool
	BurnSubtitle    bool
}

func (s *Store) ListHighlights(ctx context.Context, query, tag string, starredOnly bool, workID string) ([]HighlightDTO, error) {
	where := []string{"h.deleted_at IS NULL", "w.deleted_at IS NULL"}
	args := []any{}
	if workID != "" {
		where = append(where, "h.work_id = ?")
		args = append(args, workID)
	}
	if starredOnly {
		where = append(where, "h.starred = 1")
	}

	var ftsSet map[string]bool
	q := strings.TrimSpace(query)
	if q != "" {
		if ftsQ := escapeFTSQuery(q); ftsQ != "" {
			if rows, err := s.db.QueryContext(ctx, `SELECT highlight_id FROM highlights_fts WHERE highlights_fts MATCH ?`, ftsQ); err == nil {
				ftsSet = map[string]bool{}
				for rows.Next() {
					var id string
					if rows.Scan(&id) == nil {
						ftsSet[id] = true
					}
				}
				rows.Close()
			}
		}
		if len(ftsSet) == 0 {
			ftsSet = nil
			for _, tok := range strings.Fields(q) {
				like := "%" + escapeLike(strings.ToLower(tok)) + "%"
				where = append(where, `(LOWER(h.quote_zh) LIKE ? ESCAPE '\' OR LOWER(h.quote_en) LIKE ? ESCAPE '\' OR LOWER(h.note) LIKE ? ESCAPE '\' OR LOWER(h.tags_json) LIKE ? ESCAPE '\' OR LOWER(w.title) LIKE ? ESCAPE '\')`)
				args = append(args, like, like, like, like, like)
			}
		}
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT h.id, h.work_id, COALESCE(h.episode_id,''), w.title, w.year, h.episode_label,
		       h.timestamp_ms, h.raw_still_path, h.burned_still_path, h.quote_zh, h.quote_en,
		       h.note, h.tags_json, h.starred, h.burn_subtitle, h.created_at
		FROM highlights h
		JOIN works w ON w.id = h.work_id
		WHERE `+strings.Join(where, " AND ")+`
		ORDER BY h.created_at DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []HighlightDTO{}
	for rows.Next() {
		var h HighlightDTO
		var rawPath, burnedPath, tagsJSON string
		var starred, burnSub int
		if rows.Scan(&h.ID, &h.WorkID, &h.EpisodeID, &h.WorkTitle, &h.WorkYear, &h.EpisodeLabel,
			&h.TimestampMs, &rawPath, &burnedPath, &h.QuoteZh, &h.QuoteEn,
			&h.Note, &tagsJSON, &starred, &burnSub, &h.CreatedAt) != nil {
			continue
		}
		if ftsSet != nil && len(ftsSet) > 0 && !ftsSet[h.ID] {
			continue
		}
		h.Tags = unmarshalStringSlice(tagsJSON)
		if tag != "" && tag != "all" && !containsString(h.Tags, tag) {
			continue
		}
		h.Starred = starred == 1
		h.BurnSubtitle = burnSub == 1
		h.TimestampSec = float64(h.TimestampMs) / 1000.0
		h.RawStillURL = s.prefixURL("/api/highlights/" + h.ID + "/image?variant=raw")
		if h.BurnSubtitle && burnedPath != "" {
			h.StillURL = s.prefixURL("/api/highlights/" + h.ID + "/image?variant=burned")
		} else {
			h.StillURL = h.RawStillURL
		}
		out = append(out, h)
	}
	return out, nil
}

func (s *Store) GetHighlightRecord(ctx context.Context, id string) (hl *HighlightDTO, rawRel, burnedRel string, err error) {
	var h HighlightDTO
	var tagsJSON string
	var starred, burnSub int
	err = s.db.QueryRowContext(ctx, `
		SELECT h.id, h.work_id, COALESCE(h.episode_id,''), w.title, w.year, h.episode_label,
		       h.timestamp_ms, h.raw_still_path, h.burned_still_path, h.quote_zh, h.quote_en,
		       h.note, h.tags_json, h.starred, h.burn_subtitle, h.created_at
		FROM highlights h JOIN works w ON w.id=h.work_id
		WHERE h.id=? AND h.deleted_at IS NULL AND w.deleted_at IS NULL`, id,
	).Scan(&h.ID, &h.WorkID, &h.EpisodeID, &h.WorkTitle, &h.WorkYear, &h.EpisodeLabel,
		&h.TimestampMs, &rawRel, &burnedRel, &h.QuoteZh, &h.QuoteEn,
		&h.Note, &tagsJSON, &starred, &burnSub, &h.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, "", "", ErrNotFound("高光记录不存在")
	}
	if err != nil {
		return nil, "", "", err
	}
	h.Tags = unmarshalStringSlice(tagsJSON)
	h.Starred = starred == 1
	h.BurnSubtitle = burnSub == 1
	h.TimestampSec = float64(h.TimestampMs) / 1000.0
	h.RawStillURL = s.prefixURL("/api/highlights/" + h.ID + "/image?variant=raw")
	if h.BurnSubtitle && burnedRel != "" {
		h.StillURL = s.prefixURL("/api/highlights/" + h.ID + "/image?variant=burned")
	} else {
		h.StillURL = h.RawStillURL
	}
	return &h, rawRel, burnedRel, nil
}

func (s *Store) CreateHighlight(ctx context.Context, in CreateHighlightInput) (*HighlightDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var workTitle string
	var workYear int
	if err := s.db.QueryRowContext(ctx, `SELECT title, year FROM works WHERE id=? AND deleted_at IS NULL`, in.WorkID).Scan(&workTitle, &workYear); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("作品不存在")
		}
		return nil, err
	}
	now := NowUTC()
	id := NewID("hl_", 6)
	var epParam any
	if in.EpisodeID != "" {
		epParam = in.EpisodeID
	}
	starredInt, burnInt := 0, 0
	if in.Starred {
		starredInt = 1
	}
	if in.BurnSubtitle {
		burnInt = 1
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.ExecContext(ctx, `
		INSERT INTO highlights(
			id, work_id, episode_id, episode_label, timestamp_ms, raw_still_path, burned_still_path,
			quote_zh, quote_en, note, tags_json, starred, burn_subtitle, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, in.WorkID, epParam, in.EpisodeLabel, in.TimestampMs, in.RawStillPath, in.BurnedStillPath,
		strings.TrimSpace(in.QuoteZh), strings.TrimSpace(in.QuoteEn), strings.TrimSpace(in.Note),
		marshalJSON(nonNilSlice(in.Tags)), starredInt, burnInt, now, now,
	)
	if err != nil {
		return nil, err
	}
	if err := s.rebuildHighlightFTSTx(ctx, tx, id, in.WorkID, workTitle, in.QuoteZh, in.QuoteEn, in.Note, in.Tags); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	h, _, _, err := s.GetHighlightRecord(ctx, id)
	return h, err
}

func (s *Store) UpdateHighlight(ctx context.Context, id string, note, quoteZh, quoteEn *string, tags *[]string, starred, burnSubtitle *bool, burnedPath *string) (*HighlightDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var workID, workTitle, curNote, curZh, curEn, curTagsJSON, curBurned string
	var curStar, curBurn int
	err = tx.QueryRowContext(ctx, `
		SELECT h.work_id, w.title, h.note, h.quote_zh, h.quote_en, h.tags_json, h.starred, h.burn_subtitle, h.burned_still_path
		FROM highlights h JOIN works w ON w.id=h.work_id
		WHERE h.id=? AND h.deleted_at IS NULL AND w.deleted_at IS NULL`, id,
	).Scan(&workID, &workTitle, &curNote, &curZh, &curEn, &curTagsJSON, &curStar, &curBurn, &curBurned)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("高光记录不存在")
	}
	if err != nil {
		return nil, err
	}

	if note != nil {
		curNote = strings.TrimSpace(*note)
	}
	if quoteZh != nil {
		curZh = strings.TrimSpace(*quoteZh)
	}
	if quoteEn != nil {
		curEn = strings.TrimSpace(*quoteEn)
	}
	curTags := unmarshalStringSlice(curTagsJSON)
	if tags != nil {
		curTags = nonNilSlice(*tags)
	}
	if starred != nil {
		if *starred {
			curStar = 1
		} else {
			curStar = 0
		}
	}
	if burnSubtitle != nil {
		if *burnSubtitle {
			curBurn = 1
		} else {
			curBurn = 0
		}
	}
	if burnedPath != nil {
		curBurned = *burnedPath
	}

	_, err = tx.ExecContext(ctx, `
		UPDATE highlights SET note=?, quote_zh=?, quote_en=?, tags_json=?, starred=?, burn_subtitle=?, burned_still_path=?, updated_at=?
		WHERE id=?`,
		curNote, curZh, curEn, marshalJSON(curTags), curStar, curBurn, curBurned, NowUTC(), id,
	)
	if err != nil {
		return nil, err
	}
	if err := s.rebuildHighlightFTSTx(ctx, tx, id, workID, workTitle, curZh, curEn, curNote, curTags); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	h, _, _, err := s.GetHighlightRecord(ctx, id)
	return h, err
}

func (s *Store) SoftDeleteHighlight(ctx context.Context, id string) error {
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

	var workID, title, quote string
	if err := tx.QueryRowContext(ctx, `SELECT h.work_id, w.title, h.quote_zh FROM highlights h JOIN works w ON w.id=h.work_id WHERE h.id=? AND h.deleted_at IS NULL AND w.deleted_at IS NULL`, id).Scan(&workID, &title, &quote); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound("高光记录不存在")
		}
		return err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE highlights SET deleted_at=?, updated_at=? WHERE id=?`, now, now, id); err != nil {
		return err
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM highlights_fts WHERE highlight_id=?`, id)
	_, err = tx.ExecContext(ctx, `
		INSERT INTO trash_items(id, entity_type, entity_id, work_id, title, origin_note, size_bytes, deleted_at, expires_at)
		VALUES (?,?,?,?,?,?,0,?,?)`,
		NewID("tr_", 6), "highlight", id, workID, fmt.Sprintf("高光：《%s》%s", title, quote), "已移入回收站，宽限期内可一键还原", now, expiresAt,
	)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) rebuildHighlightFTSTx(ctx context.Context, tx *sql.Tx, id, workID, workTitle, zh, en, note string, tags []string) error {
	_, _ = tx.ExecContext(ctx, `DELETE FROM highlights_fts WHERE highlight_id=?`, id)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO highlights_fts(highlight_id, work_id, work_title, quote_zh, quote_en, note, tags)
		VALUES (?,?,?,?,?,?,?)`,
		id, workID, workTitle, zh, en, note, strings.Join(tags, " "),
	)
	return err
}

func (s *Store) rebuildHighlightFTSByIDTx(ctx context.Context, tx *sql.Tx, highlightID string) error {
	var workID, workTitle, zh, en, note, tagsJSON string
	err := tx.QueryRowContext(ctx, `
		SELECT h.work_id, w.title, h.quote_zh, h.quote_en, h.note, h.tags_json
		FROM highlights h JOIN works w ON w.id=h.work_id
		WHERE h.id=? AND h.deleted_at IS NULL AND w.deleted_at IS NULL`, highlightID,
	).Scan(&workID, &workTitle, &zh, &en, &note, &tagsJSON)
	if err != nil {
		return nil
	}
	return s.rebuildHighlightFTSTx(ctx, tx, highlightID, workID, workTitle, zh, en, note, unmarshalStringSlice(tagsJSON))
}

func (s *Store) rebuildHighlightsFTSForWorkTx(ctx context.Context, tx *sql.Tx, workID, workTitle string) error {
	type hlRow struct {
		id, zh, en, note, tagsJSON string
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, quote_zh, quote_en, note, tags_json FROM highlights WHERE work_id=? AND deleted_at IS NULL`, workID)
	if err != nil {
		return err
	}
	var list []hlRow
	for rows.Next() {
		var r hlRow
		if rows.Scan(&r.id, &r.zh, &r.en, &r.note, &r.tagsJSON) == nil {
			list = append(list, r)
		}
	}
	rows.Close()
	for _, r := range list {
		if err := s.rebuildHighlightFTSTx(ctx, tx, r.id, workID, workTitle, r.zh, r.en, r.note, unmarshalStringSlice(r.tagsJSON)); err != nil {
			return err
		}
	}
	return nil
}
