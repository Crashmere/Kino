package media

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/store"
)

type QualityProfile struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	MaxHeight  int    `json:"maxHeight"`
	BitrateKbps int   `json:"bitrateKbps"`
}

var QualityProfiles = []QualityProfile{
	{ID: "orig", Label: "原画", MaxHeight: 0, BitrateKbps: 0},
	{ID: "1080p_8m", Label: "1080p 8M", MaxHeight: 1080, BitrateKbps: 8000},
	{ID: "1080p_5m", Label: "1080p 5M", MaxHeight: 1080, BitrateKbps: 5000},
	{ID: "720p_4m", Label: "720p 4M", MaxHeight: 720, BitrateKbps: 4000},
	{ID: "480p_1.5m", Label: "480p 1.5M", MaxHeight: 480, BitrateKbps: 1500},
}

func LookupQuality(id string) QualityProfile {
	for _, p := range QualityProfiles {
		if p.ID == id {
			return p
		}
	}
	return QualityProfiles[0]
}

type ClientCaps struct {
	HEVC bool `json:"hevc"`
	AV1  bool `json:"av1"`
	HDR  bool `json:"hdr"`
}

type PlanRequest struct {
	WorkID       string     `json:"workId"`
	EpisodeID    string     `json:"episodeId,omitempty"`
	Quality      string     `json:"quality"`
	AudioTrackID string     `json:"audioTrackId,omitempty"`
	SubtitleID   string     `json:"subtitleId,omitempty"`
	StartSec     float64    `json:"startSec"`
	Gateway      string     `json:"-"`
	IsPublic     bool       `json:"-"`
	Caps         ClientCaps `json:"caps"`
}

type NerdStatsDTO struct {
	Tier        string `json:"tier"`
	PathLabel   string `json:"pathLabel"`
	Engine      string `json:"engine"`
	Bitrate     string `json:"bitrate"`
	Gateway     string `json:"gateway"`
	CPUFallback bool   `json:"cpuFallback"`
}

type PlanResponse struct {
	SessionID        string                 `json:"sessionId"`
	MediaID          string                 `json:"mediaId"`
	Tier             string                 `json:"tier"` // L1 | L1_EXPORT | L2 | L3
	StreamType       string                 `json:"streamType"` // direct | hls
	StreamURL        string                 `json:"streamUrl"`
	StartSec         float64                `json:"startSec"`
	DurationSec      float64                `json:"durationSec"`
	ReusableExportID string                 `json:"reusableExportId,omitempty"`
	SelectedAudioID  string                 `json:"selectedAudioId,omitempty"`
	SelectedSubID    string                 `json:"selectedSubId,omitempty"`
	AudioTracks      []store.AudioTrackDTO  `json:"audioTracks"`
	Subtitles        []store.SubtitleDTO    `json:"subtitles"`
	Chapters         []store.ChapterDTO     `json:"chapters"`
	SpriteVTTURL     string                 `json:"spriteVttUrl,omitempty"`
	NerdStats        NerdStatsDTO           `json:"nerdStats"`
	Qualities        []QualityProfile       `json:"qualities"`
	ActiveQuality    string                 `json:"activeQuality"`
}

type HLSSession struct {
	ID            string
	Media         *store.MediaRecord
	Dir           string
	Tier          string // L2 | L3
	Profile       QualityProfile
	AudioStream   int
	BurnSubStream int // >=0 when burning PGS/VOBSUB
	StartSec      float64
	CPUFallback   bool
	LastSeen      time.Time

	mu     sync.Mutex
	cmd    *exec.Cmd
	cancel context.CancelFunc
	closed bool
}

type HLSManager struct {
	cfg      config.Config
	store    *store.Store
	gpu      *GPUManager
	mu       sync.Mutex
	sessions map[string]*HLSSession
	stopCh   chan struct{}
}

func NewHLSManager(cfg config.Config, st *store.Store, gpu *GPUManager) *HLSManager {
	m := &HLSManager{
		cfg:      cfg,
		store:    st,
		gpu:      gpu,
		sessions: map[string]*HLSSession{},
		stopCh:   make(chan struct{}),
	}
	go m.reaperLoop()
	return m
}

