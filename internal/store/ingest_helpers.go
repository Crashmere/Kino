package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type UploadSessionRecord struct {
	ID             string
	Filename       string
	ExpectedSize   int64
	ReceivedBytes  int64
	ChunkSize      int64
	ExpectedSHA256 string
	Purpose        string
	MetaJSON       string
	TempPath       string
	Status         string
	ExpiresAt      string
}

func (s *Store) CheckDuplicateSHA256(ctx context.Context, hash string) (existingID, title, status string, dup bool) {
	hash = strings.ToLower(strings.TrimSpace(hash))
	if hash == "" {
		return "", "", "", false
	}
	err := s.db.QueryRowContext(ctx, `
		SELECT m.id, w.title, m.status FROM media_files m
		JOIN works w ON w.id = m.work_id
		WHERE m.sha256 = ? AND m.status = 'active' AND w.deleted_at IS NULL LIMIT 1`, hash,
	).Scan(&existingID, &title, &status)
	if err == nil {
		return existingID, title, status, true
	}
	return "", "", "", false
}

func (s *Store) CreateUploadSession(ctx context.Context, filename string, expectedSize, chunkSize int64, expectedSHA, purpose, metaJSON string) (*UploadSessionRecord, error) {
	if expectedSHA != "" {
		if _, title, st, dup := s.CheckDuplicateSHA256(ctx, expectedSHA); dup {
			msg := fmt.Sprintf("相同 SHA-256 的文件已存在于片库《%s》（状态：%s）", title, st)
			return nil, ErrConflict("DUPLICATE_SHA256", msg)
		}
	}
	if chunkSize <= 0 {
		chunkSize = 64 * 1024 * 1024
	}
	if chunkSize > 128*1024*1024 {
		chunkSize = 128 * 1024 * 1024
	}
	id := NewID("u_", 16) // 32 hex chars matching nginx regex u_[0-9a-f]{32}
	tempRel := id + ".part"
	abs := filepath.Join(s.cfg.UploadsDir(), tempRel)
	f, err := os.Create(abs)
	if err != nil {
		return nil, err
	}
	f.Close()

	now := NowUTC()
	exp := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	if metaJSON == "" {
		metaJSON = "{}"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO upload_sessions(id, filename, expected_size, received_bytes, chunk_size, expected_sha256, purpose, meta_json, temp_path, status, expires_at, created_at, updated_at)
		VALUES (?,?,?,0,?,?,?,?,?,'uploading',?,?,?)`,
		id, filename, expectedSize, chunkSize, strings.ToLower(strings.TrimSpace(expectedSHA)), purpose, metaJSON, tempRel, exp, now, now,
	)
	if err != nil {
		_ = os.Remove(abs)
		return nil, err
	}
	return s.GetUploadSession(ctx, id)
}

func (s *Store) GetUploadSession(ctx context.Context, id string) (*UploadSessionRecord, error) {
	var r UploadSessionRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT id, filename, expected_size, received_bytes, chunk_size, expected_sha256, purpose, meta_json, temp_path, status, expires_at
		FROM upload_sessions WHERE id=?`, id,
	).Scan(&r.ID, &r.Filename, &r.ExpectedSize, &r.ReceivedBytes, &r.ChunkSize, &r.ExpectedSHA256, &r.Purpose, &r.MetaJSON, &r.TempPath, &r.Status, &r.ExpiresAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("上传会话不存在")
	}
	return &r, err
}

func (s *Store) UpdateUploadOffset(ctx context.Context, id string, received int64, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `UPDATE upload_sessions SET received_bytes=?, status=?, updated_at=? WHERE id=?`, received, status, NowUTC(), id)
	return err
}

func (s *Store) AbortUploadSession(ctx context.Context, id string) error {
	sess, err := s.GetUploadSession(ctx, id)
	if err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(s.cfg.UploadsDir(), sess.TempPath))
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.db.ExecContext(ctx, `UPDATE upload_sessions SET status='aborted', updated_at=? WHERE id=?`, NowUTC(), id)
	return err
}

