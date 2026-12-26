package store

import (
	"context"
	"crypto/rand"
	"math/big"
	"strings"
)

func escapeLike(q string) string {
	q = strings.ReplaceAll(q, `\`, `\\`)
	q = strings.ReplaceAll(q, `%`, `\%`)
	q = strings.ReplaceAll(q, `_`, `\_`)
	return q
}

func escapeFTSQuery(q string) string {
	tokens := strings.Fields(strings.TrimSpace(q))
	if len(tokens) == 0 {
		return ""
	}
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if len([]rune(tok)) < 3 {
			return ""
		}
		clean := strings.ReplaceAll(tok, `"`, `""`)
		parts = append(parts, `"`+clean+`"`)
	}
	return strings.Join(parts, " ")
}

func (s *Store) searchWorkIDs(ctx context.Context, q string, limit int) ([]string, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 20
	}
	var ids []string
	if ftsQ := escapeFTSQuery(q); ftsQ != "" {
		rows, err := s.db.QueryContext(ctx, `
			SELECT wf.work_id FROM works_fts wf
			JOIN works w ON w.id = wf.work_id
			WHERE works_fts MATCH ? AND w.deleted_at IS NULL
			LIMIT ?`, ftsQ, limit)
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
		tokens := strings.Fields(q)
		where := []string{"w.deleted_at IS NULL"}
		args := []any{}
		for _, tok := range tokens {
			like := "%" + escapeLike(strings.ToLower(tok)) + "%"
			where = append(where, `(
				LOWER(w.title) LIKE ? ESCAPE '\' OR LOWER(w.original_title) LIKE ? ESCAPE '\' OR LOWER(w.sort_title) LIKE ? ESCAPE '\'
				OR LOWER(w.aliases_json) LIKE ? ESCAPE '\' OR LOWER(w.tags_json) LIKE ? ESCAPE '\' OR LOWER(w.synopsis) LIKE ? ESCAPE '\'
				OR LOWER(w.short_review) LIKE ? ESCAPE '\'
				OR EXISTS (
					SELECT 1 FROM work_credits wc JOIN persons p ON p.id = wc.person_id
					WHERE wc.work_id = w.id AND (
						LOWER(p.name) LIKE ? ESCAPE '\' OR LOWER(p.original_name) LIKE ? ESCAPE '\' OR LOWER(p.aliases_json) LIKE ? ESCAPE '\'
					)
				)
				OR EXISTS (
					SELECT 1 FROM episodes e WHERE e.work_id = w.id AND e.deleted_at IS NULL AND LOWER(e.title) LIKE ? ESCAPE '\'
				)
			)`)
			for i := 0; i < 11; i++ {
				args = append(args, like)
			}
		}
		args = append(args, limit)
		rows, err := s.db.QueryContext(ctx, `
			SELECT w.id FROM works w
			WHERE `+strings.Join(where, " AND ")+`
			ORDER BY w.updated_at DESC LIMIT ?`, args...)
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

	workIDs, _ := s.searchWorkIDs(ctx, q, 10)
	for _, id := range workIDs {
		if w, err := s.loadWork(ctx, id, false); err == nil && w != nil {
			res.Works = append(res.Works, *w)
		}
	}

	like := "%" + escapeLike(strings.ToLower(q)) + "%"
	if rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM persons
		WHERE LOWER(name) LIKE ? ESCAPE '\' OR LOWER(original_name) LIKE ? ESCAPE '\' OR LOWER(aliases_json) LIKE ? ESCAPE '\'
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