func (m *HLSManager) Shutdown() {
	close(m.stopCh)
	m.mu.Lock()
	list := make([]*HLSSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = map[string]*HLSSession{}
	m.mu.Unlock()
	for _, s := range list {
		m.terminateSession(s)
	}
}

func (m *HLSManager) reaperLoop() {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-65 * time.Second)
			m.mu.Lock()
			var expired []*HLSSession
			for id, s := range m.sessions {
				if s.LastSeen.Before(cutoff) {
					expired = append(expired, s)
					delete(m.sessions, id)
				}
			}
			m.mu.Unlock()
			for _, s := range expired {
				m.terminateSession(s)
			}
		}
	}
}

func (m *HLSManager) terminateSession(s *HLSSession) {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancel
	cmd := s.cmd
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	m.gpu.ReleaseLive(s.ID)
	go func(dir string) {
		time.Sleep(5 * time.Second)
		_ = os.RemoveAll(dir)
	}(s.Dir)
}

func (m *HLSManager) CloseSession(sid string) {
	m.mu.Lock()
	s, ok := m.sessions[sid]
	if ok {
		delete(m.sessions, sid)
	}
	m.mu.Unlock()
	if ok {
		m.terminateSession(s)
	}
}

func (m *HLSManager) Heartbeat(sid string) bool {
	m.mu.Lock()
	s, ok := m.sessions[sid]
	if ok {
		s.LastSeen = time.Now()
	}
	m.mu.Unlock()
	if ok {
		m.gpu.TouchLive(sid)
	}
	return ok
}

func (m *HLSManager) GetSession(sid string) *HLSSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.sessions[sid]
	if s != nil {
		s.LastSeen = time.Now()
		m.gpu.TouchLive(sid)
	}
	return s
}