func (s *Store) CleanupExpiredUploads(ctx context.Context) {
	staleVerifying := time.Now().UTC().Add(-1 * time.Hour).Format(time.RFC3339)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, temp_path FROM upload_sessions
		WHERE (status='uploading' AND expires_at <= ?) OR (status='verifying' AND updated_at <= ?)`,
		NowUTC(), staleVerifying)
	if err != nil {
		return
	}
	type pair struct{ id, temp string }
	var list []pair
	for rows.Next() {
		var p pair
		if rows.Scan(&p.id, &p.temp) == nil {
			list = append(list, p)
		}
	}
	rows.Close()
	for _, p := range list {
		_ = os.Remove(filepath.Join(s.cfg.UploadsDir(), p.temp))
		_, _ = s.db.ExecContext(ctx, `UPDATE upload_sessions SET status='aborted', updated_at=? WHERE id=?`, NowUTC(), p.id)
	}
}

// BindMediaFile binds a finalized media file inside data/media/ to a movie Work or Episode.
// If replace=true, any existing active MediaFile on that slot is moved to trash cleanly while preserving upper-layer data.
// ValidateBindSlot checks work/episode validity, duplicate SHA-256, and slot occupancy BEFORE touching files on disk.
func (s *Store) ValidateBindSlot(ctx context.Context, workID, episodeID, shaHex string, replace bool) error {
	if _, title, st, dup := s.CheckDuplicateSHA256(ctx, shaHex); dup {
		return ErrConflict("DUPLICATE_SHA256", fmt.Sprintf("相同 SHA-256 的原件已存在于《%s》（%s）", title, st))
	}
	var workKind string
	if err := s.db.QueryRowContext(ctx, `SELECT kind FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&workKind); err != nil {
		if err == sql.ErrNoRows {
			return ErrNotFound("目标作品不存在")
		}
		return err
	}
	if workKind == "series" && episodeID == "" {
		return ErrBadRequest("MISSING_EPISODE", "剧集导入必须指定目标单集 episodeId")
	}
	if episodeID != "" {
		var epCnt int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE id=? AND work_id=? AND deleted_at IS NULL`, episodeID, workID).Scan(&epCnt); err != nil || epCnt == 0 {
			return ErrNotFound("目标单集不存在或不属于该作品")
		}
	}
	if !replace {
		var oldID string
		if episodeID == "" {
			_ = s.db.QueryRowContext(ctx, `SELECT id FROM media_files WHERE work_id=? AND episode_id IS NULL AND status='active'`, workID).Scan(&oldID)
		} else {
			_ = s.db.QueryRowContext(ctx, `SELECT id FROM media_files WHERE episode_id=? AND status='active'`, episodeID).Scan(&oldID)
		}
		if oldID != "" {
			return ErrConflict("MEDIA_EXISTS", "目标条目已绑定视频原件，如需更换请使用显式替换")
		}
	}
	return nil
}

func (s *Store) BindMediaFile(ctx context.Context, workID, episodeID, relPath, origFilename, shaHex string, sizeBytes int64, replace bool) (string, error) {
	if _, title, st, dup := s.CheckDuplicateSHA256(ctx, shaHex); dup {
		return "", ErrConflict("DUPLICATE_SHA256", fmt.Sprintf("相同 SHA-256 的原件已存在于《%s》（%s）", title, st))
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	retentionDays := s.GetIntSetting(ctx, "trash_retention_days", 14)
	now := NowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()

	var workKind string
	if err := tx.QueryRowContext(ctx, `SELECT kind FROM works WHERE id=? AND deleted_at IS NULL`, workID).Scan(&workKind); err != nil {
		if err == sql.ErrNoRows {
			return "", ErrNotFound("目标作品不存在")
		}
		return "", err
	}
	if workKind == "series" && episodeID == "" {
		return "", ErrBadRequest("MISSING_EPISODE", "剧集导入必须指定目标单集 episodeId")
	}
	if episodeID != "" {
		var epCnt int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM episodes WHERE id=? AND work_id=? AND deleted_at IS NULL`, episodeID, workID).Scan(&epCnt); err != nil || epCnt == 0 {
			return "", ErrNotFound("目标单集不存在或不属于该作品")
		}
	}

	var oldID, oldRel, oldSpec string
	var oldSize int64
	if episodeID == "" {
		_ = tx.QueryRowContext(ctx, `SELECT id, rel_path, spec_label, size_bytes FROM media_files WHERE work_id=? AND episode_id IS NULL AND status='active'`, workID).Scan(&oldID, &oldRel, &oldSpec, &oldSize)
	} else {
		_ = tx.QueryRowContext(ctx, `SELECT id, rel_path, spec_label, size_bytes FROM media_files WHERE episode_id=? AND status='active'`, episodeID).Scan(&oldID, &oldRel, &oldSpec, &oldSize)
	}

	var movedOldSrc, movedOldDst string
	var oldEmbSubPaths []string
	if oldID != "" {
		if !replace {
			return "", ErrConflict("MEDIA_EXISTS", "目标条目已绑定视频原件，如需更换请使用显式替换")
		}
		trashID := NewID("tr_", 6)
		trashRel := filepath.ToSlash(filepath.Join(trashID, filepath.Base(oldRel)))
		srcAbs := filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(oldRel))
		dstAbs := filepath.Join(s.cfg.TrashDir(), filepath.FromSlash(trashRel))

		if sRows, err := tx.QueryContext(ctx, `SELECT rel_path FROM media_subtitles WHERE media_file_id=? AND source='embedded' AND rel_path<>''`, oldID); err == nil {
			for sRows.Next() {
				var sr string
				if sRows.Scan(&sr) == nil {
					oldEmbSubPaths = append(oldEmbSubPaths, sr)
				}
			}
			sRows.Close()
		}

		if _, err := tx.ExecContext(ctx, `UPDATE media_files SET status='trashed', rel_path=?, updated_at=? WHERE id=?`, trashRel, now, oldID); err != nil {
			return "", err
		}
		_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET media_file_id=NULL WHERE media_file_id=? AND source='external'`, oldID)
		_, _ = tx.ExecContext(ctx, `DELETE FROM media_subtitles WHERE media_file_id=? AND source='embedded'`, oldID)
		exp := time.Now().UTC().Add(time.Duration(retentionDays) * 24 * time.Hour).Format(time.RFC3339)
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO trash_items(id, entity_type, entity_id, work_id, title, origin_note, trash_rel_path, original_rel_path, size_bytes, deleted_at, expires_at)
			VALUES (?,'media_release',?,?,?, ?,?,?, ?,?,?)`,
			trashID, oldID, workID, fmt.Sprintf("被替换的旧原件 (%s)", oldSpec), "显式替换时保留历史评分、高光与外挂字幕", trashRel, oldRel, oldSize, now, exp,
		); err != nil {
			return "", err
		}
		if _, err := os.Stat(srcAbs); err == nil {
			if err := os.MkdirAll(filepath.Dir(dstAbs), 0o755); err != nil {
				return "", err
			}
			if err := os.Rename(srcAbs, dstAbs); err != nil {
				return "", fmt.Errorf("move replaced media to trash: %w", err)
			}
			movedOldSrc, movedOldDst = srcAbs, dstAbs
		}
	}

	rollbackMove := func() {
		if movedOldDst != "" && movedOldSrc != "" {
			_ = os.Rename(movedOldDst, movedOldSrc)
			_ = os.Remove(filepath.Dir(movedOldDst))
		}
	}

	mediaID := NewID("mf_", 6)
	var epParam any
	if episodeID != "" {
		epParam = episodeID
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(origFilename)), ".")
	_, err = tx.ExecContext(ctx, `
		INSERT INTO media_files(
			id, work_id, episode_id, rel_path, orig_filename, container, size_bytes, sha256,
			prep_status, status, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,'pending','active',?,?)`,
		mediaID, workID, epParam, relPath, origFilename, ext, sizeBytes, strings.ToLower(shaHex), now, now,
	)
	if err != nil {
		rollbackMove()
		return "", err
	}

	if episodeID == "" {
		_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET media_file_id=? WHERE work_id=? AND episode_id IS NULL AND source='external'`, mediaID, workID)
	} else {
		_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET media_file_id=? WHERE work_id=? AND episode_id=? AND source='external'`, mediaID, workID, episodeID)
	}

	if err := tx.Commit(); err != nil {
		rollbackMove()
		return "", err
	}

	if oldID != "" {
		_ = os.RemoveAll(filepath.Join(s.cfg.SpritesDir(), oldID))
		s.cleanupExportsForMedia(ctx, oldID)
		for _, sr := range oldEmbSubPaths {
			_ = os.Remove(filepath.Join(s.cfg.SubtitlesDir(), filepath.FromSlash(sr)))
		}
	}
	return mediaID, nil
}

