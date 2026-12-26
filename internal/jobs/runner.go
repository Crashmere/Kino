package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/ingest"
	"github.com/Crashmere/Kino/internal/media"
	"github.com/Crashmere/Kino/internal/store"
)

type Runner struct {
	cfg    config.Config
	store  *store.Store
	ingest *ingest.Service
	gpu    *media.GPUManager

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewRunner(cfg config.Config, st *store.Store, ing *ingest.Service, gpu *media.GPUManager) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{
		cfg:    cfg,
		store:  st,
		ingest: ing,
		gpu:    gpu,
		ctx:    ctx,
		cancel: cancel,
	}
}

func (r *Runner) Start() {
	_ = r.store.RecoverInterruptedJobs(r.ctx)

	// Worker 1: IO-bound jobs (local_import, sha256_audit)
	r.wg.Add(1)
	go r.workerLoop([]string{"local_import", "sha256_audit"})

	// Worker 2: Media/GPU background queue (preprocess, export_mp4) strictly concurrency 1
	r.wg.Add(1)
	go r.workerLoop([]string{"preprocess", "export_mp4"})

	// Periodic maintenance reaper (expired trash, stale uploads, expired exports)
	r.wg.Add(1)
	go r.maintenanceLoop()
}

func (r *Runner) Stop() {
	r.cancel()
	r.wg.Wait()
}

func (r *Runner) maintenanceLoop() {
	defer r.wg.Done()
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.store.CleanupExpiredUploads(r.ctx)
			_, _, _ = r.store.EmptyTrash(r.ctx, true)
			media.CleanupExportsLRU(r.ctx, r.cfg, r.store)
		}
	}
}

func (r *Runner) workerLoop(kinds []string) {
	defer r.wg.Done()
	for {
		select {
		case <-r.ctx.Done():
			return
		default:
		}
		job, err := r.store.ClaimNextJob(r.ctx, kinds)
		if err != nil {
			log.Printf("[kino/jobs] claim error: %v", err)
			time.Sleep(2 * time.Second)
			continue
		}
		if job == nil {
			select {
			case <-r.ctx.Done():
				return
			case <-time.After(1 * time.Second):
			}
			continue
		}
		r.execute(job)
	}
}

func (r *Runner) execute(job *store.BackgroundJobDTO) {
	switch job.Kind {
	case "local_import":
		var payload ingest.LocalImportPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			r.store.FinishJob(r.ctx, job.ID, "failed", "参数解析失败", err.Error(), "")
			return
		}
		res, err := r.ingest.RunLocalImportJob(r.ctx, job.ID, payload)
		if err != nil {
			r.store.FinishJob(r.ctx, job.ID, "failed", "本地/外接盘直导失败", err.Error(), "")
			return
		}
		b, _ := json.Marshal(res)
		r.store.FinishJob(r.ctx, job.ID, "succeeded", "直接导入并完成 SHA-256 校验", "", string(b))

	case "preprocess":
		var p struct {
			MediaFileID string `json:"mediaFileId"`
		}
		_ = json.Unmarshal([]byte(job.PayloadJSON), &p)
		if p.MediaFileID == "" {
			p.MediaFileID = job.TargetID
		}
		if err := r.runPreprocess(job.ID, p.MediaFileID); err != nil {
			r.store.FinishJob(r.ctx, job.ID, "failed", "预处理部分失败（原片仍可播）", err.Error(), "")
			return
		}
		r.store.FinishJob(r.ctx, job.ID, "succeeded", "探测、字幕与雪碧图预处理完成", "", "{}")

	case "export_mp4":
		var p media.ExportParams
		if err := json.Unmarshal([]byte(job.PayloadJSON), &p); err != nil {
			r.store.FinishJob(r.ctx, job.ID, "failed", "导出参数解析失败", err.Error(), "")
			return
		}
		if err := media.RunOfflineExport(r.ctx, r.cfg, r.store, r.gpu, job.ID, p); err != nil {
			r.store.FinishJob(r.ctx, job.ID, "failed", "离线导出失败", err.Error(), "")
			return
		}
		r.store.FinishJob(r.ctx, job.ID, "succeeded", "离线轻量 MP4 压制完成", "", "{}")

	case "sha256_audit":
		res, err := r.runSHA256Audit(job.ID)
		if err != nil {
			r.store.FinishJob(r.ctx, job.ID, "failed", "巡检中断", err.Error(), "")
			return
		}
		b, _ := json.Marshal(res)
		summary := fmt.Sprintf("巡检完成：%v/%v 健康", res["healthy"], res["total"])
		r.store.FinishJob(r.ctx, job.ID, "succeeded", summary, "", string(b))
	}
}

