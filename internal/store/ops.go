package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Settings helpers
func (s *Store) GetSetting(ctx context.Context, key string) (string, bool) {
	var raw string
	if err := s.db.QueryRowContext(ctx, `SELECT value_json FROM settings WHERE key=?`, key).Scan(&raw); err != nil {
		return "", false
	}
	return raw, true
}

func (s *Store) GetIntSetting(ctx context.Context, key string, fallback int) int {
	raw, ok := s.GetSetting(ctx, key)
	if !ok {
		return fallback
	}
	var v int
	if err := json.Unmarshal([]byte(raw), &v); err == nil && v > 0 {
		return v
	}
	if iv, err := strconv.Atoi(strings.Trim(raw, `"`)); err == nil && iv > 0 {
		return iv
	}
	return fallback
}

func (s *Store) GetStringSetting(ctx context.Context, key, fallback string) string {
	raw, ok := s.GetSetting(ctx, key)
	if !ok {
		return fallback
	}
	var v string
	if err := json.Unmarshal([]byte(raw), &v); err == nil && v != "" {
		return v
	}
	return strings.Trim(raw, `"`)
}

func (s *Store) SetSetting(ctx context.Context, key string, val any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO settings(key, value_json, updated_at) VALUES (?,?,?)
		ON CONFLICT(key) DO UPDATE SET value_json=excluded.value_json, updated_at=excluded.updated_at`,
		key, string(b), NowUTC(),
	)
	return err
}

func (s *Store) GetAllSettings(ctx context.Context) map[string]any {
	out := map[string]any{
		"public_max_quality":        "1080p_8m",
		"gpu_live_slots":            2,
		"trash_retention_days":      14,
		"export_retention_days":     7,
		"export_cache_quota_gb":     40,
		"auto_binge_pause_episodes": 3,
	}
	rows, err := s.db.QueryContext(ctx, `SELECT key, value_json FROM settings`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k, raw string
		if rows.Scan(&k, &raw) == nil {
			var v any
			if json.Unmarshal([]byte(raw), &v) == nil {
				out[k] = v
			}
		}
	}
	return out
}

// Background jobs
func (s *Store) EnqueueJob(ctx context.Context, kind, targetType, targetID, payloadJSON string) (*BackgroundJobDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	id := NewID("job_", 6)
	if payloadJSON == "" {
		payloadJSON = "{}"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO background_jobs(id, kind, target_type, target_id, status, progress_pct, stage_text, payload_json, created_at, updated_at)
		VALUES (?,?,?,?,'queued',0,'排队中',?,?,?)`,
		id, kind, targetType, targetID, payloadJSON, now, now,
	)
	if err != nil {
		return nil, err
	}
	return s.GetJob(ctx, id)
}

func (s *Store) GetJob(ctx context.Context, id string) (*BackgroundJobDTO, error) {
	var j BackgroundJobDTO
	err := s.db.QueryRowContext(ctx, `
		SELECT id, kind, target_type, target_id, status, progress_pct, stage_text, error_msg, payload_json, result_json, created_at, updated_at
		FROM background_jobs WHERE id=?`, id,
	).Scan(&j.ID, &j.Kind, &j.TargetType, &j.TargetID, &j.Status, &j.ProgressPct, &j.StageText, &j.ErrorMsg, &j.PayloadJSON, &j.ResultJSON, &j.CreatedAt, &j.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("任务不存在")
	}
	return &j, err
}

func (s *Store) ListJobs(ctx context.Context, kind string, limit int) ([]BackgroundJobDTO, error) {
	return s.ListJobsFiltered(ctx, kind, "", limit)
}

