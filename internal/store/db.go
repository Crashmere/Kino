package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/Crashmere/Kino/internal/config"
	_ "modernc.org/sqlite"
)

type Store struct {
	cfg config.Config
	db  *sql.DB
	mu  sync.Mutex
}

func Open(cfg config.Config) (*Store, error) {
	if err := cfg.EnsureDirs(); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)", cfg.DBPath())
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single pooled connection serializes writes cleanly for a single-user server with zero SQLITE_BUSY.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	s := &Store{cfg: cfg, db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate sqlite: %w", err)
	}
	return s, nil
}

// OpenReadOnly opens an existing SQLite database without creating directories or running migrations.
func OpenReadOnly(cfg config.Config) (*Store, error) {
	if _, err := os.Stat(cfg.DBPath()); err != nil {
		return nil, fmt.Errorf("database file not found at %s: %w", cfg.DBPath(), err)
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)&_pragma=temp_store(MEMORY)", cfg.DBPath())
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite read-only: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return &Store{cfg: cfg, db: db}, nil
}

func (s *Store) Close() error          { return s.db.Close() }
func (s *Store) Config() config.Config { return s.cfg }
func (s *Store) DB() *sql.DB           { return s.db }

func (s *Store) Ping(ctx context.Context) error {
	return s.db.PingContext(ctx)
}