func (m *HLSManager) PlanAndStart(ctx context.Context, req PlanRequest) (*PlanResponse, error) {
	rec, err := m.store.GetActiveMediaForTarget(ctx, req.WorkID, req.EpisodeID)
	if err != nil {
		return nil, err
	}
	work, err := m.store.GetWorkDetail(ctx, req.WorkID)
	if err != nil {
		return nil, err
	}
	var mi *store.MediaInfoDTO
	if req.EpisodeID != "" {
		for _, sea := range work.Seasons {
			for _, ep := range sea.Episodes {
				if ep.ID == req.EpisodeID {
					mi = ep.Media
				}
			}
		}
	} else {
		mi = work.Media
	}
	if mi == nil {
		return nil, store.ErrNotFound("媒体信息缺失")
	}

	// Default quality cap for public gateway (vps / ali) unless explicitly requested
	qID := strings.TrimSpace(req.Quality)
	if qID == "" {
		if req.IsPublic {
			qID = m.store.GetStringSetting(ctx, "public_max_quality", "1080p_8m")
		} else {
			qID = "orig"
		}
	}
	profile := LookupQuality(qID)

	// Pick audio track with series/season preference inheritance
	selectedAudio := pickAudioTrack(mi.AudioTracks, req.AudioTrackID, work, req.EpisodeID)
	selectedAudioID := ""
	audioStream := -1
	audioNative := true
	if selectedAudio != nil {
		selectedAudioID = selectedAudio.ID
		audioStream = selectedAudio.Stream
		ac := strings.ToLower(selectedAudio.Codec)
		audioNative = ac == "aac" || ac == "opus" || ac == "mp3"
	}

	// Pick subtitle track with inheritance (distinguishing full vs forced)
	selectedSub := pickSubtitleTrack(mi.Subtitles, req.SubtitleID, work, req.EpisodeID)
	selectedSubID := ""
	burnGraphicSub := false
	burnSubStream := -1
	if selectedSub != nil {
		selectedSubID = selectedSub.ID
		if selectedSub.Format == "PGS" || selectedSub.Format == "VOBSUB" {
			burnGraphicSub = true
			if subRec, err := m.store.GetSubtitleRecord(ctx, selectedSub.ID); err == nil {
				burnSubStream = subRec.StreamIndex
			}
		}
	}

	prefix := strings.TrimSuffix(m.cfg.Prefix, "/")
	resp := &PlanResponse{
		MediaID:         rec.ID,
		StartSec:        req.StartSec,
		DurationSec:     float64(rec.DurationMs) / 1000.0,
		SelectedAudioID: selectedAudioID,
		SelectedSubID:   selectedSubID,
		AudioTracks:     mi.AudioTracks,
		Subtitles:       mi.Subtitles,
		Chapters:        mi.Chapters,
		Qualities:       QualityProfiles,
		ActiveQuality:   profile.ID,
	}
	if rec.HasSprite && rec.SpriteVTT != "" {
		resp.SpriteVTTURL = fmt.Sprintf("%s/api/media/%s/sprites/%s", prefix, rec.ID, rec.SpriteVTT)
	}

	// Priority 1: L1 reuse of non-expired, non-burned offline export MP4 when downscaling (especially on vps/ali public gateways)
	if !burnGraphicSub && profile.ID != "orig" {
		if expID, _, expProfile, ok := m.store.FindReusableExport(ctx, rec.ID, profile.MaxHeight, profile.BitrateKbps); ok {
			resp.Tier = "L1_EXPORT"
			resp.StreamType = "direct"
			resp.ReusableExportID = expID
			resp.StreamURL = fmt.Sprintf("%s/api/exports/%s/stream", prefix, expID)
			resp.NerdStats = NerdStatsDTO{
				Tier:      "L1_EXPORT",
				PathLabel: "L1 复用现成离线导出 MP4",
				Engine:    "零转码直出 (" + expProfile + ")",
				Bitrate:   fmt.Sprintf("%.1f Mbps", float64(profile.BitrateKbps)/1000.0),
				Gateway:   req.Gateway,
			}
			return resp, nil
		}
	}

	vc := strings.ToLower(rec.VideoCodec)
	videoNative := vc == "h264" || (vc == "hevc" && req.Caps.HEVC) || (vc == "av1" && req.Caps.AV1) || vc == "vp9"
	// 10-bit H.264 (Hi10P) is not broadly hardware-decoded by browsers
	if vc == "h264" && rec.BitDepth > 8 {
		videoNative = false
	}
	needHDRToneMap := rec.HDRType != "sdr" && !req.Caps.HDR
	containerNative := strings.Contains(strings.ToLower(rec.Container), "mp4") || strings.Contains(strings.ToLower(rec.Container), "mov") || strings.Contains(strings.ToLower(rec.Container), "webm")

	// Priority 2: L1 Direct Play original file (HTTP Range)
	if profile.ID == "orig" && containerNative && videoNative && audioNative && !needHDRToneMap && !burnGraphicSub {
		resp.Tier = "L1"
		resp.StreamType = "direct"
		resp.StreamURL = fmt.Sprintf("%s/api/playback/direct/%s", prefix, rec.ID)
		resp.NerdStats = NerdStatsDTO{
			Tier:      "L1",
			PathLabel: "L1 原件直出 (Direct Play)",
			Engine:    "零转码 HTTP Range",
			Bitrate:   fmt.Sprintf("%.1f Mbps", mi.BitrateMbps),
			Gateway:   req.Gateway,
		}
		return resp, nil
	}

	// Priority 3 (L2 Remux) vs Priority 4 (L3 RTX 3070 Hardware Transcode)
	tier := "L3"
	if profile.ID == "orig" && videoNative && !needHDRToneMap && !burnGraphicSub {
		tier = "L2"
	}

	sid := store.NewID("hls_", 6)
	sessDir := filepath.Join(m.cfg.HLSDir(), sid)
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		return nil, err
	}
	sess := &HLSSession{
		ID:            sid,
		Media:         rec,
		Dir:           sessDir,
		Tier:          tier,
		Profile:       profile,
		AudioStream:   audioStream,
		BurnSubStream: burnSubStream,
		StartSec:      req.StartSec,
		LastSeen:      time.Now(),
	}

	if err := m.startFFmpeg(sess, req.StartSec); err != nil {
		_ = os.RemoveAll(sessDir)
		return nil, err
	}

	m.mu.Lock()
	m.sessions[sid] = sess
	m.mu.Unlock()

	if tier == "L3" && !sess.CPUFallback {
		m.gpu.AcquireLive(sid, func() {
			m.CloseSession(sid)
		})
	}

	resp.SessionID = sid
	resp.Tier = tier
	resp.StreamType = "hls"
	resp.StreamURL = fmt.Sprintf("%s/api/playback/hls/%s/index.m3u8", prefix, sid)
	if tier == "L2" {
		resp.NerdStats = NerdStatsDTO{
			Tier:      "L2",
			PathLabel: "L2 无损重封装 (fMP4 HLS)",
			Engine:    "Video Copy + AAC",
			Bitrate:   fmt.Sprintf("%.1f Mbps", mi.BitrateMbps),
			Gateway:   req.Gateway,
		}
	} else {
		engine := "RTX 3070 NVENC fMP4"
		if sess.CPUFallback {
			engine = "CPU libx264 回退 fMP4"
		}
		br := fmt.Sprintf("%.1f Mbps", float64(profile.BitrateKbps)/1000.0)
		if profile.BitrateKbps == 0 {
			br = fmt.Sprintf("%.1f Mbps", mi.BitrateMbps)
		}
		label := "L3 RTX 3070 实时转码"
		if burnGraphicSub {
			label = "L3 图形字幕实时烧录"
		} else if needHDRToneMap {
			label = "L3 HDR→SDR 色调映射转码"
		}
		resp.NerdStats = NerdStatsDTO{
			Tier:        "L3",
			PathLabel:   label,
			Engine:      engine,
			Bitrate:     br,
			Gateway:     req.Gateway,
			CPUFallback: sess.CPUFallback,
		}
	}
	return resp, nil
}

