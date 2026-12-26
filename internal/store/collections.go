package store

import (
	"context"
	"database/sql"
	"strings"
)

func (s *Store) ListCollections(ctx context.Context) ([]CollectionDTO, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, kind, description, created_at, updated_at FROM collections ORDER BY updated_at DESC`)
	if err != nil {
		return nil, err
	}
	var cols []CollectionDTO
	for rows.Next() {
		var c CollectionDTO
		if rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Description, &c.CreatedAt, &c.UpdatedAt) == nil {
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
	err := s.db.QueryRowContext(ctx, `SELECT id, name, kind, description, created_at, updated_at FROM collections WHERE id=?`, colID).
		Scan(&c.ID, &c.Name, &c.Kind, &c.Description, &c.CreatedAt, &c.UpdatedAt)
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
		var wid string
		if rows.Scan(&wid) == nil {
			out = append(out, wid)
		}
	}
	return out
}

func (s *Store) CreateCollection(ctx context.Context, name, kind, desc string, workIDs []string) (*CollectionDTO, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, ErrBadRequest("INVALID_NAME", "合集名称不能为空")
	}
	if kind != "ordered" && kind != "curated" {
		kind = "curated"
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	now := NowUTC()
	id := NewID("col_", 6)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `INSERT INTO collections(id, name, kind, description, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		id, name, kind, strings.TrimSpace(desc), now, now); err != nil {
		return nil, err
	}
	for i, wid := range workIDs {
		_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO collection_items(collection_id, work_id, position, added_at) VALUES (?,?,?,?)`, id, wid, i, now)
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
	for _, wid := range workIDs {
		maxPos++
		_, _ = tx.ExecContext(ctx, `INSERT OR IGNORE INTO collection_items(collection_id, work_id, position, added_at) VALUES (?,?,?,?)`, colID, wid, maxPos, now)
	}
	_, _ = tx.ExecContext(ctx, `UPDATE collections SET updated_at=? WHERE id=?`, now, colID)
	return tx.Commit()
}

func (s *Store) RemoveWorkFromCollection(ctx context.Context, colID, workID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `DELETE FROM collection_items WHERE collection_id=? AND work_id=?`, colID, workID)
	return err
}

func (s *Store) ReorderCollectionItems(ctx context.Context, colID string, orderedWorkIDs []string) (*CollectionDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for idx, wid := range orderedWorkIDs {
		_, _ = tx.ExecContext(ctx, `UPDATE collection_items SET position=? WHERE collection_id=? AND work_id=?`, idx, colID, wid)
	}
	_, _ = tx.ExecContext(ctx, `UPDATE collections SET updated_at=? WHERE id=?`, NowUTC(), colID)
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetCollection(ctx, colID)
}