func (s *Store) Check(ctx context.Context, full bool) (map[string]any, error) {
	q := "PRAGMA quick_check"
	if full {
		q = "PRAGMA integrity_check"
	}
	var res string
	if err := s.db.QueryRowContext(ctx, q).Scan(&res); err != nil {
		return nil, err
	}
	var works, media, highlights int
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM works WHERE deleted_at IS NULL`).Scan(&works)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM media_files WHERE status='active'`).Scan(&media)
	_ = s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM highlights WHERE deleted_at IS NULL`).Scan(&highlights)
	return map[string]any{
		"ok":         strings.EqualFold(res, "ok"),
		"check":      res,
		"works":      works,
		"mediaFiles": media,
		"highlights": highlights,
		"dbPath":     s.cfg.DBPath(),
	}, nil
}

func (s *Store) prefixURL(rel string) string {
	p := strings.TrimSuffix(s.cfg.Prefix, "/")
	if rel == "" {
		return ""
	}
	if strings.HasPrefix(rel, "/") {
		return p + rel
	}
	return p + "/" + rel
}

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL)`); err != nil {
		return err
	}
	var current int
	_ = s.db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current)
	if current < 1 {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(schemaV1); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply schema v1: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (1, ?)`, NowUTC()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		current = 1
	}
	if current < 2 {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`DROP INDEX IF EXISTS idx_media_sha256; CREATE UNIQUE INDEX IF NOT EXISTS idx_media_sha256 ON media_files(sha256) WHERE status = 'active';`); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply schema v2: %w", err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (2, ?)`, NowUTC()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		current = 2
	}
	if current < 3 {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`ALTER TABLE media_files ADD COLUMN normalized INTEGER NOT NULL DEFAULT 0;`); err != nil {
			// Ignore if column already exists on retry
			if !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
				tx.Rollback()
				return fmt.Errorf("apply schema v3 add normalized: %w", err)
			}
		}
		// Backfill width-aware spec_label for cinemascope 4K/1080p releases
		rows, qErr := tx.Query(`SELECT id, width, height, hdr_type FROM media_files`)
		if qErr == nil {
			type mfSpec struct {
				id  string
				w   int
				h   int
				hdr string
			}
			var items []mfSpec
			for rows.Next() {
				var it mfSpec
				if rows.Scan(&it.id, &it.w, &it.h, &it.hdr) == nil {
					items = append(items, it)
				}
			}
			rows.Close()
			for _, it := range items {
				lbl := BuildSpecLabel(it.w, it.h, it.hdr)
				_, _ = tx.Exec(`UPDATE media_files SET spec_label=? WHERE id=?`, lbl, it.id)
			}
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, applied_at) VALUES (3, ?)`, NowUTC()); err != nil {
			tx.Rollback()
			return fmt.Errorf("apply schema v3 record: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

const schemaV1 = `
CREATE TABLE works (
  id                  TEXT PRIMARY KEY,
  kind                TEXT NOT NULL CHECK (kind IN ('movie','series')),
  title               TEXT NOT NULL,
  original_title      TEXT NOT NULL DEFAULT '',
  sort_title          TEXT NOT NULL,
  aliases_json        TEXT NOT NULL DEFAULT '[]',
  year                INTEGER NOT NULL DEFAULT 0,
  region              TEXT NOT NULL DEFAULT '',
  genres_json         TEXT NOT NULL DEFAULT '[]',
  runtime_min         INTEGER NOT NULL DEFAULT 0,
  synopsis            TEXT NOT NULL DEFAULT '',
  poster_path         TEXT NOT NULL DEFAULT '',
  backdrop_path       TEXT NOT NULL DEFAULT '',
  poster_tone_json    TEXT NOT NULL DEFAULT '["#1c202c","#3a4259","#0f1118"]',
  poster_accent       TEXT NOT NULL DEFAULT '#d96846',
  status              TEXT NOT NULL DEFAULT 'want' CHECK (status IN ('want','watching','watched','dropped')),
  rating              INTEGER CHECK (rating BETWEEN 1 AND 10),
  short_review        TEXT NOT NULL DEFAULT '',
  tags_json           TEXT NOT NULL DEFAULT '[]',
  tmdb_id             TEXT NOT NULL DEFAULT '',
  imdb_id             TEXT NOT NULL DEFAULT '',
  douban_id           TEXT NOT NULL DEFAULT '',
  bangumi_id          TEXT NOT NULL DEFAULT '',
  watch_count         INTEGER NOT NULL DEFAULT 0,
  default_audio_lang  TEXT NOT NULL DEFAULT '',
  default_sub_lang    TEXT NOT NULL DEFAULT '',
  default_sub_forced  INTEGER NOT NULL DEFAULT 0,
  active_episode_id   TEXT NOT NULL DEFAULT '',
  deleted_at          TEXT,
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL
);
CREATE INDEX idx_works_kind_status ON works(kind, status) WHERE deleted_at IS NULL;
CREATE INDEX idx_works_sort_title  ON works(sort_title)   WHERE deleted_at IS NULL;
CREATE INDEX idx_works_ext_tmdb    ON works(tmdb_id)      WHERE tmdb_id <> '';
CREATE INDEX idx_works_ext_imdb    ON works(imdb_id)      WHERE imdb_id <> '';
CREATE INDEX idx_works_ext_douban  ON works(douban_id)    WHERE douban_id <> '';
CREATE INDEX idx_works_ext_bangumi ON works(bangumi_id)   WHERE bangumi_id <> '';

CREATE TABLE seasons (
  id                  TEXT PRIMARY KEY,
  work_id             TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  season_number       INTEGER NOT NULL CHECK (season_number >= 0),
  title               TEXT NOT NULL,
  synopsis            TEXT NOT NULL DEFAULT '',
  year                INTEGER NOT NULL DEFAULT 0,
  poster_path         TEXT NOT NULL DEFAULT '',
  status              TEXT NOT NULL DEFAULT 'want' CHECK (status IN ('want','watching','watched','dropped')),
  rating              INTEGER CHECK (rating BETWEEN 1 AND 10),
  short_review        TEXT NOT NULL DEFAULT '',
  watch_count         INTEGER NOT NULL DEFAULT 0,
  default_audio_lang  TEXT NOT NULL DEFAULT '',
  default_sub_lang    TEXT NOT NULL DEFAULT '',
  default_sub_forced  INTEGER,
  deleted_at          TEXT,
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL,
  UNIQUE(work_id, season_number)
);
CREATE INDEX idx_seasons_work ON seasons(work_id, season_number) WHERE deleted_at IS NULL;