type MediaRecord struct {
	ID           string
	WorkID       string
	EpisodeID    string
	RelPath      string
	AbsPath      string
	OrigFilename string
	Container    string
	SizeBytes    int64
	SHA256       string
	DurationMs   int64
	Width        int
	Height       int
	VideoCodec   string
	BitDepth     int
	HDRType      string
	FPSNum       int
	FPSDen       int
	BitrateBps   int64
	SpecLabel    string
	HasSprite    bool
	SpriteVTT    string
	Normalized   bool
}

func (s *Store) GetMediaRecord(ctx context.Context, mediaID string) (*MediaRecord, error) {
	var r MediaRecord
	var hasSpr, normInt int
	err := s.db.QueryRowContext(ctx, `
		SELECT m.id, m.work_id, COALESCE(m.episode_id,''), m.rel_path, m.orig_filename, m.container, m.size_bytes, m.sha256,
		       m.duration_ms, m.width, m.height, m.video_codec, m.bit_depth, m.hdr_type, m.fps_num, m.fps_den, m.bitrate_bps,
		       m.spec_label, m.has_sprite, m.sprite_vtt_path, m.normalized
		FROM media_files m
		JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
		LEFT JOIN episodes e ON e.id = m.episode_id
		WHERE m.id=? AND m.status='active' AND (m.episode_id IS NULL OR e.deleted_at IS NULL)`, mediaID,
	).Scan(&r.ID, &r.WorkID, &r.EpisodeID, &r.RelPath, &r.OrigFilename, &r.Container, &r.SizeBytes, &r.SHA256,
		&r.DurationMs, &r.Width, &r.Height, &r.VideoCodec, &r.BitDepth, &r.HDRType, &r.FPSNum, &r.FPSDen,
		&r.BitrateBps, &r.SpecLabel, &hasSpr, &r.SpriteVTT, &normInt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("媒体原件不存在")
	}
	if err != nil {
		return nil, err
	}
	r.HasSprite = hasSpr == 1
	r.Normalized = normInt == 1
	r.AbsPath = filepath.Join(s.cfg.MediaDir(), filepath.FromSlash(r.RelPath))
	return &r, nil
}

