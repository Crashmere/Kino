package media

import (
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
	"sync"
	"syscall"
	"time"

	"github.com/Crashmere/Kino/internal/config"
	"github.com/Crashmere/Kino/internal/store"
)

type QualityProfile struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	MaxHeight   int    `json:"maxHeight"`
	BitrateKbps int    `json:"bitrateKbps"`
}

var QualityProfiles = []QualityProfile{
	{ID: "orig", Label: "原画", MaxHeight: 0, BitrateKbps: 0},
	{ID: "1080p_12m", Label: "1080p 12M 高码", MaxHeight: 1080, BitrateKbps: 12000},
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
	HEVC   bool `json:"hevc"`
	HEVC10 bool `json:"hevc10"`
	HEV1   bool `json:"hev1"`
	AV1    bool `json:"av1"`
	HDR    bool `json:"hdr"`
}

type PlanRequest struct {
	WorkID         string     `json:"workId"`
	EpisodeID      string     `json:"episodeId,omitempty"`
	Quality        string     `json:"quality"`
	AudioTrackID   string     `json:"audioTrackId,omitempty"`
	SubtitleID     string     `json:"subtitleId,omitempty"`
	StartSec       float64    `json:"startSec"`
	ForceTranscode bool       `json:"forceTranscode,omitempty"`
	Gateway        string     `json:"-"`
	IsPublic       bool       `json:"-"`
	Caps           ClientCaps `json:"caps"`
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
	SessionID        string                `json:"sessionId"`
	MediaID          string                `json:"mediaId"`
	EpisodeID        string                `json:"episodeId,omitempty"`
	Tier             string                `json:"tier"`       // L1 | L1_EXPORT | L2 | L3
	StreamType       string                `json:"streamType"` // direct | hls
	StreamURL        string                `json:"streamUrl"`
	StartSec         float64               `json:"startSec"`
	DurationSec      float64               `json:"durationSec"`
	ReusableExportID string                `json:"reusableExportId,omitempty"`
	SelectedAudioID  string                `json:"selectedAudioId,omitempty"`
	SelectedSubID    string                `json:"selectedSubId,omitempty"`
	AudioTracks      []store.AudioTrackDTO `json:"audioTracks"`
	Subtitles        []store.SubtitleDTO   `json:"subtitles"`
	Chapters         []store.ChapterDTO    `json:"chapters"`
	SpriteVTTURL     string                `json:"spriteVttUrl,omitempty"`
	NerdStats        NerdStatsDTO          `json:"nerdStats"`
	Qualities        []QualityProfile      `json:"qualities"`
	ActiveQuality    string                `json:"activeQuality"`
	IsTranscoding    bool                  `json:"isTranscoding"`
	TranscodeReason  string                `json:"transcodeReason,omitempty"`
	AutoDownscaled   bool                  `json:"autoDownscaled,omitempty"`
}

type HLSSession struct {
	ID            string
	Media         *store.MediaRecord
	Dir           string
	Tier          string // L2 | L3
	Profile       QualityProfile
	AudioStream   int
	AudioCopyOK   bool
	BurnSubStream int // >=0 when burning PGS/VOBSUB
	StartSec      float64
	CPUFallback   bool
	OpenCLTonemap bool
	LastSeen      time.Time

	lifecycleMu   sync.Mutex
	mu            sync.Mutex
	cmd           *exec.Cmd
	cancel        context.CancelFunc
	waitDone      chan struct{}
	gen           uint64
	closed        bool
	lastClientSeg int
	throttled     bool
}

func (s *HLSSession) IsClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

type HLSManager struct {
	cfg      config.Config
	store    *store.Store
	gpu      *GPUManager
	mu       sync.Mutex
	sessions map[string]*HLSSession
	stopCh   chan struct{}
	stopOnce sync.Once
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
	m.stopOnce.Do(func() { close(m.stopCh) })
	m.mu.Lock()
	list := make([]*HLSSession, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	m.sessions = map[string]*HLSSession{}
	m.mu.Unlock()
	for _, s := range list {
		// Synchronous cleanup on shutdown so HLS directories never leak across deploys/restarts
		m.terminateSession(s, true)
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
				m.terminateSession(s, false)
			}
		}
	}
}