CREATE TABLE episodes (
  id                   TEXT PRIMARY KEY,
  work_id              TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  season_id            TEXT NOT NULL REFERENCES seasons(id) ON DELETE CASCADE,
  season_number        INTEGER NOT NULL,
  episode_number       INTEGER NOT NULL CHECK (episode_number >= 0),
  title                TEXT NOT NULL,
  synopsis             TEXT NOT NULL DEFAULT '',
  air_date             TEXT NOT NULL DEFAULT '',
  runtime_min          INTEGER NOT NULL DEFAULT 0,
  still_path           TEXT NOT NULL DEFAULT '',
  watched              INTEGER NOT NULL DEFAULT 0,
  watch_count          INTEGER NOT NULL DEFAULT 0,
  rating               INTEGER CHECK (rating BETWEEN 1 AND 10),
  short_note           TEXT NOT NULL DEFAULT '',
  insert_after_season  INTEGER,
  insert_after_episode INTEGER,
  insert_after_label   TEXT NOT NULL DEFAULT '',
  deleted_at           TEXT,
  created_at           TEXT NOT NULL,
  updated_at           TEXT NOT NULL,
  UNIQUE(season_id, episode_number)
);
CREATE INDEX idx_episodes_work_se ON episodes(work_id, season_number, episode_number) WHERE deleted_at IS NULL;

CREATE TABLE persons (
  id              TEXT PRIMARY KEY,
  name            TEXT NOT NULL,
  original_name   TEXT NOT NULL DEFAULT '',
  aliases_json    TEXT NOT NULL DEFAULT '[]',
  tmdb_person_id  TEXT NOT NULL DEFAULT '',
  avatar_path     TEXT NOT NULL DEFAULT '',
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);
CREATE INDEX idx_persons_name ON persons(name);
CREATE INDEX idx_persons_tmdb ON persons(tmdb_person_id) WHERE tmdb_person_id <> '';

CREATE TABLE work_credits (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  work_id     TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  person_id   TEXT NOT NULL REFERENCES persons(id) ON DELETE CASCADE,
  role        TEXT NOT NULL,
  character   TEXT NOT NULL DEFAULT '',
  sort_order  INTEGER NOT NULL DEFAULT 0,
  UNIQUE(work_id, person_id, role, character)
);
CREATE INDEX idx_credits_work   ON work_credits(work_id, sort_order);
CREATE INDEX idx_credits_person ON work_credits(person_id);