func (s *Store) ListJobsFiltered(ctx context.Context, kind, targetID string, limit int) ([]BackgroundJobDTO, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	where := []string{}
	args := []any{}
	if kind != "" {
		where = append(where, "kind=?")
		args = append(args, kind)
	}
	if targetID != "" {
		where = append(where, "target_id=?")
		args = append(args, targetID)
	}
	q := `SELECT id, kind, target_type, target_id, status, progress_pct, stage_text, error_msg, payload_json, result_json, created_at, updated_at FROM background_jobs`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY CASE status WHEN 'running' THEN 0 WHEN 'queued' THEN 1 ELSE 2 END, CASE WHEN status='queued' THEN created_at END ASC, updated_at DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BackgroundJobDTO{}
	for rows.Next() {
		var j BackgroundJobDTO
		if rows.Scan(&j.ID, &j.Kind, &j.TargetType, &j.TargetID, &j.Status, &j.ProgressPct, &j.StageText, &j.ErrorMsg, &j.PayloadJSON, &j.ResultJSON, &j.CreatedAt, &j.UpdatedAt) == nil {
			out = append(out, j)
		}
	}
	return out, nil
}

func (s *Store) RecoverInterruptedJobs(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	_, err := s.db.ExecContext(ctx, `UPDATE background_jobs SET status='queued', stage_text='服务重启后恢复排队', updated_at=? WHERE status='running'`, now)
	return err
}

func (s *Store) ClaimNextJob(ctx context.Context, kinds []string) (*BackgroundJobDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(kinds) == 0 {
		return nil, nil
	}
	ph := make([]string, len(kinds))
	args := make([]any, len(kinds))
	for i, k := range kinds {
		ph[i] = "?"
		args[i] = k
	}
	var id string
	err := s.db.QueryRowContext(ctx, `
		SELECT id FROM background_jobs WHERE status='queued' AND kind IN (`+strings.Join(ph, ",")+`)
		ORDER BY created_at ASC LIMIT 1`, args...).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	now := NowUTC()
	_, err = s.db.ExecContext(ctx, `UPDATE background_jobs SET status='running', started_at=?, updated_at=? WHERE id=?`, now, now, id)
	if err != nil {
		return nil, err
	}
	return s.GetJob(ctx, id)
}

func (s *Store) UpdateJobProgress(ctx context.Context, id string, pct int, stage string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.ExecContext(ctx, `UPDATE background_jobs SET progress_pct=?, stage_text=?, updated_at=? WHERE id=?`, pct, stage, NowUTC(), id)
}

func (s *Store) FinishJob(ctx context.Context, id, status, stage, errMsg, resultJSON string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	pct := 100
	if status != "succeeded" {
		pct = 0
	}
	if resultJSON == "" {
		resultJSON = "{}"
	}
	_, _ = s.db.ExecContext(ctx, `
		UPDATE background_jobs SET status=?, progress_pct=CASE WHEN ?='succeeded' THEN 100 ELSE progress_pct END,
		stage_text=?, error_msg=?, result_json=?, finished_at=?, updated_at=? WHERE id=?`,
		status, status, stage, errMsg, resultJSON, now, now, id)
	_ = pct
}

func (s *Store) RetryJob(ctx context.Context, id string) (*BackgroundJobDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var curStatus string
	if err := s.db.QueryRowContext(ctx, `SELECT status FROM background_jobs WHERE id=?`, id).Scan(&curStatus); err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNotFound("任务不存在")
		}
		return nil, err
	}
	if curStatus != "failed" && curStatus != "cancelled" {
		return nil, ErrConflict("JOB_NOT_RETRYABLE", "仅失败或已取消的任务允许重试（当前状态："+curStatus+"）")
	}
	now := NowUTC()
	_, err := s.db.ExecContext(ctx, `UPDATE background_jobs SET status='queued', progress_pct=0, stage_text='手动重试排队', error_msg='', updated_at=? WHERE id=? AND status IN ('failed','cancelled')`, now, id)
	if err != nil {
		return nil, err
	}
	return s.GetJob(ctx, id)
}

