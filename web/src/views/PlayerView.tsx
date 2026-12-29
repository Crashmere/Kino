import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Hls from 'hls.js';
import JASSUB from 'jassub';
import {
  Activity,
  ArrowLeft,
  Bookmark,
  ChevronDown,
  ListVideo,
  Loader2,
  Lock,
  Maximize2,
  Minimize2,
  PanelRight,
  Pause,
  Play,
  RotateCcw,
  Settings2,
  SkipForward,
  Subtitles,
  Unlock,
  Volume1,
  Volume2,
  VolumeX,
  X,
} from 'lucide-react';
import { API_PREFIX, kinoApi } from '../api/client';
import { AnchoredPopover } from '../components/AnchoredPopover';
import { DialogueStitchDialog } from '../components/DialogueStitchDialog';
import { WorkbenchDialog } from '../components/WorkbenchDialog';
import { pushEscapeHandler } from '../core/keyboard';
import { PlaybackLease } from '../core/lease';
import { BlurSwap, useIsMobile } from '../core/motion';
import { useKino } from '../core/store';
import { PlayerCompanionDrawer, type CompanionTab } from '../player/PlayerCompanionDrawer';
import {
  FITS,
  QuickTracksPanel,
  SPEEDS,
  TheaterDrillMenu,
  type DrillPage,
  type NightControlProps,
  type SleepMode,
} from '../player/PlayerDockMenus';
import { PlayerTimeline } from '../player/PlayerTimeline';
import { fmtTime, isGraphicSubtitle, loadPlayerPrefs, savePlayerPrefs } from '../player/format';
import { loadSpriteCues, type SpriteCue } from '../player/sprites';
import type { Episode, FrameStripItem, PlaybackPlan, SubtitleLine, SubtitleTrack, Work } from '../types';

function detectBrowserCaps() {
  if (typeof document === 'undefined') {
    return { hevc: false, hevc10: false, hev1: false, av1: false, hdr: false };
  }
  const v = document.createElement('video');
  const hevc = v.canPlayType('video/mp4; codecs="hvc1.1.6.L120.90"') !== '';
  const hevc10 = v.canPlayType('video/mp4; codecs="hvc1.2.4.L120.90"') !== '';
  const hev1 = v.canPlayType('video/mp4; codecs="hev1.1.6.L120.90"') !== '';
  const av1 = v.canPlayType('video/mp4; codecs="av01.0.08M.08"') !== '';
  const hdr = typeof window !== 'undefined' && Boolean(window.matchMedia?.('(dynamic-range: high)')?.matches);
  return { hevc, hevc10, hev1, av1, hdr };
}

const SHORTCUTS_LIST: { keys: string; desc: string }[] = [
  { keys: 'Space / K', desc: '播放 / 暂停' },
  { keys: '← / →', desc: '快退 / 快进 10 秒（长按 → 临时 2x）' },
  { keys: 'J / L', desc: '快退 / 快进 10 秒' },
  { keys: '↑ / ↓', desc: '音量 +5% / -5%' },
  { keys: 'M', desc: '静音切换' },
  { keys: 'F / 双击画布', desc: '切换全屏' },
  { keys: ', / .', desc: '暂停并逐帧步进（上一帧 / 下一帧）' },
  { keys: 'N', desc: '定格原画高光 · 5 帧胶片微调' },
  { keys: 'C', desc: '快速开关字幕' },
  { keys: 'S', desc: '展开 / 收起影院浮层边栏' },
  { keys: 'I', desc: '显示 / 隐藏 Nerd Stats 播放管线' },
  { keys: 'Esc', desc: '逐层关闭气泡、边栏或退出全屏' },
];

