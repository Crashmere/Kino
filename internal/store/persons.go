package store

import (
	"context"
	"database/sql"
	"strings"
)

func (s *Store) replaceCreditsTx(ctx context.Context, tx *sql.Tx, workID string, credits []CreditInput, now string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_credits WHERE work_id=?`, workID); err != nil {
		return err
	}
	for idx, c := range credits {
		name := strings.TrimSpace(c.Name)
		if name == "" && c.PersonID == "" {
			continue
		}
		pid := strings.TrimSpace(c.PersonID)
		if pid == "" {
			var err error
			pid, err = s.findOrCreatePersonTx(ctx, tx, name, strings.TrimSpace(c.OriginalName), strings.TrimSpace(c.TMDBPersonID), now)
			if err != nil {
				return err
			}
		}
		role := strings.TrimSpace(c.Role)
		if role == "" {
			role = "主演"
		}
		_, err := tx.ExecContext(ctx, `
			INSERT INTO work_credits(work_id, person_id, role, character, sort_order)
			VALUES (?,?,?,?,?)
			ON CONFLICT(work_id, person_id, role, character) DO NOTHING`, workID, pid, role, strings.TrimSpace(c.Character), idx)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) findOrCreatePersonTx(ctx context.Context, tx *sql.Tx, name, origName, tmdbID, now string) (string, error) {
	var id string
	if tmdbID != "" {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM persons WHERE tmdb_person_id=? LIMIT 1`, tmdbID).Scan(&id); err == nil {
			return id, nil
		}
	}
	lookupNames := []string{}
	if name != "" {
		lookupNames = append(lookupNames, name)
	}
	if origName != "" && !strings.EqualFold(origName, name) {
		lookupNames = append(lookupNames, origName)
	}
	for _, candidate := range lookupNames {
		err := tx.QueryRowContext(ctx, `
			SELECT id FROM persons
			WHERE LOWER(name)=LOWER(?)
			   OR (original_name<>'' AND LOWER(original_name)=LOWER(?))
			   OR EXISTS (SELECT 1 FROM json_each(aliases_json) WHERE LOWER(value)=LOWER(?))
			LIMIT 1`, candidate, candidate, candidate).Scan(&id)
		if err == nil {
			if tmdbID != "" || origName != "" {
				_, _ = tx.ExecContext(ctx, `
					UPDATE persons
					SET tmdb_person_id=CASE WHEN tmdb_person_id='' AND ?<>'' THEN ? ELSE tmdb_person_id END,
					    original_name=CASE WHEN original_name='' AND ?<>'' THEN ? ELSE original_name END,
					    updated_at=?
					WHERE id=?`, tmdbID, tmdbID, origName, origName, now, id)
			}
			return id, nil
		}
	}
	id = NewID("per_", 6)
	_, err := tx.ExecContext(ctx, `
		INSERT INTO persons(id, name, original_name, aliases_json, tmdb_person_id, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?)`, id, name, origName, "[]", tmdbID, now, now)
	return id, err
}