// Fonts
func (s *Store) ListFonts(ctx context.Context, workID string) ([]FontDTO, error) {
	var rows *sql.Rows
	var err error
	if workID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, scope, COALESCE(work_id,''), family_name, filename, size_bytes, created_at
			FROM fonts WHERE scope='global' OR work_id=? ORDER BY scope ASC, family_name ASC`, workID)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, scope, COALESCE(work_id,''), family_name, filename, size_bytes, created_at
			FROM fonts ORDER BY scope ASC, family_name ASC`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FontDTO{}
	for rows.Next() {
		var f FontDTO
		if rows.Scan(&f.ID, &f.Scope, &f.WorkID, &f.FamilyName, &f.Filename, &f.SizeBytes, &f.CreatedAt) == nil {
			f.DownloadURL = s.prefixURL("/api/fonts/file/" + f.ID)
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *Store) AddFont(ctx context.Context, scope, workID, mediaFileID, familyName, filename, relPath, hash string, sizeBytes int64) (*FontDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := NewID("fnt_", 6)
	now := NowUTC()
	var wParam, mParam any
	if workID != "" {
		wParam = workID
	}
	if mediaFileID != "" {
		mParam = mediaFileID
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO fonts(id, scope, work_id, media_file_id, family_name, filename, rel_path, size_bytes, sha256, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`,
		id, scope, wParam, mParam, familyName, filename, relPath, sizeBytes, hash, now,
	)
	if err != nil {
		return nil, err
	}
	return &FontDTO{
		ID:          id,
		Scope:       scope,
		WorkID:      workID,
		FamilyName:  familyName,
		Filename:    filename,
		SizeBytes:   sizeBytes,
		DownloadURL: s.prefixURL("/api/fonts/file/" + id),
		CreatedAt:   now,
	}, nil
}

func (s *Store) GetFontFile(ctx context.Context, fontID string) (absPath, filename string, err error) {
	var rel string
	err = s.db.QueryRowContext(ctx, `SELECT rel_path, filename FROM fonts WHERE id=?`, fontID).Scan(&rel, &filename)
	if err == sql.ErrNoRows {
		return "", "", ErrNotFound("字体文件不存在")
	}
	if err != nil {
		return "", "", err
	}
	return filepath.Join(s.cfg.FontsDir(), filepath.FromSlash(rel)), filename, nil
}

func (s *Store) DeleteFont(ctx context.Context, fontID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rel string
	if err := s.db.QueryRowContext(ctx, `SELECT rel_path FROM fonts WHERE id=?`, fontID).Scan(&rel); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound("字体不存在")
		}
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM fonts WHERE id=?`, fontID)
	if err == nil && rel != "" {
		_ = os.Remove(filepath.Join(s.cfg.FontsDir(), filepath.FromSlash(rel)))
	}
	return err
}

// External signed 12h player tokens
func (s *Store) CreateExternalToken(ctx context.Context, mediaFileID, subtitleID, gateway, playerHint string) (rawToken string, dto *ExternalTokenDTO, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var workTitle string
	if err := s.db.QueryRowContext(ctx, `SELECT w.title FROM media_files m JOIN works w ON w.id=m.work_id WHERE m.id=? AND m.status='active'`, mediaFileID).Scan(&workTitle); err != nil {
		if err == sql.ErrNoRows {
			return "", nil, ErrNotFound("目标媒体原件不存在")
		}
		return "", nil, err
	}

	rawBytes := make([]byte, 24)
	_, _ = rand.Read(rawBytes)
	rawToken = "ext_" + hex.EncodeToString(rawBytes)
	sum := sha256.Sum256([]byte(rawToken))
	hashHex := hex.EncodeToString(sum[:])
	shortCode := rawToken[:8] + "…" + rawToken[len(rawToken)-4:]

	id := NewID("tok_", 6)
	now := NowUTC()
	exp := time.Now().UTC().Add(12 * time.Hour).Format(time.RFC3339)

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO external_tokens(id, token_hash, short_code, media_file_id, subtitle_id, gateway, player_hint, expires_at, created_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		id, hashHex, shortCode, mediaFileID, subtitleID, gateway, playerHint, exp, now,
	)
	if err != nil {
		return "", nil, err
	}
	return rawToken, &ExternalTokenDTO{
		ID:          id,
		MediaFileID: mediaFileID,
		WorkTitle:   workTitle,
		PlayerHint:  playerHint,
		Gateway:     gateway,
		ExpiresIn:   HumanDurationUntil(exp),
		ExpiresAt:   exp,
		ShortCode:   shortCode,
	}, nil
}

func (s *Store) VerifyExternalToken(ctx context.Context, rawToken string) (mediaFileID, subtitleID string, err error) {
	sum := sha256.Sum256([]byte(rawToken))
	hashHex := hex.EncodeToString(sum[:])
	var exp string
	var revoked sql.NullString
	err = s.db.QueryRowContext(ctx, `
		SELECT media_file_id, subtitle_id, expires_at, revoked_at
		FROM external_tokens WHERE token_hash=?`, hashHex,
	).Scan(&mediaFileID, &subtitleID, &exp, &revoked)
	if err == sql.ErrNoRows || revoked.Valid {
		return "", "", ErrNotFound("外部直链令牌无效或已吊销")
	}
	if err != nil {
		return "", "", err
	}
	if exp <= NowUTC() {
		return "", "", ErrNotFound("外部直链令牌已过期")
	}
	return mediaFileID, subtitleID, nil
}

func (s *Store) ListExternalTokens(ctx context.Context) ([]ExternalTokenDTO, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT t.id, t.media_file_id, w.title, t.player_hint, t.gateway, t.expires_at, t.short_code
		FROM external_tokens t
		JOIN media_files m ON m.id = t.media_file_id
		JOIN works w ON w.id = m.work_id
		WHERE t.revoked_at IS NULL AND t.expires_at > ?
		ORDER BY t.created_at DESC`, NowUTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExternalTokenDTO{}
	for rows.Next() {
		var t ExternalTokenDTO
		if rows.Scan(&t.ID, &t.MediaFileID, &t.WorkTitle, &t.PlayerHint, &t.Gateway, &t.ExpiresAt, &t.ShortCode) == nil {
			t.ExpiresIn = HumanDurationUntil(t.ExpiresAt)
			out = append(out, t)
		}
	}
	return out, nil
}

func (s *Store) RevokeExternalToken(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if id == "" || id == "all" {
		_, err := s.db.ExecContext(ctx, `UPDATE external_tokens SET revoked_at=? WHERE revoked_at IS NULL`, NowUTC())
		return err
	}
	_, err := s.db.ExecContext(ctx, `UPDATE external_tokens SET revoked_at=? WHERE id=?`, NowUTC(), id)
	return err
}

// Export artifacts (RTX 3070 offline MP4 + public L1 cache reuse)
func (s *Store) ListExports(ctx context.Context) ([]ExportTaskDTO, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.media_file_id, m.work_id, w.title, e.profile_label, e.size_bytes,
		       e.status, j.progress_pct, j.stage_text, e.public_reusable, e.expires_at
		FROM export_artifacts e
		JOIN media_files m ON m.id = e.media_file_id
		JOIN works w ON w.id = m.work_id
		JOIN background_jobs j ON j.id = e.job_id
		WHERE e.status <> 'expired'
		ORDER BY e.created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExportTaskDTO{}
	for rows.Next() {
		var t ExportTaskDTO
		var reusable int
		var exp string
		if rows.Scan(&t.ID, &t.MediaFileID, &t.WorkID, &t.WorkTitle, &t.Profile, &t.SizeBytes,
			&t.Status, &t.ProgressPct, &t.EtaText, &reusable, &exp) == nil {
			t.SizeGB = FormatGB(t.SizeBytes)
			t.PublicReusable = reusable == 1
			t.DaysLeft = DaysRemaining(exp)
			if t.Status == "ready" {
				t.DownloadURL = s.prefixURL("/api/exports/" + t.ID + "/download")
				t.StreamURL = s.prefixURL("/api/exports/" + t.ID + "/stream")
			}
			out = append(out, t)
		}
	}
	return out, nil
}

type CreateExportRecord struct {
	ExportID       string
	MediaFileID    string
	ProfileLabel   string
	TargetHeight   int
	TargetKbps     int
	AudioTrackID   string
	SubMode        string
	SubtitleID     string
	PublicReusable bool
	PayloadJSON    string
}

func (s *Store) CreateExportWithJob(ctx context.Context, rec CreateExportRecord) (*BackgroundJobDTO, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	jobID := NewID("job_", 6)
	days := s.GetIntSetting(ctx, "export_retention_days", 7)
	expAt := time.Now().UTC().Add(time.Duration(days) * 24 * time.Hour).Format(time.RFC3339)
	reusable := 0
	if rec.PublicReusable {
		reusable = 1
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO background_jobs(id, kind, target_type, target_id, status, progress_pct, stage_text, payload_json, created_at, updated_at)
		VALUES (?,'export_mp4','media',?,'queued',0,'排队中',?,?,?)`,
		jobID, rec.MediaFileID, rec.PayloadJSON, now, now,
	); err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO export_artifacts(
			id, media_file_id, job_id, profile_label, target_height, target_kbps,
			audio_track_id, sub_mode, subtitle_id, public_reusable, rel_path, size_bytes,
			status, expires_at, last_accessed_at, created_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,0,'encoding',?,?,?)`,
		rec.ExportID, rec.MediaFileID, jobID, rec.ProfileLabel, rec.TargetHeight, rec.TargetKbps,
		rec.AudioTrackID, rec.SubMode, rec.SubtitleID, reusable, rec.ExportID+".mp4", expAt, now, now,
	); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.GetJob(ctx, jobID)
}

func (s *Store) FindReusableExport(ctx context.Context, mediaFileID, audioTrackID string, isPrimaryAudio bool, maxHeight int, maxKbps int) (exportID, absPath, profileLabel string, ok bool) {
	var rel string
	primInt := 0
	if isPrimaryAudio {
		primInt = 1
	}
	err := s.db.QueryRowContext(ctx, `
		SELECT id, rel_path, profile_label FROM export_artifacts
		WHERE media_file_id=? AND public_reusable=1 AND status='ready' AND expires_at > ?
		  AND target_height <= ? AND target_kbps <= ?
		  AND (? = '' OR audio_track_id = ? OR (? = 1 AND audio_track_id = ''))
		ORDER BY target_height DESC, target_kbps DESC LIMIT 1`,
		mediaFileID, NowUTC(), maxHeight, maxKbps+1200, audioTrackID, audioTrackID, primInt,
	).Scan(&exportID, &rel, &profileLabel)
	if err != nil {
		return "", "", "", false
	}
	abs := filepath.Join(s.cfg.ExportsDir(), filepath.FromSlash(rel))
	if _, err := os.Stat(abs); err != nil {
		return "", "", "", false
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE export_artifacts SET last_accessed_at=? WHERE id=?`, NowUTC(), exportID)
	return exportID, abs, profileLabel, true
}

func (s *Store) GetExportFile(ctx context.Context, exportID string) (absPath, filename string, err error) {
	var rel, title, profile string
	err = s.db.QueryRowContext(ctx, `
		SELECT e.rel_path, w.title, e.profile_label
		FROM export_artifacts e
		JOIN media_files m ON m.id=e.media_file_id
		JOIN works w ON w.id=m.work_id
		WHERE e.id=? AND e.status='ready'`, exportID).Scan(&rel, &title, &profile)
	if err == sql.ErrNoRows {
		return "", "", ErrNotFound("导出文件不存在或尚未完成")
	}
	if err != nil {
		return "", "", err
	}
	_, _ = s.db.ExecContext(ctx, `UPDATE export_artifacts SET last_accessed_at=? WHERE id=?`, NowUTC(), exportID)
	safe := strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(title)
	return filepath.Join(s.cfg.ExportsDir(), filepath.FromSlash(rel)), fmt.Sprintf("%s_%s.mp4", safe, exportID), nil
}

func (s *Store) DeleteExport(ctx context.Context, exportID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rel string
	if err := s.db.QueryRowContext(ctx, `SELECT rel_path FROM export_artifacts WHERE id=?`, exportID).Scan(&rel); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound("导出记录不存在")
		}
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM export_artifacts WHERE id=?`, exportID)
	if err == nil && rel != "" {
		_ = os.Remove(filepath.Join(s.cfg.ExportsDir(), filepath.FromSlash(rel)))
	}
	return err
}

func (s *Store) cleanupExportsForMedia(ctx context.Context, mediaFileID string) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, rel_path FROM export_artifacts WHERE media_file_id=?`, mediaFileID)
	if err != nil {
		return
	}
	type pair struct{ id, rel string }
	var list []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.id, &p.rel) == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	for _, p := range list {
		_ = os.Remove(filepath.Join(s.cfg.ExportsDir(), filepath.FromSlash(p.rel)))
		_, _ = s.db.ExecContext(ctx, `DELETE FROM export_artifacts WHERE id=?`, p.id)
	}
}