func (s *Store) GetActiveMediaForTarget(ctx context.Context, workID, episodeID string) (*MediaRecord, error) {
	var mid string
	var err error
	if episodeID != "" {
		if workID != "" {
			err = s.db.QueryRowContext(ctx, `
				SELECT m.id FROM media_files m
				JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
				JOIN episodes e ON e.id = m.episode_id AND e.deleted_at IS NULL
				WHERE m.episode_id=? AND m.work_id=? AND m.status='active'`, episodeID, workID).Scan(&mid)
		} else {
			err = s.db.QueryRowContext(ctx, `
				SELECT m.id FROM media_files m
				JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
				JOIN episodes e ON e.id = m.episode_id AND e.deleted_at IS NULL
				WHERE m.episode_id=? AND m.status='active'`, episodeID).Scan(&mid)
		}
	} else {
		err = s.db.QueryRowContext(ctx, `
			SELECT m.id FROM media_files m
			JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
			WHERE m.work_id=? AND m.episode_id IS NULL AND m.status='active'`, workID).Scan(&mid)
	}
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("该条目当前为「仅档案」态，尚未绑定视频原件")
	}
	if err != nil {
		return nil, err
	}
	return s.GetMediaRecord(ctx, mid)
}

func (s *Store) ListAllActiveMediaRecords(ctx context.Context) ([]MediaRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id FROM media_files m
		JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
		LEFT JOIN episodes e ON e.id = m.episode_id
		WHERE m.status='active' AND (m.episode_id IS NULL OR e.deleted_at IS NULL)
		ORDER BY m.created_at ASC`)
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
	out := make([]MediaRecord, 0, len(ids))
	for _, id := range ids {
		if r, err := s.GetMediaRecord(ctx, id); err == nil {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (s *Store) MarkMediaVerified(ctx context.Context, mediaID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.db.ExecContext(ctx, `UPDATE media_files SET last_verified_at=? WHERE id=?`, NowUTC(), mediaID)
}

type SubtitleRecord struct {
	ID           string
	WorkID       string
	EpisodeID    string
	MediaFileID  string
	Source       string
	StreamIndex  int
	Format       string
	Language     string
	DisplayLabel string
	RelPath      string
	AbsPath      string
	OrigEncoding string
	OffsetMs     int64
	IsDefault    bool
	IsForced     bool
}

func (s *Store) GetSubtitleRecord(ctx context.Context, subID string) (*SubtitleRecord, error) {
	var r SubtitleRecord
	var streamIdx sql.NullInt64
	var def, forced int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, work_id, COALESCE(episode_id,''), COALESCE(media_file_id,''), source, stream_index,
		       format, language, display_label, rel_path, orig_encoding, offset_ms, is_default, is_forced
		FROM media_subtitles WHERE id=?`, subID,
	).Scan(&r.ID, &r.WorkID, &r.EpisodeID, &r.MediaFileID, &r.Source, &streamIdx,
		&r.Format, &r.Language, &r.DisplayLabel, &r.RelPath, &r.OrigEncoding, &r.OffsetMs, &def, &forced)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound("字幕不存在")
	}
	if err != nil {
		return nil, err
	}
	if streamIdx.Valid {
		r.StreamIndex = int(streamIdx.Int64)
	}
	r.IsDefault = def == 1
	r.IsForced = forced == 1
	if r.RelPath != "" {
		r.AbsPath = filepath.Join(s.cfg.SubtitlesDir(), filepath.FromSlash(r.RelPath))
	}
	return &r, nil
}

