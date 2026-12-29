package media

import (
	"bufio"
	"bytes"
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
func RunOfflineExport(ctx context.Context, cfg config.Config, st *store.Store, gpu *GPUManager, jobID string, p ExportParams) (retErr error) {
	defer func() {
		if retErr != nil {
			finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer cancel()
			_, _ = st.DB().ExecContext(finCtx, `UPDATE export_artifacts SET status='failed' WHERE id=?`, p.ExportID)
		}
	}()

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
		subRec, err = st.GetSubtitleRecord(ctx, p.SubtitleID)
		if err != nil {
			return err
		}
	}

	isBitmapSub := subRec != nil && (subRec.Format == "PGS" || subRec.Format == "VOBSUB")
	if p.SubMode == "soft" && isBitmapSub {
		return fmt.Errorf("MP4 软字幕不支持图形字幕 (%s)，请改用硬烧字幕或选择文本字幕", subRec.Format)
	}

	var flatFonts string
	if p.SubMode == "burn" && subRec != nil && !isBitmapSub && subRec.AbsPath != "" {
		var cleanupFonts func()
		flatFonts, cleanupFonts, _ = StageFlatFontDir(cfg.FontsDir(), rec.WorkID)
		defer cleanupFonts()
	}

	burnSubPath := ""
	burnSubFormat := ""
	if p.SubMode == "burn" && subRec != nil && !isBitmapSub && subRec.AbsPath != "" {
		burnSubPath = subRec.AbsPath
		burnSubFormat = subRec.Format
		if subRec.OffsetMs != 0 {
			if raw, rErr := os.ReadFile(subRec.AbsPath); rErr == nil {
				cues := ParseCues(raw, subRec.Format)
				vtt := ToWebVTT(cues, float64(subRec.OffsetMs)/1000.0)
				shiftedPath := tmpAbs + ".sub.vtt"
				if wErr := os.WriteFile(shiftedPath, []byte(vtt), 0o644); wErr == nil {
					defer os.Remove(shiftedPath)
					burnSubPath = shiftedPath
					burnSubFormat = "VTT"
				}
			}
		}
	}

	isHDR := rec.HDRType != "" && rec.HDRType != "sdr"
	fps := mediaFPS(rec)
	capFPS := fps > 60.5
	canCUDADecode := !(strings.ToLower(rec.VideoCodec) == "h264" && rec.BitDepth > 8)

	encode := func(useGPU bool, useOpenCL bool, hdrFallback bool) error {
		args := []string{"-nostdin", "-y", "-v", "error", "-progress", "pipe:1", "-nostats", "-threads", "4", "-filter_threads", "2"}
		pureCUDASDR := useGPU && !isHDR && canCUDADecode && p.SubMode != "burn"

		if useGPU && useOpenCL && isHDR && p.SubMode != "burn" {
			args = append(args, "-init_hw_device", "opencl=ocl", "-filter_hw_device", "ocl")
		}
		if useGPU && canCUDADecode && p.SubMode != "burn" {
			if pureCUDASDR || (useOpenCL && isHDR && p.TargetHeight > 0) {
				args = append(args, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda")
			} else {
				args = append(args, "-hwaccel", "cuda")
			}
		}
		args = append(args, "-i", rec.AbsPath)

		softSubInputIdx := -1
		if p.SubMode == "soft" && subRec != nil && subRec.AbsPath != "" {
			if subRec.OffsetMs != 0 {
				args = append(args, "-itsoffset", fmt.Sprintf("%.3f", float64(subRec.OffsetMs)/1000.0))
			}
			args = append(args, "-i", subRec.AbsPath)
			softSubInputIdx = 1
		}

		audioMap := "0:a:0?"
		if p.AudioStream >= 0 {
			audioMap = fmt.Sprintf("0:%d", p.AudioStream)
		}

		if pureCUDASDR {
			var chain []string
			if capFPS {
				chain = append(chain, "fps=60")
			}
			if p.TargetHeight > 0 {
				chain = append(chain, fmt.Sprintf("scale_cuda=-2:min(ih\\,%d):format=nv12:reset_sar=1", p.TargetHeight))
			} else {
				chain = append(chain, "scale_cuda=w=trunc(iw/2)*2:h=trunc(ih/2)*2:format=nv12:reset_sar=1")
			}
			args = append(args, "-map", "0:v:0", "-map", audioMap)
			if softSubInputIdx >= 0 {
				args = append(args, "-map", fmt.Sprintf("%d:0", softSubInputIdx), "-c:s", "mov_text")
			}
			args = append(args, "-vf", strings.Join(chain, ","))
		} else if useGPU && useOpenCL && isHDR && p.SubMode != "burn" {
			var chain []string
			if capFPS {
				chain = append(chain, "fps=60")
			}
			if p.TargetHeight > 0 {
				chain = append(chain,
					fmt.Sprintf("scale_cuda=-2:min(ih\\,%d):format=p010le", p.TargetHeight),
					"hwdownload", "format=p010le", "hwupload",
					"tonemap_opencl=tonemap=hable:param=1.0:desat=0:t=bt709:m=bt709:p=bt709:format=nv12",
					"hwdownload", "format=nv12",
				)
			} else {
				chain = append(chain,
					"format=p010le", "hwupload",
					"tonemap_opencl=tonemap=hable:param=1.0:desat=0:t=bt709:m=bt709:p=bt709:format=nv12",
					"hwdownload", "format=nv12",
				)
			}
			args = append(args, "-map", "0:v:0", "-map", audioMap)
			if softSubInputIdx >= 0 {
				args = append(args, "-map", fmt.Sprintf("%d:0", softSubInputIdx), "-c:s", "mov_text")
			}
			args = append(args, "-vf", strings.Join(chain, ","))
		} else {
			var filters []string
			if capFPS {
				filters = append(filters, "fps=60")
			}
			// Always scale BEFORE CPU HDR tonemapping (4x faster on 4K -> 1080p)
			if p.TargetHeight > 0 {
				filters = append(filters, fmt.Sprintf("scale=-2:min(ih\\,%d)", p.TargetHeight))
			}
			if isHDR {
				filters = append(filters, HDRToneMapFilter(rec.HDRType, hdrFallback))
			}

			if p.SubMode == "burn" && isBitmapSub && subRec.StreamIndex >= 0 {
				baseChain := "[0:v:0]"
				if len(filters) > 0 {
					baseChain += strings.Join(filters, ",") + "[base];"
				} else {
					baseChain += "copy[base];"
				}
				outFmt := "yuv420p"
				if useGPU {
					outFmt = "nv12"
				}
				fc := fmt.Sprintf("%s[0:%d][base]scale2ref[sub][base2];[base2][sub]overlay=eof_action=pass,format=%s[vout]", baseChain, subRec.StreamIndex, outFmt)
				args = append(args, "-filter_complex", fc, "-map", "[vout]", "-map", audioMap)
			} else {
				if p.SubMode == "burn" && burnSubPath != "" {
					esc := escapeFFmpegFilterPath(burnSubPath)
					fOpt := ""
					if flatFonts != "" {
						fOpt = ":fontsdir=" + escapeFFmpegFilterPath(flatFonts)
					}
					if burnSubFormat == "ASS" || burnSubFormat == "SSA" {
						filters = append(filters, fmt.Sprintf("ass=filename=%s%s", esc, fOpt))
					} else {
						filters = append(filters, fmt.Sprintf("subtitles=filename=%s%s", esc, fOpt))
					}
				}
				args = append(args, "-map", "0:v:0", "-map", audioMap)
				if softSubInputIdx >= 0 {
					args = append(args, "-map", fmt.Sprintf("%d:0", softSubInputIdx), "-c:s", "mov_text")
				}
				if len(filters) > 0 {
					args = append(args, "-vf", strings.Join(filters, ","))
				}
				if useGPU {
					args = append(args, "-pix_fmt", "nv12")
				} else {
					args = append(args, "-pix_fmt", "yuv420p")
				}
			}
		}

		kbps := p.TargetKbps
		if kbps <= 0 {
			kbps = 5000
		}
		if useGPU {
			args = append(args,
				"-c:v", "h264_nvenc",
				"-profile:v", "high",
				"-preset", "p5",
				"-rc", "vbr",
				"-b:v", fmt.Sprintf("%dk", kbps),
				"-maxrate", fmt.Sprintf("%dk", int(float64(kbps)*1.25)),
				"-bufsize", fmt.Sprintf("%dk", kbps*2),
			)
		} else {
			args = append(args,
				"-c:v", "libx264",
				"-profile:v", "high",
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
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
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
		if err := cmd.Wait(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if len(msg) > 400 {
				msg = msg[len(msg)-400:]
			}
			if msg != "" {
				return fmt.Errorf("%s (%w)", msg, err)
			}
			return err
		}
		return nil
	}

	st.UpdateJobProgress(ctx, jobID, 2, "RTX 3070 开始压制")
	if isHDR && p.SubMode != "burn" {
		err = encode(true, true, false)
	} else {
		err = encode(true, false, false)
	}
	if err != nil && isHDR {
		err = encode(true, false, false)
		if err != nil {
			err = encode(true, false, true)
		}
	}
	if err != nil {
		st.UpdateJobProgress(ctx, jobID, 5, "NVENC 不支持当前规格，自动切入 CPU 回退")
		err = encode(false, false, false)
		if err != nil && isHDR {
			err = encode(false, false, true)
		}
		if err != nil {
			return err
		}
	}

	info, err := os.Stat(tmpAbs)
	if err != nil {
		return err
	}
	if err := os.Rename(tmpAbs, outAbs); err != nil {
		return err
	}
	finCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := st.DB().ExecContext(finCtx, `UPDATE export_artifacts SET status='ready', size_bytes=?, rel_path=?, last_accessed_at=? WHERE id=?`,
		info.Size(), outRel, store.NowUTC(), p.ExportID); err != nil {
		return err
	}

	CleanupExportsLRU(finCtx, cfg, st)
	return nil
}

func CleanupExportsLRU(ctx context.Context, cfg config.Config, st *store.Store) {
	now := store.NowUTC()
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