// Trash management
func (s *Store) ListTrash(ctx context.Context) ([]TrashItemDTO, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, entity_type, entity_id, work_id, title, origin_note, size_bytes, deleted_at, expires_at
		FROM trash_items ORDER BY deleted_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TrashItemDTO{}
	for rows.Next() {
		var t TrashItemDTO
		var exp string
		if rows.Scan(&t.ID, &t.EntityType, &t.EntityID, &t.WorkID, &t.Title, &t.OriginNote, &t.SizeBytes, &t.DeletedAt, &exp) == nil {
			t.SizeGB = FormatGB(t.SizeBytes)
			t.DaysLeft = DaysRemaining(exp)
			out = append(out, t)
		}
	}
	return out, nil
}

func (s *Store) RestoreTrashItem(ctx context.Context, trashID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var entityType, entityID, workID, trashRel, origRel string
	err := s.db.QueryRowContext(ctx, `
		SELECT entity_type, entity_id, work_id, trash_rel_path, original_rel_path
		FROM trash_items WHERE id=?`, trashID,
	).Scan(&entityType, &entityID, &workID, &trashRel, &origRel)
	if err == sql.ErrNoRows {
		return ErrNotFound("回收站条目不存在")
	}
	if err != nil {
		return err
	}

	now := NowUTC()
	switch entityType {
	case "media_release":
		srcAbs := filepath.Join(s.cfg.TrashDir(), filepath.FromSlash(trashRel))
		dstAbs := filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(origRel))
		if _, err := os.Stat(srcAbs); err != nil {
			return ErrNotFound("回收站物理视频文件缺失，无法还原")
		}

		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()

		var epID string
		_ = tx.QueryRowContext(ctx, `SELECT COALESCE(episode_id,'') FROM media_files WHERE id=?`, entityID).Scan(&epID)
		if _, err := tx.ExecContext(ctx, `UPDATE media_files SET status='active', rel_path=?, updated_at=? WHERE id=?`, origRel, now, entityID); err != nil {
			return ErrConflict("MEDIA_SLOT_OCCUPIED", "目标作品/单集已绑定其他视频原件或存在同哈希原件，请先释放后再还原")
		}
		if epID == "" {
			_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET media_file_id=? WHERE work_id=? AND episode_id IS NULL AND source='external' AND media_file_id IS NULL`, entityID, workID)
		} else {
			_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET media_file_id=? WHERE work_id=? AND episode_id=? AND source='external' AND media_file_id IS NULL`, entityID, workID, epID)
		}
		var wasDeleted sql.NullString
		_ = tx.QueryRowContext(ctx, `SELECT deleted_at FROM works WHERE id=?`, workID).Scan(&wasDeleted)
		if wasDeleted.Valid {
			_, _ = tx.ExecContext(ctx, `UPDATE works SET deleted_at=NULL, updated_at=? WHERE id=?`, now, workID)
			_, _ = tx.ExecContext(ctx, `DELETE FROM trash_items WHERE entity_type='work' AND entity_id=?`, workID)
			_ = s.rebuildWorkFTSTx(ctx, tx, workID)
		}
		_, _ = tx.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, trashID)

		if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
			return err
		}
		if err := os.Rename(srcAbs, dstAbs); err != nil {
			return fmt.Errorf("restore media file: %w", err)
		}
		if err := tx.Commit(); err != nil {
			_ = os.Rename(dstAbs, srcAbs)
			return err
		}
		_ = os.Remove(filepath.Dir(srcAbs))
		_, _ = s.db.ExecContext(ctx, `
			INSERT INTO background_jobs(id, kind, target_type, target_id, status, progress_pct, stage_text, payload_json, created_at, updated_at)
			VALUES (?,'preprocess','media',?,'queued',0,'还原后重新预处理',?,?,?)`,
			NewID("job_", 6), entityID, fmt.Sprintf(`{"mediaFileId":%q}`, entityID), now, now,
		)
	case "work":
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		_, _ = tx.ExecContext(ctx, `UPDATE works SET deleted_at=NULL, updated_at=? WHERE id=?`, now, entityID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, trashID)
		_ = s.rebuildWorkFTSTx(ctx, tx, entityID)
		return tx.Commit()
	case "highlight":
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		_, _ = tx.ExecContext(ctx, `UPDATE highlights SET deleted_at=NULL, updated_at=? WHERE id=?`, now, entityID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, trashID)
		_ = s.rebuildHighlightFTSByIDTx(ctx, tx, entityID)
		return tx.Commit()
	default:
		_, _ = s.db.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, trashID)
	}
	return nil
}