func (s *Store) InsertSubtitle(ctx context.Context, r SubtitleRecord) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := NewID("sub_", 6)
	now := NowUTC()
	var epP, mfP, stP any
	if r.EpisodeID != "" {
		epP = r.EpisodeID
	}
	if r.MediaFileID != "" {
		mfP = r.MediaFileID
	}
	if r.Source == "embedded" {
		stP = r.StreamIndex
	}
	defInt, forcedInt := 0, 0
	if r.IsDefault {
		defInt = 1
	}
	if r.IsForced {
		forcedInt = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO media_subtitles(
			id, work_id, episode_id, media_file_id, source, stream_index, format, language,
			display_label, rel_path, orig_encoding, offset_ms, is_default, is_forced, created_at, updated_at
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, r.WorkID, epP, mfP, r.Source, stP, strings.ToUpper(r.Format), r.Language,
		r.DisplayLabel, r.RelPath, r.OrigEncoding, r.OffsetMs, defInt, forcedInt, now, now,
	)
	return id, err
}

func (s *Store) PatchSubtitle(ctx context.Context, subID string, offsetMs *int64, label *string, isDefault *bool) (*SubtitleRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.GetSubtitleRecord(ctx, subID)
	if err != nil {
		return nil, err
	}
	if offsetMs != nil {
		cur.OffsetMs = *offsetMs
	}
	if label != nil && strings.TrimSpace(*label) != "" {
		cur.DisplayLabel = strings.TrimSpace(*label)
	}
	defInt := 0
	if cur.IsDefault {
		defInt = 1
	}
	if isDefault != nil {
		if *isDefault {
			defInt = 1
			_, _ = s.db.ExecContext(ctx, `UPDATE media_subtitles SET is_default=0 WHERE work_id=? AND COALESCE(episode_id,'')=?`, cur.WorkID, cur.EpisodeID)
		} else {
			defInt = 0
		}
	}
	_, err = s.db.ExecContext(ctx, `UPDATE media_subtitles SET offset_ms=?, display_label=?, is_default=?, updated_at=? WHERE id=?`,
		cur.OffsetMs, cur.DisplayLabel, defInt, NowUTC(), subID)
	if err != nil {
		return nil, err
	}
	return s.GetSubtitleRecord(ctx, subID)
}

