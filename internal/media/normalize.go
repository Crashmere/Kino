package media

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/store"
)

type NormalizePlan struct {
	Mode   string // skip | remux | transcode
	Reason string
	OutW   int
	OutH   int
	CapFPS bool
	CQ     int
	MaxKbps int
}

type NormalizeResult struct {
	Mode       string
	Reason     string
	TempPath   string
	SHA256     string
	SizeBytes  int64
	FinalProbe *ProbeResult
}

func probeFPS(p *ProbeResult) float64 {
	if p != nil && p.FPSDen > 0 && p.FPSNum > 0 {
		fps := float64(p.FPSNum) / float64(p.FPSDen)
		if fps > 1 && fps <= 240 {
			return fps
		}
	}
	return 23.976
}

func isRealMP4Container(container, path string) bool {
	c := strings.ToLower(container)
	if strings.Contains(c, "matroska") {
		return false
	}
	return strings.Contains(c, "mp4") && strings.EqualFold(filepath.Ext(path), ".mp4")
}

// InspectNormalization evaluates whether a media file already meets the Kino Canonical MP4 contract:
// MP4 (+faststart) + H.264 High 8-bit 4:2:0 SDR BT.709 (<=60fps, square pixel, upright, no cover pic/sub streams)
// + all audio tracks AAC <=2ch with default track at index 0.
func InspectNormalization(p *ProbeResult, absPath string) NormalizePlan {
	plan := NormalizePlan{
		Mode: "skip",
		OutW: p.Width,
		OutH: p.Height,
	}
	if p == nil || p.Width <= 0 || p.Height <= 0 {
		plan.Mode = "skip"
		plan.Reason = "无有效视频流"
		return plan
	}

	if p.SARNum > 0 && p.SARDen > 0 && p.SARNum != p.SARDen {
		ratio := float64(p.SARNum) / float64(p.SARDen)
		if math.Abs(ratio-1.0) > 0.015 {
			plan.OutW = int(math.Round(float64(p.Width) * ratio))
		}
	}
	if plan.OutW%2 != 0 {
		plan.OutW &^= 1
	}
	if plan.OutH%2 != 0 {
		plan.OutH &^= 1
	}

	fps := probeFPS(p)
	plan.CapFPS = fps > 60.5

	// Balanced high-quality NVENC targets (4K CQ21/25M, 1080p CQ20/12M, <=720p CQ20/6M)
	switch {
	case plan.OutW >= 3000 || plan.OutH >= 1600:
		plan.CQ = 21
		plan.MaxKbps = 25000
	case plan.OutW >= 1800 || plan.OutH >= 1000:
		plan.CQ = 20
		plan.MaxKbps = 12000
	default:
		plan.CQ = 20
		plan.MaxKbps = 6000
	}

	vc := strings.ToLower(p.VideoCodec)
	pf := strings.ToLower(p.PixFmt)
	sarSkewed := p.SARNum > 0 && p.SARDen > 0 && math.Abs(float64(p.SARNum)/float64(p.SARDen)-1.0) > 0.015
	oddDims := p.Width%2 != 0 || p.Height%2 != 0
	is420 := pf == "" || pf == "yuv420p" || pf == "yuvj420p" || pf == "nv12"

	var videoReasons []string
	if vc != "h264" {
		videoReasons = append(videoReasons, "视频编码 "+strings.ToUpper(vc))
	}
	if p.BitDepth > 8 {
		videoReasons = append(videoReasons, fmt.Sprintf("%d-bit", p.BitDepth))
	}
	if !is420 {
		videoReasons = append(videoReasons, "像素格式 "+pf)
	}
	if p.HDRType != "" && p.HDRType != "sdr" {
		videoReasons = append(videoReasons, strings.ToUpper(p.HDRType)+"→SDR")
	}
	if plan.CapFPS {
		videoReasons = append(videoReasons, fmt.Sprintf("%.0ffps→60fps", fps))
	}
	if sarSkewed || oddDims {
		videoReasons = append(videoReasons, "像素比例/偶数尺寸校正")
	}
	if p.Rotation != 0 {
		videoReasons = append(videoReasons, fmt.Sprintf("旋转 %d°", p.Rotation))
	}
	if len(videoReasons) > 0 {
		plan.Mode = "transcode"
		plan.Reason = strings.Join(videoReasons, " · ")
		return plan
	}

	// Video is already compliant H.264 8-bit 4:2:0 SDR <=60fps; check container, faststart, audio, extra streams
	var remuxReasons []string
	if !isRealMP4Container(p.Container, absPath) {
		remuxReasons = append(remuxReasons, "封装转 MP4")
	} else if !p.FastStart {
		remuxReasons = append(remuxReasons, "补齐 +faststart")
	}
	if p.VideoStreamCount > 1 || p.MainVideoStreamIndex > 0 {
		remuxReasons = append(remuxReasons, "剥离内嵌图片流/重排主流")
	}
	if len(p.Subtitles) > 0 {
		remuxReasons = append(remuxReasons, "剥离内封字幕流")
	}
	if len(p.Fonts) > 0 {
		remuxReasons = append(remuxReasons, "剥离字体附件")
	}
	needAudioOrder := false
	for i, a := range p.AudioTracks {
		ac := strings.ToLower(a.Codec)
		if ac != "aac" || a.Channels > 2 {
			remuxReasons = append(remuxReasons, fmt.Sprintf("音轨#%d(%s %dch→AAC 2.0)", i+1, strings.ToUpper(ac), a.Channels))
		}
		if i > 0 && a.IsDefault && !p.AudioTracks[0].IsDefault {
			needAudioOrder = true
		}
	}
	if needAudioOrder {
		remuxReasons = append(remuxReasons, "默认音轨置前")
	}

	if len(remuxReasons) > 0 {
		plan.Mode = "remux"
		plan.Reason = strings.Join(remuxReasons, " · ")
		return plan
	}
	plan.Mode = "skip"
	plan.Reason = "已符合通用 MP4 规格"
	return plan
}