func (s *Store) ListPersons(ctx context.Context) ([]PersonDTO, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id FROM persons ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	out := make([]PersonDTO, 0, len(ids))
	for _, id := range ids {
		p, err := s.GetPerson(ctx, id)
		if err == nil && p != nil {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (s *Store) GetPerson(ctx context.Context, personID string) (*PersonDTO, error) {
	var p PersonDTO
	var aliasesJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, original_name, aliases_json, tmdb_person_id FROM persons WHERE id=?`, personID,
	).Scan(&p.ID, &p.Name, &p.OriginalName, &aliasesJSON, &p.TMDBID)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("影人不存在")
	}
	if err != nil {
		return nil, err
	}
	p.Aliases = unmarshalStringSlice(aliasesJSON)
	p.Initials = PersonInitials(p.Name, p.OriginalName)

	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(DISTINCT w.id), COUNT(DISTINCT CASE WHEN w.status='watched' THEN w.id END)
		FROM work_credits wc JOIN works w ON w.id = wc.work_id
		WHERE wc.person_id=? AND w.deleted_at IS NULL`, personID,
	).Scan(&p.TotalWorks, &p.WatchedWorks)

	var bp string
	_ = s.db.QueryRowContext(ctx, `
		SELECT w.backdrop_path FROM work_credits wc JOIN works w ON w.id=wc.work_id
		WHERE wc.person_id=? AND w.deleted_at IS NULL AND w.backdrop_path<>''
		ORDER BY COALESCE(w.rating,0) DESC, w.year DESC LIMIT 1`, personID).Scan(&bp)
	if bp != "" {
		p.BackdropURL = s.prefixURL("/api/artwork/" + bp)
	}

	p.DuplicateCandidate = s.detectDuplicatePerson(ctx, &p)
	return &p, nil
}

func (s *Store) detectDuplicatePerson(ctx context.Context, p *PersonDTO) *DuplicateCandidateDTO {
	// Materialize all candidate rows and close the cursor BEFORE running any follow-up query,
	// because s.db uses SetMaxOpenConns(1) and nested queries on open rows would deadlock.
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, original_name, aliases_json, tmdb_person_id FROM persons WHERE id <> ?`, p.ID)
	if err != nil {
		return nil
	}
	type cand struct {
		id, name, orig, aliases, tmdb string
	}
	var cands []cand
	for rows.Next() {
		var c cand
		if rows.Scan(&c.id, &c.name, &c.orig, &c.aliases, &c.tmdb) == nil {
			cands = append(cands, c)
		}
	}
	rows.Close()

	myKeys := personNormKeys(p.Name, p.OriginalName, p.Aliases)
	for _, c := range cands {
		matched := false
		if p.TMDBID != "" && c.tmdb != "" && p.TMDBID == c.tmdb {
			matched = true
		}
		if !matched {
			oKeys := personNormKeys(c.name, c.orig, unmarshalStringSlice(c.aliases))
			for k := range myKeys {
				if oKeys[k] {
					matched = true
					break
				}
			}
		}
		if matched {
			titles := []string{}
			wRows, _ := s.db.QueryContext(ctx, `
				SELECT DISTINCT w.title FROM work_credits wc JOIN works w ON w.id=wc.work_id
				WHERE wc.person_id=? AND w.deleted_at IS NULL ORDER BY w.year DESC`, c.id)
			if wRows != nil {
				for wRows.Next() {
					var t string
					if wRows.Scan(&t) == nil {
						titles = append(titles, t)
					}
				}
				wRows.Close()
			}
			sample := titles
			if len(sample) > 3 {
				sample = sample[:3]
			}
			return &DuplicateCandidateDTO{
				ID:           c.id,
				Name:         c.name,
				WorkCount:    len(titles),
				SampleTitles: sample,
			}
		}
	}
	return nil
}

func personNormKeys(name, orig string, aliases []string) map[string]bool {
	out := map[string]bool{}
	add := func(s string) {
		n := strings.ToLower(strings.TrimSpace(s))
		n = strings.ReplaceAll(n, "·", "")
		n = strings.ReplaceAll(n, " ", "")
		n = strings.ReplaceAll(n, "-", "")
		if len([]rune(n)) >= 2 {
			out[n] = true
		}
	}
	add(name)
	add(orig)
	for _, a := range aliases {
		add(a)
	}
	return out
}

// MergePerson atomically migrates all WorkCredits, aliases, and external IDs from sourceID into targetID.
func (s *Store) MergePerson(ctx context.Context, targetID, sourceID string) (*PersonDTO, error) {
	if targetID == "" || sourceID == "" || targetID == sourceID {
		return nil, ErrBadRequest("INVALID_MERGE", "请选择两个不同的影人执行合并")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var tName, tOrig, tAliases, tTMDB string
	if err := tx.QueryRowContext(ctx, `SELECT name, original_name, aliases_json, tmdb_person_id FROM persons WHERE id=?`, targetID).Scan(&tName, &tOrig, &tAliases, &tTMDB); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("目标影人不存在")
		}
		return nil, err
	}
	var sName, sOrig, sAliases, sTMDB string
	if err := tx.QueryRowContext(ctx, `SELECT name, original_name, aliases_json, tmdb_person_id FROM persons WHERE id=?`, sourceID).Scan(&sName, &sOrig, &sAliases, &sTMDB); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("待合并影人不存在")
		}
		return nil, err
	}

	// Collect affected works for BOTH source and target so target works gain merged aliases in FTS5
	var affectedWorks []string
	if rows, err := tx.QueryContext(ctx, `SELECT DISTINCT work_id FROM work_credits WHERE person_id IN (?,?)`, sourceID, targetID); err == nil {
		for rows.Next() {
			var wid string
			if rows.Scan(&wid) == nil {
				affectedWorks = append(affectedWorks, wid)
			}
		}
		rows.Close()
	}

	// Migrate credits atomically without violating UNIQUE(work_id, person_id, role, character)
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO work_credits(work_id, person_id, role, character, sort_order)
		SELECT work_id, ?, role, character, sort_order FROM work_credits WHERE person_id=?
		ON CONFLICT(work_id, person_id, role, character) DO NOTHING`, targetID, sourceID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM work_credits WHERE person_id=?`, sourceID); err != nil {
		return nil, err
	}

	// Promote original_name & tmdb_person_id BEFORE building aliases to avoid duplicating sOrig
	if tOrig == "" && sOrig != "" {
		tOrig = sOrig
	}
	if tTMDB == "" && sTMDB != "" {
		tTMDB = sTMDB
	}

	aliasSet := map[string]bool{}
	mergedAliases := []string{}
	addAlias := func(v string) {
		v = strings.TrimSpace(v)
		if v == "" || strings.EqualFold(v, tName) || strings.EqualFold(v, tOrig) || aliasSet[strings.ToLower(v)] {
			return
		}
		aliasSet[strings.ToLower(v)] = true
		mergedAliases = append(mergedAliases, v)
	}
	for _, a := range unmarshalStringSlice(tAliases) {
		addAlias(a)
	}
	addAlias(sName)
	addAlias(sOrig)
	for _, a := range unmarshalStringSlice(sAliases) {
		addAlias(a)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE persons SET original_name=?, aliases_json=?, tmdb_person_id=?, updated_at=? WHERE id=?`,
		tOrig, marshalJSON(mergedAliases), tTMDB, NowUTC(), targetID); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM persons WHERE id=?`, sourceID); err != nil {
		return nil, err
	}

	for _, wid := range affectedWorks {
		_ = s.rebuildWorkFTSTx(ctx, tx, wid)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetPerson(ctx, targetID)
}