func (s *Store) EmptyTrash(ctx context.Context, expiredOnly bool) (int64, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	q := `SELECT id, entity_type, entity_id, trash_rel_path, size_bytes FROM trash_items`
	args := []any{}
	if expiredOnly {
		q += ` WHERE expires_at <= ?`
		args = append(args, NowUTC())
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return 0, 0, err
	}
	type tRow struct {
		id, eType, eID, rel string
		size                int64
	}
	var list []tRow
	for rows.Next() {
		var r tRow
		if rows.Scan(&r.id, &r.eType, &r.eID, &r.rel, &r.size) == nil {
			list = append(list, r)
		}
	}
	rows.Close()

	var freed int64
	for _, r := range list {
		if r.rel != "" {
			abs := filepath.Join(s.cfg.TrashDir(), filepath.FromSlash(r.rel))
			_ = os.Remove(abs)
			_ = os.Remove(filepath.Dir(abs))
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return freed, 0, err
		}
		switch r.eType {
		case "media_release":
			_, _ = tx.ExecContext(ctx, `DELETE FROM media_files WHERE id=? AND status='trashed'`, r.eID)
		case "work":
			_, _ = tx.ExecContext(ctx, `DELETE FROM highlights_fts WHERE work_id=?`, r.eID)
			_, _ = tx.ExecContext(ctx, `DELETE FROM works_fts WHERE work_id=?`, r.eID)
			_, _ = tx.ExecContext(ctx, `DELETE FROM works WHERE id=? AND deleted_at IS NOT NULL`, r.eID)
		case "highlight":
			var rawP, burnP string
			_ = tx.QueryRowContext(ctx, `SELECT raw_still_path, burned_still_path FROM highlights WHERE id=?`, r.eID).Scan(&rawP, &burnP)
			if rawP != "" {
				_ = os.Remove(filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(rawP)))
			}
			if burnP != "" {
				_ = os.Remove(filepath.Join(s.cfg.HighlightsDir(), filepath.FromSlash(burnP)))
			}
			_, _ = tx.ExecContext(ctx, `DELETE FROM highlights_fts WHERE highlight_id=?`, r.eID)
			_, _ = tx.ExecContext(ctx, `DELETE FROM highlights WHERE id=? AND deleted_at IS NOT NULL`, r.eID)
		}
		_, _ = tx.ExecContext(ctx, `DELETE FROM trash_items WHERE id=?`, r.id)
		if err := tx.Commit(); err != nil {
			return freed, 0, err
		}
		if r.eType == "work" {
			_ = os.RemoveAll(filepath.Join(s.cfg.ArtworkDir(), r.eID))
			_ = os.RemoveAll(filepath.Join(s.cfg.SubtitlesDir(), r.eID))
			_ = os.RemoveAll(filepath.Join(s.cfg.FontsDir(), "works", r.eID))
			_ = os.RemoveAll(filepath.Join(s.cfg.HighlightsDir(), r.eID))
		}
		freed += r.size
	}
	return freed, len(list), nil
}