CREATE TABLE collections (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL,
  kind        TEXT NOT NULL CHECK (kind IN ('ordered','curated')),
  description TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE TABLE collection_items (
  collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
  work_id       TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  position      INTEGER NOT NULL DEFAULT 0,
  added_at      TEXT NOT NULL,
  PRIMARY KEY (collection_id, work_id)
);
CREATE INDEX idx_col_items_pos  ON collection_items(collection_id, position);
CREATE INDEX idx_col_items_work ON collection_items(work_id);

CREATE TABLE media_files (
  id                  TEXT PRIMARY KEY,
  work_id             TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  episode_id          TEXT REFERENCES episodes(id) ON DELETE CASCADE,
  rel_path            TEXT NOT NULL,
  orig_filename       TEXT NOT NULL,
  container           TEXT NOT NULL DEFAULT '',
  size_bytes          INTEGER NOT NULL,
  sha256              TEXT NOT NULL,
  duration_ms         INTEGER NOT NULL DEFAULT 0,
  width               INTEGER NOT NULL DEFAULT 0,
  height              INTEGER NOT NULL DEFAULT 0,
  video_codec         TEXT NOT NULL DEFAULT '',
  video_profile       TEXT NOT NULL DEFAULT '',
  bit_depth           INTEGER NOT NULL DEFAULT 8,
  hdr_type            TEXT NOT NULL DEFAULT 'sdr' CHECK (hdr_type IN ('sdr','hdr10','hlg','dv')),
  fps_num             INTEGER NOT NULL DEFAULT 0,
  fps_den             INTEGER NOT NULL DEFAULT 1,
  bitrate_bps         INTEGER NOT NULL DEFAULT 0,
  spec_label          TEXT NOT NULL DEFAULT '',
  prep_status         TEXT NOT NULL DEFAULT 'pending' CHECK (prep_status IN ('pending','running','ready','failed')),
  prep_error          TEXT NOT NULL DEFAULT '',
  has_sprite          INTEGER NOT NULL DEFAULT 0,
  sprite_vtt_path     TEXT NOT NULL DEFAULT '',
  last_verified_at    TEXT,
  status              TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','trashed')),
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_media_movie_active   ON media_files(work_id)    WHERE episode_id IS NULL AND status = 'active';
CREATE UNIQUE INDEX idx_media_episode_active ON media_files(episode_id) WHERE episode_id IS NOT NULL AND status = 'active';
CREATE UNIQUE INDEX idx_media_sha256         ON media_files(sha256) WHERE status = 'active';

CREATE TABLE media_audio_tracks (
  id             TEXT PRIMARY KEY,
  media_file_id  TEXT NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
  stream_index   INTEGER NOT NULL,
  codec          TEXT NOT NULL,
  language       TEXT NOT NULL DEFAULT 'und',
  title          TEXT NOT NULL DEFAULT '',
  display_label  TEXT NOT NULL DEFAULT '',
  channels       INTEGER NOT NULL DEFAULT 2,
  channel_layout TEXT NOT NULL DEFAULT '',
  bitrate_bps    INTEGER NOT NULL DEFAULT 0,
  is_default     INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_audio_media ON media_audio_tracks(media_file_id, stream_index);

CREATE TABLE media_subtitles (
  id            TEXT PRIMARY KEY,
  work_id       TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  episode_id    TEXT REFERENCES episodes(id) ON DELETE CASCADE,
  media_file_id TEXT REFERENCES media_files(id) ON DELETE SET NULL,
  source        TEXT NOT NULL CHECK (source IN ('embedded','external')),
  stream_index  INTEGER,
  format        TEXT NOT NULL CHECK (format IN ('ASS','SSA','SRT','VTT','PGS','VOBSUB')),
  language      TEXT NOT NULL DEFAULT 'und',
  display_label TEXT NOT NULL DEFAULT '',
  rel_path      TEXT NOT NULL DEFAULT '',
  orig_encoding TEXT NOT NULL DEFAULT 'UTF-8',
  offset_ms     INTEGER NOT NULL DEFAULT 0,
  is_default    INTEGER NOT NULL DEFAULT 0,
  is_forced     INTEGER NOT NULL DEFAULT 0,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);
CREATE INDEX idx_sub_work_ep ON media_subtitles(work_id, episode_id);
CREATE INDEX idx_sub_media   ON media_subtitles(media_file_id);

CREATE TABLE media_chapters (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  media_file_id TEXT NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
  chapter_index INTEGER NOT NULL,
  title         TEXT NOT NULL DEFAULT '',
  start_ms      INTEGER NOT NULL,
  end_ms        INTEGER NOT NULL,
  kind          TEXT NOT NULL DEFAULT 'chapter' CHECK (kind IN ('chapter','op','ed'))
);
CREATE INDEX idx_chapters_media ON media_chapters(media_file_id, start_ms);

CREATE TABLE fonts (
  id            TEXT PRIMARY KEY,
  scope         TEXT NOT NULL CHECK (scope IN ('global','work','embedded')),
  work_id       TEXT REFERENCES works(id) ON DELETE CASCADE,
  media_file_id TEXT REFERENCES media_files(id) ON DELETE CASCADE,
  family_name   TEXT NOT NULL,
  filename      TEXT NOT NULL,
  rel_path      TEXT NOT NULL,
  size_bytes    INTEGER NOT NULL,
  sha256        TEXT NOT NULL,
  created_at    TEXT NOT NULL
);
CREATE INDEX idx_fonts_scope ON fonts(scope, work_id);

CREATE TABLE playback_states (
  id                   TEXT PRIMARY KEY,
  work_id              TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  episode_id           TEXT REFERENCES episodes(id) ON DELETE CASCADE,
  position_ms          INTEGER NOT NULL DEFAULT 0,
  duration_ms          INTEGER NOT NULL DEFAULT 0,
  is_rewatching        INTEGER NOT NULL DEFAULT 0,
  hidden_from_continue INTEGER NOT NULL DEFAULT 0,
  audio_track_id       TEXT NOT NULL DEFAULT '',
  primary_sub_id       TEXT NOT NULL DEFAULT '',
  secondary_sub_id     TEXT NOT NULL DEFAULT '',
  updated_at           TEXT NOT NULL
);
CREATE UNIQUE INDEX idx_pb_movie   ON playback_states(work_id)    WHERE episode_id IS NULL;
CREATE UNIQUE INDEX idx_pb_episode ON playback_states(episode_id) WHERE episode_id IS NOT NULL;
CREATE INDEX idx_pb_updated        ON playback_states(updated_at DESC);

CREATE TABLE watch_logs (
  id                   TEXT PRIMARY KEY,
  work_id              TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  season_id            TEXT REFERENCES seasons(id) ON DELETE SET NULL,
  episode_id           TEXT REFERENCES episodes(id) ON DELETE SET NULL,
  scope                TEXT NOT NULL CHECK (scope IN ('movie','series','season','episode')),
  watched_date         TEXT NOT NULL,
  round_number         INTEGER NOT NULL DEFAULT 1,
  round_label          TEXT NOT NULL DEFAULT '首刷',
  source_type          TEXT NOT NULL CHECK (source_type IN ('online','external','cinema','manual')),
  source_label         TEXT NOT NULL DEFAULT '',
  rating               INTEGER CHECK (rating BETWEEN 1 AND 10),
  note                 TEXT NOT NULL DEFAULT '',
  archive_only         INTEGER NOT NULL DEFAULT 0,
  duration_min         INTEGER NOT NULL DEFAULT 0,
  is_estimated_runtime INTEGER NOT NULL DEFAULT 0,
  created_at           TEXT NOT NULL
);
CREATE INDEX idx_logs_date ON watch_logs(watched_date DESC, created_at DESC);
CREATE INDEX idx_logs_work ON watch_logs(work_id, watched_date DESC);

CREATE TABLE highlights (
  id                TEXT PRIMARY KEY,
  work_id           TEXT NOT NULL REFERENCES works(id) ON DELETE CASCADE,
  episode_id        TEXT REFERENCES episodes(id) ON DELETE SET NULL,
  episode_label     TEXT NOT NULL DEFAULT '',
  timestamp_ms      INTEGER NOT NULL,
  raw_still_path    TEXT NOT NULL,
  burned_still_path TEXT NOT NULL DEFAULT '',
  quote_zh          TEXT NOT NULL DEFAULT '',
  quote_en          TEXT NOT NULL DEFAULT '',
  note              TEXT NOT NULL DEFAULT '',
  tags_json         TEXT NOT NULL DEFAULT '[]',
  starred           INTEGER NOT NULL DEFAULT 0,
  burn_subtitle     INTEGER NOT NULL DEFAULT 0,
  deleted_at        TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE INDEX idx_hl_work ON highlights(work_id, timestamp_ms) WHERE deleted_at IS NULL;
CREATE INDEX idx_hl_star ON highlights(starred, created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE upload_sessions (
  id              TEXT PRIMARY KEY,
  filename        TEXT NOT NULL,
  expected_size   INTEGER NOT NULL,
  received_bytes  INTEGER NOT NULL DEFAULT 0,
  chunk_size      INTEGER NOT NULL,
  expected_sha256 TEXT NOT NULL DEFAULT '',
  purpose         TEXT NOT NULL CHECK (purpose IN ('media_import','media_replace','subtitle','font','artwork')),
  meta_json       TEXT NOT NULL DEFAULT '{}',
  temp_path       TEXT NOT NULL,
  status          TEXT NOT NULL DEFAULT 'uploading' CHECK (status IN ('uploading','verifying','completed','aborted')),
  expires_at      TEXT NOT NULL,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);

CREATE TABLE background_jobs (
  id           TEXT PRIMARY KEY,
  kind         TEXT NOT NULL CHECK (kind IN ('local_import','preprocess','export_mp4','sha256_audit')),
  target_type  TEXT NOT NULL DEFAULT '',
  target_id    TEXT NOT NULL DEFAULT '',
  status       TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued','running','paused','succeeded','failed','cancelled')),
  progress_pct INTEGER NOT NULL DEFAULT 0,
  stage_text   TEXT NOT NULL DEFAULT '',
  error_msg    TEXT NOT NULL DEFAULT '',
  payload_json TEXT NOT NULL DEFAULT '{}',
  result_json  TEXT NOT NULL DEFAULT '{}',
  created_at   TEXT NOT NULL,
  started_at   TEXT,
  finished_at  TEXT,
  updated_at   TEXT NOT NULL
);
CREATE INDEX idx_jobs_kind_status ON background_jobs(kind, status, created_at);

CREATE TABLE export_artifacts (
  id               TEXT PRIMARY KEY,
  media_file_id    TEXT NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
  job_id           TEXT NOT NULL REFERENCES background_jobs(id) ON DELETE CASCADE,
  profile_label    TEXT NOT NULL,
  target_height    INTEGER NOT NULL,
  target_kbps      INTEGER NOT NULL,
  audio_track_id   TEXT NOT NULL DEFAULT '',
  sub_mode         TEXT NOT NULL CHECK (sub_mode IN ('none','soft','burn')),
  subtitle_id      TEXT NOT NULL DEFAULT '',
  public_reusable  INTEGER NOT NULL DEFAULT 0,
  rel_path         TEXT NOT NULL,
  size_bytes       INTEGER NOT NULL DEFAULT 0,
  status           TEXT NOT NULL DEFAULT 'encoding' CHECK (status IN ('encoding','ready','failed','expired')),
  expires_at       TEXT NOT NULL,
  last_accessed_at TEXT NOT NULL,
  created_at       TEXT NOT NULL
);
CREATE INDEX idx_exports_reuse ON export_artifacts(media_file_id, public_reusable, status);

CREATE TABLE external_tokens (
  id            TEXT PRIMARY KEY,
  token_hash    TEXT NOT NULL UNIQUE,
  short_code    TEXT NOT NULL,
  media_file_id TEXT NOT NULL REFERENCES media_files(id) ON DELETE CASCADE,
  subtitle_id   TEXT NOT NULL DEFAULT '',
  gateway       TEXT NOT NULL,
  player_hint   TEXT NOT NULL DEFAULT '',
  expires_at    TEXT NOT NULL,
  revoked_at    TEXT,
  created_at    TEXT NOT NULL
);
CREATE INDEX idx_ext_tokens_active ON external_tokens(expires_at) WHERE revoked_at IS NULL;

CREATE TABLE trash_items (
  id                TEXT PRIMARY KEY,
  entity_type       TEXT NOT NULL CHECK (entity_type IN ('media_release','work','season','episode','highlight')),
  entity_id         TEXT NOT NULL,
  work_id           TEXT NOT NULL DEFAULT '',
  title             TEXT NOT NULL,
  origin_note       TEXT NOT NULL,
  trash_rel_path    TEXT NOT NULL DEFAULT '',
  original_rel_path TEXT NOT NULL DEFAULT '',
  size_bytes        INTEGER NOT NULL DEFAULT 0,
  snapshot_json     TEXT NOT NULL DEFAULT '{}',
  deleted_at        TEXT NOT NULL,
  expires_at        TEXT NOT NULL
);
CREATE INDEX idx_trash_expires ON trash_items(expires_at);

CREATE TABLE settings (
  key        TEXT PRIMARY KEY,
  value_json TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE VIRTUAL TABLE works_fts USING fts5(
  work_id UNINDEXED,
  title,
  original_title,
  aliases,
  credits_text,
  synopsis,
  tags,
  short_review,
  episode_titles,
  tokenize='trigram'
);

CREATE VIRTUAL TABLE highlights_fts USING fts5(
  highlight_id UNINDEXED,
  work_id UNINDEXED,
  work_title,
  quote_zh,
  quote_en,
  note,
  tags,
  tokenize='trigram'
);
`