// orderAudioTracks places the default audio track first while preserving relative order of remaining tracks.
func orderAudioTracks(tracks []ProbeAudio) []ProbeAudio {
	if len(tracks) <= 1 {
		return tracks
	}
	defIdx := -1
	for i, t := range tracks {
		if t.IsDefault {
			defIdx = i
			break
		}
	}
	if defIdx <= 0 {
		return tracks
	}
	out := make([]ProbeAudio, 0, len(tracks))
	out = append(out, tracks[defIdx])
	for i, t := range tracks {
		if i != defIdx {
			out = append(out, t)
		}
	}
	return out
}

// NormalizeMediaToCanonicalMP4 converts a media file into a verified, faststart H.264 8-bit SDR + AAC 2.0 MP4
// written to a sibling temp file (never mutating the original until caller verifies & commits).
func NormalizeMediaToCanonicalMP4(
	ctx context.Context,
	cfg config.Config,
	gpu *GPUManager,
	rec *store.MediaRecord,
	probe *ProbeResult,
	onProgress func(pct int, stage string),
) (*NormalizeResult, error) {
	plan := InspectNormalization(probe, rec.AbsPath)
	if plan.Mode == "skip" {
		return &NormalizeResult{Mode: "skip", Reason: plan.Reason, FinalProbe: probe}, nil
	}

	if plan.Mode == "transcode" {
		if onProgress != nil {
			onProgress(36, "等待 RTX 3070 后台转码槽位…")
		}
		if err := gpu.AcquireBackground(ctx); err != nil {
			return nil, err
		}
		defer gpu.ReleaseBackground()
	}

	tmpPath := filepath.Join(filepath.Dir(rec.AbsPath), store.NewID("norm_", 5)+".mp4")
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	orderedAud := orderAudioTracks(probe.AudioTracks)
	vidMap := "0:v:0"
	if probe.MainVideoStreamIndex >= 0 {
		vidMap = fmt.Sprintf("0:%d", probe.MainVideoStreamIndex)
	}
	isHDR := probe.HDRType != "" && probe.HDRType != "sdr"
	canCUDADecode := !(strings.ToLower(probe.VideoCodec) == "h264" && probe.BitDepth > 8) && probe.Rotation == 0

	buildArgs := func(mode string, useGPU bool, useOpenCL bool, hdrFallback bool, forceAudioReencode bool) []string {
		args := []string{"-nostdin", "-y", "-v", "error", "-progress", "pipe:1", "-nostats", "-threads", "4", "-filter_threads", "2"}

		if mode == "transcode" && useGPU && useOpenCL && isHDR {
			args = append(args, "-init_hw_device", "opencl=ocl", "-filter_hw_device", "ocl")
		}
		if mode == "transcode" && useGPU && canCUDADecode {
			if !isHDR && !useOpenCL {
				args = append(args, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda")
			} else {
				args = append(args, "-hwaccel", "cuda")
			}
		}

		args = append(args, "-i", rec.AbsPath, "-map", vidMap)
		for _, a := range orderedAud {
			args = append(args, "-map", fmt.Sprintf("0:%d", a.StreamIndex))
		}
		args = append(args, "-map_chapters", "0", "-sn", "-dn")

		if mode == "remux" {
			args = append(args, "-c:v", "copy")
		} else {
			if useGPU && useOpenCL && isHDR {
				var chain []string
				if plan.CapFPS {
					chain = append(chain, "fps=60")
				}
				chain = append(chain,
					"format=p010le",
					"hwupload",
					"tonemap_opencl=tonemap=hable:param=1.0:desat=0:t=bt709:m=bt709:p=bt709:format=nv12",
					"hwdownload",
					"format=nv12",
				)
				if plan.OutW != probe.Width || plan.OutH != probe.Height {
					chain = append(chain, fmt.Sprintf("scale=%d:%d", plan.OutW, plan.OutH))
				}
				chain = append(chain, "setsar=1")
				args = append(args, "-vf", strings.Join(chain, ","))
			} else if useGPU && !isHDR && canCUDADecode {
				var chain []string
				if plan.CapFPS {
					chain = append(chain, "fps=60")
				}
				chain = append(chain, fmt.Sprintf("scale_cuda=w=%d:h=%d:format=nv12:reset_sar=1", plan.OutW, plan.OutH))
				args = append(args, "-vf", strings.Join(chain, ","))
			} else {
				var chain []string
				if plan.CapFPS {
					chain = append(chain, "fps=60")
				}
				if isHDR {
					chain = append(chain, HDRToneMapFilter(probe.HDRType, hdrFallback))
				}
				if plan.OutW != probe.Width || plan.OutH != probe.Height || probe.Rotation != 0 {
					chain = append(chain, fmt.Sprintf("scale=%d:%d", plan.OutW, plan.OutH))
				}
				chain = append(chain, "setsar=1")
				if useGPU {
					chain = append(chain, "format=nv12")
				} else {
					chain = append(chain, "format=yuv420p")
				}
				args = append(args, "-vf", strings.Join(chain, ","))
			}

			if useGPU {
				args = append(args,
					"-c:v", "h264_nvenc",
					"-profile:v", "high",
					"-preset", "p5",
					"-tune", "hq",
					"-rc", "vbr",
					"-cq", strconv.Itoa(plan.CQ),
					"-b:v", "0",
					"-maxrate", fmt.Sprintf("%dk", plan.MaxKbps),
					"-bufsize", fmt.Sprintf("%dk", plan.MaxKbps*2),
					"-spatial-aq", "1",
					"-temporal-aq", "1",
					"-bf", "3",
					"-b_ref_mode", "middle",
				)
			} else {
				args = append(args,
					"-c:v", "libx264",
					"-profile:v", "high",
					"-preset", "medium",
					"-crf", strconv.Itoa(plan.CQ),
					"-maxrate", fmt.Sprintf("%dk", plan.MaxKbps),
					"-bufsize", fmt.Sprintf("%dk", plan.MaxKbps*2),
				)
			}
			// Tag BT.709 VUI via bitstream filter rather than -colorspace so FFmpeg 8 does not insert CPU auto_scale on cuda hwframes
			args = append(args,
				"-bsf:v", "h264_metadata=colour_primaries=1:transfer_characteristics=1:matrix_coefficients=1:video_full_range_flag=0",
			)
		}

		for i, a := range orderedAud {
			ac := strings.ToLower(a.Codec)
			if !forceAudioReencode && ac == "aac" && a.Channels > 0 && a.Channels <= 2 {
				args = append(args, fmt.Sprintf("-c:a:%d", i), "copy")
			} else {
				args = append(args,
					fmt.Sprintf("-c:a:%d", i), "aac",
					fmt.Sprintf("-ac:a:%d", i), "2",
					fmt.Sprintf("-ar:a:%d", i), "48000",
					fmt.Sprintf("-b:a:%d", i), "224k",
				)
			}
			if i == 0 {
				args = append(args, fmt.Sprintf("-disposition:a:%d", i), "default")
			} else {
				args = append(args, fmt.Sprintf("-disposition:a:%d", i), "0")
			}
			if a.Language != "" {
				args = append(args, fmt.Sprintf("-metadata:s:a:%d", i), "language="+a.Language)
			}
			if a.Title != "" {
				args = append(args, fmt.Sprintf("-metadata:s:a:%d", i), "title="+a.Title)
			}
		}

		args = append(args, "-max_muxing_queue_size", "4096", "-movflags", "+faststart", "-f", "mp4", tmpPath)
		return args
	}

	runFFmpeg := func(args []string, label string) error {
		_ = os.Remove(tmpPath)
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
		sc := bufio.NewScanner(stdout)
		lastUpdate := time.Now()
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "out_time_us=") && probe.DurationMs > 0 {
				if us, err := strconv.ParseInt(strings.TrimPrefix(line, "out_time_us="), 10, 64); err == nil && us > 0 {
					frac := float64(us/1000) / float64(probe.DurationMs)
					if frac > 1 {
						frac = 1
					}
					pct := 38 + int(frac*46) // 38%..84%
					if time.Since(lastUpdate) >= 1500*time.Millisecond && onProgress != nil {
						onProgress(pct, fmt.Sprintf("%s (%d%%)", label, int(frac*100)))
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
			return fmt.Errorf("%s failed: %s (%w)", label, msg, err)
		}
		return nil
	}

	var runErr error
	if plan.Mode == "remux" {
		if onProgress != nil {
			onProgress(40, "无损重封装为通用 MP4 ("+plan.Reason+")")
		}
		runErr = runFFmpeg(buildArgs("remux", false, false, false, false), "无损重封装 MP4")
		if runErr != nil {
			runErr = runFFmpeg(buildArgs("remux", false, false, false, true), "无损重封装 MP4（重编码音轨）")
		}
		if runErr != nil {
			// Rare fallback: malformed H.264 bitstream cannot remux cleanly into MP4 -> transcode cleanly on GPU
			log.Printf("[kino/norm] remux failed for %s (%v), falling back to GPU transcode", rec.ID, runErr)
			plan.Mode = "transcode"
		}
	}

	if plan.Mode == "transcode" {
		if onProgress != nil {
			onProgress(38, "RTX 3070 统一规范化转码 ("+plan.Reason+")")
		}
		if isHDR {
			runErr = runFFmpeg(buildArgs("transcode", true, true, false, false), "RTX 3070 OpenCL HDR→SDR 规范化")
			if runErr != nil {
				log.Printf("[kino/norm] OpenCL HDR normalize failed for %s (%v), trying NVENC+zscale", rec.ID, runErr)
				runErr = runFFmpeg(buildArgs("transcode", true, false, false, false), "NVENC+zscale HDR→SDR 规范化")
				if runErr != nil {
					runErr = runFFmpeg(buildArgs("transcode", true, false, true, false), "NVENC+zscale HDR→SDR 规范化")
				}
			}
		} else {
			runErr = runFFmpeg(buildArgs("transcode", true, false, false, false), "RTX 3070 GPU 规范化转码")
			if runErr != nil {
				log.Printf("[kino/norm] GPU scale_cuda normalize failed for %s (%v), trying CPU-decode+NVENC", rec.ID, runErr)
				canCUDADecode = false
				runErr = runFFmpeg(buildArgs("transcode", true, false, false, true), "NVENC 规范化转码")
			}
		}
		if runErr != nil {
			log.Printf("[kino/norm] NVENC normalize failed for %s (%v), falling back to CPU libx264", rec.ID, runErr)
			runErr = runFFmpeg(buildArgs("transcode", false, false, false, true), "CPU libx264 回退规范化")
			if runErr != nil && isHDR {
				runErr = runFFmpeg(buildArgs("transcode", false, false, true, true), "CPU libx264 HDR 回退规范化")
			}
		}
	}

	if runErr != nil {
		return nil, runErr
	}

	// Verify output integrity before returning
	if onProgress != nil {
		onProgress(85, "校验规范化 MP4 完整性并计算 SHA-256")
	}
	finalProbe, err := ProbeMedia(ctx, tmpPath)
	if err != nil {
		return nil, fmt.Errorf("verify normalized MP4 probe: %w", err)
	}
	if strings.ToLower(finalProbe.VideoCodec) != "h264" || finalProbe.Width <= 0 || finalProbe.Height <= 0 {
		return nil, fmt.Errorf("verify normalized MP4 invalid video stream: codec=%s %dx%d", finalProbe.VideoCodec, finalProbe.Width, finalProbe.Height)
	}
	if probe.DurationMs > 10_000 {
		diff := math.Abs(float64(finalProbe.DurationMs - probe.DurationMs))
		maxDiff := math.Max(8000.0, float64(probe.DurationMs)*0.025)
		if diff > maxDiff {
			return nil, fmt.Errorf("verify normalized MP4 duration mismatch: got %dms, expected %dms", finalProbe.DurationMs, probe.DurationMs)
		}
	}
	if len(probe.AudioTracks) > 0 && len(finalProbe.AudioTracks) == 0 {
		return nil, fmt.Errorf("verify normalized MP4 missing audio tracks")
	}

	shaHex, sizeBytes, err := HashFile(ctx, tmpPath)
	if err != nil {
		return nil, fmt.Errorf("hash normalized MP4: %w", err)
	}
	if sizeBytes == 0 {
		return nil, fmt.Errorf("normalized MP4 is empty")
	}

	cleanup = false
	return &NormalizeResult{
		Mode:       plan.Mode,
		Reason:     plan.Reason,
		TempPath:   tmpPath,
		SHA256:     shaHex,
		SizeBytes:  sizeBytes,
		FinalProbe: finalProbe,
	}, nil
}