func (m *HLSManager) SeekSession(sid string, targetSec float64) error {
	s := m.GetSession(sid)
	if s == nil {
		return store.ErrNotFound("播放会话已结束")
	}
	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	s.mu.Unlock()

	// Clear old segments cleanly before starting from target keyframe
	if entries, err := os.ReadDir(s.Dir); err == nil {
		for _, e := range entries {
			_ = os.Remove(filepath.Join(s.Dir, e.Name()))
		}
	}
	s.StartSec = targetSec
	return m.startFFmpeg(s, targetSec)
}

func (m *HLSManager) startFFmpeg(s *HLSSession, startSec float64) error {
	tryRun := func(useGPU bool) error {
		runCtx, cancel := context.WithCancel(context.Background())
		args := m.buildHLSArgs(s, startSec, useGPU)
		cmd := exec.CommandContext(runCtx, "ffmpeg", args...)
		cmd.Dir = s.Dir
		cmd.Env = append(os.Environ(),
			"CUDA_CACHE_PATH="+m.cfg.CUDADir(),
			"CUDA_CACHE_MAXSIZE=33554432",
		)
		if err := cmd.Start(); err != nil {
			cancel()
			return err
		}

		s.mu.Lock()
		s.cmd = cmd
		s.cancel = cancel
		s.CPUFallback = !useGPU && s.Tier == "L3"
		s.mu.Unlock()

		// Wait up to 8s for index.m3u8 and init.mp4 to appear, catching early GPU failures for automatic CPU fallback.
		doneCh := make(chan error, 1)
		go func() {
			doneCh <- cmd.Wait()
		}()

		playlist := filepath.Join(s.Dir, "index.m3u8")
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if info, err := os.Stat(playlist); err == nil && info.Size() > 20 {
				return nil
			}
			select {
			case err := <-doneCh:
				cancel()
				if err == nil {
					if info, serr := os.Stat(playlist); serr == nil && info.Size() > 20 {
						return nil
					}
				}
				return fmt.Errorf("ffmpeg exited early: %v", err)
			case <-time.After(150 * time.Millisecond):
			}
		}
		return nil
	}

	if s.Tier == "L2" {
		return tryRun(false)
	}
	if err := tryRun(true); err != nil {
		log.Printf("[kino/hls] NVENC start failed for %s (%v), falling back to CPU libx264", s.ID, err)
		return tryRun(false)
	}
	return nil
}

