package jobs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime/debug"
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
	hls    *media.HLSManager

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewRunner(cfg config.Config, st *store.Store, ing *ingest.Service, gpu *media.GPUManager, hls *media.HLSManager) *Runner {
	ctx, cancel := context.WithCancel(context.Background())
	return &Runner{
		cfg:    cfg,
		store:  st,
		ingest: ing,
		gpu:    gpu,
		hls:    hls,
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

	// Periodic maintenance reaper (expired trash, stale uploads, expired exports, stale temp/HLS dirs)
	r.wg.Add(1)
	go r.maintenanceLoop()
}

func (r *Runner) Stop() {
	r.cancel()
	r.wg.Wait()
}

func (r *Runner) finishCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(r.ctx), 10*time.Second)
}

func (r *Runner) finishJobSafe(id, status, stageText, errMsg, resultJSON string) {
	ctx, cancel := r.finishCtx()
	defer cancel()
	r.store.FinishJob(ctx, id, status, stageText, errMsg, resultJSON)
}

func (r *Runner) runMaintenanceOnce() {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[kino/jobs] maintenance panic recovered: %v\n%s", rec, debug.Stack())
		}
	}()
	r.store.CleanupExpiredUploads(r.ctx)
	_, _, _ = r.store.EmptyTrash(r.ctx, true)
	media.CleanupExportsLRU(r.ctx, r.cfg, r.store)
	r.cleanupTempAndOrphanHLS()
}

func (r *Runner) cleanupTempAndOrphanHLS() {
	now := time.Now()
	if entries, err := os.ReadDir(r.cfg.TmpDir()); err == nil {
		for _, e := range entries {
			name := e.Name()
			if !strings.HasPrefix(name, "strip_") &&
				!strings.HasPrefix(name, "preview_") &&
				!strings.HasPrefix(name, "fonts_") &&
				!strings.HasPrefix(name, "stitch_") {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			if now.Sub(fi.ModTime()) > 30*time.Minute {
				_ = os.RemoveAll(filepath.Join(r.cfg.TmpDir(), name))
			}
		}
	}

	var active map[string]struct{}
	if r.hls != nil {
		active = r.hls.ActiveSessionIDs()
	}
	if entries, err := os.ReadDir(r.cfg.HLSDir()); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if _, ok := active[e.Name()]; ok {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue
			}
			if now.Sub(fi.ModTime()) > 2*time.Hour {
				_ = os.RemoveAll(filepath.Join(r.cfg.HLSDir(), e.Name()))
			}
		}
	}
}

func (r *Runner) maintenanceLoop() {
	defer r.wg.Done()
	select {
	case <-r.ctx.Done():
		return
	case <-time.After(30 * time.Second):
		r.runMaintenanceOnce()
	}
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-r.ctx.Done():
			return
		case <-ticker.C:
			r.runMaintenanceOnce()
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
			if r.ctx.Err() != nil {
				return
			}
			log.Printf("[kino/jobs] claim error: %v", err)
			select {
			case <-r.ctx.Done():
				return
			case <-time.After(2 * time.Second):
			}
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
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[kino/jobs] panic in job %s (%s): %v\n%s", job.ID, job.Kind, rec, debug.Stack())
			r.finishJobSafe(job.ID, "failed", "后台任务异常中止", fmt.Sprintf("panic: %v", rec), "")
		}
	}()

	switch job.Kind {
	case "local_import":
		var payload ingest.LocalImportPayload
		if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
			r.finishJobSafe(job.ID, "failed", "参数解析失败", err.Error(), "")
			return
		}
		res, err := r.ingest.RunLocalImportJob(r.ctx, job.ID, payload)
		if err != nil {
			r.finishJobSafe(job.ID, "failed", "本地/外接盘直导失败", err.Error(), "")
			return
		}
		b, _ := json.Marshal(res)
		r.finishJobSafe(job.ID, "succeeded", "直接导入并完成 SHA-256 校验", "", string(b))

	case "preprocess":
		var p struct {
			MediaFileID string `json:"mediaFileId"`
		}
		_ = json.Unmarshal([]byte(job.PayloadJSON), &p)
		if p.MediaFileID == "" {
			p.MediaFileID = job.TargetID
		}
		summary, err := r.runPreprocess(job.ID, p.MediaFileID)
		if err != nil {
			r.finishJobSafe(job.ID, "failed", "预处理/规范化部分失败（原片仍可播）", err.Error(), "")
			return
		}
		if summary == "" {
			summary = "规范化 MP4、字幕与雪碧图预处理完成"
		}
		r.finishJobSafe(job.ID, "succeeded", summary, "", "{}")

	case "export_mp4":
		var p media.ExportParams
		if err := json.Unmarshal([]byte(job.PayloadJSON), &p); err != nil {
			r.finishJobSafe(job.ID, "failed", "导出参数解析失败", err.Error(), "")
			return
		}
		if err := media.RunOfflineExport(r.ctx, r.cfg, r.store, r.gpu, job.ID, p); err != nil {
			r.finishJobSafe(job.ID, "failed", "离线导出失败", err.Error(), "")
			return
		}
		r.finishJobSafe(job.ID, "succeeded", "离线轻量 MP4 压制完成", "", "{}")

	case "sha256_audit":
		res, err := r.runSHA256Audit(job.ID)
		if err != nil {
			r.finishJobSafe(job.ID, "failed", "巡检中断", err.Error(), "")
			return
		}
		b, _ := json.Marshal(res)
		summary := fmt.Sprintf("巡检完成：%v/%v 健康", res["healthy"], res["total"])
		r.finishJobSafe(job.ID, "succeeded", summary, "", string(b))
	}
}