func (m *HLSManager) stopProcessLocked(s *HLSSession) {
	s.mu.Lock()
	cancel := s.cancel
	cmd := s.cmd
	waitDone := s.waitDone
	wasThrottled := s.throttled
	s.cancel = nil
	s.cmd = nil
	s.waitDone = nil
	s.throttled = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		if wasThrottled {
			_ = syscall.Kill(cmd.Process.Pid, syscall.SIGCONT)
		}
		_ = cmd.Process.Kill()
	}
	if waitDone != nil {
		select {
		case <-waitDone:
		case <-time.After(3 * time.Second):
		}
	}
}

func (m *HLSManager) terminateSession(s *HLSSession, syncRemove bool) {
	s.lifecycleMu.Lock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		s.lifecycleMu.Unlock()
		return
	}
	s.closed = true
	s.mu.Unlock()

	m.stopProcessLocked(s)
	m.gpu.ReleaseLive(s.ID)
	s.lifecycleMu.Unlock()

	if syncRemove {
		_ = os.RemoveAll(s.Dir)
		return
	}
	go func(dir string) {
		time.Sleep(3 * time.Second)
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
		m.terminateSession(s, false)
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

func (m *HLSManager) ActiveSessionIDs() map[string]struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]struct{}, len(m.sessions))
	for id := range m.sessions {
		out[id] = struct{}{}
	}
	return out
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

func parseSegmentIndex(filename string, gen uint64) (int, bool) {
	prefix := fmt.Sprintf("g%d_seg_", gen)
	if !strings.HasPrefix(filename, prefix) || !strings.HasSuffix(filename, ".m4s") {
		return 0, false
	}
	numStr := strings.TrimSuffix(strings.TrimPrefix(filename, prefix), ".m4s")
	idx, err := strconv.Atoi(numStr)
	if err != nil {
		return 0, false
	}
	return idx, true
}

func latestWrittenSegment(dir string, gen uint64) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return -1
	}
	maxIdx := -1
	for _, e := range entries {
		if idx, ok := parseSegmentIndex(e.Name(), gen); ok && idx > maxIdx {
			maxIdx = idx
		}
	}
	return maxIdx
}

// NotifySegmentServed tracks client playback frontier and wakes a SIGSTOP-throttled FFmpeg process.
func (m *HLSManager) NotifySegmentServed(sid, filename string) {
	s := m.GetSession(sid)
	if s == nil {
		return
	}
	s.mu.Lock()
	gen := s.gen
	idx, ok := parseSegmentIndex(filename, gen)
	if ok && idx > s.lastClientSeg {
		s.lastClientSeg = idx
	}
	shouldResume := false
	pid := 0
	if s.throttled && s.cmd != nil && s.cmd.Process != nil {
		maxSeg := latestWrittenSegment(s.Dir, gen)
		if maxSeg-s.lastClientSeg <= 30 {
			s.throttled = false
			shouldResume = true
			pid = s.cmd.Process.Pid
		}
	}
	s.mu.Unlock()
	if shouldResume && pid > 0 {
		_ = syscall.Kill(pid, syscall.SIGCONT)
	}
}

func (m *HLSManager) throttleLoop(s *HLSSession, gen uint64, pid int, waitDone <-chan struct{}) {
	ticker := time.NewTicker(800 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-waitDone:
			return
		case <-m.stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			if s.closed || s.gen != gen || s.cmd == nil || s.cmd.Process == nil || s.cmd.Process.Pid != pid {
				s.mu.Unlock()
				return
			}
			clientSeg := s.lastClientSeg
			throttled := s.throttled
			dir := s.Dir
			s.mu.Unlock()

			maxSeg := latestWrittenSegment(dir, gen)
			if maxSeg < 0 {
				continue
			}
			lead := maxSeg - clientSeg
			if !throttled && lead >= 45 {
				// Pause FFmpeg ~90s ahead of client to avoid burning GPU/NVMe writing gigabytes of unwatched segments
				if err := syscall.Kill(pid, syscall.SIGSTOP); err == nil {
					s.mu.Lock()
					if s.gen == gen && !s.closed {
						s.throttled = true
					}
					s.mu.Unlock()
				}
			} else if throttled && lead <= 30 {
				if err := syscall.Kill(pid, syscall.SIGCONT); err == nil {
					s.mu.Lock()
					if s.gen == gen {
						s.throttled = false
					}
					s.mu.Unlock()
				}
			}
		}
	}
}