export function PlayerView({
  workId,
  episodeId,
  startSec,
}: {
  workId?: string;
  episodeId?: string;
  startSec?: number;
}) {
  const { works, highlights, commandOpen, goBack, navigate, refreshWork, refreshAll, notify } = useKino();
  const isMobileViewport = useIsMobile(960);

  const [workDetail, setWorkDetail] = useState<Work | null>(() => works.find((w) => w.id === workId) ?? null);
  const work = workDetail ?? works.find((w) => w.id === workId);

  const [plan, setPlan] = useState<PlaybackPlan | null>(null);
  const [planError, setPlanError] = useState<string | null>(null);
  const [planLoading, setPlanLoading] = useState(true);
  const [planNonce, setPlanNonce] = useState(0);
  const [forceTranscode, setForceTranscode] = useState(false);
  const [sessionStopped, setSessionStopped] = useState(false);
  const sessionStoppedRef = useRef(false);
  const pausedAtRef = useRef<number | null>(null);

  const containerRef = useRef<HTMLDivElement>(null);
  const videoRef = useRef<HTMLVideoElement>(null);
  const hlsRef = useRef<Hls | null>(null);
  const jassubRef = useRef<JASSUB | null>(null);
  const [jassubReady, setJassubReady] = useState(false);
  const sessionIdRef = useRef<string>('');
  const hlsBaseOffsetRef = useRef<number>(0);
  const [hlsBaseOffset, setHlsBaseOffset] = useState<number>(0);

  const updateHlsBaseOffset = useCallback((val: number) => {
    hlsBaseOffsetRef.current = val;
    setHlsBaseOffset(val);
  }, []);

  // Web Audio chain refs (DynamicsCompressorNode + GainNode)
  const audioCtxRef = useRef<AudioContext | null>(null);
  const audioSourceRef = useRef<MediaElementAudioSourceNode | null>(null);
  const compNodeRef = useRef<DynamicsCompressorNode | null>(null);
  const gainNodeRef = useRef<GainNode | null>(null);

  // Playback state
  const initialPrefs = useMemo(() => loadPlayerPrefs(), []);
  const [playing, setPlaying] = useState(false);
  const [buffering, setBuffering] = useState(false);
  const [curSec, setCurSec] = useState<number>(startSec ?? 0);
  const [durationSec, setDurationSec] = useState<number>(0);
  const [bufferedSec, setBufferedSec] = useState<number>(0);
  const [bufferedEndSec, setBufferedEndSec] = useState<number>(0);
  const [prevSec, setPrevSec] = useState<number | null>(null);
  const [volume, setVolume] = useState<number>(initialPrefs.volume);
  const [muted, setMuted] = useState<boolean>(initialPrefs.muted);

  const [speedIdx, setSpeedIdx] = useState(2); // 1.0x
  const [reqQuality, setReqQuality] = useState<string>('');
  const [reqAudioId, setReqAudioId] = useState<string>('');
  const [reqSubForPlan, setReqSubForPlan] = useState<string | undefined>(undefined);
  const [fitIdx, setFitIdx] = useState(0);
  const [subId, setSubId] = useState<string>('');
  const lastNonOffSubIdRef = useRef<string>('');
  const [secondarySubId, setSecondarySubId] = useState<string>('');
  const secondarySubDirtyRef = useRef(false);
  const [subOffset, setSubOffset] = useState<number>(0);
  const subOffsetRef = useRef<number>(0);
  subOffsetRef.current = subOffset;
  const [subScale, setSubScale] = useState<number>(initialPrefs.subScale);
  const [followCues, setFollowCues] = useState<boolean>(initialPrefs.followCues);

  const activeQuality = reqQuality || plan?.activeQuality || '';
  const activeAudioId = reqAudioId || plan?.selectedAudioId || '';

  // Parsed subtitle cues & sprites
  const [cues, setCues] = useState<SubtitleLine[]>([]);
  const [secondaryCues, setSecondaryCues] = useState<SubtitleLine[]>([]);
  const [secondaryOffset, setSecondaryOffset] = useState<number>(0);
  const [spriteCues, setSpriteCues] = useState<SpriteCue[]>([]);

  // Night / Bedtime Linked Mode
  const [nightPreset, setNightPreset] = useState(false);
  const [nightComp, setNightComp] = useState(false);
  const [gainPct, setGainPct] = useState(100);
  const [dimPct, setDimPct] = useState(0);
  const [sleepMode, setSleepMode] = useState<SleepMode>('off');
  const sleepTimerRef = useRef<number | null>(null);

  // Chrome auto-hide & theater surfaces (companion drawer defaults to CLOSED!)
  const [chromeVisible, setChromeVisible] = useState(true);
  const chromeHoverRef = useRef(false);
  const idleTimerRef = useRef<number | null>(null);
  const [timelineHovering, setTimelineHovering] = useState(false);
  const [scrubbing, setScrubbing] = useState(false);

  const [nerdOpen, setNerdOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerTab, setDrawerTab] = useState<CompanionTab>('lines');
  const [mobileTab, setMobileTab] = useState<CompanionTab>('lines');
  const [quickTracksOpen, setQuickTracksOpen] = useState(false);
  const [dockMenuOpen, setDockMenuOpen] = useState(false);
  const [drillPage, setDrillPage] = useState<DrillPage>('root');
  const [drillDir, setDrillDir] = useState<'fwd' | 'back'>('fwd');
  const [shortcutsOpen, setShortcutsOpen] = useState(false);

  const [isDesktopFs, setIsDesktopFs] = useState(false);
  const [mobileFs, setMobileFs] = useState(false);
  const [isPortraitWindow, setIsPortraitWindow] = useState(() =>
    typeof window !== 'undefined' ? window.innerHeight > window.innerWidth : false,
  );
  const [iosNativeFallback, setIosNativeFallback] = useState(false);
  const supportsWebkitFs =
    typeof HTMLVideoElement !== 'undefined' && 'webkitEnterFullscreen' in HTMLVideoElement.prototype;
  const [locked, setLocked] = useState(false);
  const [temp2x, setTemp2x] = useState(false);
  const [centerFeedback, setCenterFeedback] = useState<{ key: number; kind: 'play' | 'pause' | 'text'; text?: string } | null>(null);
  const [hudPill, setHudPill] = useState<string | null>(null);
  const hudPillTimerRef = useRef<number | null>(null);

  // Auto-next episode & anti-binge
  const [autoNextCountdown, setAutoNextCountdown] = useState<number | null>(null);
  const [bingePauseOpen, setBingePauseOpen] = useState(false);

  // Multi-select stitch
  const [selectedLineIds, setSelectedLineIds] = useState<string[]>([]);
  const [stitchOpen, setStitchOpen] = useState(false);

  // N-key 5-frame capture workbench
  const [captureOpen, setCaptureOpen] = useState(false);
  const captureOpenRef = useRef(false);
  captureOpenRef.current = captureOpen;
  const [captureSnapSec, setCaptureSnapSec] = useState<number>(0);
  const [captureFrames, setCaptureFrames] = useState<FrameStripItem[]>([]);
  const [captureLoading, setCaptureLoading] = useState(false);
  const [captureIdx, setCaptureIdx] = useState(2);
  const [captureBurnSub, setCaptureBurnSub] = useState(false);
  const [captureNote, setCaptureNote] = useState('');
  const [captureSaving, setCaptureSaving] = useState(false);

  // Popover anchor refs
  const tracksBtnRef = useRef<HTMLButtonElement>(null);
  const dockMenuBtnRef = useRef<HTMLButtonElement>(null);
  const mobileSettingsBtnRef = useRef<HTMLButtonElement>(null);
  const mobileTracksBtnRef = useRef<HTMLButtonElement>(null);

  // Seek race protection
  const seekAbortRef = useRef<AbortController | null>(null);
  const seekSeqRef = useRef<number>(0);

  // Progress tracking refs
  const playedDeltaRef = useRef<number>(0);
  const completedThisSessionRef = useRef<boolean>(false);
  const flushInFlightRef = useRef<boolean>(false);
  const curSecRef = useRef<number>(curSec);
  curSecRef.current = curSec;
  const durationRef = useRef<number>(durationSec);
  durationRef.current = durationSec;

  const flashHudPill = useCallback((text: string, ms = 1100) => {
    setHudPill(text);
    if (hudPillTimerRef.current) window.clearTimeout(hudPillTimerRef.current);
    hudPillTimerRef.current = window.setTimeout(() => setHudPill(null), ms);
  }, []);

  const flashCenter = useCallback((kind: 'play' | 'pause' | 'text', text?: string) => {
    setCenterFeedback({ key: Date.now(), kind, text });
    window.setTimeout(() => {
      setCenterFeedback((prev) => (prev && Date.now() - prev.key >= 520 ? null : prev));
    }, 580);
  }, []);

  // Track portrait vs landscape orientation for mobile true-landscape fallback
  useEffect(() => {
    const syncOrientation = () => {
      setIsPortraitWindow(window.innerHeight > window.innerWidth);
      if (window.innerWidth <= 960) chromeHoverRef.current = false;
    };
    window.addEventListener('resize', syncOrientation);
    return () => window.removeEventListener('resize', syncOrientation);
  }, []);

  // Keep chrome visibility & 3s auto-hide timer rock-solid
  const chromePinned =
    !playing ||
    scrubbing ||
    timelineHovering ||
    quickTracksOpen ||
    dockMenuOpen ||
    drawerOpen ||
    captureOpen ||
    stitchOpen ||
    shortcutsOpen ||
    bingePauseOpen ||
    planLoading ||
    Boolean(planError);

  const scheduleAutoHide = useCallback(() => {
    if (idleTimerRef.current) {
      window.clearTimeout(idleTimerRef.current);
      idleTimerRef.current = null;
    }
    if (chromePinned || chromeHoverRef.current) return;
    idleTimerRef.current = window.setTimeout(() => {
      if (!chromeHoverRef.current) {
        setChromeVisible(false);
      }
    }, 3000);
  }, [chromePinned]);

  const bumpChrome = useCallback(() => {
    setChromeVisible(true);
    scheduleAutoHide();
  }, [scheduleAutoHide]);

  useEffect(() => {
    if (chromePinned) {
      if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
      setChromeVisible(true);
      return;
    }
    scheduleAutoHide();
    return () => {
      if (idleTimerRef.current) window.clearTimeout(idleTimerRef.current);
    };
  }, [chromePinned, scheduleAutoHide]);

  // Layered Escape stack for player overlay surfaces
  useEffect(() => {
    if (!drawerOpen) return;
    return pushEscapeHandler(() => setDrawerOpen(false));
  }, [drawerOpen]);

  useEffect(() => {
    if (!nerdOpen) return;
    return pushEscapeHandler(() => setNerdOpen(false));
  }, [nerdOpen]);

  // Fetch full work detail (series seasons/episodes & media specs)
  useEffect(() => {
    if (!workId) return;
    kinoApi.getWorkDetail(workId).then((r) => setWorkDetail(r.work)).catch(() => {});
  }, [workId]);

  const stopActiveSession = useCallback(() => {
    seekAbortRef.current?.abort();
    seekAbortRef.current = null;
    if (hlsRef.current) {
      hlsRef.current.destroy();
      hlsRef.current = null;
    }
    if (sessionIdRef.current) {
      void kinoApi.closeSession(sessionIdRef.current);
      sessionIdRef.current = '';
    }
  }, []);

  const haltSessionForPause = useCallback(() => {
    stopActiveSession();
    sessionStoppedRef.current = true;
    setSessionStopped(true);
  }, [stopActiveSession]);

  // Same-origin playback lease across browser tabs
  const leaseRef = useRef<PlaybackLease | null>(null);
  useEffect(() => {
    const lease = new PlaybackLease((otherTitle) => {
      videoRef.current?.pause();
      haltSessionForPause();
      notify(`已在另一标签页播放《${otherTitle}》，当前标签页已自动暂停`);
    });
    leaseRef.current = lease;
    return () => lease.close();
  }, [haltSessionForPause, notify]);

  // Sync native Fullscreen state
  useEffect(() => {
    const onFsChange = () => {
      setIsDesktopFs(Boolean(document.fullscreenElement));
      if (!document.fullscreenElement && isMobileViewport) {
        // Keep CSS fallback independent if user explicitly exited native FS
      }
    };
    document.addEventListener('fullscreenchange', onFsChange);
    return () => document.removeEventListener('fullscreenchange', onFsChange);
  }, [isMobileViewport]);

  // Sync native volume & mute to <video> and localStorage
  useEffect(() => {
    const v = videoRef.current;
    if (v) {
      v.volume = Math.max(0, Math.min(1, volume));
      v.muted = muted;
    }
    savePlayerPrefs({ volume, muted });
  }, [volume, muted]);

  // Determine current/next episode & Season 0 SP hint for series
  const { currentEp, nextEp, insertedSp } = useMemo(() => {
    if (!work || work.kind !== 'series') {
      return { currentEp: null as Episode | null, nextEp: null as Episode | null, insertedSp: null as Episode | null };
    }
    const seasons = work.seasons ?? [];
    const regularEps = seasons
      .filter((s) => s.seasonNumber > 0)
      .sort((a, b) => a.seasonNumber - b.seasonNumber)
      .flatMap((s) => s.episodes ?? []);
    const spEps = seasons.find((s) => s.seasonNumber === 0)?.episodes ?? [];
    const allEps = [...regularEps, ...spEps];
    const targetEpId = plan?.episodeId || episodeId || work.activeEpisodeId;
    const cur =
      (targetEpId ? allEps.find((e) => e.id === targetEpId) : undefined) ??
      regularEps.find((e) => e.hasMedia) ??
      regularEps[0] ??
      allEps[0] ??
      null;
    if (!cur) return { currentEp: null, nextEp: null, insertedSp: null };
    const idx = regularEps.findIndex((e) => e.id === cur.id);
    const next = idx >= 0 && idx + 1 < regularEps.length ? regularEps[idx + 1] : null;
    const sp =
      spEps.find((s) => s.insertAfter?.season === cur.seasonNumber && s.insertAfter.episode === cur.episodeNumber) ??
      null;
    return { currentEp: cur, nextEp: next, insertedSp: sp };
  }, [work, episodeId, plan?.episodeId]);

  const activeEpisodeId = plan?.episodeId || episodeId || currentEp?.id || undefined;
  const activeEpisodeIdRef = useRef<string | undefined>(activeEpisodeId);
  activeEpisodeIdRef.current = activeEpisodeId;

  useEffect(() => {
    completedThisSessionRef.current = false;
    setForceTranscode(false);
  }, [workId, activeEpisodeId]);

  const activeSubObj = (plan?.subtitles ?? []).find((s) => s.id === subId);

  // Request playback plan
  useEffect(() => {
    if (!workId) return;
    let cancelled = false;
    setPlanLoading(true);
    setPlanError(null);
    sessionStoppedRef.current = false;
    setSessionStopped(false);
    pausedAtRef.current = null;
    stopActiveSession();

    const initialStart = startSec ?? (work?.kind === 'series' ? currentEp?.progressSec ?? 0 : work?.activeProgressSec ?? 0);
    const resumeFrom = curSecRef.current > 2 ? curSecRef.current : initialStart;
    const planEpId =
      episodeId || activeEpisodeIdRef.current || (work?.kind === 'series' ? work.activeEpisodeId || undefined : undefined);

    kinoApi
      .planPlayback({
        workId,
        episodeId: planEpId,
        quality: reqQuality || undefined,
        audioTrackId: reqAudioId || undefined,
        subtitleId: reqSubForPlan,
        startSec: resumeFrom,
        forceTranscode: forceTranscode || undefined,
        caps: detectBrowserCaps(),
      })
      .then((res) => {
        if (cancelled) {
          if (res.sessionId) void kinoApi.closeSession(res.sessionId);
          return;
        }
        setPlan(res);
        setPlanLoading(false);
        setDurationSec(res.durationSec || 0);
        sessionIdRef.current = res.sessionId || '';
        updateHlsBaseOffset(res.streamType === 'hls' ? res.startSec : 0);
        if (curSecRef.current === 0 && res.startSec > 0) {
          setCurSec(res.startSec);
        }
        if (!subId && res.selectedSubId) {
          setSubId(res.selectedSubId);
          lastNonOffSubIdRef.current = res.selectedSubId;
          const foundSub = (res.subtitles ?? []).find((s) => s.id === res.selectedSubId);
          if (foundSub) setSubOffset(foundSub.offsetSec || 0);
        }
      })
      .catch((e) => {
        if (cancelled) return;
        setPlanLoading(false);
        setPlanError(e instanceof Error ? e.message : '初始化播放管线失败');
      });

    return () => {
      cancelled = true;
      stopActiveSession();
    };
  }, [workId, episodeId, reqQuality, reqAudioId, reqSubForPlan, planNonce, forceTranscode]);

  // Helper to attach HLS stream cleanly with error recovery
  const mountHlsUrl = useCallback((video: HTMLVideoElement, streamUrl: string) => {
    if (hlsRef.current) {
      hlsRef.current.destroy();
      hlsRef.current = null;
    }
    if (Hls.isSupported()) {
      let networkRetries = 0;
      let mediaRetries = 0;
      const hls = new Hls({
        lowLatencyMode: false,
        backBufferLength: 30,
        maxBufferLength: 45,
        xhrSetup: (xhr) => {
          xhr.withCredentials = true;
        },
      });
      hls.loadSource(streamUrl);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        if (!captureOpenRef.current) {
          video.play().catch(() => {});
        }
      });
      hls.on(Hls.Events.FRAG_LOADED, () => {
        networkRetries = 0;
        setBuffering(false);
      });
      hls.on(Hls.Events.ERROR, (_ev, data) => {
        if (!data.fatal) return;
        if (data.type === Hls.ErrorTypes.NETWORK_ERROR && networkRetries < 4) {
          networkRetries += 1;
          window.setTimeout(() => {
            if (hlsRef.current === hls) hls.startLoad();
          }, 350);
        } else if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRetries < 2) {
          mediaRetries += 1;
          hls.recoverMediaError();
        } else {
          hls.destroy();
          if (hlsRef.current === hls) hlsRef.current = null;
          setBuffering(false);
          setPlanError(`播放流中断（${data.details || data.type}），请重试或切换清晰度`);
        }
      });
      hlsRef.current = hls;
    } else if (video.canPlayType('application/vnd.apple.mpegurl')) {
      video.src = streamUrl;
      if (!captureOpenRef.current) {
        video.play().catch(() => {});
      }
    }
  }, []);

  // Attach video stream when plan changes
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !plan) return;

    video.onloadedmetadata = null;
    video.volume = Math.max(0, Math.min(1, volume));
    video.muted = muted;

    if (plan.streamType === 'direct') {
      if (hlsRef.current) {
        hlsRef.current.destroy();
        hlsRef.current = null;
      }
      video.src = plan.streamUrl;
      video.onloadedmetadata = () => {
        if (plan.startSec > 1 && video.duration > plan.startSec + 2) {
          video.currentTime = plan.startSec;
        }
        if (!captureOpenRef.current) {
          video.play().catch(() => {});
        }
      };
    } else {
      setBuffering(true);
      mountHlsUrl(video, plan.streamUrl);
    }

    return () => {
      video.onloadedmetadata = null;
      if (hlsRef.current) {
        hlsRef.current.destroy();
        hlsRef.current = null;
      }
    };
  }, [plan, mountHlsUrl]);

  // Session heartbeat every 15s (auto-release HLS GPU session after >90s paused)
  useEffect(() => {
    if (!plan?.sessionId || sessionStopped) return;
    const sid = plan.sessionId;
    const isHls = plan.streamType === 'hls';
    const id = window.setInterval(() => {
      if (!sessionIdRef.current || sessionStoppedRef.current) return;
      if (isHls && videoRef.current?.paused && pausedAtRef.current !== null && Date.now() - pausedAtRef.current >= 90_000) {
        haltSessionForPause();
        return;
      }
      void kinoApi.heartbeatSession(sid).catch(() => {});
    }, 15_000);
    return () => window.clearInterval(id);
  }, [plan?.sessionId, plan?.streamType, sessionStopped, haltSessionForPause]);

  // Load seekbar WebVTT sprites
  useEffect(() => {
    if (!plan?.spriteVttUrl) {
      setSpriteCues([]);
      return;
    }
    const ctrl = new AbortController();
    loadSpriteCues(plan.spriteVttUrl, ctrl.signal).then(setSpriteCues).catch(() => {});
    return () => ctrl.abort();
  }, [plan?.spriteVttUrl]);

  // Load primary subtitle cues & mount offline JASSUB (libass WASM) for ASS/SSA
  useEffect(() => {
    setJassubReady(false);
    const active = (plan?.subtitles ?? []).find((s) => s.id === subId);
    if (!plan || !active || isGraphicSubtitle(active)) {
      setCues([]);
      if (jassubRef.current) {
        void jassubRef.current.destroy().catch(() => {});
        jassubRef.current = null;
      }
      return;
    }

    const ctrl = new AbortController();
    kinoApi
      .getSubtitleCues(plan.mediaId, active.id, ctrl.signal)
      .then((res) => {
        setCues(res.cues ?? []);
        setSubOffset(res.offsetSec || 0);
      })
      .catch(() => {});

    let mounted = true;
    const mountASS = async () => {
      if (jassubRef.current) {
        await jassubRef.current.destroy().catch(() => {});
        jassubRef.current = null;
      }
      if (iosNativeFallback || (active.format !== 'ASS' && active.format !== 'SSA') || !videoRef.current || !active.downloadUrl) {
        return;
      }
      let instance: JASSUB | null = null;
      try {
        const fontRes = await kinoApi.listFonts(workId);
        if (!mounted || !videoRef.current) return;
        const availableFonts: Record<string, string> = {};
        const fontUrls: string[] = [];
        for (const f of fontRes.fonts ?? []) {
          const familyKey = f.familyName.trim().toLowerCase();
          availableFonts[familyKey] = f.downloadUrl;
          fontUrls.push(f.downloadUrl);
        }
        if (!availableFonts['noto sans cjk sc']) {
          availableFonts['noto sans cjk sc'] = `${API_PREFIX}/api/fonts/fallback-cjk`;
        }
        const initialBase = plan.streamType === 'hls' ? hlsBaseOffsetRef.current : 0;
        instance = new JASSUB({
          video: videoRef.current,
          subUrl: active.downloadUrl,
          timeOffset: initialBase - (active.offsetSec || 0),
          fonts: fontUrls,
          availableFonts,
          defaultFont: 'noto sans cjk sc',
          queryFonts: false,
        });
        jassubRef.current = instance;
        await instance.ready;
        if (!mounted) {
          void instance.destroy().catch(() => {});
          if (jassubRef.current === instance) jassubRef.current = null;
          return;
        }
        instance.timeOffset = (plan.streamType === 'hls' ? hlsBaseOffsetRef.current : 0) - subOffsetRef.current;
        setJassubReady(true);
      } catch {
        if (instance) {
          void instance.destroy().catch(() => {});
          if (jassubRef.current === instance) jassubRef.current = null;
        }
        if (mounted) setJassubReady(false);
      }
    };
    void mountASS();

    return () => {
      mounted = false;
      ctrl.abort();
      setJassubReady(false);
      if (jassubRef.current) {
        void jassubRef.current.destroy().catch(() => {});
        jassubRef.current = null;
      }
    };
  }, [plan?.mediaId, plan?.streamType, subId, iosNativeFallback, workId]);

  useEffect(() => {
    if (jassubRef.current) {
      const base = plan?.streamType === 'hls' ? hlsBaseOffset : 0;
      jassubRef.current.timeOffset = base - subOffset;
    }
  }, [hlsBaseOffset, subOffset, plan?.streamType, jassubReady]);

  // Load secondary subtitle cues
  useEffect(() => {
    if (!plan || !secondarySubId || secondarySubId === subId) {
      setSecondaryCues([]);
      return;
    }
    const ctrl = new AbortController();
    kinoApi
      .getSubtitleCues(plan.mediaId, secondarySubId, ctrl.signal)
      .then((res) => {
        setSecondaryCues(res.cues ?? []);
        setSecondaryOffset(res.offsetSec || 0);
      })
      .catch(() => {});
    return () => ctrl.abort();
  }, [plan?.mediaId, secondarySubId, subId]);

  // Web Audio API Night Mode Loudness Compressor + 100%-300% Software Gain
  const ensureAudioGraph = useCallback(() => {
    const video = videoRef.current;
    if (!video || iosNativeFallback || typeof AudioContext === 'undefined') return;
    if (!audioCtxRef.current) {
      const ctx = new AudioContext();
      const src = ctx.createMediaElementSource(video);
      const comp = ctx.createDynamicsCompressor();
      comp.threshold.value = -28;
      comp.knee.value = 18;
      comp.ratio.value = 8;
      comp.attack.value = 0.005;
      comp.release.value = 0.18;
      const gain = ctx.createGain();
      gain.gain.value = 1;
      src.connect(gain);
      gain.connect(ctx.destination);
      audioCtxRef.current = ctx;
      audioSourceRef.current = src;
      compNodeRef.current = comp;
      gainNodeRef.current = gain;
    }
    if (audioCtxRef.current.state === 'suspended') {
      void audioCtxRef.current.resume();
    }
  }, [iosNativeFallback]);

  useEffect(() => {
    if (!nightComp && gainPct === 100 && !audioSourceRef.current) return;
    if (nightComp || gainPct !== 100) ensureAudioGraph();
    const src = audioSourceRef.current;
    const comp = compNodeRef.current;
    const gain = gainNodeRef.current;
    if (!src || !comp || !gain) return;
    src.disconnect();
    comp.disconnect();
    if (nightComp) {
      src.connect(comp);
      comp.connect(gain);
    } else {
      src.connect(gain);
    }
    gain.gain.value = Math.max(1, Math.min(3, gainPct / 100));
  }, [nightComp, gainPct, ensureAudioGraph]);

  useEffect(() => {
    return () => {
      void audioCtxRef.current?.close();
    };
  }, []);

  // Sync playback rate
  useEffect(() => {
    if (videoRef.current) {
      videoRef.current.playbackRate = temp2x ? 2.0 : SPEEDS[speedIdx];
    }
  }, [speedIdx, temp2x]);

  // Persist progress periodically & on unmount
  const flushProgress = useCallback(
    async (opts?: { keepalive?: boolean }) => {
      if (!workId || curSecRef.current <= 0) return;
      if (
        completedThisSessionRef.current &&
        durationRef.current > 0 &&
        curSecRef.current >= durationRef.current * 0.85
      ) {
        return;
      }
      if (!opts?.keepalive && flushInFlightRef.current) return;
      const delta = Math.floor(playedDeltaRef.current);
      const activeAud = (plan?.audioTracks ?? []).find((a) => a.id === activeAudioId);
      const activeSub = (plan?.subtitles ?? []).find((s) => s.id === subId);
      if (!opts?.keepalive) flushInFlightRef.current = true;
      try {
        const res = await kinoApi.savePlaybackProgress(
          {
            workId,
            episodeId: activeEpisodeIdRef.current,
            positionMs: Math.round(curSecRef.current * 1000),
            durationMs: Math.round(durationRef.current * 1000),
            playedDeltaSec: delta,
            audioTrackId: activeAudioId || undefined,
            primarySubId: subId || undefined,
            secondarySubId: secondarySubDirtyRef.current ? secondarySubId : undefined,
            audioLang: activeAud?.lang,
            subLang: activeSub?.lang,
          },
          opts,
        );
        if (res?.completed) {
          completedThisSessionRef.current = true;
          playedDeltaRef.current = 0;
          if (res.autoLogged) notify('已自动标记本片/本集已看并写入观影日志');
        }
      } catch {
        // Ignore transient network errors
      } finally {
        if (!opts?.keepalive) flushInFlightRef.current = false;
      }
    },
    [workId, plan, activeAudioId, subId, secondarySubId, notify],
  );

  const flushProgressRef = useRef(flushProgress);
  flushProgressRef.current = flushProgress;

  useEffect(() => {
    if (!playing) return;
    const id = window.setInterval(() => {
      playedDeltaRef.current += 10;
      void flushProgressRef.current();
    }, 10_000);
    return () => window.clearInterval(id);
  }, [playing]);

  useEffect(() => {
    return () => {
      void flushProgressRef.current();
    };
  }, []);

  useEffect(() => {
    let sent = false;
    const onUnload = () => {
      if (sent) return;
      sent = true;
      if (sessionIdRef.current) {
        void kinoApi.closeSession(sessionIdRef.current);
        sessionIdRef.current = '';
      }
      void flushProgressRef.current({ keepalive: true });
    };
    const onPageShow = () => {
      sent = false;
    };
    window.addEventListener('pagehide', onUnload);
    window.addEventListener('beforeunload', onUnload);
    window.addEventListener('pageshow', onPageShow);
    return () => {
      window.removeEventListener('pagehide', onUnload);
      window.removeEventListener('beforeunload', onUnload);
      window.removeEventListener('pageshow', onPageShow);
    };
  }, []);

  // Sleep Timer
  useEffect(() => {
    if (sleepTimerRef.current) window.clearTimeout(sleepTimerRef.current);
    if (sleepMode === '15' || sleepMode === '30' || sleepMode === '60') {
      const ms = Number(sleepMode) * 60_000;
      sleepTimerRef.current = window.setTimeout(() => {
        videoRef.current?.pause();
        haltSessionForPause();
        setSleepMode('off');
        notify('睡眠定时已到，已暂停放映并释放 nas GPU 会话');
      }, ms);
    }
    return () => {
      if (sleepTimerRef.current) window.clearTimeout(sleepTimerRef.current);
    };
  }, [sleepMode, haltSessionForPause, notify]);

  // Race-free, exact-PTS seek helper
  const jumpTo = useCallback(
    async (target: number, recordPrev = true) => {
      const clamped = Math.max(0, Math.min(durationRef.current || target, target));
      if (recordPrev && Math.abs(clamped - curSecRef.current) > 3) {
        setPrevSec(curSecRef.current);
      }
      if (durationRef.current > 0 && clamped < durationRef.current * 0.85) {
        completedThisSessionRef.current = false;
      }
      setCurSec(clamped);

      const video = videoRef.current;
      if (!video || !plan) return;
      if (plan.streamType === 'direct') {
        video.currentTime = clamped;
        return;
      }

      // HLS: seek locally if within buffered window; otherwise trigger generation-isolated server seek
      const rel = clamped - hlsBaseOffsetRef.current;
      let inBuffered = false;
      for (let i = 0; i < video.buffered.length; i++) {
        if (rel >= video.buffered.start(i) - 0.5 && rel <= video.buffered.end(i) + 0.5) {
          inBuffered = true;
          break;
        }
      }
      if (inBuffered && rel >= 0) {
        video.currentTime = rel;
        return;
      }

      if (plan.sessionId && !sessionStoppedRef.current) {
        seekAbortRef.current?.abort();
        const ctrl = new AbortController();
        seekAbortRef.current = ctrl;
        const seq = ++seekSeqRef.current;
        setBuffering(true);
        try {
          const res = await kinoApi.seekSession(plan.sessionId, clamped, ctrl.signal);
          if (seq !== seekSeqRef.current || ctrl.signal.aborted) return;
          const actualBase = typeof res.startSec === 'number' ? res.startSec : clamped;
          updateHlsBaseOffset(actualBase);
          setCurSec(actualBase);
          const nextUrl = res.streamUrl || `${plan.streamUrl}?r=${Date.now()}`;
          if (hlsRef.current) {
            hlsRef.current.loadSource(nextUrl);
            if (!captureOpenRef.current) video.play().catch(() => {});
          } else {
            mountHlsUrl(video, nextUrl);
          }
        } catch (err) {
          if (err instanceof DOMException && err.name === 'AbortError') return;
          if (seq === seekSeqRef.current) {
            setBuffering(false);
            notify('拖动重定位失败，请重试');
          }
        }
      } else if (sessionStoppedRef.current) {
        sessionStoppedRef.current = false;
        setSessionStopped(false);
        setPlanNonce((n) => n + 1);
      }
    },
    [plan, notify, updateHlsBaseOffset, mountHlsUrl],
  );

  // React to startSec prop updates
  const lastStartSecPropRef = useRef<number | undefined>(startSec);
  useEffect(() => {
    if (startSec != null && startSec !== lastStartSecPropRef.current) {
      lastStartSecPropRef.current = startSec;
      if (plan) {
        void jumpTo(startSec);
      } else {
        setCurSec(startSec);
      }
    }
  }, [startSec, plan, jumpTo]);

  const togglePlay = useCallback(
    (withRipple = false) => {
      const v = videoRef.current;
      if (!v) return;
      bumpChrome();
      if (v.paused) {
        leaseRef.current?.claim(work?.title ?? 'Kino');
        if (sessionStoppedRef.current) {
          sessionStoppedRef.current = false;
          setSessionStopped(false);
          setPlanNonce((n) => n + 1);
          if (withRipple) flashCenter('play');
          return;
        }
        v.play().catch(() => {});
        if (withRipple) flashCenter('play');
      } else {
        v.pause();
        if (withRipple) flashCenter('pause');
      }
    },
    [work?.title, bumpChrome, flashCenter],
  );

  // Accurate single-frame step (works cleanly on BOTH L1 Direct Play and buffered fMP4 HLS!)
  const stepFrame = useCallback(
    (dir: -1 | 1) => {
      const v = videoRef.current;
      if (!v) return;
      v.pause();
      bumpChrome();
      const fps = work?.media?.fps && work.media.fps > 1 ? work.media.fps : 23.976;
      const step = dir * (1 / fps);
      if (!plan || plan.streamType === 'direct') {
        const next = Math.max(0, Math.min(durationRef.current || v.duration || 99999, v.currentTime + step));
        v.currentTime = next;
        setCurSec(next);
        flashHudPill(dir > 0 ? '+1 帧' : '-1 帧', 700);
        return;
      }
      const nextRel = v.currentTime + step;
      if (nextRel >= 0 && v.buffered.length > 0) {
        const bufStart = v.buffered.start(0);
        const bufEnd = v.buffered.end(v.buffered.length - 1);
        if (nextRel >= bufStart - 0.05 && nextRel <= bufEnd + 0.05) {
          v.currentTime = Math.max(0, nextRel);
          setCurSec(hlsBaseOffsetRef.current + Math.max(0, nextRel));
          flashHudPill(dir > 0 ? '+1 帧' : '-1 帧', 700);
          return;
        }
      }
      void jumpTo(curSecRef.current + (dir > 0 ? step : -2), false);
    },
    [work?.media?.fps, plan, jumpTo, bumpChrome, flashHudPill],
  );

  // Open N-key 5-frame capture dialog (guarantees video pauses & stays paused!)
  const openCaptureDialog = useCallback(async () => {
    const snapSec = curSecRef.current;
    captureOpenRef.current = true;
    videoRef.current?.pause();
    setPlaying(false);
    setQuickTracksOpen(false);
    setDockMenuOpen(false);
    setCaptureSnapSec(snapSec);
    setCaptureOpen(true);
    setCaptureIdx(2);
    setCaptureFrames([]);
    if (!plan?.mediaId) return;
    setCaptureLoading(true);
    try {
      const res = await kinoApi.getFrameStrip(plan.mediaId, Math.round(snapSec * 1000));
      setCaptureFrames(res.frames ?? []);
    } catch (e) {
      notify(e instanceof Error ? e.message : '抽帧预览失败');
    } finally {
      setCaptureLoading(false);
    }
  }, [plan?.mediaId, notify]);

  const adjustVolume = useCallback(
    (delta: number) => {
      setMuted(false);
      setVolume((prev) => {
        const next = Math.round(Math.max(0, Math.min(1, prev + delta)) * 100) / 100;
        flashHudPill(`音量 ${Math.round(next * 100)}%`);
        return next;
      });
    },
    [flashHudPill],
  );

  const toggleMute = useCallback(() => {
    setMuted((prev) => {
      const next = !prev;
      flashHudPill(next ? '已静音' : `音量 ${Math.round(volume * 100)}%`);
      return next;
    });
  }, [volume, flashHudPill]);

  const toggleSubQuick = useCallback(() => {
    if (!plan?.subtitles?.length) return;
    if (subId && subId !== 'off') {
      lastNonOffSubIdRef.current = subId;
      const wasGraphic = isGraphicSubtitle(activeSubObj);
      setSubId('off');
      if (wasGraphic || (reqSubForPlan && reqSubForPlan !== 'off')) setReqSubForPlan('off');
      flashHudPill('已关闭字幕');
    } else {
      const restore =
        plan.subtitles.find((s) => s.id === lastNonOffSubIdRef.current) ??
        plan.subtitles.find((s) => s.id === plan.selectedSubId) ??
        plan.subtitles[0];
      if (!restore) return;
      setSubId(restore.id);
      if (isGraphicSubtitle(restore)) setReqSubForPlan(restore.id);
      flashHudPill(`字幕：${restore.label}`);
    }
  }, [plan, subId, activeSubObj, reqSubForPlan, flashHudPill]);

  const toggleFullscreen = useCallback(async () => {
    const el = containerRef.current;
    if (!isMobileViewport && el && typeof el.requestFullscreen === 'function' && document.fullscreenEnabled !== false) {
      try {
        if (document.fullscreenElement) {
          await document.exitFullscreen();
        } else {
          await el.requestFullscreen();
        }
        return;
      } catch {
        // Fall through
      }
    }
    setMobileFs((prev) => {
      const next = !prev;
      if (next) {
        if (el && typeof el.requestFullscreen === 'function') {
          el.requestFullscreen().catch(() => {});
        }
        try {
          const orient = screen.orientation as ScreenOrientation & { lock?: (m: string) => Promise<void> };
          orient?.lock?.('landscape').catch(() => {});
        } catch {
          // CSS rotated landscape fallback handles iOS Safari / desktop mobile preview
        }
      } else {
        if (document.fullscreenElement) {
          document.exitFullscreen().catch(() => {});
        }
        try {
          screen.orientation?.unlock?.();
        } catch {
          // ignore
        }
      }
      return next;
    });
  }, [isMobileViewport]);

  useEffect(() => {
    if (!mobileFs) return;
    return pushEscapeHandler(() => void toggleFullscreen());
  }, [mobileFs, toggleFullscreen]);

  // Complete standard cinema keyboard shortcuts
  useEffect(() => {
    let holdRightTimer: number | null = null;
    let rightKeyArmed = false;
    const isTypingTarget = () => {
      const el = document.activeElement as HTMLElement | null;
      const tag = el?.tagName;
      return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || Boolean(el?.isContentEditable);
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing || e.ctrlKey || e.metaKey || e.altKey) return;
      if (isTypingTarget()) return;
      if (locked || commandOpen || stitchOpen || bingePauseOpen) return;
      if (captureOpen) {
        if (e.key === ',') setCaptureIdx((f) => Math.max(0, f - 1));
        else if (e.key === '.') setCaptureIdx((f) => Math.min(4, f + 1));
        return;
      }
      if (shortcutsOpen) return;

      const low = e.key.toLowerCase();
      if (e.key === ' ' || low === 'k') {
        e.preventDefault();
        togglePlay(true);
      } else if (e.key === ',') {
        e.preventDefault();
        stepFrame(-1);
      } else if (e.key === '.') {
        e.preventDefault();
        stepFrame(1);
      } else if (low === 'i') {
        setNerdOpen((n) => !n);
      } else if (low === 'n') {
        e.preventDefault();
        void openCaptureDialog();
      } else if (low === 'f') {
        e.preventDefault();
        void toggleFullscreen();
      } else if (low === 'm') {
        e.preventDefault();
        toggleMute();
      } else if (low === 'c') {
        e.preventDefault();
        toggleSubQuick();
      } else if (low === 's') {
        e.preventDefault();
        setDrawerOpen((o) => !o);
      } else if (e.key === '?') {
        e.preventDefault();
        setShortcutsOpen((o) => !o);
      } else if (e.key === 'ArrowUp') {
        e.preventDefault();
        adjustVolume(0.05);
      } else if (e.key === 'ArrowDown') {
        e.preventDefault();
        adjustVolume(-0.05);
      } else if (e.key === 'ArrowLeft' || low === 'j') {
        e.preventDefault();
        bumpChrome();
        void jumpTo(curSecRef.current - 10);
        flashHudPill('« -10s', 800);
      } else if (low === 'l') {
        e.preventDefault();
        bumpChrome();
        void jumpTo(curSecRef.current + 10);
        flashHudPill('+10s »', 800);
      } else if (e.key === 'ArrowRight' && !e.repeat) {
        e.preventDefault();
        rightKeyArmed = true;
        holdRightTimer = window.setTimeout(() => setTemp2x(true), 280);
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key !== 'ArrowRight') return;
      if (holdRightTimer) {
        window.clearTimeout(holdRightTimer);
        holdRightTimer = null;
      }
      const wasArmed = rightKeyArmed;
      rightKeyArmed = false;
      if (temp2x) {
        setTemp2x(false);
        return;
      }
      if (!wasArmed || isTypingTarget() || locked || captureOpen || commandOpen || stitchOpen || bingePauseOpen || shortcutsOpen) {
        return;
      }
      bumpChrome();
      void jumpTo(curSecRef.current + 10);
      flashHudPill('+10s »', 800);
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    return () => {
      if (holdRightTimer) window.clearTimeout(holdRightTimer);
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
    };
  }, [
    locked,
    captureOpen,
    commandOpen,
    stitchOpen,
    bingePauseOpen,
    shortcutsOpen,
    temp2x,
    togglePlay,
    stepFrame,
    openCaptureDialog,
    toggleFullscreen,
    toggleMute,
    toggleSubQuick,
    adjustVolume,
    jumpTo,
    bumpChrome,
    flashHudPill,
  ]);

  // Active chapter & OP/ED skip
  const activeChapter = useMemo(() => {
    const chaps = plan?.chapters ?? [];
    if (!chaps.length) return null;
    return chaps.find((c) => curSec >= c.startSec && curSec < c.endSec) ?? null;
  }, [plan?.chapters, curSec]);

  const showQuickSkip85 = !activeChapter && work?.kind === 'series' && curSec >= 5 && curSec <= 240;

  // Active text subtitle lines
  const useJassubCanvas = jassubReady && !iosNativeFallback && (activeSubObj?.format === 'ASS' || activeSubObj?.format === 'SSA');
  const activeLine = useMemo(() => {
    const eff = curSec - subOffset;
    return cues.find((c) => eff >= c.sec && eff <= c.endSec) ?? null;
  }, [cues, curSec, subOffset]);

  const activeSecondaryLine = useMemo(() => {
    if (!secondaryCues.length) return null;
    const eff = curSec - secondaryOffset;
    return secondaryCues.find((c) => eff >= c.sec && eff <= c.endSec) ?? null;
  }, [secondaryCues, curSec, secondaryOffset]);

  // Nearest dialogue line for N-key highlight prefill
  const nearestLine = useMemo(() => {
    const refSec = captureOpen ? captureSnapSec : curSec;
    const eff = refSec - subOffset;
    const exact = cues.find((c) => eff >= c.sec && eff <= c.endSec);
    if (exact) return exact;
    let best: SubtitleLine | null = null;
    let minDiff = 8;
    for (const c of cues) {
      const diff = Math.abs(c.sec - eff);
      if (diff < minDiff) {
        minDiff = diff;
        best = c;
      }
    }
    return best;
  }, [captureOpen, captureSnapSec, cues, curSec, subOffset]);

  const workHighlights = useMemo(
    () =>
      highlights.filter((h) => {
        if (h.workId !== workId) return false;
        if (work?.kind === 'series' && activeEpisodeId) {
          return h.episodeId === activeEpisodeId;
        }
        return true;
      }),
    [highlights, workId, work?.kind, activeEpisodeId],
  );

  // Persist subtitle offset
  const persistOffset = useCallback(
    async (nextOffset: number) => {
      const rounded = Number(nextOffset.toFixed(2));
      setSubOffset(rounded);
      if (!subId || subId === 'off') return;
      try {
        await kinoApi.patchSubtitle(subId, { offsetSec: rounded });
      } catch {
        // Ignore transient failure
      }
    },
    [subId],
  );

  // Auto-next episode countdown near end
  useEffect(() => {
    if (!nextEp || sleepMode === 'ep_end' || durationSec <= 60) {
      setAutoNextCountdown(null);
      return;
    }
    const remain = durationSec - curSec;
    const inEd = activeChapter?.kind === 'ed';
    if (playing && (inEd || (remain > 0 && remain <= 35))) {
      setAutoNextCountdown((prev) => (prev == null ? 15 : prev));
    } else {
      setAutoNextCountdown(null);
    }
  }, [nextEp, sleepMode, durationSec, curSec, playing, activeChapter]);

  useEffect(() => {
    if (autoNextCountdown == null) return;
    if (autoNextCountdown <= 0 && nextEp && workId) {
      const bingeCount = Number(sessionStorage.getItem('kino_binge_count') || '0') + 1;
      if (bingeCount >= 3) {
        sessionStorage.setItem('kino_binge_count', '0');
        videoRef.current?.pause();
        haltSessionForPause();
        setAutoNextCountdown(null);
        setBingePauseOpen(true);
        return;
      }
      sessionStorage.setItem('kino_binge_count', String(bingeCount));
      navigate({ page: 'player', id: workId, episodeId: nextEp.id, startSec: 0 });
      return;
    }
    const t = window.setTimeout(() => setAutoNextCountdown((n) => (n != null ? n - 1 : null)), 1000);
    return () => window.clearTimeout(t);
  }, [autoNextCountdown, nextEp, workId, navigate, haltSessionForPause]);

  const totalSec = Math.max(1, durationSec || (work?.runtimeMin ?? 0) * 60 || 1);

  const endsAt = (() => {
    const rate = SPEEDS[speedIdx];
    const remainSec = Math.max(0, (totalSec - curSec) / rate);
    const end = new Date(Date.now() + remainSec * 1000);
    return `${String(end.getHours()).padStart(2, '0')}:${String(end.getMinutes()).padStart(2, '0')}`;
  })();

  // Clean Canvas Gesture Handler (Desktop: click=play/pause, dblclick=fullscreen, hold=2x; Touch: tap=toggle chrome, dbltap=±10s, hold=2x, h-swipe=seek, v-swipe=dim/vol)
  const gestureRef = useRef<{
    pointerId: number | null;
    pointerType: string;
    startX: number;
    startY: number;
    mode: 'idle' | 'hold' | 'h-seek' | 'v-dim' | 'v-vol';
    startSec: number;
    startDim: number;
    startVol: number;
    seekPreviewSec: number;
    holdTimer: number | null;
    singleTapTimer: number | null;
    lastTapAt: number;
  }>({
    pointerId: null,
    pointerType: 'mouse',
    startX: 0,
    startY: 0,
    mode: 'idle',
    startSec: 0,
    startDim: 0,
    startVol: 1,
    seekPreviewSec: 0,
    holdTimer: null,
    singleTapTimer: null,
    lastTapAt: 0,
  });

  const cancelGestureHold = useCallback(() => {
    const g = gestureRef.current;
    if (g.holdTimer) {
      window.clearTimeout(g.holdTimer);
      g.holdTimer = null;
    }
    setTemp2x(false);
  }, []);

  const onCanvasPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    if (e.button !== 0 && e.pointerType === 'mouse') return;
    if (locked) {
      bumpChrome();
      return;
    }
    const g = gestureRef.current;
    g.pointerId = e.pointerId;
    g.pointerType = e.pointerType;
    g.startX = e.clientX;
    g.startY = e.clientY;
    g.mode = 'idle';
    g.startSec = curSecRef.current;
    g.startDim = dimPct;
    g.startVol = volume;
    g.seekPreviewSec = curSecRef.current;

    if (g.holdTimer) window.clearTimeout(g.holdTimer);
    g.holdTimer = window.setTimeout(() => {
      if (g.mode === 'idle') {
        g.mode = 'hold';
        setTemp2x(true);
      }
    }, 340);
  };

  const onCanvasPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = gestureRef.current;
    if (g.pointerId !== e.pointerId || locked) return;
    const dx = e.clientX - g.startX;
    const dy = e.clientY - g.startY;
    if (Math.hypot(dx, dy) > 10 && g.holdTimer) {
      window.clearTimeout(g.holdTimer);
      g.holdTimer = null;
    }
    if (g.pointerType === 'mouse') return;

    const rect = e.currentTarget.getBoundingClientRect();
    if (g.mode === 'idle') {
      if (Math.abs(dx) > 22 && Math.abs(dx) > Math.abs(dy) * 1.35) {
        g.mode = 'h-seek';
      } else if (Math.abs(dy) > 22 && Math.abs(dy) > Math.abs(dx) * 1.35) {
        g.mode = g.startX - rect.left < rect.width / 2 ? 'v-dim' : 'v-vol';
      }
    }
    if (g.mode === 'h-seek') {
      const deltaSec = (dx / Math.max(200, rect.width)) * Math.min(180, totalSec * 0.25);
      const next = Math.max(0, Math.min(totalSec, g.startSec + deltaSec));
      g.seekPreviewSec = next;
      flashHudPill(`${deltaSec >= 0 ? '+' : ''}${Math.round(deltaSec)}s · ${fmtTime(next, totalSec >= 3600)}`, 1400);
    } else if (g.mode === 'v-dim') {
      const nextDim = Math.round(Math.max(0, Math.min(50, g.startDim + (dy / 160) * 50)) / 5) * 5;
      setDimPct(nextDim);
      flashHudPill(`夜间降亮 -${nextDim}%`, 900);
    } else if (g.mode === 'v-vol') {
      const nextVol = Math.round(Math.max(0, Math.min(1, g.startVol - dy / 180)) * 20) / 20;
      setMuted(nextVol === 0);
      setVolume(nextVol);
      flashHudPill(`音量 ${Math.round(nextVol * 100)}%`, 900);
    }
  };

  const onCanvasPointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    const g = gestureRef.current;
    if (g.pointerId !== e.pointerId) return;
    g.pointerId = null;
    const mode = g.mode;
    g.mode = 'idle';
    cancelGestureHold();
    if (locked) return;

    if (mode === 'hold') return;
    if (mode === 'h-seek') {
      void jumpTo(g.seekPreviewSec);
      return;
    }
    if (mode === 'v-dim' || mode === 'v-vol') return;

    // Close open overlay drawer/popover first on canvas click instead of accidentally toggling play
    if (quickTracksOpen || dockMenuOpen) {
      setQuickTracksOpen(false);
      setDockMenuOpen(false);
      return;
    }

    sessionStorage.setItem('kino_binge_count', '0');
    const now = Date.now();
    const isDouble = now - g.lastTapAt < 250;
    g.lastTapAt = now;

    if (g.singleTapTimer) {
      window.clearTimeout(g.singleTapTimer);
      g.singleTapTimer = null;
    }

    if (e.pointerType === 'mouse' && !isMobileViewport) {
      if (isDouble) {
        void toggleFullscreen();
      } else {
        g.singleTapTimer = window.setTimeout(() => {
          g.singleTapTimer = null;
          togglePlay(true);
        }, 190);
      }
    } else {
      // Touch ergonomics: single tap toggles chrome; double-tap left/right seeks ±10s
      if (isDouble) {
        const rect = e.currentTarget.getBoundingClientRect();
        const rightSide = e.clientX - rect.left > rect.width / 2;
        void jumpTo(curSecRef.current + (rightSide ? 10 : -10));
        flashCenter('text', rightSide ? '+10s »' : '« -10s');
      } else {
        g.singleTapTimer = window.setTimeout(() => {
          g.singleTapTimer = null;
          setChromeVisible((v) => {
            const next = !v;
            if (next) scheduleAutoHide();
            return next;
          });
        }, 210);
      }
    }
  };

  const toggleNightPreset = () => {
    const next = !nightPreset;
    setNightPreset(next);
    setNightComp(next);
    setDimPct(next ? 24 : 0);
    setSleepMode(next ? 'ep_end' : 'off');
    notify(next ? '已开启夜间/躺看预设（深夜压缩 + 柔和降亮 + 本集播完停）' : '已关闭夜间/躺看预设');
  };

  const togglePiP = async () => {
    const v = videoRef.current;
    if (!v || !document.pictureInPictureEnabled) {
      notify('当前浏览器暂不支持画中画');
      return;
    }
    try {
      if (document.pictureInPictureElement) await document.exitPictureInPicture();
      else await v.requestPictureInPicture();
    } catch {
      notify('当前浏览器暂不支持画中画');
    }
  };

  const toggleNativeIosFullscreen = () => {
    const v = videoRef.current as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null;
    if (!v || typeof v.webkitEnterFullscreen !== 'function') return;
    const next = !iosNativeFallback;
    setIosNativeFallback(next);
    if (next) {
      v.webkitEnterFullscreen();
      notify('已切入系统原生全屏兼容态（单轨 WebVTT 字幕 + 系统音频）');
    } else {
      notify('已切回网页容器全屏（支持 libass ASS 特效与 Web Audio 增益）');
    }
  };

  const handleSelectSubtitle = (choice: SubtitleTrack | 'off') => {
    const wasGraphic = isGraphicSubtitle(activeSubObj);
    if (choice === 'off') {
      setSubId('off');
      if (wasGraphic || (reqSubForPlan && reqSubForPlan !== 'off')) {
        setReqSubForPlan('off');
      }
      flashHudPill('已关闭字幕');
      return;
    }
    const isGraphic = isGraphicSubtitle(choice);
    setSubId(choice.id);
    lastNonOffSubIdRef.current = choice.id;
    if (isGraphic) {
      setReqSubForPlan(choice.id);
    } else if (wasGraphic || (reqSubForPlan && reqSubForPlan !== choice.id)) {
      setReqSubForPlan(choice.id);
    }
    notify(isGraphic ? '已选图形字幕：自动切入 nas RTX 3070 L3 实时烧录' : `已切换字幕：${choice.label}`);
  };

  const handleSelectEpisode = (ep: Episode) => {
    if (!workId) return;
    void flushProgress();
    stopActiveSession();
    setDrawerOpen(false);
    navigate({ page: 'player', id: workId, episodeId: ep.id, startSec: ep.progressSec > 5 ? ep.progressSec : 0 });
  };

  const saveHighlight = async () => {
    if (!workId || captureSaving) return;
    setCaptureSaving(true);
    const chosenTsMs = captureFrames[captureIdx]?.tsMs ?? Math.round(captureSnapSec * 1000);
    try {
      await kinoApi.createHighlight({
        workId,
        episodeId: activeEpisodeId,
        episodeLabel: currentEp ? `S${currentEp.seasonNumber}E${String(currentEp.episodeNumber).padStart(2, '0')}` : undefined,
        timestampMs: chosenTsMs,
        quoteZh: nearestLine?.zh ?? '',
        quoteEn: nearestLine?.en ?? '',
        note: captureNote.trim(),
        tags: ['高光'],
        starred: true,
        burnSubtitle: captureBurnSub,
      });
      await refreshAll();
      setCaptureNote('');
      setCaptureOpen(false);
      notify('已从原件抽取高清高光（自动 HDR→SDR 色调映射）并同步打点');
    } catch (e) {
      notify(e instanceof Error ? e.message : '保存高光失败');
    } finally {
      setCaptureSaving(false);
    }
  };

  const nightControlProps: NightControlProps = {
    nightPreset,
    nightComp,
    gainPct,
    dimPct,
    sleepMode,
    supportsWebkitFs,
    iosNativeFallback,
    onToggleNightPreset: toggleNightPreset,
    onToggleNightComp: () => setNightComp((v) => !v),
    onChangeGainPct: setGainPct,
    onChangeDimPct: setDimPct,
    onChangeSleepMode: setSleepMode,
    onToggleIosNative: toggleNativeIosFullscreen,
  };

  const openCompanionAt = (tab: CompanionTab) => {
    setQuickTracksOpen(false);
    setDockMenuOpen(false);
    if (isMobileViewport && !mobileFs) {
      setMobileTab(tab);
      return;
    }
    setDrawerTab(tab);
    setDrawerOpen(true);
  };

  const isRotatedMobileFs = isMobileViewport && mobileFs && isPortraitWindow;
  const isChromeHidden = !chromeVisible && !locked;
  const subScaleRatio = subScale / 100;
  const volIcon = muted || volume === 0 ? <VolumeX size={15} /> : volume < 0.5 ? <Volume1 size={15} /> : <Volume2 size={15} />;

  return (
    <div
      ref={containerRef}
      className={[
        'player-root',
        locked ? 'is-locked' : '',
        isChromeHidden ? 'is-chrome-hidden' : '',
        mobileFs ? 'is-mobile-fs' : '',
        isRotatedMobileFs ? 'is-mobile-fs-rotated' : '',
        drawerOpen ? 'has-drawer-open' : '',
      ]
        .filter(Boolean)
        .join(' ')}
      onPointerMove={(e) => {
        if (e.pointerType === 'mouse' && !isMobileViewport && !locked) {
          bumpChrome();
        }
      }}
    >
      <div className="player-stage-col">
        <div className="player-viewport">
          <video
            ref={videoRef}
            playsInline
            crossOrigin="anonymous"
            className="player-frame-img"
            data-fit={FITS[fitIdx].id}
            style={{ filter: `brightness(${1 - dimPct / 100})` }}
            onPlay={() => {
              pausedAtRef.current = null;
              setPlaying(true);
              setBuffering(false);
              leaseRef.current?.claim(work?.title ?? 'Kino');
            }}
            onPause={(e) => {
              setPlaying(false);
              if (!e.currentTarget.ended) {
                pausedAtRef.current = Date.now();
                void flushProgressRef.current();
              }
            }}
            onError={() => {
              if (plan?.streamType === 'direct' && !forceTranscode) {
                setForceTranscode(true);
                notify('浏览器无法直接解码当前原件，已自动切换 RTX 3070 实时转码');
              } else if (plan?.streamType === 'direct') {
                setBuffering(false);
                setPlanError('视频流解码失败，请重试或切换清晰度');
              }
            }}
            onWaiting={() => setBuffering(true)}
            onPlaying={() => setBuffering(false)}
            onCanPlay={() => setBuffering(false)}
            onSeeked={() => setBuffering(false)}
            onTimeUpdate={(e) => {
              if (scrubbing) return;
              const v = e.currentTarget;
              const base = plan?.streamType === 'hls' ? hlsBaseOffsetRef.current : 0;
              const realSec = base + v.currentTime;
              setCurSec(realSec);
              if (v.buffered.length > 0) {
                const bufEnd = v.buffered.end(v.buffered.length - 1);
                setBufferedSec(Math.max(0, bufEnd - v.currentTime));
                setBufferedEndSec(Math.min(durationRef.current || realSec, base + bufEnd));
              }
            }}
            onDurationChange={(e) => {
              const d = e.currentTarget.duration;
              if (Number.isFinite(d) && d > 0 && plan?.streamType === 'direct') {
                setDurationSec(d);
              }
            }}
            onEnded={() => {
              setPlaying(false);
              setBuffering(false);
              void flushProgress();
              if (sleepMode === 'ep_end') {
                haltSessionForPause();
                setSleepMode('off');
                notify('本集已播完，按睡眠定时自动停播并释放 nas GPU');
              }
            }}
          >
            {iosNativeFallback && activeSubObj?.downloadUrl && (
              <track
                key={`${activeSubObj.id}-${plan?.streamType === 'hls' ? hlsBaseOffset.toFixed(2) : 'direct'}-${subOffset.toFixed(2)}`}
                kind="subtitles"
                default
                label={activeSubObj.label}
                src={
                  plan?.streamType === 'hls'
                    ? `${activeSubObj.downloadUrl}?format=vtt&offsetSec=${hlsBaseOffset.toFixed(2)}&v=${subOffset.toFixed(2)}`
                    : `${activeSubObj.downloadUrl}?format=vtt&v=${subOffset.toFixed(2)}`
                }
              />
            )}
          </video>

          {/* Dedicated Canvas Gesture Layer (STRICTLY behind chrome so buttons NEVER leak gestures!) */}
          <div
            className="td-canvas-gesture"
            onPointerDown={onCanvasPointerDown}
            onPointerMove={onCanvasPointerMove}
            onPointerUp={onCanvasPointerUp}
            onPointerCancel={cancelGestureHold}
            onPointerLeave={cancelGestureHold}
          />

          {/* Subtle Buffering / Negotiation Indicator */}
          {(planLoading || (buffering && !planError && !captureOpen)) && (
            <div className="td-buffer-pill" aria-live="polite">
              <Loader2 size={16} className="td-spin" />
              <span>{planLoading ? '正在协商播放管线（L1 / L2 / RTX 3070 L3）…' : '缓冲中…'}</span>
            </div>
          )}

          {planError && (
            <div
              className="td-error-card"
              onPointerDown={(e) => e.stopPropagation()}
              onPointerUp={(e) => e.stopPropagation()}
            >
              <div style={{ fontWeight: 600, color: 'var(--k-danger-text)', fontSize: 14.5 }}>无法启动播放</div>
              <div style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 6, lineHeight: 1.55 }}>{planError}</div>
              <div style={{ display: 'flex', justifyContent: 'center', gap: 10, marginTop: 14 }}>
                <button
                  type="button"
                  className="k-btn-glass"
                  style={{ height: 36 }}
                  onClick={() => {
                    setPlanError(null);
                    setPlanNonce((n) => n + 1);
                  }}
                >
                  重试
                </button>
                <button type="button" className="k-btn-ivory" style={{ height: 36 }} onClick={goBack}>
                  返回详情
                </button>
              </div>
            </div>
          )}

          {/* Center Feedback Ripple (Click Play/Pause or Touch ±10s) */}
          {centerFeedback && (
            <div key={centerFeedback.key} className="td-center-ripple" aria-hidden="true">
              {centerFeedback.kind === 'play' ? (
                <Play size={26} fill="currentColor" stroke="none" />
              ) : centerFeedback.kind === 'pause' ? (
                <Pause size={26} fill="currentColor" stroke="none" />
              ) : (
                <span className="k-mono" style={{ fontSize: 15, fontWeight: 600 }}>{centerFeedback.text}</span>
              )}
            </div>
          )}

          {/* Transient HUD Pill (Volume / Seek / Frame / Subtitle quick toggle) */}
          {hudPill && (
            <div className="td-hud-pill" aria-live="polite">
              {hudPill}
            </div>
          )}

          {temp2x && (
            <div className="td-hud-pill">⏩ 2.0x 临时快进中（松开恢复）</div>
          )}

          {iosNativeFallback && (
            <div className="td-ios-banner">
              系统原生全屏兼容态：已降级为系统单轨 WebVTT 字幕与原生音频
            </div>
          )}

          {/* Lock Screen Unlock Button */}
          {locked && (
            <button
              type="button"
              className="td-unlock-pill motion-press"
              onPointerDown={(e) => e.stopPropagation()}
              onPointerUp={(e) => e.stopPropagation()}
              onClick={() => {
                setLocked(false);
                bumpChrome();
              }}
            >
              <Unlock size={15} /> 已锁屏 · 点此解锁
            </button>
          )}

          {/* Live DOM Subtitle Overlay (for SRT/VTT or secondary bilingual track; glides cleanly when chrome auto-hides) */}
          {!iosNativeFallback && ((!useJassubCanvas && activeLine) || activeSecondaryLine) && (
            <div
              className="player-subtitle-layer"
              style={{ '--td-sub-scale': subScaleRatio } as React.CSSProperties}
            >
              {!useJassubCanvas && activeLine?.zh && <div className="player-sub-zh">{activeLine.zh}</div>}
              {!useJassubCanvas && activeLine?.en && <div className="player-sub-en">{activeLine.en}</div>}
              {activeSecondaryLine && (
                <div className="player-sub-en">
                  {activeSecondaryLine.zh || activeSecondaryLine.en || activeSecondaryLine.text}
                </div>
              )}
            </div>
          )}

          {/* Top Bar (Auto-Hides cleanly after 3s idle) */}
          <div
            className="player-top-bar"
            onPointerEnter={(e) => {
              if (e.pointerType === 'mouse' && !isMobileViewport) chromeHoverRef.current = true;
            }}
            onPointerLeave={(e) => {
              if (e.pointerType === 'mouse') {
                chromeHoverRef.current = false;
                scheduleAutoHide();
              }
            }}
            onPointerDown={(e) => e.stopPropagation()}
            onPointerUp={(e) => e.stopPropagation()}
          >
            <div className="td-top-left">
              <button
                type="button"
                className="td-top-back motion-press"
                onClick={() => {
                  if (mobileFs) {
                    void toggleFullscreen();
                    return;
                  }
                  void flushProgress();
                  stopActiveSession();
                  if (workId) void refreshWork(workId);
                  goBack();
                }}
                aria-label="返回"
              >
                <ArrowLeft size={18} />
              </button>

              <div className="td-top-titles">
                <div className="td-top-title-row">
                  <strong className="k-truncate td-work-title">
                    {work?.title ?? '放映厅'}
                    {currentEp
                      ? ` · S${currentEp.seasonNumber}E${String(currentEp.episodeNumber).padStart(2, '0')} ${currentEp.title}`
                      : ''}
                  </strong>
                  {(plan?.chapters?.length ?? 0) > 0 && (
                    <button
                      type="button"
                      className="td-chapter-pill player-desktop-only motion-press"
                      onClick={() => openCompanionAt('chapters')}
                      title="打开章节目录"
                    >
                      <span className="k-truncate">{activeChapter?.title || `共 ${plan?.chapters.length} 章`}</span>
                      <ChevronDown size={12} />
                    </button>
                  )}
                </div>
                <div className="k-nums k-truncate td-top-meta">
                  {plan?.nerdStats.pathLabel ?? '准备就绪'} · 预计 {endsAt} 结束
                </div>
              </div>
            </div>

            <div className="td-top-actions">
              {work?.kind === 'series' && (
                <button
                  type="button"
                  className={`td-top-pill player-desktop-only motion-press ${drawerOpen && drawerTab === 'episodes' ? 'is-active' : ''}`}
                  onClick={() => openCompanionAt('episodes')}
                  title="切换季与分集"
                >
                  <ListVideo size={14} /> 选集
                </button>
              )}
              <button
                type="button"
                className={`td-top-pill player-desktop-only motion-press ${nerdOpen ? 'is-active' : ''}`}
                onClick={() => setNerdOpen((n) => !n)}
                title="技术信息浮层 (I)"
              >
                <Activity size={14} /> Stats
              </button>
              <button
                type="button"
                className={`td-top-pill player-desktop-only motion-press ${drawerOpen ? 'is-active' : ''}`}
                onClick={() => {
                  setQuickTracksOpen(false);
                  setDockMenuOpen(false);
                  setDrawerOpen((o) => !o);
                }}
                title="展开/收起影院浮层边栏 (S)"
              >
                <PanelRight size={14} /> 边栏
              </button>
              <button
                type="button"
                className="td-top-pill td-lock-top-btn motion-press"
                onClick={() => setLocked(true)}
                title="锁定触控防误触"
                aria-label="锁屏防误触"
              >
                <Lock size={14} />
              </button>
              {isMobileViewport && (
                <button
                  ref={mobileSettingsBtnRef}
                  type="button"
                  className="td-top-back motion-press"
                  onClick={() => {
                    setQuickTracksOpen(false);
                    setDrillPage('root');
                    setDockMenuOpen((o) => !o);
                  }}
                  aria-label="播放设置"
                >
                  <Settings2 size={18} />
                </button>
              )}
            </div>
          </div>

          {/* Mobile Center Touch Transport (44–52px targets, only visible when chrome is awake) */}
          {isMobileViewport && !planLoading && !planError && (
            <div
              className="td-mobile-center-controls"
              onPointerDown={(e) => e.stopPropagation()}
              onPointerUp={(e) => e.stopPropagation()}
            >
              <button
                type="button"
                className="td-mobile-jump-btn motion-press"
                onClick={() => {
                  bumpChrome();
                  void jumpTo(curSecRef.current - 10);
                }}
                aria-label="快退 10 秒"
              >
                -10s
              </button>
              <button
                type="button"
                className="td-mobile-play-btn motion-press"
                onClick={() => togglePlay(false)}
                aria-label={playing ? '暂停' : '播放'}
              >
                {playing ? (
                  <Pause size={22} fill="currentColor" stroke="none" />
                ) : (
                  <Play size={22} fill="currentColor" stroke="none" style={{ marginLeft: 2 }} />
                )}
              </button>
              <button
                type="button"
                className="td-mobile-jump-btn motion-press"
                onClick={() => {
                  bumpChrome();
                  void jumpTo(curSecRef.current + 10);
                }}
                aria-label="快进 10 秒"
              >
                +10s
              </button>
            </div>
          )}

          {/* Nerd Stats HUD (Shortcut I) */}
          {nerdOpen && plan && (
            <div
              className="nerd-stats-hud"
              onPointerDown={(e) => e.stopPropagation()}
              onPointerUp={(e) => e.stopPropagation()}
            >
              <div style={{ display: 'flex', justifyContent: 'space-between', paddingBottom: 8, marginBottom: 8, borderBottom: '1px solid var(--k-hairline)' }}>
                <strong>Nerd Stats · 播放管线</strong>
                <span className="k-mono" style={{ color: 'var(--k-success)' }}>{plan.nerdStats.gateway}</span>
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '6px 12px', color: 'var(--k-text-2)' }}>
                <span>播放路径</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>
                  <BlurSwap swapKey={plan.nerdStats.pathLabel}>{plan.nerdStats.pathLabel}</BlurSwap>
                </span>
                <span>硬件引擎</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{plan.nerdStats.engine}</span>
                <span>实时码率</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{plan.nerdStats.bitrate}</span>
                <span>缓冲水位</span>
                <span className="k-mono" style={{ textAlign: 'right', color: 'var(--k-success)' }}>{bufferedSec.toFixed(1)} s</span>
                <span>音频处理</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>
                  {iosNativeFallback ? '原生降级' : `${nightComp ? '深夜压缩 ' : '直通 '}${gainPct}%`}
                </span>
                <span>睡眠定时</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>
                  {sleepMode === 'off' ? '关闭' : sleepMode === 'ep_end' ? '本集播完停' : `${sleepMode} 分钟`}
                </span>
              </div>
            </div>
          )}

          {/* Contextual Floating Pills (Return Previous Position + Skip OP/ED + Auto-Next) — yields cleanly during timeline hover */}
          <div
            className={`player-float-pills ${timelineHovering ? 'is-yielding' : ''}`}
            onPointerEnter={(e) => {
              if (e.pointerType === 'mouse' && !isMobileViewport) chromeHoverRef.current = true;
            }}
            onPointerLeave={(e) => {
              if (e.pointerType === 'mouse') {
                chromeHoverRef.current = false;
                scheduleAutoHide();
              }
            }}
            onPointerDown={(e) => e.stopPropagation()}
            onPointerUp={(e) => e.stopPropagation()}
          >
            {prevSec != null ? (
              <button
                type="button"
                className="td-context-pill motion-press"
                onClick={() => {
                  const back = prevSec;
                  setPrevSec(null);
                  void jumpTo(back, false);
                  flashHudPill(`已返回 ${fmtTime(back, totalSec >= 3600)}`);
                }}
              >
                <RotateCcw size={13} /> 返回 <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{fmtTime(prevSec, totalSec >= 3600)}</span>
              </button>
            ) : (
              <span />
            )}

            <div style={{ display: 'flex', gap: 8, pointerEvents: 'auto' }}>
              {activeChapter && (activeChapter.kind === 'op' || activeChapter.kind === 'ed') && (
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  style={{ height: 34, padding: '0 14px', fontSize: 12 }}
                  onClick={() => void jumpTo(activeChapter.endSec)}
                >
                  <SkipForward size={13} /> {activeChapter.kind === 'op' ? '跳过片头' : '跳过片尾'}
                </button>
              )}
              {showQuickSkip85 && (
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  style={{ height: 34, padding: '0 14px', fontSize: 12 }}
                  onClick={() => void jumpTo(curSec + 85)}
                >
                  <SkipForward size={13} /> 跳过片头 +85s
                </button>
              )}
              {autoNextCountdown != null && nextEp && workId && (
                <div className="td-autonext-card">
                  {insertedSp && (
                    <button
                      type="button"
                      className="k-btn-glass"
                      style={{ height: 30, fontSize: 11.5 }}
                      onClick={() => navigate({ page: 'player', id: workId, episodeId: insertedSp.id, startSec: 0 })}
                    >
                      先看 SP：{insertedSp.title}
                    </button>
                  )}
                  <button
                    type="button"
                    className="k-btn-ivory"
                    style={{ height: 30, padding: '0 14px', fontSize: 12 }}
                    onClick={() => navigate({ page: 'player', id: workId, episodeId: nextEp.id, startSec: 0 })}
                  >
                    下一集 E{nextEp.episodeNumber} ({autoNextCountdown}s)
                  </button>
                </div>
              )}
            </div>
          </div>

          {/* Desktop Centered Floating Theater Dock (Concept B · 精简影院坞) */}
          <div
            className="td-dock-wrap"
            onPointerEnter={(e) => {
              if (e.pointerType === 'mouse' && !isMobileViewport) chromeHoverRef.current = true;
            }}
            onPointerLeave={(e) => {
              if (e.pointerType === 'mouse') {
                chromeHoverRef.current = false;
                scheduleAutoHide();
              }
            }}
            onPointerDown={(e) => e.stopPropagation()}
            onPointerUp={(e) => e.stopPropagation()}
          >
            <div className="td-dock">
              <PlayerTimeline
                curSec={curSec}
                totalSec={totalSec}
                bufferedEndSec={bufferedEndSec}
                chapters={plan?.chapters ?? []}
                highlights={workHighlights}
                spriteCues={spriteCues}
                disabled={locked || isChromeHidden}
                onScrubStart={() => setScrubbing(true)}
                onScrubMove={(sec) => setCurSec(sec)}
                onScrubCommit={(sec, prev) => {
                  setScrubbing(false);
                  if (prev != null && Math.abs(sec - prev) > 3) setPrevSec(prev);
                  void jumpTo(sec, false);
                }}
                onScrubCancel={() => setScrubbing(false)}
                onHoverChange={setTimelineHovering}
              />

              <div className="td-dock-row">
                {/* Left Group: Play/Pause + Hover-Expanding Volume + Time */}
                <div className="td-dock-group">
                  <button
                    type="button"
                    className="td-play-btn motion-press"
                    onClick={() => togglePlay(false)}
                    aria-label={playing ? '暂停' : '播放'}
                  >
                    {playing ? (
                      <Pause size={16} fill="currentColor" stroke="none" />
                    ) : (
                      <Play size={16} fill="currentColor" stroke="none" style={{ marginLeft: 1 }} />
                    )}
                  </button>

                  <div
                    className="td-vol-cluster player-desktop-only"
                    onWheel={(e) => {
                      e.preventDefault();
                      adjustVolume(e.deltaY < 0 ? 0.05 : -0.05);
                    }}
                  >
                    <button
                      type="button"
                      className="td-vol-btn motion-press"
                      onClick={toggleMute}
                      title={muted ? '取消静音 (M)' : `音量 ${Math.round(volume * 100)}% (M)`}
                      aria-label={muted ? '取消静音' : '静音'}
                    >
                      {volIcon}
                    </button>
                    <div className="td-vol-slider-wrap">
                      <input
                        type="range"
                        min={0}
                        max={100}
                        step={2}
                        value={muted ? 0 : Math.round(volume * 100)}
                        onChange={(e) => {
                          const next = Number(e.target.value) / 100;
                          setMuted(next === 0);
                          setVolume(next);
                        }}
                        className="k-slider"
                        aria-label="音量"
                      />
                    </div>
                  </div>

                  <span className="k-mono td-time-readout">
                    {fmtTime(curSec, totalSec >= 3600)}{' '}
                    <span className="td-time-total">/ {fmtTime(totalSec, totalSec >= 3600)}</span>
                  </span>
                </div>

                {/* Right Group (精简影院坞): ★ 记高光 + 💬 字幕/音轨 + ⚙ 级联菜单 + ⛶ 全屏 */}
                <div className="td-dock-group">
                  <button
                    type="button"
                    className="td-dock-gold-btn player-desktop-only motion-press"
                    onClick={() => void openCaptureDialog()}
                    title="定格原画高光 (N)"
                  >
                    <Bookmark size={13} fill="currentColor" /> 记高光
                  </button>

                  <button
                    ref={tracksBtnRef}
                    type="button"
                    className={`td-dock-btn player-desktop-only motion-press ${quickTracksOpen ? 'is-active' : ''}`}
                    onClick={() => {
                      setDockMenuOpen(false);
                      setQuickTracksOpen((o) => !o);
                    }}
                    title="字幕与音轨快选 (C 快速开关)"
                  >
                    <Subtitles size={15} />
                    <span>字幕</span>
                  </button>

                  <button
                    ref={dockMenuBtnRef}
                    type="button"
                    className={`td-dock-btn player-desktop-only motion-press ${dockMenuOpen ? 'is-active' : ''}`}
                    onClick={() => {
                      setQuickTracksOpen(false);
                      setDrillPage('root');
                      setDockMenuOpen((o) => !o);
                    }}
                    title="画质、倍速、音轨、字幕与夜间控制"
                  >
                    <Settings2 size={15} />
                    <span className="k-mono">{plan?.tier ?? 'L1'} · {SPEEDS[speedIdx]}x</span>
                  </button>

                  <button
                    type="button"
                    className={`td-dock-icon-btn motion-press ${isDesktopFs || mobileFs ? 'is-active' : ''}`}
                    onClick={() => void toggleFullscreen()}
                    title="切换全屏 (F)"
                    aria-label="切换全屏"
                  >
                    {isDesktopFs || mobileFs ? <Minimize2 size={16} /> : <Maximize2 size={16} />}
                  </button>
                </div>
              </div>
            </div>
          </div>

          {/* Desktop Always-Overlay Translucent Companion Sidebar (NEVER squishes video!) */}
          <PlayerCompanionDrawer
            mode="overlay"
            open={drawerOpen && (!isMobileViewport || mobileFs)}
            activeTab={drawerTab}
            onChangeTab={setDrawerTab}
            onClose={() => setDrawerOpen(false)}
            work={work}
            activeEpisodeId={activeEpisodeId}
            curSec={curSec}
            totalSec={totalSec}
            cues={cues}
            subOffset={subOffset}
            followCues={followCues}
            onToggleFollowCues={(next) => {
              setFollowCues(next);
              savePlayerPrefs({ followCues: next });
            }}
            selectedLineIds={selectedLineIds}
            onToggleLineSelect={(id) =>
              setSelectedLineIds((prev) =>
                prev.includes(id) ? prev.filter((x) => x !== id) : prev.length < 6 ? [...prev, id] : prev,
              )
            }
            onClearLineSelection={() => setSelectedLineIds([])}
            onOpenStitch={() => setStitchOpen(true)}
            onJumpTo={(sec) => void jumpTo(sec)}
            onAlignSubToFrame={(lineSec) => {
              const delta = Number((curSec - lineSec).toFixed(2));
              void persistOffset(delta);
              notify(`已所见即对齐字幕偏移：${delta >= 0 ? '+' : ''}${delta}s（已持久化）`);
            }}
            onNudgeSubOffset={(nextOff) => void persistOffset(nextOff)}
            highlights={workHighlights}
            onOpenCapture={() => void openCaptureDialog()}
            chapters={plan?.chapters ?? []}
            onSelectEpisode={handleSelectEpisode}
          />
        </div>

        {/* Mobile Portrait Quick Action Strip (44px touch targets) + Native Below-Video 4-Tab Panel */}
        <div className="player-mobile-under">
          <div className="td-mobile-action-strip">
            <button
              type="button"
              className="td-mobile-gold-btn motion-press"
              onClick={() => void openCaptureDialog()}
            >
              <Bookmark size={14} fill="currentColor" /> 记高光
            </button>
            <div className="td-mobile-action-right">
              <button
                ref={mobileTracksBtnRef}
                type="button"
                className="td-mobile-chip-btn motion-press"
                onClick={() => {
                  setDockMenuOpen(false);
                  setQuickTracksOpen(true);
                }}
              >
                <Subtitles size={14} /> 字幕({plan?.subtitles?.length ?? 0})
              </button>
              <button
                type="button"
                className="td-mobile-chip-btn k-mono motion-press"
                onClick={() => {
                  setQuickTracksOpen(false);
                  setDrillPage('speed');
                  setDockMenuOpen(true);
                }}
              >
                {SPEEDS[speedIdx]}x
              </button>
            </div>
          </div>

          <PlayerCompanionDrawer
            mode="mobile-inline"
            open={isMobileViewport && !mobileFs}
            activeTab={mobileTab}
            onChangeTab={setMobileTab}
            work={work}
            activeEpisodeId={activeEpisodeId}
            curSec={curSec}
            totalSec={totalSec}
            cues={cues}
            subOffset={subOffset}
            followCues={followCues}
            onToggleFollowCues={(next) => {
              setFollowCues(next);
              savePlayerPrefs({ followCues: next });
            }}
            selectedLineIds={selectedLineIds}
            onToggleLineSelect={(id) =>
              setSelectedLineIds((prev) =>
                prev.includes(id) ? prev.filter((x) => x !== id) : prev.length < 6 ? [...prev, id] : prev,
              )
            }
            onClearLineSelection={() => setSelectedLineIds([])}
            onOpenStitch={() => setStitchOpen(true)}
            onJumpTo={(sec) => void jumpTo(sec)}
            onAlignSubToFrame={(lineSec) => {
              const delta = Number((curSec - lineSec).toFixed(2));
              void persistOffset(delta);
              notify(`已所见即对齐字幕偏移：${delta >= 0 ? '+' : ''}${delta}s（已持久化）`);
            }}
            onNudgeSubOffset={(nextOff) => void persistOffset(nextOff)}
            highlights={workHighlights}
            onOpenCapture={() => void openCaptureDialog()}
            chapters={plan?.chapters ?? []}
            onSelectEpisode={handleSelectEpisode}
            nightProps={nightControlProps}
          />
        </div>
      </div>

      {/* L2 Quick Subtitles & Audio Popover / Mobile Bottom Sheet */}
      <AnchoredPopover
        open={quickTracksOpen}
        onClose={() => setQuickTracksOpen(false)}
        anchorRef={isMobileViewport ? mobileTracksBtnRef : tracksBtnRef}
        placement="top"
        align="right"
        width={344}
        gap={54}
        sheetTitle="字幕与音轨"
      >
        <QuickTracksPanel
          plan={plan}
          activeAudioId={activeAudioId}
          subId={subId}
          secondarySubId={secondarySubId}
          subScale={subScale}
          subOffset={subOffset}
          onSelectAudio={(id, label) => {
            setReqAudioId(id);
            notify(`音轨切换：${label}`);
          }}
          onSelectSub={handleSelectSubtitle}
          onSelectSecondarySub={(id) => {
            secondarySubDirtyRef.current = true;
            setSecondarySubId(id);
          }}
          onChangeSubScale={(sz) => {
            setSubScale(sz);
            savePlayerPrefs({ subScale: sz });
          }}
          onNudgeSubOffset={(nextOff) => void persistOffset(nextOff)}
        />
      </AnchoredPopover>

      {/* L2 Apple TV / IINA Cascade Drill-Down Settings Popover / Mobile Bottom Sheet */}
      <AnchoredPopover
        open={dockMenuOpen}
        onClose={() => {
          setDockMenuOpen(false);
          setDrillPage('root');
        }}
        anchorRef={isMobileViewport ? mobileSettingsBtnRef : dockMenuBtnRef}
        placement="top"
        align="right"
        width={344}
        gap={54}
        sheetTitle="播放控制"
      >
        <TheaterDrillMenu
          {...nightControlProps}
          plan={plan}
          activeQuality={activeQuality}
          activeAudioId={activeAudioId}
          subId={subId}
          secondarySubId={secondarySubId}
          subScale={subScale}
          subOffset={subOffset}
          speedIdx={speedIdx}
          fitIdx={fitIdx}
          drillPage={drillPage}
          drillDir={drillDir}
          onChangeDrillPage={(page, dir) => {
            setDrillDir(dir);
            setDrillPage(page);
          }}
          onSelectQuality={(id, label) => {
            setReqQuality(id);
            notify(`正在切换清晰度：${label}`);
          }}
          onSelectAudio={(id, label) => {
            setReqAudioId(id);
            notify(`音轨切换：${label}`);
          }}
          onSelectSub={handleSelectSubtitle}
          onSelectSecondarySub={(id) => {
            secondarySubDirtyRef.current = true;
            setSecondarySubId(id);
          }}
          onChangeSubScale={(sz) => {
            setSubScale(sz);
            savePlayerPrefs({ subScale: sz });
          }}
          onNudgeSubOffset={(nextOff) => void persistOffset(nextOff)}
          onSelectSpeedIdx={setSpeedIdx}
          onSelectFitIdx={setFitIdx}
          onStepFrame={stepFrame}
          onTogglePiP={() => void togglePiP()}
          hideRootTitle={isMobileViewport}
          onOpenShortcuts={() => {
            setDockMenuOpen(false);
            setShortcutsOpen(true);
          }}
        />
      </AnchoredPopover>

      {/* L4 5-Frame HDR->SDR Filmstrip Capture Workbench */}
      <WorkbenchDialog open={captureOpen} onClose={() => setCaptureOpen(false)} wide>
        <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <div>
              <h3 style={{ fontSize: 15.5, fontWeight: 600 }}>定格原画高光 · 5 帧胶片微调</h3>
              <p style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                已暂停放映 · 服务端单次原件抽帧并自动执行 HDR → SDR 色调映射 · 可按 , / . 键微调
              </p>
            </div>
            <button type="button" className="k-btn-icon" onClick={() => setCaptureOpen(false)} aria-label="关闭">
              <X size={15} />
            </button>
          </div>

          <div style={{ position: 'relative', aspectRatio: '16 / 9', borderRadius: 12, overflow: 'hidden', background: '#000', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            {captureLoading ? (
              <div style={{ display: 'inline-flex', alignItems: 'center', gap: 8, fontSize: 13, color: 'var(--k-text-2)' }}>
                <Loader2 size={15} className="td-spin" /> 正在从原件抽取 5 帧胶片（自动 HDR→SDR）…
              </div>
            ) : captureFrames[captureIdx] ? (
              <img src={captureFrames[captureIdx].url} alt="" style={{ width: '100%', height: '100%', objectFit: 'contain' }} />
            ) : null}
            <span className="k-mono" style={{ position: 'absolute', top: 10, left: 10, padding: '3px 8px', borderRadius: 6, background: 'rgba(0,0,0,0.72)', color: 'var(--k-gold)', fontSize: 12 }}>
              {fmtTime((captureFrames[captureIdx]?.tsMs ?? captureSnapSec * 1000) / 1000, totalSec >= 3600)} ·{' '}
              {captureIdx - 2 >= 0 ? `+${captureIdx - 2}f` : `${captureIdx - 2}f`}
            </span>
            {captureBurnSub && nearestLine && (
              <div className="hl-quote-overlay">
                <div style={{ fontSize: 15, color: 'var(--k-quote-ink)' }}>{nearestLine.zh}</div>
                {nearestLine.en && <div style={{ fontSize: 12, color: 'var(--k-quote-sub)', marginTop: 2 }}>{nearestLine.en}</div>}
              </div>
            )}
          </div>

          {captureFrames.length > 0 && (
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: 8 }}>
              {captureFrames.map((f, idx) => (
                <button
                  key={f.delta}
                  type="button"
                  className="motion-press"
                  style={{
                    position: 'relative',
                    aspectRatio: '16 / 9',
                    borderRadius: 8,
                    overflow: 'hidden',
                    boxShadow: captureIdx === idx ? '0 0 0 2px var(--k-gold)' : '0 0 0 1px var(--k-hairline)',
                  }}
                  onClick={() => setCaptureIdx(idx)}
                >
                  <img src={f.url} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
                  <span className="k-mono" style={{ position: 'absolute', right: 5, bottom: 3, fontSize: 11, textShadow: '0 1px 4px #000' }}>
                    {f.delta === 0 ? '0' : f.delta > 0 ? `+${f.delta}` : f.delta}
                  </span>
                </button>
              ))}
            </div>
          )}

          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12.5 }}>
            <span style={{ color: 'var(--k-text-2)' }}>截图字幕合成</span>
            <button type="button" className="preset-chip is-active" style={{ height: 32 }} onClick={() => setCaptureBurnSub((v) => !v)}>
              {captureBurnSub ? '合成当前双语字幕' : '保留纯原画画面'}
            </button>
          </div>

          <input
            type="text"
            className="k-input"
            placeholder="写一句观影批注（可选）…"
            value={captureNote}
            onChange={(e) => setCaptureNote(e.target.value)}
          />

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
            <button type="button" className="k-btn-ghost" onClick={() => setCaptureOpen(false)}>取消</button>
            <button type="button" className="k-btn-ivory motion-press" disabled={captureSaving} onClick={() => void saveHighlight()}>
              {captureSaving ? '正在原画落盘…' : '保存高光'}
            </button>
          </div>
        </div>
      </WorkbenchDialog>

      {/* Keyboard Shortcuts Cheatsheet (?) */}
      <WorkbenchDialog open={shortcutsOpen} onClose={() => setShortcutsOpen(false)}>
        <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h3 style={{ fontSize: 15.5, fontWeight: 600 }}>放映厅快捷键</h3>
            <button type="button" className="k-btn-icon" onClick={() => setShortcutsOpen(false)} aria-label="关闭">
              <X size={15} />
            </button>
          </div>
          <div className="td-shortcuts-grid">
            {SHORTCUTS_LIST.map((item) => (
              <div key={item.keys} className="td-shortcut-row">
                <span className="k-mono td-shortcut-kbd">{item.keys}</span>
                <span style={{ color: 'var(--k-text-2)', fontSize: 12.5 }}>{item.desc}</span>
              </div>
            ))}
          </div>
        </div>
      </WorkbenchDialog>

      {/* Anti-binge gentle confirmation dialog */}
      <WorkbenchDialog open={bingePauseOpen} onClose={() => setBingePauseOpen(false)}>
        <div style={{ padding: 24, display: 'flex', flexDirection: 'column', gap: 14 }}>
          <h3 style={{ fontSize: 16, fontWeight: 600 }}>还在看吗？</h3>
          <p style={{ fontSize: 13, color: 'var(--k-text-2)', lineHeight: 1.6 }}>
            已连续自动连播 3 集且期间无交互，已暂停连播并释放 nas GPU，防止睡着后冲乱未看记录。
          </p>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
            <button type="button" className="k-btn-ghost" onClick={() => { setBingePauseOpen(false); goBack(); }}>今晚就到这</button>
            {nextEp && workId && (
              <button
                type="button"
                className="k-btn-ivory motion-press"
                onClick={() => {
                  setBingePauseOpen(false);
                  navigate({ page: 'player', id: workId, episodeId: nextEp.id, startSec: 0 });
                }}
              >
                继续播放下一集
              </button>
            )}
          </div>
        </div>
      </WorkbenchDialog>

      <DialogueStitchDialog
        open={stitchOpen}
        onClose={() => setStitchOpen(false)}
        workTitle={work?.title ?? 'Kino'}
        mediaId={plan?.mediaId}
        frames={cues
          .filter((l) => selectedLineIds.includes(l.id))
          .map((l) => ({
            stillUrl: work?.backdropUrl ?? '',
            zh: l.zh || l.text || '',
            en: l.en,
            sec: l.sec + subOffset,
          }))}
      />
    </div>
  );
}