func (r *Runner) existingSubtitleHashes(ctx context.Context, workID, episodeID string) map[string]bool {
	hashes := map[string]bool{}
	q := `SELECT rel_path FROM media_subtitles WHERE work_id=? AND rel_path <> ''`
	args := []any{workID}
	if episodeID == "" {
		q += ` AND episode_id IS NULL`
	} else {
		q += ` AND episode_id=?`
		args = append(args, episodeID)
	}
	rows, err := r.store.DB().QueryContext(ctx, q, args...)
	if err != nil {
		return hashes
	}
	defer rows.Close()
	for rows.Next() {
		var rel string
		if rows.Scan(&rel) == nil && rel != "" {
			abs := filepath.Join(r.cfg.SubtitlesDir(), filepath.FromSlash(rel))
			if raw, rErr := os.ReadFile(abs); rErr == nil && len(raw) > 0 {
				sum := sha256.Sum256(raw)
				hashes[hex.EncodeToString(sum[:])] = true
			}
		}
	}
	return hashes
}

func (r *Runner) runPreprocess(jobID, mediaID string) (summary string, retErr error) {
	rec, err := r.store.GetMediaRecord(r.ctx, mediaID)
	if err != nil {
		return "", err
	}
	_, _ = r.store.DB().ExecContext(r.ctx, `UPDATE media_files SET prep_status='running', prep_error='', updated_at=? WHERE id=?`, store.NowUTC(), mediaID)
	defer func() {
		if retErr != nil {
			finCtx, cancel := r.finishCtx()
			defer cancel()
			_, _ = r.store.DB().ExecContext(finCtx, `UPDATE media_files SET prep_status='failed', prep_error=?, updated_at=? WHERE id=?`, retErr.Error(), store.NowUTC(), mediaID)
		}
	}()

	r.store.UpdateJobProgress(r.ctx, jobID, 6, "正在执行 ffprobe 探测媒体流与章节")
	probe, err := media.ProbeMedia(r.ctx, rec.AbsPath)
	if err != nil {
		return "", err
	}

	origWasHDR := probe.HDRType != "" && probe.HDRType != "sdr"
	specLabel := store.BuildSpecLabel(probe.Width, probe.Height, probe.HDRType)
	now := store.NowUTC()
	tx, err := r.store.DB().BeginTx(r.ctx, nil)
	if err != nil {
		return "", err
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
		return "", err
	}
	durMin := int(math.Round(float64(probe.DurationMs) / 60000.0))
	if durMin > 0 {
		if rec.EpisodeID != "" {
			_, _ = tx.ExecContext(r.ctx, `UPDATE episodes SET runtime_min=CASE WHEN runtime_min=0 THEN ? ELSE runtime_min END WHERE id=?`, durMin, rec.EpisodeID)
		} else {
			_, _ = tx.ExecContext(r.ctx, `UPDATE works SET runtime_min=CASE WHEN runtime_min=0 THEN ? ELSE runtime_min END WHERE id=?`, durMin, rec.WorkID)
		}
	}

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
	if err := tx.Commit(); err != nil {
		return "", err
	}

	// Promote previously extracted text subtitles to external so they survive normalization with IDs/offsets intact
	_ = r.store.PromoteEmbeddedTextSubtitles(r.ctx, mediaID)
	seenSubHashes := r.existingSubtitleHashes(r.ctx, rec.WorkID, rec.EpisodeID)

	var nonFatalErrors []string
	ocrCount := 0

	// Step 1: Extract embedded text subtitles (deduped by SHA-256) & archive + OCR PGS/VOBSUB BEFORE normalizing container
	if len(probe.Subtitles) > 0 {
		r.store.UpdateJobProgress(r.ctx, jobID, 15, "抽离内封字幕并归一化为无 BOM UTF-8")
		for _, sub := range probe.Subtitles {
			label := sub.Title
			if label == "" {
				label = fmt.Sprintf("%s (%s)", strings.ToUpper(sub.Language), sub.Format)
			}
			if sub.IsForced && !strings.Contains(strings.ToLower(label), "forced") && !strings.Contains(label, "强制") {
				label += " · 强制"
			}
			if sub.IsText {
				ext := "." + strings.ToLower(sub.Format)
				relPath := filepath.ToSlash(filepath.Join(rec.WorkID, fmt.Sprintf("%s_s%d%s", mediaID, sub.StreamIndex, ext)))
				absOut := filepath.Join(r.cfg.SubtitlesDir(), filepath.FromSlash(relPath))
				enc, err := media.ExtractEmbeddedSubtitle(r.ctx, rec.AbsPath, sub.StreamIndex, sub.Format, absOut)
				if err != nil {
					nonFatalErrors = append(nonFatalErrors, fmt.Sprintf("字幕流#%d抽离失败: %v", sub.StreamIndex, err))
					continue
				}
				raw, _ := os.ReadFile(absOut)
				sum := sha256.Sum256(raw)
				sumHex := hex.EncodeToString(sum[:])
				if seenSubHashes[sumHex] {
					// Identical subtitle already stored; remove duplicate file if it differs from existing
					continue
				}
				seenSubHashes[sumHex] = true
				_, _ = r.store.InsertSubtitle(r.ctx, store.SubtitleRecord{
					WorkID:       rec.WorkID,
					EpisodeID:    rec.EpisodeID,
					MediaFileID:  mediaID,
					Source:       "external",
					Format:       sub.Format,
					Language:     sub.Language,
					DisplayLabel: label,
					RelPath:      relPath,
					OrigEncoding: enc,
					IsDefault:    sub.IsDefault,
					IsForced:     sub.IsForced,
				})
				continue
			}

			// Graphic subtitle (PGS / VOBSUB): back up raw .sup/.mks and run local RapidOCR into UTF-8 .srt
			if !media.ShouldOCRGraphicSub(sub, probe.Subtitles) {
				continue
			}
			backupExt := ".sup"
			if strings.EqualFold(sub.Format, "VOBSUB") {
				backupExt = ".mks"
			}
			backupRel := filepath.ToSlash(filepath.Join(rec.WorkID, "backup", fmt.Sprintf("%s_s%d%s", mediaID, sub.StreamIndex, backupExt)))
			backupAbs := filepath.Join(r.cfg.SubtitlesDir(), filepath.FromSlash(backupRel))
			if info, statErr := os.Stat(backupAbs); statErr != nil || info.Size() == 0 {
				r.store.UpdateJobProgress(r.ctx, jobID, 22, fmt.Sprintf("备份图形字幕流 #%d (%s)", sub.StreamIndex, sub.Format))
				if err := media.ExtractGraphicSubtitleBackup(r.ctx, rec.AbsPath, sub.StreamIndex, sub.Format, backupAbs); err != nil {
					nonFatalErrors = append(nonFatalErrors, fmt.Sprintf("图形字幕#%d备份失败: %v", sub.StreamIndex, err))
					continue
				}
			}

			ocrRel := filepath.ToSlash(filepath.Join(rec.WorkID, fmt.Sprintf("%s_ocr_s%d.srt", mediaID, sub.StreamIndex)))
			ocrAbs := filepath.Join(r.cfg.SubtitlesDir(), filepath.FromSlash(ocrRel))
			if info, statErr := os.Stat(ocrAbs); statErr != nil || info.Size() == 0 {
				r.store.UpdateJobProgress(r.ctx, jobID, 26, fmt.Sprintf("本地 OCR 识别 %s 字幕 #%d (%s)", sub.Format, sub.StreamIndex, label))
				res, ocrErr := media.RunSubtitleOCR(r.ctx, backupAbs, -1, sub.Format, ocrAbs)
				if ocrErr != nil {
					log.Printf("[kino/ocr] %s stream %d failed: %v", mediaID, sub.StreamIndex, ocrErr)
					nonFatalErrors = append(nonFatalErrors, fmt.Sprintf("图形字幕#%d OCR 失败: %v", sub.StreamIndex, ocrErr))
					continue
				}
				log.Printf("[kino/ocr] %s stream %d -> %d cues in %.1fs", mediaID, sub.StreamIndex, res.Cues, res.ElapsedSec)
			}
			raw, rErr := os.ReadFile(ocrAbs)
			if rErr == nil && len(raw) > 10 {
				sum := sha256.Sum256(raw)
				sumHex := hex.EncodeToString(sum[:])
				if !seenSubHashes[sumHex] {
					seenSubHashes[sumHex] = true
					ocrLabel := label
					if !strings.Contains(ocrLabel, "OCR") {
						ocrLabel += " · OCR"
					}
					_, _ = r.store.InsertSubtitle(r.ctx, store.SubtitleRecord{
						WorkID:       rec.WorkID,
						EpisodeID:    rec.EpisodeID,
						MediaFileID:  mediaID,
						Source:       "external",
						Format:       "SRT",
						Language:     sub.Language,
						DisplayLabel: ocrLabel,
						RelPath:      ocrRel,
						OrigEncoding: "UTF-8",
						IsDefault:    sub.IsDefault,
						IsForced:     sub.IsForced,
					})
					ocrCount++
				}
			}
		}
	}

	// Step 2: Extract embedded MKV font attachments (deduplicated by sha256)
	if len(probe.Fonts) > 0 {
		r.store.UpdateJobProgress(r.ctx, jobID, 32, "抽离内封字体附件")
		tmpFontDir := filepath.Join(r.cfg.TmpDir(), "fonts_"+mediaID)
		extracted, _ := media.ExtractEmbeddedFonts(r.ctx, rec.AbsPath, tmpFontDir, probe.Fonts)
		for _, fp := range extracted {
			if raw, err := os.ReadFile(fp); err == nil {
				_, _ = r.ingest.AttachFontBytes(r.ctx, "embedded", rec.WorkID, mediaID, filepath.Base(fp), raw)
			}
		}
		_ = os.RemoveAll(tmpFontDir)
	}

	// Step 3: Canonical MP4 Normalization (H.264 8-bit SDR <=60fps + AAC 2.0 + faststart)
	normReplaced := false
	normMode := "skip"
	normRes, normErr := media.NormalizeMediaToCanonicalMP4(r.ctx, r.cfg, r.gpu, rec, probe, func(pct int, stage string) {
		r.store.UpdateJobProgress(r.ctx, jobID, pct, stage)
	})
	if normErr != nil {
		return "", fmt.Errorf("规范化 MP4 失败: %w", normErr)
	}
	normMode = normRes.Mode
	if normRes.Mode == "skip" {
		_ = r.store.MarkMediaNormalized(r.ctx, mediaID)
	} else {
		oldAbsPath := rec.AbsPath
		stem := strings.TrimSuffix(rec.OrigFilename, filepath.Ext(rec.OrigFilename))
		if stem == "" {
			stem = mediaID
		}
		newOrigFilename := stem + ".mp4"
		safeMP4 := media.SanitizeFilename(newOrigFilename)
		subDir := filepath.Join("movies", rec.WorkID)
		finalName := normRes.SHA256[:12] + "_" + safeMP4
		if rec.EpisodeID != "" {
			subDir = filepath.Join("series", rec.WorkID)
			finalName = rec.EpisodeID + "_" + finalName
		}
		newRelPath := filepath.ToSlash(filepath.Join(subDir, finalName))
		finalAbs := filepath.Join(r.cfg.MediaDir(), filepath.FromSlash(newRelPath))
		if finalAbs == oldAbsPath {
			finalName = store.NewID("n_", 3) + "_" + finalName
			newRelPath = filepath.ToSlash(filepath.Join(subDir, finalName))
			finalAbs = filepath.Join(r.cfg.MediaDir(), filepath.FromSlash(newRelPath))
		} else if _, statErr := os.Stat(finalAbs); statErr == nil {
			finalName = store.NewID("n_", 3) + "_" + finalName
			newRelPath = filepath.ToSlash(filepath.Join(subDir, finalName))
			finalAbs = filepath.Join(r.cfg.MediaDir(), filepath.FromSlash(newRelPath))
		}
		if err := os.MkdirAll(filepath.Dir(finalAbs), 0o755); err != nil {
			_ = os.Remove(normRes.TempPath)
			return "", err
		}
		if err := os.Rename(normRes.TempPath, finalAbs); err != nil {
			_ = os.Remove(normRes.TempPath)
			return "", fmt.Errorf("publish normalized MP4: %w", err)
		}

		fp := normRes.FinalProbe
		newSpec := store.BuildSpecLabel(fp.Width, fp.Height, fp.HDRType)
		auds := make([]store.NormalizedAudioInput, 0, len(fp.AudioTracks))
		for _, a := range fp.AudioTracks {
			auds = append(auds, store.NormalizedAudioInput{
				StreamIndex:   a.StreamIndex,
				Codec:         a.Codec,
				Language:      a.Language,
				Title:         a.Title,
				Channels:      a.Channels,
				ChannelLayout: a.ChannelLayout,
				BitrateBps:    a.BitrateBps,
				IsDefault:     a.IsDefault,
			})
		}
		chaps := make([]store.NormalizedChapterInput, 0, len(fp.Chapters))
		for _, ch := range fp.Chapters {
			chaps = append(chaps, store.NormalizedChapterInput{
				Index:   ch.Index,
				Title:   ch.Title,
				StartMs: ch.StartMs,
				EndMs:   ch.EndMs,
				Kind:    ch.Kind,
			})
		}

		if err := r.store.ApplyNormalizedMedia(r.ctx, store.NormalizedMediaUpdate{
			MediaID:      mediaID,
			WorkID:       rec.WorkID,
			EpisodeID:    rec.EpisodeID,
			RelPath:      newRelPath,
			OrigFilename: newOrigFilename,
			Container:    fp.Container,
			SizeBytes:    normRes.SizeBytes,
			SHA256:       normRes.SHA256,
			DurationMs:   fp.DurationMs,
			Width:        fp.Width,
			Height:       fp.Height,
			VideoCodec:   fp.VideoCodec,
			VideoProfile: fp.VideoProfile,
			BitDepth:     fp.BitDepth,
			HDRType:      fp.HDRType,
			FPSNum:       fp.FPSNum,
			FPSDen:       fp.FPSDen,
			BitrateBps:   fp.BitrateBps,
			SpecLabel:    newSpec,
			AudioTracks:  auds,
			Chapters:     chaps,
		}); err != nil {
			_ = os.Remove(finalAbs)
			return "", fmt.Errorf("commit normalized media to DB: %w", err)
		}

		// Only delete old source file AFTER new canonical MP4 is verified and committed to SQLite
		if oldAbsPath != "" && oldAbsPath != finalAbs {
			_ = os.Remove(oldAbsPath)
		}
		rec.AbsPath = finalAbs
		rec.RelPath = newRelPath
		rec.OrigFilename = newOrigFilename
		rec.HDRType = fp.HDRType
		probe = fp
		normReplaced = true
	}

	// Step 4: Auto-extract a crisp SDR still for work backdrop or episode still if missing
	r.maybeGenerateDefaultStill(rec, probe)

	// Step 5: Generate seekbar preview sprites (always regenerate if previously HDR or missing)
	needSprite := !rec.HasSprite || (normReplaced && origWasHDR)
	if needSprite {
		r.store.UpdateJobProgress(r.ctx, jobID, 90, "生成进度条悬停预览雪碧图")
		if err := r.gpu.AcquireBackground(r.ctx); err != nil {
			nonFatalErrors = append(nonFatalErrors, "雪碧图任务被取消或中断: "+err.Error())
		} else {
			spriteOutDir := filepath.Join(r.cfg.SpritesDir(), mediaID)
			vttName, sErr := media.GenerateSprites(r.ctx, rec.AbsPath, probe.HDRType, spriteOutDir, float64(probe.DurationMs)/1000.0)
			r.gpu.ReleaseBackground()
			if sErr != nil {
				nonFatalErrors = append(nonFatalErrors, "雪碧图生成失败: "+sErr.Error())
			} else {
				finCtx, cancel := r.finishCtx()
				_, _ = r.store.DB().ExecContext(finCtx, `UPDATE media_files SET has_sprite=1, sprite_vtt_path=?, updated_at=? WHERE id=?`, vttName, store.NowUTC(), mediaID)
				cancel()
			}
		}
	}

	if len(nonFatalErrors) > 0 {
		return "", fmt.Errorf("%s", strings.Join(nonFatalErrors, "; "))
	}
	finCtx, cancel := r.finishCtx()
	defer cancel()
	_, _ = r.store.DB().ExecContext(finCtx, `UPDATE media_files SET prep_status='ready', prep_error='', updated_at=? WHERE id=?`, store.NowUTC(), mediaID)

	modeText := "已是通用 MP4（免重编）"
	if normMode == "remux" {
		modeText = "已无损重封装为通用 MP4"
	} else if normMode == "transcode" {
		modeText = "已通过 RTX 3070 规范化为通用 MP4"
	}
	if ocrCount > 0 {
		modeText += fmt.Sprintf(" · OCR 转换 %d 条图形字幕", ocrCount)
	}
	return modeText, nil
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
	missing := []map[string]string{}
	corrupted := []map[string]string{}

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
