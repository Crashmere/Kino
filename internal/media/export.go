package media

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/store"
)

type ExportParams struct {
	ExportID     string `json:"exportId"`
	MediaFileID  string `json:"mediaFileId"`
	TargetHeight int    `json:"targetHeight"`
	TargetKbps   int    `json:"targetKbps"`
	AudioStream  int    `json:"audioStream"`
	SubMode      string `json:"subMode"` // none | soft | burn
	SubtitleID   string `json:"subtitleId"`
}

// RunOfflineExport transcodes a lightweight +faststart MP4 on RTX 3070 (with CPU fallback)
// using background GPU slot that yields to live playback.
func RunOfflineExport(ctx context.Context, cfg config.Config, st *store.Store, gpu *GPUManager, jobID string, p ExportParams) error {
	rec, err := st.GetMediaRecord(ctx, p.MediaFileID)
	if err != nil {
		return err
	}
	if err := gpu.AcquireBackground(ctx); err != nil {
		return err
	}
	defer gpu.ReleaseBackground()

	outRel := p.ExportID + ".mp4"
	outAbs := filepath.Join(cfg.ExportsDir(), outRel)
	if err := os.MkdirAll(filepath.Dir(outAbs), 0o755); err != nil {
		return err
	}
	tmpAbs := outAbs + ".encoding.mp4"
	defer os.Remove(tmpAbs)

	var subRec *store.SubtitleRecord
	if p.SubtitleID != "" {
		subRec, _ = st.GetSubtitleRecord(ctx, p.SubtitleID)
	}

	encode := func(useGPU bool) error {
		args := []string{"-y", "-v", "error", "-progress", "pipe:1", "-nostats"}
		if useGPU && rec.HDRType == "sdr" && p.SubMode != "burn" {
			args = append(args, "-hwaccel", "cuda")
		}
		args = append(args, "-i", rec.AbsPath)

		softSubInputIdx := -1
		if p.SubMode == "soft" && subRec != nil && subRec.AbsPath != "" {
			args = append(args, "-i", subRec.AbsPath)
			softSubInputIdx = 1
		}

		var filters []string
		if rec.HDRType != "sdr" {
			filters = append(filters, "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p")
		}
		if p.TargetHeight > 0 {
			filters = append(filters, fmt.Sprintf("scale=-2:min(ih\\,%d)", p.TargetHeight))
		}
		if p.SubMode == "burn" && subRec != nil && subRec.AbsPath != "" {
			esc := escapeFFmpegFilterPath(subRec.AbsPath)
			fDir := escapeFFmpegFilterPath(cfg.FontsDir())
			if subRec.Format == "ASS" || subRec.Format == "SSA" {
				filters = append(filters, fmt.Sprintf("ass='%s':fontsdir='%s'", esc, fDir))
			} else {
				filters = append(filters, fmt.Sprintf("subtitles='%s':fontsdir='%s'", esc, fDir))
			}
		}

		args = append(args, "-map", "0:v:0")
		if p.AudioStream >= 0 {
			args = append(args, "-map", fmt.Sprintf("0:%d", p.AudioStream))
		} else {
			args = append(args, "-map", "0:a:0?")
		}
		if softSubInputIdx >= 0 {
			args = append(args, "-map", fmt.Sprintf("%d:0", softSubInputIdx), "-c:s", "mov_text")
		}
		if len(filters) > 0 {
			args = append(args, "-vf", strings.Join(filters, ","))
		}
		args = append(args, "-pix_fmt", "yuv420p")

		kbps := p.TargetKbps
		if kbps <= 0 {
			kbps = 5000
		}
		if useGPU {
			args = append(args,
				"-c:v", "h264_nvenc",
				"-preset", "p5",
				"-rc", "vbr",
				"-b:v", fmt.Sprintf("%dk", kbps),
				"-maxrate", fmt.Sprintf("%dk", int(float64(kbps)*1.25)),
				"-bufsize", fmt.Sprintf("%dk", kbps*2),
			)
		} else {
			args = append(args,
				"-c:v", "libx264",
				"-preset", "fast",
				"-b:v", fmt.Sprintf("%dk", kbps),
				"-maxrate", fmt.Sprintf("%dk", int(float64(kbps)*1.25)),
				"-bufsize", fmt.Sprintf("%dk", kbps*2),
			)
		}
		args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k", "-movflags", "+faststart", tmpAbs)

		cmd := exec.CommandContext(ctx, "ffmpeg", args...)
		cmd.Env = append(os.Environ(),
			"CUDA_CACHE_PATH="+cfg.CUDADir(),
			"CUDA_CACHE_MAXSIZE=33554432",
		)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}

		modeLabel := "NVENC 压制中"
		if !useGPU {
			modeLabel = "CPU 回退压制中"
		}
		sc := bufio.NewScanner(stdout)
		lastUpdate := time.Now()
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "out_time_us=") && rec.DurationMs > 0 {
				if us, err := strconv.ParseInt(strings.TrimPrefix(line, "out_time_us="), 10, 64); err == nil {
					pct := int((us / 1000) * 100 / rec.DurationMs)
					if pct > 99 {
						pct = 99
					}
					if pct < 1 {
						pct = 1
					}
					if time.Since(lastUpdate) >= time.Second {
						st.UpdateJobProgress(ctx, jobID, pct, fmt.Sprintf("%s (%d%%)", modeLabel, pct))
						lastUpdate = time.Now()
					}
				}
			}
		}
		return cmd.Wait()
	}

	st.UpdateJobProgress(ctx, jobID, 2, "RTX 3070 开始压制")
	if err := encode(true); err != nil {
		st.UpdateJobProgress(ctx, jobID, 5, "NVENC 不支持当前规格，自动切入 CPU 回退")
		if err2 := encode(false); err2 != nil {
			_, _ = st.DB().ExecContext(ctx, `UPDATE export_artifacts SET status='failed' WHERE id=?`, p.ExportID)
			return err2
		}
	}

	info, err := os.Stat(tmpAbs)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpAbs, outAbs); err != nil {
		return err
	}
	_, _ = st.DB().ExecContext(ctx, `UPDATE export_artifacts SET status='ready', size_bytes=?, rel_path=?, last_accessed_at=? WHERE id=?`,
		info.Size(), outRel, store.NowUTC(), p.ExportID)

	// Enforce export TTL and quota LRU
	CleanupExportsLRU(ctx, cfg, st)
	return nil
}