func (r *Runner) runPreprocess(jobID, mediaID string) error {
	rec, err := r.store.GetMediaRecord(r.ctx, mediaID)
	if err != nil {
		return err
	}
	_, _ = r.store.DB().ExecContext(r.ctx, `UPDATE media_files SET prep_status='running', prep_error='', updated_at=? WHERE id=?`, store.NowUTC(), mediaID)

	r.store.UpdateJobProgress(r.ctx, jobID, 10, "正在执行 ffprobe 探测媒体流与章节")
	probe, err := media.ProbeMedia(r.ctx, rec.AbsPath)
	if err != nil {
		_, _ = r.store.DB().ExecContext(r.ctx, `UPDATE media_files SET prep_status='failed', prep_error=?, updated_at=? WHERE id=?`, err.Error(), store.NowUTC(), mediaID)
		return err
	}

	specLabel := store.BuildSpecLabel(probe.Height, probe.HDRType)
	now := store.NowUTC()
	tx, err := r.store.DB().BeginTx(r.ctx, nil)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(r.ctx, `
		UPDATE media_files SET
			container=?, duration_ms=?, width=?, height=?, video_codec=?, video_profile=?,
			bit_depth=?, hdr_type=?, fps_num=?, fps_den=?, bitrate_bps=?, spec_label=?, updated_at=?
		WHERE id=?`,
		probe.Container, probe.DurationMs, probe.Width, probe.Height, probe.VideoCodec, probe.VideoProfile,
		probe.BitDepth, probe.HDRType, probe.FPSNum, probe.FPSDen, probe.BitrateBps, specLabel, now, mediaID,
	)
	if err != nil {
		tx.Rollback()
		return err
	}
	// Sync runtime_min to movie or episode if previously 0
	durMin := int(math.Round(float64(probe.DurationMs) / 60000.0))
	if durMin > 0 {
		if rec.EpisodeID != "" {
			_, _ = tx.ExecContext(r.ctx, `UPDATE episodes SET runtime_min=CASE WHEN runtime_min=0 THEN ? ELSE runtime_min END WHERE id=?`, durMin, rec.EpisodeID)
		} else {
			_, _ = tx.ExecContext(r.ctx, `UPDATE works SET runtime_min=CASE WHEN runtime_min=0 THEN ? ELSE runtime_min END WHERE id=?`, durMin, rec.WorkID)
		}
	}

	// Replace probed audio tracks & chapters
	_, _ = tx.ExecContext(r.ctx, `DELETE FROM media_audio_tracks WHERE media_file_id=?`, mediaID)
	for _, a := range probe.AudioTracks {
		defInt := 0
		if a.IsDefault {
			defInt = 1
		}
		_, _ = tx.ExecContext(r.ctx, `
			INSERT INTO media_audio_tracks(id, media_file_id, stream_index, codec, language, title, display_label, channels, channel_layout, bitrate_bps, is_default)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			store.NewID("aud_", 6), mediaID, a.StreamIndex, a.Codec, a.Language, a.Title, a.Title, a.Channels, a.ChannelLayout, a.BitrateBps, defInt,
		)
	}
	_, _ = tx.ExecContext(r.ctx, `DELETE FROM media_chapters WHERE media_file_id=?`, mediaID)
	for _, ch := range probe.Chapters {
		_, _ = tx.ExecContext(r.ctx, `
			INSERT INTO media_chapters(media_file_id, chapter_index, title, start_ms, end_ms, kind)
			VALUES (?,?,?,?,?,?)`,
			mediaID, ch.Index, ch.Title, ch.StartMs, ch.EndMs, ch.Kind,
		)
	}
	// Reset embedded subtitle rows for re-extraction (keep external subtitles untouched!)
	_, _ = tx.ExecContext(r.ctx, `DELETE FROM media_subtitles WHERE media_file_id=? AND source='embedded'`, mediaID)
	if err := tx.Commit(); err != nil {
		return err
	}

	var nonFatalErrors []string

	// Extract embedded subtitles & normalize text subtitles to UTF-8
	r.store.UpdateJobProgress(r.ctx, jobID, 35, "抽离内封字幕并归一化为无 BOM UTF-8")
	for _, sub := range probe.Subtitles {
		label := sub.Title
		if label == "" {
			label = fmt.Sprintf("%s (%s)", strings.ToUpper(sub.Language), sub.Format)
		}
		if sub.IsForced && !strings.Contains(strings.ToLower(label), "forced") && !strings.Contains(label, "强制") {
			label += " · 强制"
		}
		relPath := ""
		origEnc := "UTF-8"
		if sub.IsText {
			ext := "." + strings.ToLower(sub.Format)
			relPath = filepath.ToSlash(filepath.Join(rec.WorkID, fmt.Sprintf("%s_s%d%s", mediaID, sub.StreamIndex, ext)))
			absOut := filepath.Join(r.cfg.SubtitlesDir(), filepath.FromSlash(relPath))
			enc, err := media.ExtractEmbeddedSubtitle(r.ctx, rec.AbsPath, sub.StreamIndex, sub.Format, absOut)
			if err != nil {
				nonFatalErrors = append(nonFatalErrors, fmt.Sprintf("字幕流#%d抽离失败: %v", sub.StreamIndex, err))
				relPath = ""
			} else {
				origEnc = enc
			}
		}
		_, _ = r.store.InsertSubtitle(r.ctx, store.SubtitleRecord{
			WorkID:       rec.WorkID,
			EpisodeID:    rec.EpisodeID,
			MediaFileID:  mediaID,
			Source:       "embedded",
			StreamIndex:  sub.StreamIndex,
			Format:       sub.Format,
			Language:     sub.Language,
			DisplayLabel: label,
			RelPath:      relPath,
			OrigEncoding: origEnc,
			IsDefault:    sub.IsDefault,
			IsForced:     sub.IsForced,
		})
	}

	// Extract embedded MKV font attachments
	if len(probe.Fonts) > 0 {
		r.store.UpdateJobProgress(r.ctx, jobID, 55, "抽离内封字体附件")
		tmpFontDir := filepath.Join(r.cfg.TmpDir(), "fonts_"+mediaID)
		extracted, _ := media.ExtractEmbeddedFonts(r.ctx, rec.AbsPath, tmpFontDir, probe.Fonts)
		for _, fp := range extracted {
			if raw, err := os.ReadFile(fp); err == nil {
				_, _ = r.ingest.AttachFontBytes(r.ctx, "embedded", rec.WorkID, mediaID, filepath.Base(fp), raw)
			}
		}
		_ = os.RemoveAll(tmpFontDir)
	}

	// Auto-extract a crisp SDR still for work backdrop or episode still if missing
	r.maybeGenerateDefaultStill(rec, probe)

	// Generate seekbar preview sprites (wait politely if live transcode is active)
	r.store.UpdateJobProgress(r.ctx, jobID, 70, "生成进度条悬停预览雪碧图")
	if err := r.gpu.AcquireBackground(r.ctx); err == nil {
		spriteOutDir := filepath.Join(r.cfg.SpritesDir(), mediaID)
		vttName, sErr := media.GenerateSprites(r.ctx, rec.AbsPath, spriteOutDir, float64(probe.DurationMs)/1000.0)
		r.gpu.ReleaseBackground()
		if sErr != nil {
			nonFatalErrors = append(nonFatalErrors, "雪碧图生成失败: "+sErr.Error())
		} else {
			_, _ = r.store.DB().ExecContext(r.ctx, `UPDATE media_files SET has_sprite=1, sprite_vtt_path=?, updated_at=? WHERE id=?`, vttName, store.NowUTC(), mediaID)
		}
	}

	if len(nonFatalErrors) > 0 {
		errSummary := strings.Join(nonFatalErrors, "; ")
		_, _ = r.store.DB().ExecContext(r.ctx, `UPDATE media_files SET prep_status='failed', prep_error=?, updated_at=? WHERE id=?`, errSummary, store.NowUTC(), mediaID)
		return fmt.Errorf("%s", errSummary)
	}
	_, _ = r.store.DB().ExecContext(r.ctx, `UPDATE media_files SET prep_status='ready', prep_error='', updated_at=? WHERE id=?`, store.NowUTC(), mediaID)
	return nil
}

func (r *Runner) maybeGenerateDefaultStill(rec *store.MediaRecord, probe *media.ProbeResult) {
	if probe.DurationMs <= 0 {
		return
	}
	sampleMs := probe.DurationMs / 5
	if sampleMs > 300_000 {
		sampleMs = 300_000
	}
	if rec.EpisodeID != "" {
		var curStill string
		_ = r.store.DB().QueryRowContext(r.ctx, `SELECT still_path FROM episodes WHERE id=?`, rec.EpisodeID).Scan(&curStill)
		if curStill == "" {
			rel := filepath.ToSlash(filepath.Join(rec.WorkID, "still_"+rec.EpisodeID+".jpg"))
			abs := filepath.Join(r.cfg.ArtworkDir(), filepath.FromSlash(rel))
			if err := media.ExtractStill(r.ctx, rec.AbsPath, probe.HDRType, sampleMs, abs, 1280); err == nil {
				_ = r.store.UpdateEpisodeStill(r.ctx, rec.EpisodeID, rel)
			}
		}
	} else {
		var curBackdrop string
		_ = r.store.DB().QueryRowContext(r.ctx, `SELECT backdrop_path FROM works WHERE id=?`, rec.WorkID).Scan(&curBackdrop)
		if curBackdrop == "" {
			rel := filepath.ToSlash(filepath.Join(rec.WorkID, "backdrop_"+rec.ID+".jpg"))
			abs := filepath.Join(r.cfg.ArtworkDir(), filepath.FromSlash(rel))
			if err := media.ExtractStill(r.ctx, rec.AbsPath, probe.HDRType, sampleMs, abs, 1920); err == nil {
				_ = r.store.UpdateWorkArtwork(r.ctx, rec.WorkID, "backdrop", rel)
			}
		}
	}
}

func (r *Runner) runSHA256Audit(jobID string) (map[string]any, error) {
	list, err := r.store.ListAllActiveMediaRecords(r.ctx)
	if err != nil {
		return nil, err
	}
	total := len(list)
	healthy := 0
	var missing []map[string]string
	var corrupted []map[string]string

	for i, rec := range list {
		if r.ctx.Err() != nil {
			return nil, r.ctx.Err()
		}
		pct := 100
		if total > 0 {
			pct = int(float64(i) / float64(total) * 100)
		}
		r.store.UpdateJobProgress(r.ctx, jobID, pct, fmt.Sprintf("校验 %s (%d/%d)", rec.OrigFilename, i+1, total))

		if _, err := os.Stat(rec.AbsPath); err != nil {
			missing = append(missing, map[string]string{"mediaId": rec.ID, "file": rec.OrigFilename, "reason": "文件缺失或外置盘离线"})
			continue
		}
		actual, _, err := media.HashFile(r.ctx, rec.AbsPath)
		if err != nil {
			missing = append(missing, map[string]string{"mediaId": rec.ID, "file": rec.OrigFilename, "reason": err.Error()})
			continue
		}
		if !strings.EqualFold(actual, rec.SHA256) {
			corrupted = append(corrupted, map[string]string{"mediaId": rec.ID, "file": rec.OrigFilename, "expected": rec.SHA256, "actual": actual})
			continue
		}
		r.store.MarkMediaVerified(r.ctx, rec.ID)
		healthy++
	}
	return map[string]any{
		"total":     total,
		"healthy":   healthy,
		"missing":   missing,
		"corrupted": corrupted,
	}, nil
}