func mediaFPS(rec *store.MediaRecord) float64 {
	if rec != nil && rec.FPSDen > 0 && rec.FPSNum > 0 {
		fps := float64(rec.FPSNum) / float64(rec.FPSDen)
		if fps > 1 && fps <= 240 {
			return fps
		}
	}
	return 23.976
}

func isStereoOrMonoChannels(ch string) bool {
	c := strings.ToLower(strings.TrimSpace(ch))
	return c == "" || c == "stereo" || c == "mono" || c == "1ch" || c == "2ch" || c == "2.0" || c == "1.0"
}

// probeNearestKeyframe resolves the exact preceding keyframe PTS for frame-accurate L2 remux seeks.
func probeNearestKeyframe(ctx context.Context, mediaPath string, targetSec float64) (float64, bool) {
	if targetSec <= 1.0 {
		return 0, true
	}
	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	from := targetSec - 10.0
	if from < 0 {
		from = 0
	}
	interval := fmt.Sprintf("%.3f%%+12", from)
	cmd := exec.CommandContext(pCtx, "ffprobe",
		"-v", "error",
		"-read_intervals", interval,
		"-select_streams", "v:0",
		"-skip_frame", "nokey",
		"-show_entries", "frame=pts_time",
		"-of", "csv=p=0",
		mediaPath,
	)
	out, err := cmd.Output()
	if err != nil {
		return targetSec, false
	}
	best := -1.0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(line), ","))
		if line == "" || line == "N/A" {
			continue
		}
		if v, err := strconv.ParseFloat(line, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if v <= targetSec+0.05 && v > best {
				best = v
			}
		}
	}
	if best >= 0 {
		return best, true
	}
	return targetSec, false
}