func CleanupExportsLRU(ctx context.Context, cfg config.Config, st *store.Store) {
	now := store.NowUTC()
	// 1. Expired exports
	if rows, err := st.DB().QueryContext(ctx, `SELECT id, rel_path FROM export_artifacts WHERE status='ready' AND expires_at <= ?`, now); err == nil {
		type pair struct{ id, rel string }
		var exp []pair
		for rows.Next() {
			var p pair
			if rows.Scan(&p.id, &p.rel) == nil {
				exp = append(exp, p)
			}
		}
		rows.Close()
		for _, p := range exp {
			_ = os.Remove(filepath.Join(cfg.ExportsDir(), filepath.FromSlash(p.rel)))
			_, _ = st.DB().ExecContext(ctx, `UPDATE export_artifacts SET status='expired' WHERE id=?`, p.id)
		}
	}

	// 2. Quota LRU eviction
	quotaGB := st.GetIntSetting(ctx, "export_cache_quota_gb", 40)
	quotaBytes := int64(quotaGB) * 1024 * 1024 * 1024
	if rows, err := st.DB().QueryContext(ctx, `SELECT id, rel_path, size_bytes FROM export_artifacts WHERE status='ready' ORDER BY last_accessed_at ASC`); err == nil {
		type row struct {
			id, rel string
			size    int64
		}
		var list []row
		var total int64
		for rows.Next() {
			var r row
			if rows.Scan(&r.id, &r.rel, &r.size) == nil {
				list = append(list, r)
				total += r.size
			}
		}
		rows.Close()
		for _, r := range list {
			if total <= quotaBytes {
				break
			}
			_ = os.Remove(filepath.Join(cfg.ExportsDir(), filepath.FromSlash(r.rel)))
			_, _ = st.DB().ExecContext(ctx, `UPDATE export_artifacts SET status='expired' WHERE id=?`, r.id)
			total -= r.size
		}
	}
}