// 5-Directory Telemetry
func (s *Store) GetSystemTelemetry(ctx context.Context, gateway string, liveUsed, liveMax, bgUsed, bgMax int) (*SystemTelemetryDTO, error) {
	tel := &SystemTelemetryDTO{
		Gateway:          gateway,
		LiveGPUSlotsUsed: liveUsed,
		LiveGPUSlotsMax:  liveMax,
		BgGPUSlotsUsed:   bgUsed,
		BgGPUSlotsMax:    bgMax,
		CurioEnabled:     s.cfg.CurioURL != "",
		YuyanEnabled:     s.cfg.YuyanURL != "",
	}

	var totalWorks, mediaWorks int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE deleted_at IS NULL`).Scan(&totalWorks)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT m.work_id) FROM media_files m JOIN works w ON w.id=m.work_id AND w.deleted_at IS NULL WHERE m.status='active'`).Scan(&mediaWorks)
	tel.MediaWorkCount = mediaWorks
	tel.ArchiveWorkCount = totalWorks - mediaWorks
	if tel.ArchiveWorkCount < 0 {
		tel.ArchiveWorkCount = 0
	}
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM trash_items`).Scan(&tel.TrashCount)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM fonts`).Scan(&tel.FontCount)
	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(CASE WHEN m.normalized=1 THEN 1 ELSE 0 END), 0)
		FROM media_files m
		JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
		LEFT JOIN episodes e ON e.id = m.episode_id
		WHERE m.status='active' AND (m.episode_id IS NULL OR e.deleted_at IS NULL)`).Scan(&tel.TotalMediaCount, &tel.NormalizedMediaCount)

	_ = s.db.QueryRowContext(ctx, `
		SELECT COALESCE(finished_at,''), stage_text FROM background_jobs
		WHERE kind='sha256_audit' AND status='succeeded' ORDER BY finished_at DESC LIMIT 1`,
	).Scan(&tel.LastAuditAt, &tel.LastAuditSummary)

	tel.Dirs = DirUsageDTO{
		MediaBytes:   dirSizeBytes(s.cfg.MediaDir()),
		CatalogBytes: dirSizeBytes(s.cfg.CatalogDir()),
		CacheBytes:   dirSizeBytes(s.cfg.CacheDir()),
		TrashBytes:   dirSizeBytes(s.cfg.TrashDir()),
		UploadsBytes: dirSizeBytes(s.cfg.UploadsDir()),
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(s.cfg.DataDir, &st); err == nil {
		tel.Dirs.DiskTotal = int64(st.Blocks) * int64(st.Bsize)
		tel.Dirs.DiskFree = int64(st.Bavail) * int64(st.Bsize)
	}
	return tel, nil
}

func dirSizeBytes(root string) int64 {
	var total int64
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			total += info.Size()
		}
		return nil
	})
	return total
}


// EnqueueNormalizeAll queues preprocess (canonical MP4 normalization + PGS/VOBSUB OCR + sprites)
// for every active unnormalized media file (ordered smallest-first so fast remuxes finish first).
func (s *Store) EnqueueNormalizeAll(ctx context.Context) (enqueued int, alreadyNormalized int, skippedActive int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_ = s.db.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM media_files m
		JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
		LEFT JOIN episodes e ON e.id = m.episode_id
		WHERE m.status='active' AND m.normalized=1 AND (m.episode_id IS NULL OR e.deleted_at IS NULL)`).Scan(&alreadyNormalized)

	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id FROM media_files m
		JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
		LEFT JOIN episodes e ON e.id = m.episode_id
		WHERE m.status='active' AND m.normalized=0 AND (m.episode_id IS NULL OR e.deleted_at IS NULL)
		ORDER BY m.size_bytes ASC`)
	if err != nil {
		return 0, alreadyNormalized, 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()

	now := NowUTC()
	for _, mid := range ids {
		var cnt int
		_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM background_jobs WHERE kind='preprocess' AND target_id=? AND status IN ('queued','running')`, mid).Scan(&cnt)
		if cnt > 0 {
			skippedActive++
			continue
		}
		jobID := NewID("job_", 6)
		payload := fmt.Sprintf(`{"mediaFileId":%q}`, mid)
		if _, insErr := s.db.ExecContext(ctx, `
			INSERT INTO background_jobs(id, kind, target_type, target_id, status, progress_pct, stage_text, payload_json, created_at, updated_at)
			VALUES (?,'preprocess','media',?,'queued',0,'排队等待规范化 MP4',?,?,?)`,
			jobID, mid, payload, now, now,
		); insErr == nil {
			enqueued++
		}
	}
	return enqueued, alreadyNormalized, skippedActive, nil
}
