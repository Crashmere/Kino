package store

import (
	"context"
	"database/sql"
	"strings"
)

func (s *Store) ListCollections(ctx context.Context) ([]CollectionDTO, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, description, created_at FROM collections ORDER BY updated_at DESC, created_at DESC`)
	if err != nil {
		return nil, err
	}
	cols := []CollectionDTO{}
	for rows.Next() {
		var c CollectionDTO
		if rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Description, &c.CreatedAt) == nil {
			c.WorkIDs = []string{}
			cols = append(cols, c)
		}
	}
	rows.Close()

	for i := range cols {
		cols[i].WorkIDs = s.loadCollectionWorkIDs(ctx, cols[i].ID)
	}
	return cols, nil
}

func (s *Store) GetCollection(ctx context.Context, colID string) (*CollectionDTO, error) {
	var c CollectionDTO
	err := s.db.QueryRowContext(ctx, `SELECT id, name, kind, description, created_at FROM collections WHERE id=?`, colID).
		Scan(&c.ID, &c.Name, &c.Kind, &c.Description, &c.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("合集不存在")
	}
	if err != nil {
		return nil, err
	}
	c.WorkIDs = s.loadCollectionWorkIDs(ctx, c.ID)
	return &c, nil
}

func (s *Store) loadCollectionWorkIDs(ctx context.Context, colID string) []string {
	rows, err := s.db.QueryContext(ctx, `
		SELECT ci.work_id FROM collection_items ci
		JOIN works w ON w.id = ci.work_id
		WHERE ci.collection_id=? AND w.deleted_at IS NULL
		ORDER BY ci.position ASC, ci.added_at ASC`, colID)
	if err != nil {
		return []string{}
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func (s *Store) filterExistingWorkIDsTx(ctx context.Context, tx *sql.Tx, workIDs []string) ([]string, error) {
	seen := map[string]bool{}
	valid := make([]string, 0, len(workIDs))
	for _, raw := range workIDs {
		wid := strings.TrimSpace(raw)
		if wid == "" || seen[wid] {
			continue
		}
		seen[wid] = true
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE id=? AND deleted_at IS NULL`, wid).Scan(&exists); err != nil {
			return nil, err
		}
		if exists == 0 {
			return nil, ErrBadRequest("INVALID_WORK_ID", "合集包含不存在或已删除的作品 ID："+wid)
		}
		valid = append(valid, wid)
	}
	return valid, nil
}

func (s *Store) CreateCollection(ctx context.Context, name, kind, description string, workIDs []string) (*CollectionDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrBadRequest("INVALID_NAME", "合集名称不能为空")
	}
	if kind != "ordered" && kind != "curated" {
		kind = "curated"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	id := NewID("col_", 6)
	now := NowUTC()

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	validIDs, err := s.filterExistingWorkIDsTx(ctx, tx, workIDs)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO collections(id, name, kind, description, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		id, name, kind, strings.TrimSpace(description), now, now); err != nil {
		return nil, err
	}
	for idx, wid := range validIDs {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO collection_items(collection_id, work_id, position, added_at) VALUES (?,?,?,?)
			ON CONFLICT(collection_id, work_id) DO UPDATE SET position=excluded.position`, id, wid, idx, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetCollection(ctx, id)
}

func (s *Store) UpdateCollection(ctx context.Context, colID string, name, kind, desc *string) (*CollectionDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var cName, cKind, cDesc string
	if err := s.db.QueryRowContext(ctx, `SELECT name, kind, description FROM collections WHERE id=?`, colID).Scan(&cName, &cKind, &cDesc); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("合集不存在")
		}
		return nil, err
	}
	if name != nil && strings.TrimSpace(*name) != "" {
		cName = strings.TrimSpace(*name)
	}
	if kind != nil && (*kind == "ordered" || *kind == "curated") {
		cKind = *kind
	}
	if desc != nil {
		cDesc = strings.TrimSpace(*desc)
	}
	_, err := s.db.ExecContext(ctx, `UPDATE collections SET name=?, kind=?, description=?, updated_at=? WHERE id=?`, cName, cKind, cDesc, NowUTC(), colID)
	if err != nil {
		return nil, err
	}
	return s.GetCollection(ctx, colID)
}

func (s *Store) DeleteCollection(ctx context.Context, colID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, `DELETE FROM collections WHERE id=?`, colID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound("合集不存在")
	}
	return nil
}

func (s *Store) AddWorksToCollection(ctx context.Context, colID string, workIDs []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM collections WHERE id=?`, colID).Scan(&exists); err != nil || exists == 0 {
		return ErrNotFound("合集不存在")
	}
	var maxPos int
	_ = s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(position), -1) FROM collection_items WHERE collection_id=?`, colID).Scan(&maxPos)
	now := NowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	validIDs, err := s.filterExistingWorkIDsTx(ctx, tx, workIDs)
	if err != nil {
		return err
	}
	for _, wid := range validIDs {
		maxPos++
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO collection_items(collection_id, work_id, position, added_at) VALUES (?,?,?,?)
			ON CONFLICT(collection_id, work_id) DO NOTHING`, colID, wid, maxPos, now); err != nil {
			return err
		}
	}
	_, _ = tx.ExecContext(ctx, `UPDATE collections SET updated_at=? WHERE id=?`, now, colID)
	return tx.Commit()
}

func (s *Store) RemoveWorkFromCollection(ctx context.Context, colID, workID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `DELETE FROM collection_items WHERE collection_id=? AND work_id=?`, colID, workID)
	if err == nil {
		_, _ = s.db.ExecContext(ctx, `UPDATE collections SET updated_at=? WHERE id=?`, NowUTC(), colID)
	}
	return err
}

// ReorderCollectionItems atomically synchronizes the collection's member list and 0..N-1 ordering.
func (s *Store) ReorderCollectionItems(ctx context.Context, colID string, orderedWorkIDs []string) (*CollectionDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM collections WHERE id=?`, colID).Scan(&exists); err != nil || exists == 0 {
		return nil, ErrNotFound("合集不存在")
	}
	validIDs, err := s.filterExistingWorkIDsTx(ctx, tx, orderedWorkIDs)
	if err != nil {
		return nil, err
	}
	addedAtMap := map[string]string{}
	if rows, err := tx.QueryContext(ctx, `SELECT work_id, added_at FROM collection_items WHERE collection_id=?`, colID); err == nil {
		for rows.Next() {
			var wid, at string
			if rows.Scan(&wid, &at) == nil {
				addedAtMap[wid] = at
			}
		}
		rows.Close()
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM collection_items WHERE collection_id=?`, colID); err != nil {
		return nil, err
	}
	now := NowUTC()
	for idx, wid := range validIDs {
		at := addedAtMap[wid]
		if at == "" {
			at = now
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO collection_items(collection_id, work_id, position, added_at) VALUES (?,?,?,?)`,
			colID, wid, idx, at); err != nil {
			return nil, err
		}
	}
	_, _ = tx.ExecContext(ctx, `UPDATE collections SET updated_at=? WHERE id=?`, now, colID)
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetCollection(ctx, colID)
}