func (m *HLSManager) buildHLSArgs(s *HLSSession, startSec float64, useGPU bool) []string {
	args := []string{"-y", "-v", "error"}
	if startSec > 1 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startSec))
	}
	if s.Tier == "L3" && useGPU && s.Media.HDRType == "sdr" && s.BurnSubStream < 0 {
		args = append(args, "-hwaccel", "cuda")
	}
	args = append(args, "-i", s.Media.AbsPath)

	// Map video & selected audio
	audioMap := "0:a:0?"
	if s.AudioStream >= 0 {
		audioMap = fmt.Sprintf("0:%d", s.AudioStream)
	}

	if s.Tier == "L2" {
		args = append(args,
			"-map", "0:v:0",
			"-map", audioMap,
			"-c:v", "copy",
			"-c:a", "aac", "-ac", "2", "-b:a", "192k",
		)
		if strings.ToLower(s.Media.VideoCodec) == "hevc" {
			args = append(args, "-tag:v", "hvc1")
		}
	} else {
		// L3 Transcode
		var filters []string
		if s.Media.HDRType != "sdr" {
			filters = append(filters, "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p")
		}
		if s.Profile.MaxHeight > 0 {
			filters = append(filters, fmt.Sprintf("scale=-2:min(ih\\,%d)", s.Profile.MaxHeight))
		}
		if s.BurnSubStream >= 0 {
			// Overlay graphical PGS/VOBSUB onto video stream
			fc := "[0:v:0]"
			if len(filters) > 0 {
				fc += strings.Join(filters, ",") + "[base];[base]"
			}
			fc += fmt.Sprintf("[0:%d]overlay=eof_action=pass,format=yuv420p[vout]", s.BurnSubStream)
			args = append(args, "-filter_complex", fc, "-map", "[vout]", "-map", audioMap)
		} else {
			args = append(args, "-map", "0:v:0", "-map", audioMap)
			if len(filters) > 0 {
				args = append(args, "-vf", strings.Join(filters, ","))
			}
			args = append(args, "-pix_fmt", "yuv420p")
		}

		bitrate := s.Profile.BitrateKbps
		if bitrate <= 0 {
			bitrate = 8000
		}
		if useGPU {
			args = append(args,
				"-c:v", "h264_nvenc",
				"-preset", "p4",
				"-rc", "vbr",
				"-b:v", fmt.Sprintf("%dk", bitrate),
				"-maxrate", fmt.Sprintf("%dk", int(float64(bitrate)*1.3)),
				"-bufsize", fmt.Sprintf("%dk", bitrate*2),
			)
		} else {
			args = append(args,
				"-c:v", "libx264",
				"-preset", "veryfast",
				"-b:v", fmt.Sprintf("%dk", bitrate),
				"-maxrate", fmt.Sprintf("%dk", int(float64(bitrate)*1.3)),
				"-bufsize", fmt.Sprintf("%dk", bitrate*2),
			)
		}
		args = append(args, "-g", "96", "-keyint_min", "48", "-sc_threshold", "0", "-c:a", "aac", "-ac", "2", "-b:a", "192k")
	}

	args = append(args,
		"-f", "hls",
		"-hls_time", "4",
		"-hls_list_size", "0",
		"-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", "init.mp4",
		"-hls_flags", "independent_segments",
		"-hls_segment_filename", "seg_%05d.m4s",
		"index.m3u8",
	)
	return args
}

func pickAudioTrack(tracks []store.AudioTrackDTO, explicitID string, work *store.WorkDTO, epID string) *store.AudioTrackDTO {
	if len(tracks) == 0 {
		return nil
	}
	if explicitID != "" {
		for i := range tracks {
			if tracks[i].ID == explicitID {
				return &tracks[i]
			}
		}
	}
	prefLang := work.DefaultAudioPref
	if epID != "" {
		for _, s := range work.Seasons {
			for _, ep := range s.Episodes {
				if ep.ID == epID && s.DefaultAudioLang != "" {
					prefLang = s.DefaultAudioLang
				}
			}
		}
	}
	if prefLang != "" {
		for i := range tracks {
			if strings.EqualFold(tracks[i].Lang, prefLang) {
				return &tracks[i]
			}
		}
	}
	for i := range tracks {
		if tracks[i].Default {
			return &tracks[i]
		}
	}
	return &tracks[0]
}

func pickSubtitleTrack(subs []store.SubtitleDTO, explicitID string, work *store.WorkDTO, epID string) *store.SubtitleDTO {
	if len(subs) == 0 {
		return nil
	}
	if explicitID == "off" {
		return nil
	}
	if explicitID != "" {
		for i := range subs {
			if subs[i].ID == explicitID {
				return &subs[i]
			}
		}
	}
	prefLang := work.DefaultSubPref
	if epID != "" {
		for _, s := range work.Seasons {
			for _, ep := range s.Episodes {
				if ep.ID == epID && s.DefaultSubLang != "" {
					prefLang = s.DefaultSubLang
				}
			}
		}
	}
	// Prefer non-forced Chinese / inherited language text subtitle
	if prefLang != "" {
		for i := range subs {
			if !subs[i].Forced && strings.EqualFold(subs[i].Lang, prefLang) && subs[i].Format != "PGS" && subs[i].Format != "VOBSUB" {
				return &subs[i]
			}
		}
	}
	for i := range subs {
		if !subs[i].Forced && store.IsZhLang(subs[i].Lang, subs[i].Label) && subs[i].Format != "PGS" && subs[i].Format != "VOBSUB" {
			return &subs[i]
		}
	}
	for i := range subs {
		if subs[i].Default {
			return &subs[i]
		}
	}
	return &subs[0]
}
