package store

import (
	"context"
	"crypto/rand"
	"math/big"
	"strings"
)

func escapeFTSQuery(q string) string {
	// Quote user query safely for FTS5 trigram phrase matching.
	clean := strings.ReplaceAll(strings.TrimSpace(q), `"`, `""`)
	return `"` + clean + `"`
}

func (s *Store) searchWorkIDs(ctx context.Context, q string, limit int) ([]string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	runes := []rune(q)
	var ids []string
	if len(runes) >= 3 {
		rows, err := s.db.QueryContext(ctx, `
			SELECT wf.work_id FROM works_fts wf
			JOIN works w ON w.id = wf.work_id
			WHERE works_fts MATCH ? AND w.deleted_at IS NULL
			LIMIT ?`, escapeFTSQuery(q), limit)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
		}
	}
	if len(ids) == 0 {
		like := "%" + strings.ToLower(q) + "%"
		rows, err := s.db.QueryContext(ctx, `
			SELECT id FROM works
			WHERE deleted_at IS NULL AND (
				LOWER(title) LIKE ? OR LOWER(original_title) LIKE ? OR LOWER(sort_title) LIKE ?
				OR LOWER(aliases_json) LIKE ? OR LOWER(tags_json) LIKE ? OR LOWER(synopsis) LIKE ?
			)
			ORDER BY updated_at DESC LIMIT ?`, like, like, like, like, like, like, limit)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

func (s *Store) GlobalSearch(ctx context.Context, q string) (*SearchResultDTO, error) {
	q = strings.TrimSpace(q)
	res := &SearchResultDTO{
		Works:      []WorkDTO{},
		Persons:    []PersonDTO{},
		Highlights: []HighlightDTO{},
	}
	if q == "" {
		works, _ := s.ListWorks(ctx, WorkFilter{Sort: "recent"})
		if len(works) > 6 {
			works = works[:6]
		}
		res.Works = works
		return res, nil
	}

	// Works
	workIDs, _ := s.searchWorkIDs(ctx, q, 10)
	for _, id := range workIDs {
		if w, err := s.loadWork(ctx, id, false); err == nil && w != nil {
			res.Works = append(res.Works, *w)
		}
	}

	// Persons
	like := "%" + strings.ToLower(q) + "%"
	if rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM persons
		WHERE LOWER(name) LIKE ? OR LOWER(original_name) LIKE ? OR LOWER(aliases_json) LIKE ?
		LIMIT 6`, like, like, like); err == nil {
		var pids []string
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				pids = append(pids, id)
			}
		}
		rows.Close()
		for _, pid := range pids {
			if p, err := s.GetPerson(ctx, pid); err == nil && p != nil {
				res.Persons = append(res.Persons, *p)
			}
		}
	}

	// Highlights (FTS5 trigram + <3 rune LIKE fallback)
	hlList, _ := s.ListHighlights(ctx, q, "", false, "")
	if len(hlList) > 8 {
		hlList = hlList[:8]
	}
	res.Highlights = hlList
	return res, nil
}

func (s *Store) RollWork(ctx context.Context, f WorkFilter, poolIDs []string, excludeIDs []string) (*WorkDTO, int, error) {
	exclude := map[string]bool{}
	for _, id := range excludeIDs {
		exclude[id] = true
	}

	var candidates []WorkDTO
	if len(poolIDs) > 0 {
		for _, id := range poolIDs {
			if exclude[id] {
				continue
			}
			if w, err := s.loadWork(ctx, id, false); err == nil && w != nil {
				candidates = append(candidates, *w)
			}
		}
	} else {
		list, err := s.ListWorks(ctx, f)
		if err != nil {
			return nil, 0, err
		}
		for _, w := range list {
			if !exclude[w.ID] {
				candidates = append(candidates, w)
			}
		}
	}
	if len(candidates) == 0 {
		return nil, 0, ErrNotFound("当前筛选范围内没有可抽取的候选作品")
	}
	n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(candidates))))
	picked := candidates[int(n.Int64())]
	return &picked, len(candidates), nil
}