func (m *HLSManager) PlanAndStart(ctx context.Context, req PlanRequest) (*PlanResponse, error) {
	work, err := m.store.GetWorkDetail(ctx, req.WorkID)
	if err != nil {
		return nil, err
	}
	epID := strings.TrimSpace(req.EpisodeID)
	if work.Kind == "series" && epID == "" {
		resolved, err := m.store.ResolveDefaultEpisode(ctx, req.WorkID)
		if err != nil {
			return nil, err
		}
		epID = resolved
	}

	rec, err := m.store.GetActiveMediaForTarget(ctx, req.WorkID, epID)
	if err != nil {
		return nil, err
	}
	var mi *store.MediaInfoDTO
	if epID != "" {
		for _, sea := range work.Seasons {
			for _, ep := range sea.Episodes {
				if ep.ID == epID {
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

	isHDRSource := rec.HDRType != "" && rec.HDRType != "sdr"
	needHDRToneMap := isHDRSource && (!req.Caps.HDR || rec.HDRType == "dv")
	is4KSource := rec.Width >= 3000 || rec.Height >= 1600
	fps := mediaFPS(rec)

	explicitQuality := strings.TrimSpace(req.Quality)
	qID := explicitQuality
	autoDownscaled := false
	if qID == "" {
		if req.IsPublic {
			qID = m.store.GetStringSetting(ctx, "public_max_quality", "1080p_8m")
		} else if needHDRToneMap && is4KSource && fps > 31.0 {
			qID = "1080p_12m"
			autoDownscaled = true
		} else {
			qID = "orig"
		}
	}
	profile := LookupQuality(qID)

	selectedAudio := pickAudioTrack(mi.AudioTracks, req.AudioTrackID, work, epID)
	selectedAudioID := ""
	audioStream := -1
	audioNative := true
	audioCopyOK := false
	audioIsPrimary := true
	if selectedAudio != nil {
		selectedAudioID = selectedAudio.ID
		audioStream = selectedAudio.Stream
		ac := strings.ToLower(selectedAudio.Codec)
		stereoOK := isStereoOrMonoChannels(selectedAudio.Channels)
		audioNative = (ac == "aac" && (stereoOK || rec.Normalized)) || ac == "mp3"
		audioCopyOK = ac == "aac" && stereoOK
		// Chrome/Firefox HTML5 <video> always plays track 0 in L1 Direct Play; only track 0 is safe for L1
		if len(mi.AudioTracks) > 1 && selectedAudio.ID != mi.AudioTracks[0].ID {
			audioIsPrimary = false
		}
	}

	selectedSub := pickSubtitleTrack(mi.Subtitles, req.SubtitleID, work, epID)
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
		EpisodeID:       epID,
		StartSec:        req.StartSec,
		DurationSec:     float64(rec.DurationMs) / 1000.0,
		SelectedAudioID: selectedAudioID,
		SelectedSubID:   selectedSubID,
		AudioTracks:     mi.AudioTracks,
		Subtitles:       mi.Subtitles,
		Chapters:        mi.Chapters,
		Qualities:       QualityProfiles,
		ActiveQuality:   profile.ID,
		AutoDownscaled:  autoDownscaled,
	}
	if rec.HasSprite && rec.SpriteVTT != "" {
		resp.SpriteVTTURL = fmt.Sprintf("%s/api/media/%s/sprites/%s", prefix, rec.ID, rec.SpriteVTT)
	}

	// Priority 1: L1 reuse of non-expired, non-burned offline export MP4 matching requested audio track
	if !burnGraphicSub && profile.ID != "orig" {
		if expID, _, expProfile, ok := m.store.FindReusableExport(ctx, rec.ID, selectedAudioID, audioIsPrimary, profile.MaxHeight, profile.BitrateKbps); ok {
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
	hevcOK := req.Caps.HEVC && (rec.BitDepth <= 8 || req.Caps.HEVC10)
	videoNative := (vc == "h264" && rec.BitDepth <= 8) || (vc == "hevc" && hevcOK) || (vc == "av1" && req.Caps.AV1)
	if fps > 60.5 {
		videoNative = false
	}
	containerNative := store.IsBrowserNativeContainer(rec.Container, rec.OrigFilename)
	if vc == "hevc" && !req.Caps.HEV1 {
		containerNative = false
	}

	// Priority 2: L1 Direct Play original file (default path for all normalized Canonical MP4 files on LAN!)
	if !req.ForceTranscode && profile.ID == "orig" && containerNative && videoNative && audioNative && audioIsPrimary && !needHDRToneMap && !burnGraphicSub {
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
	if !req.ForceTranscode && profile.ID == "orig" && videoNative && !needHDRToneMap && !burnGraphicSub {
		tier = "L2"
	}

	actualStart := req.StartSec
	if tier == "L2" && actualStart > 1.0 {
		if kf, ok := probeNearestKeyframe(ctx, rec.AbsPath, actualStart); ok {
			actualStart = kf
		}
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
		AudioCopyOK:   audioCopyOK,
		BurnSubStream: burnSubStream,
		StartSec:      actualStart,
		LastSeen:      time.Now(),
	}

	m.mu.Lock()
	m.sessions[sid] = sess
	m.mu.Unlock()

	if tier == "L3" {
		m.gpu.AcquireLive(sid, func() {
			m.CloseSession(sid)
		})
	}

	sess.lifecycleMu.Lock()
	playlistName, err := m.startFFmpegLocked(sess, actualStart)
	sess.lifecycleMu.Unlock()
	if err != nil {
		m.gpu.ReleaseLive(sid)
		m.mu.Lock()
		delete(m.sessions, sid)
		m.mu.Unlock()
		_ = os.RemoveAll(sessDir)
		return nil, err
	}
	if tier == "L3" && sess.CPUFallback {
		m.gpu.ReleaseLive(sid)
	}

	resp.SessionID = sid
	resp.Tier = tier
	resp.StreamType = "hls"
	resp.StartSec = actualStart
	resp.StreamURL = fmt.Sprintf("%s/api/playback/hls/%s/%s", prefix, sid, playlistName)
	if tier == "L2" {
		eng := "Video Copy + AAC"
		if audioCopyOK {
			eng = "Video+Audio 零转码 Copy"
		}
		resp.NerdStats = NerdStatsDTO{
			Tier:      "L2",
			PathLabel: "L2 无损重封装 (fMP4 HLS)",
			Engine:    eng,
			Bitrate:   fmt.Sprintf("%.1f Mbps", mi.BitrateMbps),
			Gateway:   req.Gateway,
		}
	} else {
		resp.IsTranscoding = true
		engine := "RTX 3070 NVENC 零拷贝 fMP4"
		if sess.OpenCLTonemap {
			engine = "RTX 3070 OpenCL+NVENC"
		} else if sess.CPUFallback {
			engine = "CPU libx264 回退 fMP4"
		}
		targetKbps := targetTranscodeBitrate(rec, profile)
		br := fmt.Sprintf("%.1f Mbps", float64(targetKbps)/1000.0)
		label := "L3 RTX 3070 实时转码"
		reason := "码率/分辨率转码"
		if burnGraphicSub {
			label = "L3 图形字幕实时烧录"
			reason = "PGS/VOBSUB 图形字幕烧录"
		} else if isHDRSource {
			if rec.HDRType == "dv" {
				label = "L3 杜比视界→SDR GPU 色调映射"
				reason = "杜比视界→SDR 色调映射"
			} else {
				label = "L3 HDR→SDR GPU 色调映射"
				reason = "HDR→SDR 色调映射"
			}
			if autoDownscaled {
				reason += "（4K 高帧率自动 1080p 高码保流畅）"
			}
		} else if !videoNative || req.ForceTranscode {
			reason = "视频编码兼容转码"
		}
		resp.TranscodeReason = reason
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

func targetTranscodeBitrate(rec *store.MediaRecord, profile QualityProfile) int {
	if profile.BitrateKbps > 0 {
		return profile.BitrateKbps
	}
	if rec != nil && (rec.Width >= 3000 || rec.Height >= 1600) {
		return 14000
	}
	return 8000
}

func (m *HLSManager) SeekSession(sid string, targetSec float64) (streamURL string, actualStartSec float64, err error) {
	s := m.GetSession(sid)
	if s == nil {
		return "", 0, store.ErrNotFound("播放会话已结束")
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()

	if s.IsClosed() {
		return "", 0, store.ErrNotFound("播放会话已结束")
	}
	m.stopProcessLocked(s)
	if s.IsClosed() {
		return "", 0, store.ErrNotFound("播放会话已结束")
	}

	actualStart := targetSec
	if actualStart < 0 {
		actualStart = 0
	}
	if s.Tier == "L2" && actualStart > 1.0 {
		if kf, ok := probeNearestKeyframe(context.Background(), s.Media.AbsPath, actualStart); ok {
			actualStart = kf
		}
	}

	s.StartSec = actualStart
	if s.Tier == "L3" {
		m.gpu.AcquireLive(s.ID, func() {
			m.CloseSession(s.ID)
		})
	}
	playlistName, err := m.startFFmpegLocked(s, actualStart)
	if err != nil || (s.Tier == "L3" && s.CPUFallback) {
		m.gpu.ReleaseLive(s.ID)
	}
	if err != nil {
		return "", 0, err
	}

	keepPrefix := strings.TrimSuffix(playlistName, "index.m3u8")
	go func(dir, keep string) {
		time.Sleep(4 * time.Second)
		entries, rErr := os.ReadDir(dir)
		if rErr != nil {
			return
		}
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), keep) {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}(s.Dir, keepPrefix)

	prefix := strings.TrimSuffix(m.cfg.Prefix, "/")
	return fmt.Sprintf("%s/api/playback/hls/%s/%s", prefix, s.ID, playlistName), actualStart, nil
}

func (m *HLSManager) startFFmpegLocked(s *HLSSession, startSec float64) (string, error) {
	tryRun := func(useGPU bool, useOpenCL bool, hdrFallback bool, usePureCUDA bool) (string, error) {
		if s.IsClosed() {
			return "", store.ErrNotFound("播放会话已结束")
		}
		s.mu.Lock()
		s.gen++
		myGen := s.gen
		s.lastClientSeg = 0
		s.throttled = false
		s.mu.Unlock()

		playlistName := fmt.Sprintf("g%d_index.m3u8", myGen)
		runCtx, cancel := context.WithCancel(context.Background())
		args := m.buildHLSArgs(s, startSec, myGen, useGPU, useOpenCL, hdrFallback, usePureCUDA)
		cmd := exec.CommandContext(runCtx, "ffmpeg", args...)
		cmd.Dir = s.Dir
		cmd.Env = append(os.Environ(),
			"CUDA_CACHE_PATH="+m.cfg.CUDADir(),
			"CUDA_CACHE_MAXSIZE=33554432",
		)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Start(); err != nil {
			cancel()
			return "", err
		}

		waitDone := make(chan struct{})
		doneCh := make(chan error, 1)
		s.mu.Lock()
		s.cmd = cmd
		s.cancel = cancel
		s.waitDone = waitDone
		s.CPUFallback = !useGPU && s.Tier == "L3"
		s.OpenCLTonemap = useGPU && useOpenCL && s.Tier == "L3"
		s.mu.Unlock()

		go m.throttleLoop(s, myGen, cmd.Process.Pid, waitDone)

		go func() {
			err := cmd.Wait()
			doneCh <- err
			close(waitDone)
			s.mu.Lock()
			isCurrent := s.gen == myGen
			s.throttled = false
			s.mu.Unlock()
			if isCurrent && useGPU && s.Tier == "L3" {
				m.gpu.ReleaseLive(s.ID)
			}
		}()

		playlist := filepath.Join(s.Dir, playlistName)
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if s.IsClosed() {
				m.stopProcessLocked(s)
				return "", store.ErrNotFound("播放会话已结束")
			}
			if info, err := os.Stat(playlist); err == nil && info.Size() > 20 {
				return playlistName, nil
			}
			select {
			case err := <-doneCh:
				cancel()
				if err == nil {
					if info, serr := os.Stat(playlist); serr == nil && info.Size() > 20 {
						return playlistName, nil
					}
				}
				msg := strings.TrimSpace(stderr.String())
				if len(msg) > 300 {
					msg = msg[len(msg)-300:]
				}
				return "", fmt.Errorf("ffmpeg exited early: %s (%v)", msg, err)
			case <-time.After(80 * time.Millisecond):
			}
		}
		if info, err := os.Stat(playlist); err == nil && info.Size() > 20 {
			return playlistName, nil
		}
		m.stopProcessLocked(s)
		return "", fmt.Errorf("ffmpeg timed out waiting for %s: %s", playlistName, strings.TrimSpace(stderr.String()))
	}

	if s.Tier == "L2" {
		return tryRun(false, false, false, false)
	}

	isHDR := s.Media.HDRType != "" && s.Media.HDRType != "sdr"
	canCUDADecode := !(strings.ToLower(s.Media.VideoCodec) == "h264" && s.Media.BitDepth > 8)
	var pl string
	var err error

	if isHDR {
		pl, err = tryRun(true, true, false, false)
		if err == nil {
			return pl, nil
		}
		log.Printf("[kino/hls] GPU OpenCL tonemap failed for %s (%v), trying NVENC+zscale", s.ID, err)
		pl, err = tryRun(true, false, false, false)
		if err != nil {
			pl, err = tryRun(true, false, true, false)
		}
	} else if canCUDADecode && s.BurnSubStream < 0 {
		pl, err = tryRun(true, false, false, true)
		if err == nil {
			return pl, nil
		}
		log.Printf("[kino/hls] pure CUDA SDR transcode failed for %s (%v), trying CPU-filter+NVENC", s.ID, err)
		pl, err = tryRun(true, false, false, false)
	} else {
		pl, err = tryRun(true, false, false, false)
	}

	if err != nil {
		log.Printf("[kino/hls] NVENC start failed for %s (%v), falling back to CPU libx264", s.ID, err)
		pl2, err2 := tryRun(false, false, false, false)
		if err2 != nil && isHDR {
			pl2, err2 = tryRun(false, false, true, false)
		}
		return pl2, err2
	}
	return pl, nil
}

func (m *HLSManager) buildHLSArgs(s *HLSSession, startSec float64, gen uint64, useGPU bool, useOpenCL bool, hdrFallback bool, usePureCUDA bool) []string {
	args := []string{"-nostdin", "-y", "-v", "error", "-threads", "4", "-filter_threads", "2"}
	isHDR := s.Media.HDRType != "" && s.Media.HDRType != "sdr"
	fps := mediaFPS(s.Media)
	capFPS := fps > 60.5
	useHybridSeek := s.Tier == "L3" && s.BurnSubStream < 0 && startSec > 2.5 && fps <= 31.0

	if useOpenCL && useGPU && s.Tier == "L3" && isHDR {
		args = append(args, "-init_hw_device", "opencl=ocl", "-filter_hw_device", "ocl")
	}

	if useHybridSeek {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startSec-2.0))
	} else if startSec > 0.5 {
		args = append(args, "-ss", fmt.Sprintf("%.3f", startSec))
	}

	canCUDADecode := !(strings.ToLower(s.Media.VideoCodec) == "h264" && s.Media.BitDepth > 8)
	if s.Tier == "L3" && useGPU && canCUDADecode {
		if usePureCUDA || (useOpenCL && isHDR && s.Profile.MaxHeight > 0 && s.BurnSubStream < 0) {
			args = append(args, "-hwaccel", "cuda", "-hwaccel_output_format", "cuda")
		} else {
			args = append(args, "-hwaccel", "cuda")
		}
	}
	args = append(args, "-i", s.Media.AbsPath)
	if useHybridSeek {
		args = append(args, "-ss", "2.000")
	}

	audioMap := "0:a:0?"
	if s.AudioStream >= 0 {
		audioMap = fmt.Sprintf("0:%d", s.AudioStream)
	}

	if s.Tier == "L2" {
		args = append(args, "-map", "0:v:0", "-map", audioMap, "-c:v", "copy")
		if s.AudioCopyOK {
			args = append(args, "-c:a", "copy")
		} else {
			args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k")
		}
		if strings.ToLower(s.Media.VideoCodec) == "hevc" {
			args = append(args, "-tag:v", "hvc1")
		}
	} else {
		if usePureCUDA && useGPU && !isHDR && s.BurnSubStream < 0 {
			var chain []string
			if capFPS {
				chain = append(chain, "fps=60")
			}
			if s.Profile.MaxHeight > 0 {
				chain = append(chain, fmt.Sprintf("scale_cuda=-2:min(ih\\,%d):format=nv12:reset_sar=1", s.Profile.MaxHeight))
			} else {
				chain = append(chain, "scale_cuda=w=trunc(iw/2)*2:h=trunc(ih/2)*2:format=nv12:reset_sar=1")
			}
			args = append(args, "-map", "0:v:0", "-map", audioMap, "-vf", strings.Join(chain, ","))
		} else if useOpenCL && useGPU && isHDR {
			var baseChain string
			fpsPre := ""
			if capFPS {
				fpsPre = "fps=60,"
			}
			if s.Profile.MaxHeight > 0 && s.BurnSubStream < 0 {
				baseChain = fmt.Sprintf("%sscale_cuda=-2:min(ih\\,%d):format=p010le,hwdownload,format=p010le,hwupload,tonemap_opencl=tonemap=hable:param=1.0:desat=0:t=bt709:m=bt709:p=bt709:format=nv12,hwdownload,format=nv12", fpsPre, s.Profile.MaxHeight)
			} else {
				baseChain = fmt.Sprintf("%sformat=p010le,hwupload,tonemap_opencl=tonemap=hable:param=1.0:desat=0:t=bt709:m=bt709:p=bt709:format=nv12,hwdownload,format=nv12", fpsPre)
				if s.Profile.MaxHeight > 0 {
					baseChain += fmt.Sprintf(",scale=-2:min(ih\\,%d)", s.Profile.MaxHeight)
				}
			}
			if s.BurnSubStream >= 0 {
				fc := fmt.Sprintf("[0:v:0]%s[base];[0:%d][base]scale2ref[sub][base2];[base2][sub]overlay=eof_action=pass:format=auto,format=nv12[vout]", baseChain, s.BurnSubStream)
				args = append(args, "-filter_complex", fc, "-map", "[vout]", "-map", audioMap)
			} else {
				args = append(args, "-map", "0:v:0", "-map", audioMap, "-vf", baseChain)
			}
		} else {
			var filters []string
			if capFPS {
				filters = append(filters, "fps=60")
			}
			if s.Profile.MaxHeight > 0 {
				filters = append(filters, fmt.Sprintf("scale=-2:min(ih\\,%d)", s.Profile.MaxHeight))
			}
			if isHDR {
				filters = append(filters, HDRToneMapFilter(s.Media.HDRType, hdrFallback))
			}
			outFmt := "yuv420p"
			if useGPU {
				outFmt = "nv12"
			}
			if s.BurnSubStream >= 0 {
				baseChain := "[0:v:0]"
				if len(filters) > 0 {
					baseChain += strings.Join(filters, ",") + "[base];"
				} else {
					baseChain += "copy[base];"
				}
				fc := fmt.Sprintf("%s[0:%d][base]scale2ref[sub][base2];[base2][sub]overlay=eof_action=pass:format=auto,format=%s[vout]", baseChain, s.BurnSubStream, outFmt)
				args = append(args, "-filter_complex", fc, "-map", "[vout]", "-map", audioMap)
			} else {
				args = append(args, "-map", "0:v:0", "-map", audioMap)
				if len(filters) > 0 {
					args = append(args, "-vf", strings.Join(filters, ","))
				}
				args = append(args, "-pix_fmt", outFmt)
			}
		}

		bitrate := targetTranscodeBitrate(s.Media, s.Profile)
		if useGPU {
			args = append(args,
				"-c:v", "h264_nvenc",
				"-profile:v", "high",
				"-preset", "p2",
				"-rc", "vbr",
				"-no-scenecut", "1",
				"-b:v", fmt.Sprintf("%dk", bitrate),
				"-maxrate", fmt.Sprintf("%dk", int(float64(bitrate)*1.3)),
				"-bufsize", fmt.Sprintf("%dk", bitrate*2),
			)
		} else {
			args = append(args,
				"-c:v", "libx264",
				"-profile:v", "high",
				"-preset", "veryfast",
				"-sc_threshold", "0",
				"-b:v", fmt.Sprintf("%dk", bitrate),
				"-maxrate", fmt.Sprintf("%dk", int(float64(bitrate)*1.3)),
				"-bufsize", fmt.Sprintf("%dk", bitrate*2),
			)
		}
		effFPS := fps
		if capFPS {
			effFPS = 60.0
		}
		gop := int(math.Round(effFPS * 2.0))
		if gop < 48 {
			gop = 48
		}
		if gop > 120 {
			gop = 120
		}
		keyMin := gop / 2
		args = append(args, "-g", strconv.Itoa(gop), "-keyint_min", strconv.Itoa(keyMin))
		if s.AudioCopyOK {
			args = append(args, "-c:a", "copy")
		} else {
			args = append(args, "-c:a", "aac", "-ac", "2", "-b:a", "192k")
		}
	}

	args = append(args,
		"-f", "hls",
		"-hls_time", "2",
		"-hls_list_size", "0",
		"-hls_playlist_type", "event",
		"-hls_segment_type", "fmp4",
		"-hls_fmp4_init_filename", fmt.Sprintf("g%d_init.mp4", gen),
		"-hls_flags", "independent_segments+temp_file",
		"-hls_segment_filename", fmt.Sprintf("g%d_seg_%%05d.m4s", gen),
		fmt.Sprintf("g%d_index.m3u8", gen),
	)
	return args
}

func canonicalLang(raw string) string {
	l := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.IndexAny(l, "-_"); idx > 0 {
		l = l[:idx]
	}
	switch l {
	case "zh", "chi", "zho", "chs", "cht", "cmn", "yue", "sc", "tc":
		return "zh"
	case "ja", "jpn", "jp":
		return "ja"
	case "en", "eng":
		return "en"
	case "ko", "kor":
		return "ko"
	case "fr", "fre", "fra":
		return "fr"
	case "de", "ger", "deu":
		return "de"
	case "es", "spa":
		return "es"
	case "ru", "rus":
		return "ru"
	case "it", "ita":
		return "it"
	default:
		return l
	}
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
		want := canonicalLang(prefLang)
		for i := range tracks {
			if canonicalLang(tracks[i].Lang) == want {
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

func isGraphicSubFormat(fmtName string) bool {
	return fmtName == "PGS" || fmtName == "VOBSUB"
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
	if prefLang != "" {
		want := canonicalLang(prefLang)
		for i := range subs {
			if !subs[i].Forced && !isGraphicSubFormat(subs[i].Format) && canonicalLang(subs[i].Lang) == want {
				return &subs[i]
			}
		}
	}
	for i := range subs {
		if !subs[i].Forced && !isGraphicSubFormat(subs[i].Format) && store.IsZhLang(subs[i].Lang, subs[i].Label) {
			return &subs[i]
		}
	}
	for i := range subs {
		if subs[i].Default && !isGraphicSubFormat(subs[i].Format) {
			return &subs[i]
		}
	}
	for i := range subs {
		if !isGraphicSubFormat(subs[i].Format) {
			return &subs[i]
		}
	}
	if prefLang != "" {
		want := canonicalLang(prefLang)
		for i := range subs {
			if !subs[i].Forced && canonicalLang(subs[i].Lang) == want {
				return &subs[i]
			}
		}
	}
	for i := range subs {
		if !subs[i].Forced && store.IsZhLang(subs[i].Lang, subs[i].Label) {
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