func (s *Store) DeleteExternalSubtitle(ctx context.Context, subID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.GetSubtitleRecord(ctx, subID)
	if err != nil {
		return err
	}
	if cur.Source != "external" {
		return ErrBadRequest("CANNOT_DELETE_EMBEDDED", "不能删除内封字幕轨")
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM media_subtitles WHERE id=?`, subID)
	if err == nil && cur.AbsPath != "" {
		_ = os.Remove(cur.AbsPath)
	}
	return err
}

// Agent /ingest/v1/ diagnostics & lookup
func (s *Store) Diagnostics(ctx context.Context, filter string) ([]WorkDTO, error) {
	switch strings.TrimSpace(filter) {
	case "", "all":
		return s.ListWorks(ctx, WorkFilter{Sort: "recent"})
	case "archive_want":
		return s.ListWorks(ctx, WorkFilter{Preset: "archiveWant", Sort: "recent"})
	case "missing_zh_sub":
		return s.ListWorks(ctx, WorkFilter{Preset: "noSub", Sort: "recent"})
	case "missing_meta":
		all, err := s.ListWorks(ctx, WorkFilter{Sort: "recent"})
		if err != nil {
			return nil, err
		}
		out := []WorkDTO{}
		for _, w := range all {
			if w.Synopsis == "" || w.PosterURL == "" || (w.ExternalIDs.TMDB == "" && w.ExternalIDs.IMDb == "" && w.ExternalIDs.Douban == "" && w.ExternalIDs.Bangumi == "") {
				out = append(out, w)
			}
		}
		return out, nil
	default:
		return nil, ErrBadRequest("INVALID_FILTER", "不支持的诊断过滤器："+filter)
	}
}

func (s *Store) LookupWork(ctx context.Context, tmdb, imdb, douban, bangumi, sha, title string, year int) (*WorkDTO, error) {
	var id string
	if sha != "" {
		_ = s.db.QueryRowContext(ctx, `
			SELECT m.work_id FROM media_files m
			JOIN works w ON w.id = m.work_id AND w.deleted_at IS NULL
			WHERE m.sha256 = ? AND m.status = 'active' LIMIT 1`, strings.ToLower(strings.TrimSpace(sha))).Scan(&id)
	}
	if id == "" && tmdb != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE tmdb_id=? AND deleted_at IS NULL LIMIT 1`, tmdb).Scan(&id)
	}
	if id == "" && imdb != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE imdb_id=? AND deleted_at IS NULL LIMIT 1`, imdb).Scan(&id)
	}
	if id == "" && douban != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE douban_id=? AND deleted_at IS NULL LIMIT 1`, douban).Scan(&id)
	}
	if id == "" && bangumi != "" {
		_ = s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE bangumi_id=? AND deleted_at IS NULL LIMIT 1`, bangumi).Scan(&id)
	}
	if id == "" && title != "" {
		if year > 0 {
			_ = s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE (LOWER(title)=LOWER(?) OR LOWER(original_title)=LOWER(?)) AND year=? AND deleted_at IS NULL LIMIT 1`, title, title, year).Scan(&id)
		} else {
			_ = s.db.QueryRowContext(ctx, `SELECT id FROM works WHERE (LOWER(title)=LOWER(?) OR LOWER(original_title)=LOWER(?)) AND deleted_at IS NULL LIMIT 1`, title, title).Scan(&id)
		}
	}
	if id == "" {
		return nil, nil
	}
	return s.GetWorkDetail(ctx, id)
}


type NormalizedAudioInput struct {
	StreamIndex   int
	Codec         string
	Language      string
	Title         string
	Channels      int
	ChannelLayout string
	BitrateBps    int64
	IsDefault     bool
}

type NormalizedChapterInput struct {
	Index   int
	Title   string
	StartMs int64
	EndMs   int64
	Kind    string
}

type NormalizedMediaUpdate struct {
	MediaID      string
	WorkID       string
	EpisodeID    string
	RelPath      string
	OrigFilename string
	Container    string
	SizeBytes    int64
	SHA256       string
	DurationMs   int64
	Width        int
	Height       int
	VideoCodec   string
	VideoProfile string
	BitDepth     int
	HDRType      string
	FPSNum       int
	FPSDen       int
	BitrateBps   int64
	SpecLabel    string
	AudioTracks  []NormalizedAudioInput
	Chapters     []NormalizedChapterInput
}

