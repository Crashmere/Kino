import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import Hls from 'hls.js';
import JASSUB from 'jassub';
import {
  Activity,
  ArrowLeft,
  Bookmark,
  Check,
  ChevronLeft,
  ChevronRight,
  Lock,
  Maximize2,
  Moon,
  PanelRight,
  Pause,
  PictureInPicture2,
  Play,
  RotateCcw,
  Search,
  Settings2,
  SkipForward,
  Sparkles,
  Unlock,
  X,
} from 'lucide-react';
import { API_PREFIX, kinoApi } from '../api/client';
import { AnchoredPopover } from '../components/AnchoredPopover';
import { DialogueStitchDialog } from '../components/DialogueStitchDialog';
import { WorkbenchDialog } from '../components/WorkbenchDialog';
import { PlaybackLease } from '../core/lease';
import { BlurSwap, RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import { findSpriteAt, loadSpriteCues, type SpriteCue } from '../player/sprites';
import type { Episode, FrameStripItem, PlaybackPlan, SubtitleLine, Work } from '../types';

function fmtTime(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const r = s % 60;
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`;
}

function detectBrowserCaps() {
  if (typeof document === 'undefined') return { hevc: false, av1: false, hdr: false };
  const v = document.createElement('video');
  const hevc =
    v.canPlayType('video/mp4; codecs="hvc1.1.6.L120.90"') !== '' ||
    v.canPlayType('video/mp4; codecs="hev1.1.6.L120.90"') !== '';
  const av1 = v.canPlayType('video/mp4; codecs="av01.0.08M.08"') !== '';
  const hdr = typeof window !== 'undefined' && window.matchMedia?.('(dynamic-range: high)')?.matches;
  return { hevc, av1, hdr };
}

const FITS = [
  { id: 'fit', label: '适应 Fit' },
  { id: 'cover', label: '填充 Cover' },
  { id: 'crop219', label: '裁切 21:9' },
] as const;

const SPEEDS = [0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 3.0];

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

  const [workDetail, setWorkDetail] = useState<Work | null>(() => works.find((w) => w.id === workId) ?? null);
  const work = workDetail ?? works.find((w) => w.id === workId);

  const [plan, setPlan] = useState<PlaybackPlan | null>(null);
  const [planError, setPlanError] = useState<string | null>(null);
  const [planLoading, setPlanLoading] = useState(true);
  const [planNonce, setPlanNonce] = useState(0);
  const [sessionStopped, setSessionStopped] = useState(false);
  const sessionStoppedRef = useRef(false);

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

  const [playing, setPlaying] = useState(false);
  const [curSec, setCurSec] = useState<number>(startSec ?? 0);
  const [durationSec, setDurationSec] = useState<number>(0);
  const [bufferedSec, setBufferedSec] = useState<number>(0);
  const [prevSec, setPrevSec] = useState<number | null>(null);

  const [speedIdx, setSpeedIdx] = useState(2); // 1.0x
  // Separate user-requested track/quality from server-selected defaults to avoid double FFmpeg spawns
  const [reqQuality, setReqQuality] = useState<string>('');
  const [reqAudioId, setReqAudioId] = useState<string>('');
  const [reqSubForPlan, setReqSubForPlan] = useState<string | undefined>(undefined);
  const [fitIdx, setFitIdx] = useState(0);
  const [subId, setSubId] = useState<string>('');
  const [secondarySubId, setSecondarySubId] = useState<string>('');
  const secondarySubDirtyRef = useRef(false);
  const [subOffset, setSubOffset] = useState<number>(0);
  const subOffsetRef = useRef<number>(0);
  subOffsetRef.current = subOffset;

  const activeQuality = reqQuality || plan?.activeQuality || '';
  const activeAudioId = reqAudioId || plan?.selectedAudioId || '';

  // Real parsed cues for primary & secondary text subtitles
  const [cues, setCues] = useState<SubtitleLine[]>([]);
  const [secondaryCues, setSecondaryCues] = useState<SubtitleLine[]>([]);
  const [secondaryOffset, setSecondaryOffset] = useState<number>(0);
  const [spriteCues, setSpriteCues] = useState<SpriteCue[]>([]);

  // Night / Bedtime Linked Mode
  const [nightPreset, setNightPreset] = useState(false);
  const [nightComp, setNightComp] = useState(false);
  const [gainPct, setGainPct] = useState(100);
  const [dimPct, setDimPct] = useState(0);
  const [sleepMode, setSleepMode] = useState<'off' | '15' | '30' | '60' | 'ep_end'>('off');
  const sleepTimerRef = useRef<number | null>(null);

  // Chrome & Mode toggles
  const [nerdOpen, setNerdOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(true);
  const [drawerTab, setDrawerTab] = useState<'lines' | 'hl'>('lines');
  const [mobileTab, setMobileTab] = useState<'lines' | 'hl' | 'night'>('lines');
  const [isDesktopFs, setIsDesktopFs] = useState(false);
  const [mobileLandFs, setMobileLandFs] = useState(false);
  const [iosNativeFallback, setIosNativeFallback] = useState(false);
  const supportsWebkitFs =
    typeof HTMLVideoElement !== 'undefined' && 'webkitEnterFullscreen' in HTMLVideoElement.prototype;
  const [locked, setLocked] = useState(false);
  const [temp2x, setTemp2x] = useState(false);
  const [gestureText, setGestureText] = useState<string | null>(null);

  // Auto-next episode & anti-binge ("Are you still watching?")
  const [autoNextCountdown, setAutoNextCountdown] = useState<number | null>(null);
  const [bingePauseOpen, setBingePauseOpen] = useState(false);

  // Seekbar hover sprite preview & scrubbing
  const [hoverPct, setHoverPct] = useState<number | null>(null);
  const [scrubbing, setScrubbing] = useState(false);
  const scrubStartRef = useRef<number | null>(null);

  // Dialogue search & multi-select stitch
  const [subQuery, setSubQuery] = useState('');
  const [selectedLineIds, setSelectedLineIds] = useState<string[]>([]);
  const [stitchOpen, setStitchOpen] = useState(false);

  // N-key 5-frame real HDR->SDR filmstrip capture workbench (L4)
  const [captureOpen, setCaptureOpen] = useState(false);
  const [captureFrames, setCaptureFrames] = useState<FrameStripItem[]>([]);
  const [captureLoading, setCaptureLoading] = useState(false);
  const [captureIdx, setCaptureIdx] = useState(2); // center frame (delta 0)
  const [captureBurnSub, setCaptureBurnSub] = useState(false);
  const [captureNote, setCaptureNote] = useState('');
  const [captureSaving, setCaptureSaving] = useState(false);

  // L2 Popovers
  const [tracksOpen, setTracksOpen] = useState(false);
  const [nightOpen, setNightOpen] = useState(false);
  const tracksBtnRef = useRef<HTMLButtonElement>(null);
  const nightBtnRef = useRef<HTMLButtonElement>(null);
  const drawerTabsRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(drawerTabsRef, drawerTab);

  // Continuous played seconds tracker & completion guard (prevents post-completion 99% rewatch overwrite)
  const playedDeltaRef = useRef<number>(0);
  const completedThisSessionRef = useRef<boolean>(false);
  const flushInFlightRef = useRef<boolean>(false);
  const curSecRef = useRef<number>(curSec);
  curSecRef.current = curSec;
  const durationRef = useRef<number>(durationSec);
  durationRef.current = durationSec;

  // Fetch full work detail (for series episode list & Season 0 insertAfter hints)
  useEffect(() => {
    if (!workId) return;
    kinoApi.getWorkDetail(workId).then((r) => setWorkDetail(r.work)).catch(() => {});
  }, [workId]);

  const stopActiveSession = useCallback(() => {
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

  // Same-origin playback lease across tabs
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

  // Sync desktop native Fullscreen state
  useEffect(() => {
    const onFsChange = () => {
      setIsDesktopFs(Boolean(document.fullscreenElement));
    };
    document.addEventListener('fullscreenchange', onFsChange);
    return () => document.removeEventListener('fullscreenchange', onFsChange);
  }, []);

  // Determine current/next episode & optional Season 0 SP hint for series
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
    const sp = spEps.find((s) => s.insertAfter?.season === cur.seasonNumber && s.insertAfter.episode === cur.episodeNumber) ?? null;
    return { currentEp: cur, nextEp: next, insertedSp: sp };
  }, [work, episodeId, plan?.episodeId]);

  const activeEpisodeId = plan?.episodeId || episodeId || currentEp?.id || undefined;
  const activeEpisodeIdRef = useRef<string | undefined>(activeEpisodeId);
  activeEpisodeIdRef.current = activeEpisodeId;

  useEffect(() => {
    completedThisSessionRef.current = false;
  }, [workId, activeEpisodeId]);

  // Request playback plan (L1 / L1_EXPORT / L2 / L3) whenever work, episode, requested quality/audio/graphic sub, or re-plan nonce changes
  const activeSubObj = (plan?.subtitles ?? []).find((s) => s.id === subId);

  useEffect(() => {
    if (!workId) return;
    let cancelled = false;
    setPlanLoading(true);
    setPlanError(null);
    sessionStoppedRef.current = false;
    setSessionStopped(false);
    stopActiveSession();

    const initialStart = startSec ?? (work?.kind === 'series' ? currentEp?.progressSec ?? 0 : work?.activeProgressSec ?? 0);
    const resumeFrom = curSecRef.current > 2 ? curSecRef.current : initialStart;
    const planEpId = episodeId || activeEpisodeIdRef.current || (work?.kind === 'series' ? work.activeEpisodeId || undefined : undefined);

    kinoApi
      .planPlayback({
        workId,
        episodeId: planEpId,
        quality: reqQuality || undefined,
        audioTrackId: reqAudioId || undefined,
        subtitleId: reqSubForPlan,
        startSec: resumeFrom,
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
  }, [workId, episodeId, reqQuality, reqAudioId, reqSubForPlan, planNonce]);

  // Attach real video stream (Direct Play / L1 Export Reuse / fMP4 HLS via hls.js or native Safari HLS)
  useEffect(() => {
    const video = videoRef.current;
    if (!video || !plan) return;

    video.onloadedmetadata = null;
    if (hlsRef.current) {
      hlsRef.current.destroy();
      hlsRef.current = null;
    }

    if (plan.streamType === 'direct') {
      video.src = plan.streamUrl;
      video.onloadedmetadata = () => {
        if (plan.startSec > 1 && video.duration > plan.startSec + 2) {
          video.currentTime = plan.startSec;
        }
        video.play().catch(() => {});
      };
    } else {
      // fMP4 HLS (CMAF) with fatal network/media error recovery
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
        hls.loadSource(plan.streamUrl);
        hls.attachMedia(video);
        hls.on(Hls.Events.MANIFEST_PARSED, () => {
          video.play().catch(() => {});
        });
        hls.on(Hls.Events.FRAG_LOADED, () => {
          networkRetries = 0;
        });
        hls.on(Hls.Events.ERROR, (_ev, data) => {
          if (!data.fatal) return;
          if (data.type === Hls.ErrorTypes.NETWORK_ERROR && networkRetries < 3) {
            networkRetries += 1;
            hls.startLoad();
          } else if (data.type === Hls.ErrorTypes.MEDIA_ERROR && mediaRetries < 2) {
            mediaRetries += 1;
            hls.recoverMediaError();
          } else {
            hls.destroy();
            if (hlsRef.current === hls) hlsRef.current = null;
            setPlanError(`播放流中断（${data.details || data.type}），请返回重试或切换清晰度`);
          }
        });
        hlsRef.current = hls;
      } else if (video.canPlayType('application/vnd.apple.mpegurl')) {
        video.src = plan.streamUrl;
        video.play().catch(() => {});
      }
    }

    return () => {
      video.onloadedmetadata = null;
      if (hlsRef.current) {
        hlsRef.current.destroy();
        hlsRef.current = null;
      }
    };
  }, [plan]);

  // Session heartbeat every 15s (stops cleanly once lease yielded or sleep timer halts session)
  useEffect(() => {
    if (!plan?.sessionId || sessionStopped) return;
    const sid = plan.sessionId;
    const id = window.setInterval(() => {
      if (!sessionIdRef.current || sessionStoppedRef.current) return;
      void kinoApi.heartbeatSession(sid).catch(() => {});
    }, 15_000);
    return () => window.clearInterval(id);
  }, [plan?.sessionId, sessionStopped]);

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

  // Load primary subtitle cues & mount offline jassub (libass WASM) for ASS/SSA with readiness tracking & CJK fallback
  useEffect(() => {
    setJassubReady(false);
    const active = (plan?.subtitles ?? []).find((s) => s.id === subId);
    if (!plan || !active || active.format === 'PGS' || active.format === 'VOBSUB') {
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

    // Mount offline libass WASM for ASS/SSA unless user toggled iOS native fullscreen compatibility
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
        // Gracefully fall back to parsed DOM cue overlay if WASM worker fails to initialize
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

  // Sync live timeOffset to jassub across HLS base offset changes, seeks, and user subtitle nudges
  useEffect(() => {
    if (jassubRef.current) {
      const base = plan?.streamType === 'hls' ? hlsBaseOffset : 0;
      jassubRef.current.timeOffset = base - subOffset;
    }
  }, [hlsBaseOffset, subOffset, plan?.streamType, jassubReady]);

  // Load optional secondary subtitle cues (bilingual dual-SRT/VTT overlay)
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
    if (!nightComp && gainPct === 100 && !audioSourceRef.current) {
      return;
    }
    if (nightComp || gainPct !== 100) {
      ensureAudioGraph();
    }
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

  // Sync playback rate (normal speed or temporary hold-2x)
  useEffect(() => {
    if (videoRef.current) {
      videoRef.current.playbackRate = temp2x ? 2.0 : SPEEDS[speedIdx];
    }
  }, [speedIdx, temp2x]);

  // Persist progress periodically & on unmount (skipping post-completion >=85% flushes and concurrent races)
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
      if (!opts?.keepalive && flushInFlightRef.current) {
        return;
      }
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
        // Ignore transient network errors during progress flush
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

  // Flush final progress and release server FFmpeg session cleanly on tab close / refresh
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

  // Sleep Timer (15/30/60 min; ep_end handled on ended event & suppresses auto-next)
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

  // Seek helper (handles both direct HTML5 seek and HLS server keyframe restart)
  const jumpTo = useCallback(
    async (target: number) => {
      const clamped = Math.max(0, Math.min(durationRef.current || target, target));
      if (Math.abs(clamped - curSecRef.current) > 3) setPrevSec(curSecRef.current);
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
      // For HLS: if within already-transcoded range relative to hlsBaseOffset, seek locally; otherwise restart FFmpeg at keyframe
      const rel = clamped - hlsBaseOffsetRef.current;
      let inBuffered = false;
      for (let i = 0; i < video.buffered.length; i++) {
        if (rel >= video.buffered.start(i) - 1 && rel <= video.buffered.end(i) + 1) {
          inBuffered = true;
          break;
        }
      }
      if (inBuffered && rel >= 0) {
        video.currentTime = rel;
      } else if (plan.sessionId && !sessionStoppedRef.current) {
        try {
          await kinoApi.seekSession(plan.sessionId, clamped);
          updateHlsBaseOffset(clamped);
          if (hlsRef.current) {
            hlsRef.current.loadSource(`${plan.streamUrl}?r=${Date.now()}`);
          } else {
            video.src = `${plan.streamUrl}?r=${Date.now()}`;
          }
          video.play().catch(() => {});
        } catch {
          notify('拖动重定位失败');
        }
      } else if (sessionStoppedRef.current) {
        sessionStoppedRef.current = false;
        setSessionStopped(false);
        setPlanNonce((n) => n + 1);
      }
    },
    [plan, notify, updateHlsBaseOffset],
  );

  // React to startSec prop updates (e.g. jumping to another highlight inside the same playing work/episode)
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

  const togglePlay = useCallback(() => {
    const v = videoRef.current;
    if (!v) return;
    if (v.paused) {
      leaseRef.current?.claim(work?.title ?? 'Kino');
      if (sessionStoppedRef.current) {
        sessionStoppedRef.current = false;
        setSessionStopped(false);
        setPlanNonce((n) => n + 1);
        return;
      }
      v.play().catch(() => {});
    } else {
      v.pause();
    }
  }, [work?.title]);

  const stepFrame = useCallback(
    (dir: -1 | 1) => {
      const v = videoRef.current;
      if (v) v.pause();
      const fps = work?.media?.fps || 23.976;
      void jumpTo(curSecRef.current + dir * (1 / fps));
    },
    [work?.media?.fps, jumpTo],
  );

  // Open N-key 5-frame real HDR->SDR filmstrip capture dialog
  const openCaptureDialog = useCallback(async () => {
    videoRef.current?.pause();
    setCaptureOpen(true);
    setCaptureIdx(2);
    setCaptureFrames([]);
    if (!plan?.mediaId) return;
    setCaptureLoading(true);
    try {
      const res = await kinoApi.getFrameStrip(plan.mediaId, Math.round(curSecRef.current * 1000));
      setCaptureFrames(res.frames ?? []);
    } catch (e) {
      notify(e instanceof Error ? e.message : '抽帧预览失败');
    } finally {
      setCaptureLoading(false);
    }
  }, [plan?.mediaId, notify]);

  // Player Keyboard Shortcuts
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
      if (e.key === ' ') {
        e.preventDefault();
        togglePlay();
      } else if (e.key === ',') {
        stepFrame(-1);
      } else if (e.key === '.') {
        stepFrame(1);
      } else if (e.key.toLowerCase() === 'i') {
        setNerdOpen((n) => !n);
      } else if (e.key.toLowerCase() === 'n') {
        void openCaptureDialog();
      } else if (e.key === 'ArrowLeft') {
        void jumpTo(curSecRef.current - 10);
      } else if (e.key === 'ArrowRight' && !e.repeat) {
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
      if (!wasArmed || isTypingTarget() || locked || captureOpen || commandOpen || stitchOpen || bingePauseOpen) {
        return;
      }
      void jumpTo(curSecRef.current + 10);
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    return () => {
      if (holdRightTimer) window.clearTimeout(holdRightTimer);
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
    };
  }, [locked, captureOpen, commandOpen, stitchOpen, bingePauseOpen, temp2x, togglePlay, stepFrame, openCaptureDialog, jumpTo]);

  // Active chapter & OP/ED skip detection (zero-config)
  const activeChapter = useMemo(() => {
    const chaps = plan?.chapters ?? [];
    if (!chaps.length) return null;
    return chaps.find((c) => curSec >= c.startSec && curSec < c.endSec) ?? null;
  }, [plan?.chapters, curSec]);

  const showQuickSkip85 = !activeChapter && work?.kind === 'series' && curSec >= 5 && curSec <= 240;

  // Active text subtitle line (rendered for SRT/VTT or fallback automatically if jassub isn't ready)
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
    if (activeLine) return activeLine;
    const eff = curSec - subOffset;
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
  }, [activeLine, cues, curSec, subOffset]);

  const filteredLines = useMemo(() => {
    const q = subQuery.trim().toLowerCase();
    const list = q
      ? cues.filter((l) => l.zh.toLowerCase().includes(q) || l.en.toLowerCase().includes(q) || (l.text ?? '').toLowerCase().includes(q))
      : cues;
    return list.slice(0, 400);
  }, [cues, subQuery]);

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

  // Persist subtitle offset via API (what-you-see-is-aligned & fine nudge)
  const persistOffset = async (nextOffset: number) => {
    const rounded = Number(nextOffset.toFixed(2));
    setSubOffset(rounded);
    if (!subId) return;
    try {
      await kinoApi.patchSubtitle(subId, { offsetSec: rounded });
    } catch {
      // Ignore transient failure
    }
  };

  // Auto-next episode countdown near end of episode (suppressed by sleepMode === 'ep_end')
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

  const endsAt = (() => {
    const rate = SPEEDS[speedIdx];
    const remainSec = Math.max(0, ((durationSec || 3600) - curSec) / rate);
    const end = new Date(Date.now() + remainSec * 1000);
    return `${String(end.getHours()).padStart(2, '0')}:${String(end.getMinutes()).padStart(2, '0')}`;
  })();

  // Double-tap ±10s & Press-and-Hold 2.0x on video canvas
  const holdTimerRef = useRef<number | null>(null);
  const lastTapRef = useRef<number>(0);
  const onVideoPointerDown = () => {
    if (locked) return;
    holdTimerRef.current = window.setTimeout(() => setTemp2x(true), 320);
  };
  const clearHold = () => {
    if (holdTimerRef.current) window.clearTimeout(holdTimerRef.current);
    setTemp2x(false);
  };
  const onVideoPointerUp = (e: React.PointerEvent<HTMLDivElement>) => {
    const wasHold = temp2x;
    clearHold();
    if (locked || wasHold) return;
    const now = Date.now();
    if (now - lastTapRef.current < 280) {
      const rect = e.currentTarget.getBoundingClientRect();
      const rightSide = e.clientX - rect.left > rect.width / 2;
      void jumpTo(curSec + (rightSide ? 10 : -10));
      setGestureText(rightSide ? '快进 +10s »' : '« 快退 -10s');
      window.setTimeout(() => setGestureText(null), 650);
    } else {
      sessionStorage.setItem('kino_binge_count', '0');
    }
    lastTapRef.current = now;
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
    if (!v || !document.pictureInPictureEnabled) return;
    try {
      if (document.pictureInPictureElement) await document.exitPictureInPicture();
      else await v.requestPictureInPicture();
    } catch {
      notify('当前浏览器暂不支持画中画');
    }
  };

  const toggleFullscreen = useCallback(async () => {
    const el = containerRef.current;
    const isDesktop = typeof window !== 'undefined' && window.innerWidth > 960;
    if (isDesktop && el && typeof el.requestFullscreen === 'function' && document.fullscreenEnabled !== false) {
      try {
        if (document.fullscreenElement) {
          await document.exitFullscreen();
        } else {
          await el.requestFullscreen();
        }
        return;
      } catch {
        // Fall through to CSS fullscreen fallback
      }
    }
    setMobileLandFs((f) => !f);
  }, []);

  const toggleNativeIosFullscreen = () => {
    const v = videoRef.current as (HTMLVideoElement & { webkitEnterFullscreen?: () => void }) | null;
    if (!v || typeof v.webkitEnterFullscreen !== 'function') {
      return;
    }
    const next = !iosNativeFallback;
    setIosNativeFallback(next);
    if (next) {
      v.webkitEnterFullscreen();
      notify('已切入系统原生全屏兼容态（单轨 WebVTT 字幕 + 系统音频）');
    } else {
      notify('已切回网页容器全屏（支持 libass ASS 特效与 Web Audio 增益）');
    }
  };

  const saveHighlight = async () => {
    if (!workId || captureSaving) return;
    setCaptureSaving(true);
    const chosenTsMs = captureFrames[captureIdx]?.tsMs ?? Math.round(curSec * 1000);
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

  const hoveredSprite = hoverPct != null && durationSec > 0 ? findSpriteAt(spriteCues, hoverPct * durationSec) : null;

  const renderNightControls = () => (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14, fontSize: 12.5 }}>
      <div style={{ padding: 12, borderRadius: 12, background: 'var(--k-gold-soft)', border: '1px solid var(--k-gold-border)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
        <div>
          <div style={{ fontWeight: 600, color: '#fff' }}>一键夜间 / 躺看预设</div>
          <div style={{ fontSize: 11.5, color: 'var(--k-text-2)', marginTop: 2 }}>深夜响度压缩 + 柔和降亮 + 本集播完停</div>
        </div>
        <button type="button" className="motion-press" style={{ height: 32, padding: '0 13px', borderRadius: 999, fontWeight: 600, background: nightPreset ? 'var(--k-gold)' : 'rgba(255,255,255,0.14)', color: nightPreset ? '#141008' : '#fff', flexShrink: 0 }} onClick={toggleNightPreset}>
          {nightPreset ? '已开启' : '开启'}
        </button>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <div>
          <div style={{ fontWeight: 500 }}>深夜动态响度压缩</div>
          <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>Web Audio 抬升轻声对白，压低爆炸峰值</div>
        </div>
        <button type="button" style={{ height: 28, padding: '0 12px', borderRadius: 999, background: nightComp ? 'var(--k-accent)' : 'var(--k-surface-2)', color: '#fff', fontSize: 12 }} onClick={() => setNightComp((v) => !v)}>
          {nightComp ? '开' : '关'}
        </button>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between' }}>
          <span>Web Audio 音量增益</span>
          <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{gainPct}%</span>
        </div>
        <input type="range" min={100} max={300} step={10} value={gainPct} onChange={(e) => setGainPct(Number(e.target.value))} className="k-slider" />
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between' }}>
          <span>夜间画面柔和降亮</span>
          <span className="k-mono" style={{ color: 'var(--k-text-2)' }}>-{dimPct}%</span>
        </div>
        <input type="range" min={0} max={50} step={5} value={dimPct} onChange={(e) => setDimPct(Number(e.target.value))} className="k-slider" />
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <div style={{ fontWeight: 500 }}>睡眠定时（本集播完停将压制连播并释放 GPU）</div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
          {(
            [
              ['off', '关'],
              ['15', '15m'],
              ['30', '30m'],
              ['60', '60m'],
              ['ep_end', '本集播完停'],
            ] as const
          ).map(([id, label]) => (
            <button key={id} type="button" style={{ height: 30, padding: '0 11px', borderRadius: 999, fontSize: 12, background: sleepMode === id ? 'var(--k-ivory)' : 'var(--k-surface-2)', color: sleepMode === id ? 'var(--k-ivory-fg)' : 'var(--k-text-2)', fontWeight: sleepMode === id ? 600 : 500 }} onClick={() => setSleepMode(id)}>
              {label}
            </button>
          ))}
        </div>
      </div>
    </div>
  );

  const renderLinesContent = () => (
    <div style={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0 }}>
      <div style={{ padding: 12, display: 'flex', flexDirection: 'column', gap: 10, borderBottom: '1px solid var(--k-hairline)' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '0 12px', height: 36, borderRadius: 10, background: 'var(--k-surface-2)' }}>
          <Search size={14} color="var(--k-text-3)" />
          <input
            type="text"
            value={subQuery}
            onChange={(e) => setSubQuery(e.target.value)}
            placeholder="搜索本片全量中英台词，点词跳播…"
            style={{ flex: 1, background: 'transparent', border: 0, fontSize: 12.5, color: '#fff' }}
          />
        </div>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12 }}>
          <span style={{ color: 'var(--k-text-2)' }}>
            字幕偏移：<strong className="k-mono" style={{ color: '#fff' }}>{subOffset >= 0 ? `+${subOffset.toFixed(1)}` : subOffset.toFixed(1)}s</strong>
          </span>
          <div style={{ display: 'inline-flex', gap: 4 }}>
            {[-0.5, -0.1, 0.1, 0.5].map((d) => (
              <button key={d} type="button" className="k-mono motion-press" style={{ padding: '3px 7px', borderRadius: 6, background: 'rgba(255,255,255,0.08)', fontSize: 11.5 }} onClick={() => void persistOffset(subOffset + d)}>
                {d > 0 ? `+${d}` : d}
              </button>
            ))}
          </div>
        </div>
      </div>

      <div style={{ flex: 1, overflowY: 'auto', padding: 10, display: 'flex', flexDirection: 'column', gap: 6 }}>
        {filteredLines.length === 0 ? (
          <div style={{ padding: 24, textAlign: 'center', fontSize: 12.5, color: 'var(--k-text-3)' }}>
            {cues.length === 0 ? '当前影片暂无可检索的文本字幕' : '未匹配到相关台词'}
          </div>
        ) : (
          filteredLines.map((line) => {
            const isCurrent = Math.abs(line.sec + subOffset - curSec) < 3;
            const isSel = selectedLineIds.includes(line.id);
            return (
              <div key={line.id} className={`player-line-row ${isCurrent ? 'is-current' : isSel ? 'is-selected' : ''}`}>
                <button
                  type="button"
                  aria-label="选择台词用于拼接长图"
                  className={`k-checkbox ${isSel ? 'is-checked' : ''}`}
                  style={{ marginTop: 2, flexShrink: 0 }}
                  onClick={() =>
                    setSelectedLineIds((prev) => (prev.includes(line.id) ? prev.filter((x) => x !== line.id) : prev.length < 6 ? [...prev, line.id] : prev))
                  }
                >
                  {isSel && <Check size={11} strokeWidth={3} />}
                </button>
                <div style={{ flex: 1, minWidth: 0 }}>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                    <button type="button" className="k-mono" style={{ fontSize: 11.5, color: 'var(--k-gold)' }} onClick={() => void jumpTo(line.sec + subOffset)}>
                      {fmtTime(line.sec)}
                    </button>
                    <button
                      type="button"
                      className="player-align-btn motion-press"
                      onClick={() => {
                        const delta = Number((curSec - line.sec).toFixed(2));
                        void persistOffset(delta);
                        notify(`已所见即对齐字幕偏移：${delta >= 0 ? '+' : ''}${delta}s（已持久化）`);
                      }}
                    >
                      对齐到此帧
                    </button>
                  </div>
                  <button type="button" style={{ display: 'block', width: '100%', textAlign: 'left', marginTop: 4 }} onClick={() => void jumpTo(line.sec + subOffset)}>
                    <div style={{ fontSize: 12.5, color: '#fff', lineHeight: 1.45 }}>{line.zh || line.text}</div>
                    {line.en && <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 2 }}>{line.en}</div>}
                  </button>
                </div>
              </div>
            );
          })
        )}
      </div>

      {selectedLineIds.length >= 2 && (
        <div style={{ padding: '10px 12px', borderTop: '1px solid var(--k-hairline-strong)', background: '#141822', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
          <span style={{ fontSize: 12 }}>
            已选 <strong style={{ color: 'var(--k-gold)' }}><RollingNumber value={selectedLineIds.length} /></strong> 句台词
          </span>
          <button type="button" className="k-btn-ivory motion-press" style={{ height: 32, padding: '0 13px', fontSize: 12 }} onClick={() => setStitchOpen(true)}>
            <Sparkles size={12} /> 直出拼接长图
          </button>
        </div>
      )}
    </div>
  );

  const renderHighlightsList = () => (
    <div style={{ flex: 1, overflowY: 'auto', padding: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
      {workHighlights.length === 0 ? (
        <div style={{ padding: 24, textAlign: 'center', fontSize: 12.5, color: 'var(--k-text-3)' }}>按 N 键定格画面即可保存原画高光</div>
      ) : (
        workHighlights.map((h) => (
          <button key={h.id} type="button" className="player-hl-row" onClick={() => void jumpTo(h.timestampSec)}>
            <img src={h.stillUrl} alt="" style={{ width: 84, height: 48, objectFit: 'cover', borderRadius: 6, flexShrink: 0 }} />
            <div style={{ minWidth: 0, flex: 1 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11.5 }}>
                <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{fmtTime(h.timestampSec)}</span>
                <span style={{ color: 'var(--k-text-3)' }}>跳回</span>
              </div>
              <div className="k-truncate" style={{ fontSize: 12.5, color: '#fff', marginTop: 3 }}>{h.quoteZh || h.note}</div>
              <div className="k-truncate" style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 2 }}>{h.note}</div>
            </div>
          </button>
        ))
      )}
    </div>
  );

  const totalSec = Math.max(1, durationSec || (work?.runtimeMin ?? 0) * 60 || 1);

  return (
    <div
      ref={containerRef}
      className={`player-root ${locked ? 'is-locked' : ''} ${mobileLandFs ? 'is-mobile-landscape' : ''} ${nightOpen || tracksOpen ? 'has-popover-open' : ''}`}
    >
      <div className="player-stage-col">
        <div className="player-viewport" onPointerDown={onVideoPointerDown} onPointerUp={onVideoPointerUp} onPointerLeave={clearHold}>
          <video
            ref={videoRef}
            playsInline
            crossOrigin="anonymous"
            className="player-frame-img"
            data-fit={FITS[fitIdx].id}
            style={{ filter: `brightness(${1 - dimPct / 100})` }}
            onPlay={() => {
              setPlaying(true);
              leaseRef.current?.claim(work?.title ?? 'Kino');
            }}
            onPause={(e) => {
              setPlaying(false);
              if (!e.currentTarget.ended) {
                void flushProgressRef.current();
              }
            }}
            onTimeUpdate={(e) => {
              if (scrubbing) return;
              const v = e.currentTarget;
              const realSec = (plan?.streamType === 'hls' ? hlsBaseOffsetRef.current : 0) + v.currentTime;
              setCurSec(realSec);
              if (v.buffered.length > 0) {
                const bufEnd = v.buffered.end(v.buffered.length - 1);
                setBufferedSec(Math.max(0, bufEnd - v.currentTime));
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

          {planLoading && (
            <div style={{ position: 'absolute', zIndex: 25, padding: '10px 18px', borderRadius: 12, background: 'rgba(0,0,0,0.75)', fontSize: 13 }}>
              正在协商播放管线（L1 / L2 / RTX 3070 L3）…
            </div>
          )}
          {planError && (
            <div style={{ position: 'absolute', zIndex: 25, padding: '16px 22px', borderRadius: 14, background: 'rgba(18,12,14,0.92)', border: '1px solid var(--k-danger)', textAlign: 'center', maxWidth: 420 }}>
              <div style={{ fontWeight: 600, color: 'var(--k-danger-text)' }}>无法启动播放</div>
              <div style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 6 }}>{planError}</div>
              <button type="button" className="k-btn-ivory" style={{ marginTop: 12, height: 34 }} onClick={goBack}>返回详情</button>
            </div>
          )}

          {/* Top Bar */}
          <div className="player-top-bar" onPointerDown={(e) => e.stopPropagation()}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 12, minWidth: 0 }}>
              <button
                type="button"
                className="k-btn-icon motion-press"
                style={{ width: 38, height: 38 }}
                onClick={() => {
                  void flushProgress();
                  stopActiveSession();
                  if (workId) void refreshWork(workId);
                  goBack();
                }}
                aria-label="返回"
              >
                <ArrowLeft size={17} />
              </button>
              <div style={{ minWidth: 0 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <strong className="k-truncate" style={{ fontSize: 15 }}>
                    {work?.title ?? '放映厅'}
                    {currentEp ? ` · S${currentEp.seasonNumber}E${String(currentEp.episodeNumber).padStart(2, '0')} ${currentEp.title}` : ''}
                  </strong>
                  {activeChapter?.title && (
                    <span className="player-desktop-only" style={{ padding: '2px 7px', borderRadius: 5, background: 'rgba(255,255,255,0.1)', fontSize: 11.5, color: 'var(--k-text-2)' }}>
                      {activeChapter.title}
                    </span>
                  )}
                </div>
                <div className="k-nums k-truncate" style={{ fontSize: 12, color: 'rgba(255,255,255,0.65)', marginTop: 2 }}>
                  {plan?.nerdStats.pathLabel ?? '准备就绪'} · 预计 {endsAt} 结束
                </div>
              </div>
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0 }}>
              <button type="button" className={`player-ctrl-btn player-desktop-only motion-press ${nerdOpen ? 'is-active' : ''}`} onClick={() => setNerdOpen((n) => !n)} title="技术信息浮层 (I)">
                <Activity size={14} /> Stats
              </button>
              <button type="button" className={`player-ctrl-btn player-desktop-only motion-press ${drawerOpen ? 'is-active' : ''}`} onClick={() => setDrawerOpen((o) => !o)}>
                <PanelRight size={14} /> 台词与高光
              </button>
              <button type="button" className="player-ctrl-btn player-desktop-only motion-press" onClick={() => void togglePiP()} title="画中画 PiP" aria-label="画中画">
                <PictureInPicture2 size={14} />
              </button>
              <button
                type="button"
                className={`player-ctrl-btn motion-press ${isDesktopFs || mobileLandFs ? 'is-active' : ''}`}
                onClick={() => void toggleFullscreen()}
                title="切换全屏"
                aria-label="切换全屏"
              >
                <Maximize2 size={14} />
              </button>
            </div>
          </div>

          {/* Nerd Stats HUD (Shortcut I) */}
          {nerdOpen && plan && (
            <div className="nerd-stats-hud" onPointerDown={(e) => e.stopPropagation()}>
              <div style={{ display: 'flex', justifyContent: 'space-between', paddingBottom: 8, marginBottom: 8, borderBottom: '1px solid var(--k-hairline)' }}>
                <strong>Nerd Stats · 播放管线</strong>
                <span className="k-mono" style={{ color: 'var(--k-success)' }}>{plan.nerdStats.gateway}</span>
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '6px 12px', color: 'var(--k-text-2)' }}>
                <span>播放路径</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}><BlurSwap swapKey={plan.nerdStats.pathLabel}>{plan.nerdStats.pathLabel}</BlurSwap></span>
                <span>硬件引擎</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{plan.nerdStats.engine}</span>
                <span>实时码率</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{plan.nerdStats.bitrate}</span>
                <span>缓冲水位</span>
                <span className="k-mono" style={{ textAlign: 'right', color: 'var(--k-success)' }}>{bufferedSec.toFixed(1)} s</span>
                <span>音频处理</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{iosNativeFallback ? '原生降级' : `${nightComp ? '深夜压缩 ' : '直通 '}${gainPct}%`}</span>
                <span>睡眠定时</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{sleepMode === 'off' ? '关闭' : sleepMode === 'ep_end' ? '本集播完停' : `${sleepMode} 分钟`}</span>
              </div>
            </div>
          )}

          {temp2x && (
            <div style={{ position: 'absolute', top: 72, left: '50%', transform: 'translateX(-50%)', zIndex: 26, padding: '6px 16px', borderRadius: 999, background: 'rgba(0,0,0,0.78)', border: '1px solid var(--k-hairline-strong)', fontSize: 12.5, fontWeight: 600 }}>
              ⏩ 2.0x 临时快进中（松开恢复）
            </div>
          )}
          {gestureText && (
            <div style={{ position: 'absolute', zIndex: 26, padding: '10px 20px', borderRadius: 14, background: 'rgba(0,0,0,0.72)', fontSize: 15, fontWeight: 600 }}>
              {gestureText}
            </div>
          )}
          {iosNativeFallback && (
            <div style={{ position: 'absolute', top: 62, left: '50%', transform: 'translateX(-50%)', zIndex: 25, padding: '5px 14px', borderRadius: 999, background: 'rgba(0,0,0,0.82)', color: 'var(--k-gold)', fontSize: 11.5, whiteSpace: 'nowrap' }}>
              系统原生全屏兼容态：ASS/双语与 Web Audio 增益降级为系统单轨 WebVTT
            </div>
          )}

          {locked && (
            <button type="button" className="player-ctrl-btn motion-press" style={{ position: 'absolute', left: 18, top: '50%', transform: 'translateY(-50%)', zIndex: 30, background: 'rgba(0,0,0,0.76)', border: '1px solid rgba(255,255,255,0.22)' }} onClick={(e) => { e.stopPropagation(); setLocked(false); }}>
              <Unlock size={14} /> 已锁屏 · 点此解锁
            </button>
          )}

          {/* Live Subtitle Overlay: primary DOM cues when JASSUB isn't active + secondary bilingual line always allowed */}
          {!iosNativeFallback && ((!useJassubCanvas && activeLine) || activeSecondaryLine) && (
            <div className="player-subtitle-layer">
              {!useJassubCanvas && activeLine?.zh && <div className="player-sub-zh">{activeLine.zh}</div>}
              {!useJassubCanvas && activeLine?.en && <div className="player-sub-en">{activeLine.en}</div>}
              {activeSecondaryLine && (
                <div className="player-sub-en">{activeSecondaryLine.zh || activeSecondaryLine.en || activeSecondaryLine.text}</div>
              )}
            </div>
          )}

          {/* Contextual Floating Pills (Return Previous Position + Zero-Config OP/ED Skip or +85s + Next Ep Card) */}
          <div className="player-float-pills" onPointerDown={(e) => e.stopPropagation()}>
            {prevSec != null ? (
              <button
                type="button"
                className="player-ctrl-btn motion-press"
                style={{ pointerEvents: 'auto', height: 32, background: 'rgba(10,12,18,0.82)' }}
                onClick={() => {
                  const back = prevSec;
                  setPrevSec(null);
                  void jumpTo(back);
                  notify('已返回跳转前位置');
                }}
              >
                <RotateCcw size={13} /> 返回 <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{fmtTime(prevSec)}</span>
              </button>
            ) : (
              <span />
            )}

            <div style={{ display: 'flex', gap: 8, pointerEvents: 'auto' }}>
              {activeChapter && (activeChapter.kind === 'op' || activeChapter.kind === 'ed') && (
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  style={{ height: 32, padding: '0 14px', fontSize: 12 }}
                  onClick={() => void jumpTo(activeChapter.endSec)}
                >
                  <SkipForward size={13} /> {activeChapter.kind === 'op' ? '跳过片头' : '跳过片尾'}
                </button>
              )}
              {showQuickSkip85 && (
                <button type="button" className="k-btn-ivory motion-press" style={{ height: 32, padding: '0 14px', fontSize: 12 }} onClick={() => void jumpTo(curSec + 85)}>
                  <SkipForward size={13} /> 跳过片头 +85s
                </button>
              )}
              {autoNextCountdown != null && nextEp && workId && (
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '6px 12px', borderRadius: 12, background: 'rgba(12,14,20,0.9)', border: '1px solid var(--k-hairline-strong)' }}>
                  {insertedSp && (
                    <button type="button" className="k-btn-glass" style={{ height: 28, fontSize: 11.5 }} onClick={() => navigate({ page: 'player', id: workId, episodeId: insertedSp.id, startSec: 0 })}>
                      先看 SP：{insertedSp.title}
                    </button>
                  )}
                  <button type="button" className="k-btn-ivory" style={{ height: 28, fontSize: 12 }} onClick={() => navigate({ page: 'player', id: workId, episodeId: nextEp.id, startSec: 0 })}>
                    下一集 E{nextEp.episodeNumber} ({autoNextCountdown}s)
                  </button>
                </div>
              )}
            </div>
          </div>

          {/* Bottom Control Chrome */}
          <div className="player-bottom-bar" onPointerDown={(e) => e.stopPropagation()}>
            <div
              className={`player-timeline ${scrubbing ? 'is-scrubbing' : ''}`}
              onPointerDown={(e) => {
                e.currentTarget.setPointerCapture(e.pointerId);
                const r = e.currentTarget.getBoundingClientRect();
                const pct = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
                scrubStartRef.current = curSec;
                setScrubbing(true);
                setHoverPct(pct);
                setCurSec(pct * totalSec);
              }}
              onPointerMove={(e) => {
                const r = e.currentTarget.getBoundingClientRect();
                const pct = Math.max(0, Math.min(1, (e.clientX - r.left) / r.width));
                setHoverPct(pct);
                if (scrubbing) setCurSec(pct * totalSec);
              }}
              onPointerUp={(e) => {
                if (e.currentTarget.hasPointerCapture(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId);
                if (scrubbing) {
                  const r = e.currentTarget.getBoundingClientRect();
                  const pct = r.width > 0 ? Math.max(0, Math.min(1, (e.clientX - r.left) / r.width)) : 0;
                  const target = pct * totalSec;
                  setCurSec(target);
                  if (scrubStartRef.current != null && Math.abs(target - scrubStartRef.current) > 3) {
                    setPrevSec(scrubStartRef.current);
                  }
                  setScrubbing(false);
                  scrubStartRef.current = null;
                  void jumpTo(target);
                }
              }}
              onPointerCancel={() => {
                scrubStartRef.current = null;
                setScrubbing(false);
                setHoverPct(null);
              }}
              onPointerLeave={() => {
                if (!scrubbing) setHoverPct(null);
              }}
            >
              {hoverPct != null && (
                <div className="player-sprite-preview" style={{ left: `${Math.max(10, Math.min(90, hoverPct * 100))}%` }}>
                  {hoveredSprite ? (
                    <div
                      style={{
                        width: hoveredSprite.w,
                        height: hoveredSprite.h,
                        margin: '0 auto',
                        backgroundImage: `url(${hoveredSprite.url})`,
                        backgroundPosition: `-${hoveredSprite.x}px -${hoveredSprite.y}px`,
                        backgroundRepeat: 'no-repeat',
                      }}
                    />
                  ) : null}
                  <div className="k-mono" style={{ padding: '4px 0', textAlign: 'center', fontSize: 11.5 }}>
                    {fmtTime(hoverPct * totalSec)}
                  </div>
                </div>
              )}

              <div className="player-timeline-track">
                <div className="player-timeline-fill" style={{ width: `${Math.min(100, (curSec / totalSec) * 100)}%` }} />
                <span className="player-timeline-thumb" style={{ left: `${Math.min(100, (curSec / totalSec) * 100)}%` }} />
                {(plan?.chapters ?? []).map((ch) => (
                  <span key={ch.index} className="player-chapter-tick" style={{ left: `${Math.min(99, (ch.startSec / totalSec) * 100)}%` }} title={ch.title} />
                ))}
                {workHighlights.map((h) => (
                  <span key={h.id} className="player-hl-pin" style={{ left: `${Math.min(99, (h.timestampSec / totalSec) * 100)}%` }} title={`${fmtTime(h.timestampSec)} · ${h.quoteZh}`} />
                ))}
              </div>
            </div>

            <div className="player-controls-row">
              <div className="player-ctrl-group">
                <button type="button" className="k-btn-ivory motion-press" style={{ width: 38, height: 38, padding: 0 }} onClick={togglePlay} aria-label={playing ? '暂停' : '播放'}>
                  {playing ? <Pause size={16} fill="currentColor" stroke="none" /> : <Play size={16} fill="currentColor" stroke="none" />}
                </button>
                <button type="button" className="player-ctrl-btn player-desktop-only motion-press" style={{ width: 34, padding: 0 }} onClick={() => stepFrame(-1)} title="上一帧 (,)" aria-label="上一帧">
                  <ChevronLeft size={15} />
                </button>
                <button type="button" className="player-ctrl-btn player-desktop-only motion-press" style={{ width: 34, padding: 0 }} onClick={() => stepFrame(1)} title="下一帧 (.)" aria-label="下一帧">
                  <ChevronRight size={15} />
                </button>
                <span className="k-mono" style={{ fontSize: 12.5, marginLeft: 4, whiteSpace: 'nowrap' }}>
                  {fmtTime(curSec)}{' '}
                  <span className="player-time-total" style={{ color: 'rgba(255,255,255,0.45)' }}>/ {fmtTime(totalSec)}</span>
                </span>
              </div>

              <div className="player-ctrl-group">
                <button type="button" className="player-ctrl-btn motion-press" style={{ background: 'var(--k-gold)', color: '#141008', fontWeight: 600 }} onClick={() => void openCaptureDialog()}>
                  <Bookmark size={13} fill="currentColor" /> 记高光
                </button>
                <button ref={nightBtnRef} type="button" className={`player-ctrl-btn motion-press ${nightPreset || nightComp || sleepMode !== 'off' ? 'is-active' : ''}`} onClick={() => setNightOpen((o) => !o)} title="夜间/躺看模式">
                  <Moon size={14} /> <span className="player-desktop-only">夜间/躺看</span>
                </button>
                <button ref={tracksBtnRef} type="button" className="player-ctrl-btn motion-press" onClick={() => setTracksOpen((o) => !o)} title="清晰度、倍速、音轨与字幕">
                  <Settings2 size={14} /> <span className="player-desktop-only">{plan?.tier ?? 'L1'} · {SPEEDS[speedIdx]}x</span>
                </button>
                <button type="button" className="player-ctrl-btn motion-press" style={{ width: 32, padding: 0 }} onClick={() => setLocked(true)} title="锁定触控屏防误触" aria-label="锁定触控屏防误触">
                  <Lock size={14} />
                </button>
              </div>
            </div>
          </div>
        </div>

        {/* Mobile Portrait Below-Video Native Tab Panel */}
        <div className="player-mobile-under">
          <div style={{ padding: '10px 14px', borderBottom: '1px solid var(--k-hairline)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div style={{ display: 'flex', gap: 6 }}>
              {(
                [
                  ['lines', '台词与对齐'],
                  ['hl', `高光 (${workHighlights.length})`],
                  ['night', '夜间/躺看'],
                ] as const
              ).map(([t, label]) => (
                <button key={t} type="button" className={`preset-chip ${mobileTab === t ? 'is-active' : ''}`} style={mobileTab === t ? { background: 'var(--k-ivory)', color: 'var(--k-ivory-fg)' } : undefined} onClick={() => setMobileTab(t)}>
                  {label}
                </button>
              ))}
            </div>
            {supportsWebkitFs && (
              <button type="button" style={{ fontSize: 11.5, color: 'var(--k-gold)' }} onClick={toggleNativeIosFullscreen}>
                {iosNativeFallback ? '切回容器全屏' : '原生兼容态'}
              </button>
            )}
          </div>
          {mobileTab === 'lines' && renderLinesContent()}
          {mobileTab === 'hl' && renderHighlightsList()}
          {mobileTab === 'night' && <div style={{ padding: 16, overflowY: 'auto' }}>{renderNightControls()}</div>}
        </div>
      </div>

      {/* Desktop L3 Right Unified 「台词与高光」 Drawer */}
      <aside className={`player-drawer ${drawerOpen ? 'is-open' : ''}`}>
        <div className="player-drawer-inner">
          <div style={{ padding: '12px 14px', borderBottom: '1px solid var(--k-hairline)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
            <div ref={drawerTabsRef} className="segmented-pill motion-tabs" style={{ background: 'var(--k-surface-2)' }}>
              <button type="button" className={`segmented-btn ${drawerTab === 'lines' ? 'is-active' : ''}`} onClick={() => setDrawerTab('lines')}>台词与对齐</button>
              <button type="button" className={`segmented-btn ${drawerTab === 'hl' ? 'is-active' : ''}`} onClick={() => setDrawerTab('hl')}>高光 ({workHighlights.length})</button>
            </div>
            <button type="button" className="k-btn-icon" style={{ width: 30, height: 30 }} onClick={() => setDrawerOpen(false)} aria-label="收起抽屉">
              <X size={14} />
            </button>
          </div>
          {drawerTab === 'lines' ? renderLinesContent() : renderHighlightsList()}
        </div>
      </aside>

      {/* L2 Night / Bedtime Popover */}
      <AnchoredPopover open={nightOpen} onClose={() => setNightOpen(false)} anchorRef={nightBtnRef} placement="top" align="right" width={330} sheetTitle="夜间 / 躺看场景联动">
        {renderNightControls()}
      </AnchoredPopover>

      {/* L2 Quality / Speed / Audio / Subtitles Popover */}
      <AnchoredPopover open={tracksOpen} onClose={() => setTracksOpen(false)} anchorRef={tracksBtnRef} placement="top" align="right" width={350} sheetTitle="清晰度、倍速、音轨与字幕">
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14, fontSize: 12.5 }}>
          <div>
            <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 6 }}>清晰度与转码路径</div>
            <div className="k-menu-list">
              {(plan?.qualities ?? []).map((q) => (
                <button
                  key={q.id}
                  type="button"
                  className="k-menu-item"
                  style={activeQuality === q.id ? { background: 'var(--k-accent-soft)', color: '#fff' } : undefined}
                  onClick={() => {
                    if (q.id === activeQuality) return;
                    setReqQuality(q.id);
                    notify(`正在切换清晰度：${q.label}`);
                  }}
                >
                  <span>{q.label}</span>
                  <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>{q.bitrateKbps > 0 ? `${(q.bitrateKbps / 1000).toFixed(1)} Mbps` : '原画直出/重封装'}</span>
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span style={{ color: 'var(--k-text-2)' }}>常驻倍速</span>
            <div style={{ display: 'inline-flex', gap: 4, flexWrap: 'wrap' }}>
              {SPEEDS.map((sp, i) => (
                <button key={sp} type="button" className="k-mono" style={{ padding: '4px 7px', borderRadius: 6, fontSize: 11.5, background: speedIdx === i ? 'var(--k-ivory)' : 'var(--k-surface-2)', color: speedIdx === i ? 'var(--k-ivory-fg)' : 'var(--k-text-2)', fontWeight: speedIdx === i ? 600 : 400 }} onClick={() => setSpeedIdx(i)}>
                  {sp}x
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span style={{ color: 'var(--k-text-2)' }}>画面裁切</span>
            <div style={{ display: 'inline-flex', gap: 4 }}>
              {FITS.map((f, i) => (
                <button key={f.id} type="button" style={{ padding: '4px 8px', borderRadius: 6, fontSize: 11.5, background: fitIdx === i ? 'var(--k-ivory)' : 'var(--k-surface-2)', color: fitIdx === i ? 'var(--k-ivory-fg)' : 'var(--k-text-2)' }} onClick={() => setFitIdx(i)}>
                  {f.label}
                </button>
              ))}
            </div>
          </div>

          {(plan?.audioTracks ?? []).length > 0 && (
            <div>
              <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 6 }}>音轨（自动继承至后续集）</div>
              <div className="k-menu-list">
                {(plan?.audioTracks ?? []).map((t) => (
                  <button
                    key={t.id}
                    type="button"
                    className="k-menu-item"
                    style={activeAudioId === t.id ? { background: 'rgba(255,255,255,0.09)' } : undefined}
                    onClick={() => {
                      if (t.id === activeAudioId) return;
                      setReqAudioId(t.id);
                      notify(`音轨切换：${t.label}`);
                    }}
                  >
                    <span className="k-truncate">{t.label}</span>
                    <span className="k-mono" style={{ fontSize: 11, color: 'var(--k-text-3)' }}>{t.channels}</span>
                  </button>
                ))}
              </div>
            </div>
          )}

          {(plan?.subtitles ?? []).length > 0 && (
            <div>
              <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 6 }}>主字幕（ASS 走离线 libass / PGS 自动切 L3 烧录）</div>
              <div className="k-menu-list">
                <button
                  type="button"
                  className="k-menu-item"
                  style={subId === 'off' ? { background: 'rgba(255,255,255,0.09)' } : undefined}
                  onClick={() => {
                    const wasGraphic = activeSubObj?.format === 'PGS' || activeSubObj?.format === 'VOBSUB';
                    setSubId('off');
                    if (wasGraphic || (reqSubForPlan && reqSubForPlan !== 'off')) {
                      setReqSubForPlan('off');
                    }
                  }}
                >
                  <span>关闭字幕</span>
                </button>
                {(plan?.subtitles ?? []).map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className="k-menu-item"
                    style={subId === s.id ? { background: 'rgba(255,255,255,0.09)' } : undefined}
                    onClick={() => {
                      const wasGraphic = activeSubObj?.format === 'PGS' || activeSubObj?.format === 'VOBSUB';
                      const isGraphic = s.format === 'PGS' || s.format === 'VOBSUB';
                      setSubId(s.id);
                      if (isGraphic) {
                        setReqSubForPlan(s.id);
                      } else if (wasGraphic || (reqSubForPlan && reqSubForPlan !== s.id)) {
                        setReqSubForPlan(s.id);
                      }
                      notify(isGraphic ? '已选图形字幕：自动切入 L3 RTX 3070 实时烧录' : `已切换主字幕：${s.label}`);
                    }}
                  >
                    <span className="k-truncate">{s.label}</span>
                    <span className="k-mono" style={{ fontSize: 11, color: s.format === 'PGS' || s.format === 'VOBSUB' ? 'var(--k-accent)' : 'var(--k-text-3)' }}>{s.format}</span>
                  </button>
                ))}
              </div>

              {(plan?.subtitles ?? []).filter((s) => s.format !== 'PGS' && s.format !== 'VOBSUB' && s.id !== subId).length >= 1 && (
                <div style={{ marginTop: 8 }}>
                  <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 4 }}>双语副字幕（独立偏移叠层）</div>
                  <select
                    className="k-input"
                    style={{ height: 32, fontSize: 12 }}
                    value={secondarySubId}
                    onChange={(e) => {
                      secondarySubDirtyRef.current = true;
                      setSecondarySubId(e.target.value);
                    }}
                  >
                    <option value="">不开启副字幕</option>
                    {(plan?.subtitles ?? [])
                      .filter((s) => s.format !== 'PGS' && s.format !== 'VOBSUB' && s.id !== subId)
                      .map((s) => (
                        <option key={s.id} value={s.id}>{s.label}</option>
                      ))}
                  </select>
                </div>
              )}
            </div>
          )}
        </div>
      </AnchoredPopover>

      {/* L4 Real 5-Frame HDR->SDR Filmstrip Capture Workbench */}
      <WorkbenchDialog open={captureOpen} onClose={() => setCaptureOpen(false)} wide>
        <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <div>
              <h3 style={{ fontSize: 15.5, fontWeight: 600 }}>定格原画高光 · 5 帧胶片微调</h3>
              <p style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                服务端直接从原始 MediaFile 抽帧并自动执行 HDR → SDR 色调映射 · 可按 , / . 键微调
              </p>
            </div>
            <button type="button" className="k-btn-icon" onClick={() => setCaptureOpen(false)} aria-label="关闭"><X size={15} /></button>
          </div>

          <div style={{ position: 'relative', aspectRatio: '16 / 9', borderRadius: 12, overflow: 'hidden', background: '#000', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            {captureLoading ? (
              <span style={{ fontSize: 13, color: 'var(--k-text-3)' }}>正在从原件抽取 5 帧胶片（自动 HDR→SDR）…</span>
            ) : captureFrames[captureIdx] ? (
              <img src={captureFrames[captureIdx].url} alt="" style={{ width: '100%', height: '100%', objectFit: 'contain' }} />
            ) : null}
            <span className="k-mono" style={{ position: 'absolute', top: 10, left: 10, padding: '3px 8px', borderRadius: 6, background: 'rgba(0,0,0,0.72)', color: 'var(--k-gold)', fontSize: 12 }}>
              {fmtTime((captureFrames[captureIdx]?.tsMs ?? curSec * 1000) / 1000)} · {captureIdx - 2 >= 0 ? `+${captureIdx - 2}f` : `${captureIdx - 2}f`}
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
                  style={{ position: 'relative', aspectRatio: '16 / 9', borderRadius: 8, overflow: 'hidden', boxShadow: captureIdx === idx ? '0 0 0 2px var(--k-gold)' : '0 0 0 1px var(--k-hairline)' }}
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
            <button type="button" className="preset-chip is-active" style={{ height: 30 }} onClick={() => setCaptureBurnSub((v) => !v)}>
              {captureBurnSub ? '合成当前双语字幕' : '保留纯原画画面'}
            </button>
          </div>

          <input type="text" className="k-input" placeholder="写一句观影批注（可选）…" value={captureNote} onChange={(e) => setCaptureNote(e.target.value)} />

          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
            <button type="button" className="k-btn-ghost" onClick={() => setCaptureOpen(false)}>取消</button>
            <button type="button" className="k-btn-ivory motion-press" disabled={captureSaving} onClick={() => void saveHighlight()}>
              {captureSaving ? '正在原画落盘…' : '保存高光'}
            </button>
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
          .map((l) => ({ stillUrl: work?.backdropUrl ?? '', zh: l.zh || l.text || '', en: l.en, sec: l.sec + subOffset }))}
      />
    </div>
  );
}