// PromoteEmbeddedTextSubtitles converts already-extracted text subtitles (rel_path != '') to external
// so they survive container normalization and re-preprocessing with IDs & offsets intact.
func (s *Store) PromoteEmbeddedTextSubtitles(ctx context.Context, mediaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.QueryContext(ctx, `SELECT id, rel_path FROM media_subtitles WHERE media_file_id=? AND source='embedded' AND rel_path <> ''`, mediaID)
	if err != nil {
		return err
	}
	var toPromote []string
	for rows.Next() {
		var id, rel string
		if rows.Scan(&id, &rel) == nil && rel != "" {
			abs := filepath.Join(s.cfg.SubtitlesDir(), filepath.FromSlash(rel))
			if info, statErr := os.Stat(abs); statErr == nil && info.Size() > 0 {
				toPromote = append(toPromote, id)
			}
		}
	}
	rows.Close()
	now := NowUTC()
	for _, id := range toPromote {
		_, _ = s.db.ExecContext(ctx, `UPDATE media_subtitles SET source='external', stream_index=NULL, updated_at=? WHERE id=?`, now, id)
	}
	return nil
}

// ApplyNormalizedMedia atomically updates media_files and stream metadata after canonical MP4 conversion,
// cleans obsolete unextracted PGS/VOBSUB rows, and resets stale audio_track_id references.
func (s *Store) ApplyNormalizedMedia(ctx context.Context, u NormalizedMediaUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.ExecContext(ctx, `
		UPDATE media_files SET
			rel_path=?, orig_filename=?, container=?, size_bytes=?, sha256=?,
			duration_ms=?, width=?, height=?, video_codec=?, video_profile=?,
			bit_depth=?, hdr_type=?, fps_num=?, fps_den=?, bitrate_bps=?, spec_label=?,
			normalized=1, updated_at=?
		WHERE id=?`,
		u.RelPath, u.OrigFilename, u.Container, u.SizeBytes, u.SHA256,
		u.DurationMs, u.Width, u.Height, u.VideoCodec, u.VideoProfile,
		u.BitDepth, u.HDRType, u.FPSNum, u.FPSDen, u.BitrateBps, u.SpecLabel,
		now, u.MediaID,
	); err != nil {
		return err
	}

	_, _ = tx.ExecContext(ctx, `DELETE FROM media_audio_tracks WHERE media_file_id=?`, u.MediaID)
	for _, a := range u.AudioTracks {
		defInt := 0
		if a.IsDefault {
			defInt = 1
		}
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO media_audio_tracks(id, media_file_id, stream_index, codec, language, title, display_label, channels, channel_layout, bitrate_bps, is_default)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			NewID("aud_", 6), u.MediaID, a.StreamIndex, a.Codec, a.Language, a.Title, a.Title, a.Channels, a.ChannelLayout, a.BitrateBps, defInt,
		)
	}

	_, _ = tx.ExecContext(ctx, `DELETE FROM media_chapters WHERE media_file_id=?`, u.MediaID)
	for _, ch := range u.Chapters {
		_, _ = tx.ExecContext(ctx, `
			INSERT INTO media_chapters(media_file_id, chapter_index, title, start_ms, end_ms, kind)
			VALUES (?,?,?,?,?,?)`,
			u.MediaID, ch.Index, ch.Title, ch.StartMs, ch.EndMs, ch.Kind,
		)
	}

	// Promote any extracted text subs still marked embedded, and remove obsolete PGS/VOBSUB stream rows
	_, _ = tx.ExecContext(ctx, `UPDATE media_subtitles SET source='external', stream_index=NULL, updated_at=? WHERE media_file_id=? AND source='embedded' AND rel_path <> ''`, now, u.MediaID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM media_subtitles WHERE media_file_id=? AND source='embedded' AND rel_path = ''`, u.MediaID)

	// Clear stale audio_track_id in playback_states since audio stream IDs were refreshed
	if u.EpisodeID != "" {
		_, _ = tx.ExecContext(ctx, `UPDATE playback_states SET audio_track_id='', updated_at=? WHERE episode_id=?`, now, u.EpisodeID)
	} else {
		_, _ = tx.ExecContext(ctx, `UPDATE playback_states SET audio_track_id='', updated_at=? WHERE work_id=? AND episode_id IS NULL`, now, u.WorkID)
	}

	return tx.Commit()
}

func (s *Store) MarkMediaNormalized(ctx context.Context, mediaID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := NowUTC()
	_, err := s.db.ExecContext(ctx, `UPDATE media_files SET normalized=1, updated_at=? WHERE id=?`, now, mediaID)
	return err
}
