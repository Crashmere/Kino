import { useEffect, useMemo, useRef, useState } from 'react';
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
  Play,
  RotateCcw,
  Search,
  Settings2,
  SkipForward,
  Sparkles,
  Unlock,
  X,
} from 'lucide-react';
import { AnchoredPopover } from '../components/AnchoredPopover';
import { DialogueStitchDialog } from '../components/DialogueStitchDialog';
import { WorkbenchDialog } from '../components/WorkbenchDialog';
import { BlurSwap, RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import { DUNE_SUBTITLE_LINES } from '../data/mockData';

function fmtTime(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const r = s % 60;
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`;
}

const QUALITIES = [
  { id: 'orig', label: '原画 L2', path: 'L2 无损重封装 (fMP4 HLS)', engine: 'Video Copy + AAC', bitrate: '22.4 Mbps', gw: 'nas LAN' },
  { id: '1080p', label: '1080p 5M ⚡', path: 'L1 复用现成离线导出 MP4', engine: '零转码直出', bitrate: '5.1 Mbps', gw: 'vps:8443' },
  { id: '720p', label: '720p 4M', path: 'L3 RTX 3070 实时转码', engine: 'NVDEC + NVENC fMP4', bitrate: '4.0 Mbps', gw: 'ali 公网' },
] as const;

const FITS = [
  { id: 'fit', label: '适应 Fit' },
  { id: 'cover', label: '填充 Cover' },
  { id: 'crop219', label: '裁切 21:9' },
] as const;

const SPEEDS = [0.75, 1.0, 1.25, 1.5, 2.0];

export function PlayerView({ workId, startSec }: { workId?: string; startSec?: number }) {
  const { works, highlights, goBack, addHighlight, updatePlaybackProgress, notify } = useKino();
  const work = works.find((w) => w.id === workId) ?? works[0];
  const totalSec = Math.max(1200, work.runtimeMin * 60);

  const [playing, setPlaying] = useState(true);
  const [curSec, setCurSec] = useState<number>(startSec ?? (work.activeProgressSec || 4722));
  const [prevSec, setPrevSec] = useState<number | null>(null);
  const [frameDelta, setFrameDelta] = useState(0);

  const [speedIdx, setSpeedIdx] = useState(1);
  const [qualityIdx, setQualityIdx] = useState(0);
  const [fitIdx, setFitIdx] = useState(0);
  const [audioId, setAudioId] = useState(work.media?.audioTracks[0]?.id ?? 'a1');
  const [subId, setSubId] = useState(work.media?.subtitles[0]?.id ?? 's1');
  const [subOffset, setSubOffset] = useState(0);

  // Night / Bedtime Linked Mode (L2 Popover above bottom bar — NEVER full-screen dimming modal!)
  const [nightPreset, setNightPreset] = useState(false);
  const [nightComp, setNightComp] = useState(false);
  const [gainPct, setGainPct] = useState(100);
  const [dimPct, setDimPct] = useState(0);
  const [sleepMode, setSleepMode] = useState<'off' | '15' | '30' | '60' | 'ep_end'>('off');

  // Chrome & Mode toggles
  const [nerdOpen, setNerdOpen] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(true);
  const [drawerTab, setDrawerTab] = useState<'lines' | 'hl'>('lines');
  const [mobileTab, setMobileTab] = useState<'lines' | 'hl' | 'night'>('lines');
  const [mobileLandFs, setMobileLandFs] = useState(false);
  const [iosNativeFallback, setIosNativeFallback] = useState(false);
  const [locked, setLocked] = useState(false);
  const [temp2x, setTemp2x] = useState(false);
  const [gestureText, setGestureText] = useState<string | null>(null);

  // Hover Sprite preview & Pointer-Capture Timeline Scrubbing
  const [hoverPct, setHoverPct] = useState<number | null>(null);
  const [scrubbing, setScrubbing] = useState(false);
  const scrubStartRef = useRef<number | null>(null);

  // Subtitle search & multi-select stitch
  const [subQuery, setSubQuery] = useState('');
  const [selectedLineIds, setSelectedLineIds] = useState<string[]>(['l2', 'l3']);
  const [stitchOpen, setStitchOpen] = useState(false);

  // N-key 5-Frame Filmstrip Capture Workbench (L4)
  const [captureOpen, setCaptureOpen] = useState(false);
  const [captureFrame, setCaptureFrame] = useState(0);
  const [captureBurnSub, setCaptureBurnSub] = useState(true);
  const [captureNote, setCaptureNote] = useState('');

  // L2 Anchored Popovers on Bottom Control Bar
  const [tracksOpen, setTracksOpen] = useState(false);
  const [nightOpen, setNightOpen] = useState(false);
  const tracksBtnRef = useRef<HTMLButtonElement>(null);
  const nightBtnRef = useRef<HTMLButtonElement>(null);
  const drawerTabsRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(drawerTabsRef, drawerTab);

  // Real gentle playback clock advancement
  useEffect(() => {
    if (!playing || captureOpen) return;
    const rate = temp2x ? 2.0 : SPEEDS[speedIdx];
    const id = window.setInterval(() => {
      setCurSec((s) => (s + rate >= totalSec ? totalSec : s + rate));
    }, 1000);
    return () => window.clearInterval(id);
  }, [playing, speedIdx, temp2x, totalSec, captureOpen]);

  // Persist active progress on exit
  const curSecRef = useRef(curSec);
  curSecRef.current = curSec;
  useEffect(() => {
    return () => updatePlaybackProgress(work.id, curSecRef.current);
  }, [work.id, updatePlaybackProgress]);

  const jumpTo = (target: number) => {
    if (Math.abs(target - curSec) > 3) setPrevSec(curSec);
    setCurSec(Math.max(0, Math.min(totalSec, target)));
  };

  const stepFrame = (dir: -1 | 1) => {
    setPlaying(false);
    setFrameDelta((d) => d + dir);
    setCurSec((s) => Math.max(0, s + dir * 0.042));
    notify(`${dir > 0 ? '前进' : '后退'} 1 帧（已暂停，按 N 可直接定格原画高光）`);
  };

  // Player Keyboard Shortcuts
  useEffect(() => {
    let holdRightTimer: number | null = null;
    const onKeyDown = (e: KeyboardEvent) => {
      const tag = (document.activeElement as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA') return;
      if (captureOpen) {
        if (e.key === ',') setCaptureFrame((f) => Math.max(-2, f - 1));
        else if (e.key === '.') setCaptureFrame((f) => Math.min(2, f + 1));
        return;
      }
      if (e.key === ' ') {
        e.preventDefault();
        setPlaying((p) => !p);
      } else if (e.key === ',') {
        stepFrame(-1);
      } else if (e.key === '.') {
        stepFrame(1);
      } else if (e.key.toLowerCase() === 'i') {
        setNerdOpen((n) => !n);
      } else if (e.key.toLowerCase() === 'n') {
        setPlaying(false);
        setCaptureFrame(0);
        setCaptureOpen(true);
      } else if (e.key === 'ArrowLeft') {
        jumpTo(curSecRef.current - 10);
      } else if (e.key === 'ArrowRight' && !e.repeat) {
        holdRightTimer = window.setTimeout(() => setTemp2x(true), 280);
      }
    };
    const onKeyUp = (e: KeyboardEvent) => {
      if (e.key === 'ArrowRight') {
        if (holdRightTimer) window.clearTimeout(holdRightTimer);
        if (temp2x) setTemp2x(false);
        else jumpTo(curSecRef.current + 10);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    window.addEventListener('keyup', onKeyUp);
    return () => {
      if (holdRightTimer) window.clearTimeout(holdRightTimer);
      window.removeEventListener('keydown', onKeyDown);
      window.removeEventListener('keyup', onKeyUp);
    };
  }, [captureOpen, temp2x]);

  // Active Subtitle Line
  const activeLine = useMemo(() => {
    const eff = curSec - subOffset;
    let best = DUNE_SUBTITLE_LINES[2];
    let minDiff = Infinity;
    for (const line of DUNE_SUBTITLE_LINES) {
      const diff = Math.abs(line.sec - eff);
      if (diff < minDiff) {
        minDiff = diff;
        best = line;
      }
    }
    return best;
  }, [curSec, subOffset]);

  const filteredLines = useMemo(() => {
    const q = subQuery.trim().toLowerCase();
    return DUNE_SUBTITLE_LINES.filter(
      (l) => !q || l.zh.toLowerCase().includes(q) || l.en.toLowerCase().includes(q),
    );
  }, [subQuery]);

  const workHighlights = useMemo(
    () => highlights.filter((h) => h.workId === work.id),
    [highlights, work.id],
  );

  const quality = QUALITIES[qualityIdx];
  const activeSubObj = work.media?.subtitles.find((s) => s.id === subId);
  const isPgs = activeSubObj?.format === 'PGS';
  const endsAt = (() => {
    const rate = SPEEDS[speedIdx];
    const remainSec = Math.max(0, (totalSec - curSec) / rate);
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
      jumpTo(curSec + (rightSide ? 10 : -10));
      setGestureText(rightSide ? '快进 +10s »' : '« 快退 -10s');
      window.setTimeout(() => setGestureText(null), 650);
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

  const renderNightControls = () => (
    <div style={{ display: 'flex', flexDirection: 'column', gap: 14, fontSize: 12.5 }}>
      <div
        style={{
          padding: 12,
          borderRadius: 12,
          background: 'var(--k-gold-soft)',
          border: '1px solid var(--k-gold-border)',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 10,
        }}
      >
        <div>
          <div style={{ fontWeight: 600, color: '#fff' }}>一键夜间 / 躺看预设</div>
          <div style={{ fontSize: 11.5, color: 'var(--k-text-2)', marginTop: 2 }}>
            深夜响度压缩 + 柔和降亮 + 本集播完停
          </div>
        </div>
        <button
          type="button"
          className="motion-press"
          style={{
            height: 32,
            padding: '0 13px',
            borderRadius: 999,
            fontWeight: 600,
            background: nightPreset ? 'var(--k-gold)' : 'rgba(255,255,255,0.14)',
            color: nightPreset ? '#141008' : '#fff',
            flexShrink: 0,
          }}
          onClick={toggleNightPreset}
        >
          {nightPreset ? '已开启' : '开启'}
        </button>
      </div>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
        <div>
          <div style={{ fontWeight: 500 }}>深夜动态响度压缩</div>
          <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>抬升轻声对白，压低爆炸峰值</div>
        </div>
        <button
          type="button"
          style={{
            height: 28,
            padding: '0 12px',
            borderRadius: 999,
            background: nightComp ? 'var(--k-accent)' : 'var(--k-surface-2)',
            color: '#fff',
            fontSize: 12,
          }}
          onClick={() => setNightComp((v) => !v)}
        >
          {nightComp ? '开' : '关'}
        </button>
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between' }}>
          <span>Web Audio 音量增益</span>
          <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{gainPct}%</span>
        </div>
        <input
          type="range"
          min={100}
          max={300}
          step={10}
          value={gainPct}
          onChange={(e) => setGainPct(Number(e.target.value))}
          className="k-slider"
        />
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 6 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between' }}>
          <span>夜间画面柔和降亮</span>
          <span className="k-mono" style={{ color: 'var(--k-text-2)' }}>-{dimPct}%</span>
        </div>
        <input
          type="range"
          min={0}
          max={50}
          step={5}
          value={dimPct}
          onChange={(e) => setDimPct(Number(e.target.value))}
          className="k-slider"
        />
      </div>

      <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
        <div style={{ fontWeight: 500 }}>睡眠定时（本集播完停将自动压制连播并释放 GPU）</div>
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
            <button
              key={id}
              type="button"
              style={{
                height: 30,
                padding: '0 11px',
                borderRadius: 999,
                fontSize: 12,
                background: sleepMode === id ? 'var(--k-ivory)' : 'var(--k-surface-2)',
                color: sleepMode === id ? 'var(--k-ivory-fg)' : 'var(--k-text-2)',
                fontWeight: sleepMode === id ? 600 : 500,
              }}
              onClick={() => setSleepMode(id)}
            >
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
              <button
                key={d}
                type="button"
                className="k-mono motion-press"
                style={{ padding: '3px 7px', borderRadius: 6, background: 'rgba(255,255,255,0.08)', fontSize: 11.5 }}
                onClick={() => setSubOffset((o) => Number((o + d).toFixed(1)))}
              >
                {d > 0 ? `+${d}` : d}
              </button>
            ))}
          </div>
        </div>
      </div>

      <div style={{ flex: 1, overflowY: 'auto', padding: 10, display: 'flex', flexDirection: 'column', gap: 6 }}>
        {filteredLines.map((line) => {
          const isCurrent = Math.abs(line.sec - curSec) < 4;
          const isSel = selectedLineIds.includes(line.id);
          return (
            <div
              key={line.id}
              className={`player-line-row ${isCurrent ? 'is-current' : isSel ? 'is-selected' : ''}`}
            >
              <button
                type="button"
                aria-label="选择台词用于拼接长图"
                className={`k-checkbox ${isSel ? 'is-checked' : ''}`}
                style={{ marginTop: 2, flexShrink: 0 }}
                onClick={() =>
                  setSelectedLineIds((prev) =>
                    prev.includes(line.id) ? prev.filter((x) => x !== line.id) : [...prev, line.id],
                  )
                }
              >
                {isSel && <Check size={11} strokeWidth={3} />}
              </button>
              <div style={{ flex: 1, minWidth: 0 }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
                  <button
                    type="button"
                    className="k-mono"
                    style={{ fontSize: 11.5, color: 'var(--k-gold)' }}
                    onClick={() => jumpTo(line.sec)}
                  >
                    {fmtTime(line.sec)}
                  </button>
                  <button
                    type="button"
                    className="player-align-btn motion-press"
                    onClick={() => {
                      const delta = Number((curSec - line.sec).toFixed(1));
                      setSubOffset(delta);
                      notify(`已所见即对齐字幕偏移：${delta >= 0 ? '+' : ''}${delta}s（持久化至本字幕轨）`);
                    }}
                  >
                    对齐到此帧
                  </button>
                </div>
                <button
                  type="button"
                  style={{ display: 'block', width: '100%', textAlign: 'left', marginTop: 4 }}
                  onClick={() => jumpTo(line.sec)}
                >
                  <div style={{ fontSize: 12.5, color: '#fff', lineHeight: 1.45 }}>{line.zh}</div>
                  <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 2 }}>{line.en}</div>
                </button>
              </div>
            </div>
          );
        })}
      </div>

      {selectedLineIds.length >= 2 && (
        <div
          style={{
            padding: '10px 12px',
            borderTop: '1px solid var(--k-hairline-strong)',
            background: '#141822',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            gap: 8,
          }}
        >
          <span style={{ fontSize: 12 }}>
            已选 <strong style={{ color: 'var(--k-gold)' }}><RollingNumber value={selectedLineIds.length} /></strong> 句台词
          </span>
          <button
            type="button"
            className="k-btn-ivory motion-press"
            style={{ height: 32, padding: '0 13px', fontSize: 12 }}
            onClick={() => setStitchOpen(true)}
          >
            <Sparkles size={12} /> 直出拼接长图
          </button>
        </div>
      )}
    </div>
  );

  const renderHighlightsList = () => (
    <div style={{ flex: 1, overflowY: 'auto', padding: 12, display: 'flex', flexDirection: 'column', gap: 10 }}>
      {workHighlights.length === 0 ? (
        <div style={{ padding: 24, textAlign: 'center', fontSize: 12.5, color: 'var(--k-text-3)' }}>
          按 N 键定格画面即可保存原画高光
        </div>
      ) : (
        workHighlights.map((h) => (
          <button
            key={h.id}
            type="button"
            className="player-hl-row"
            onClick={() => jumpTo(h.timestampSec)}
          >
            <img src={h.stillUrl} alt="" style={{ width: 84, height: 48, objectFit: 'cover', borderRadius: 6, flexShrink: 0 }} />
            <div style={{ minWidth: 0, flex: 1 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11.5 }}>
                <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{fmtTime(h.timestampSec)}</span>
                <span style={{ color: 'var(--k-text-3)' }}>跳回</span>
              </div>
              <div className="k-truncate" style={{ fontSize: 12.5, color: '#fff', marginTop: 3 }}>{h.quoteZh}</div>
              <div className="k-truncate" style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 2 }}>{h.note}</div>
            </div>
          </button>
        ))
      )}
    </div>
  );

  return (
    <div
      className={`player-root ${locked ? 'is-locked' : ''} ${mobileLandFs ? 'is-mobile-landscape' : ''} ${
        nightOpen || tracksOpen ? 'has-popover-open' : ''
      }`}
    >
      {/* Main Theater Column */}
      <div className="player-stage-col">
        <div
          className="player-viewport"
          onPointerDown={onVideoPointerDown}
          onPointerUp={onVideoPointerUp}
          onPointerLeave={clearHold}
        >
          <img
            src={work.backdropUrl}
            alt={work.title}
            className="player-frame-img"
            data-fit={FITS[fitIdx].id}
            style={{
              filter: `brightness(${1 - dimPct / 100})`,
              objectPosition: `${50 + frameDelta * 0.4}% 36%`,
            }}
          />
          <div className="player-vignette" />

          {/* Top Bar */}
          <div className="player-top-bar" onPointerDown={(e) => e.stopPropagation()}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 12, minWidth: 0 }}>
              <button
                type="button"
                className="k-btn-icon motion-press"
                style={{ width: 38, height: 38 }}
                onClick={goBack}
                aria-label="返回"
              >
                <ArrowLeft size={17} />
              </button>
              <div style={{ minWidth: 0 }}>
                <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                  <strong className="k-truncate" style={{ fontSize: 15 }}>{work.title}</strong>
                  <span className="player-desktop-only" style={{ padding: '2px 7px', borderRadius: 5, background: 'rgba(255,255,255,0.1)', fontSize: 11.5, color: 'var(--k-text-2)' }}>
                    第 4 章 · 沙虫试炼
                  </span>
                </div>
                <div className="k-nums k-truncate" style={{ fontSize: 12, color: 'rgba(255,255,255,0.65)', marginTop: 2 }}>
                  {work.media?.resolution ?? '4K'} · 预计 {endsAt} 结束
                </div>
              </div>
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexShrink: 0 }}>
              <button
                type="button"
                className={`player-ctrl-btn player-desktop-only motion-press ${nerdOpen ? 'is-active' : ''}`}
                onClick={() => setNerdOpen((n) => !n)}
                title="技术信息浮层 (I)"
              >
                <Activity size={14} /> Stats
              </button>
              <button
                type="button"
                className={`player-ctrl-btn player-desktop-only motion-press ${drawerOpen ? 'is-active' : ''}`}
                onClick={() => setDrawerOpen((o) => !o)}
              >
                <PanelRight size={14} /> 台词与高光
              </button>
              <button
                type="button"
                className="player-ctrl-btn motion-press"
                style={{ display: mobileLandFs ? 'inline-flex' : undefined }}
                onClick={() => setMobileLandFs((f) => !f)}
                title="切换网页容器全屏"
                aria-label="切换网页容器全屏"
              >
                <Maximize2 size={14} />
              </button>
            </div>
          </div>

          {/* Nerd Stats Translucent HUD (Shortcut I) */}
          {nerdOpen && (
            <div className="nerd-stats-hud" onPointerDown={(e) => e.stopPropagation()}>
              <div style={{ display: 'flex', justifyContent: 'space-between', paddingBottom: 8, marginBottom: 8, borderBottom: '1px solid var(--k-hairline)' }}>
                <strong>Nerd Stats · 播放管线</strong>
                <span className="k-mono" style={{ color: 'var(--k-success)' }}>{quality.gw}</span>
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: 'auto 1fr', gap: '6px 12px', color: 'var(--k-text-2)' }}>
                <span>播放路径</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>
                  <BlurSwap swapKey={isPgs ? 'pgs' : quality.id}>{isPgs ? 'L3 PGS 烧录' : quality.path}</BlurSwap>
                </span>
                <span>硬件引擎</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>
                  <BlurSwap swapKey={isPgs ? 'pgs-e' : quality.engine}>{isPgs ? 'RTX 3070 NVENC' : quality.engine}</BlurSwap>
                </span>
                <span>实时码率</span>
                <span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>
                  <BlurSwap swapKey={quality.bitrate}>{quality.bitrate}</BlurSwap>
                </span>
                <span>缓冲水位</span><span className="k-mono" style={{ textAlign: 'right', color: 'var(--k-success)' }}>29.2 s</span>
                <span>音频处理</span><span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{iosNativeFallback ? '原生降级' : `${nightComp ? '深夜压缩 ' : '直通 '}${gainPct}%`}</span>
                <span>睡眠定时</span><span className="k-mono" style={{ textAlign: 'right', color: '#fff' }}>{sleepMode === 'off' ? '关闭' : sleepMode === 'ep_end' ? '本集播完停' : `${sleepMode} 分钟`}</span>
              </div>
            </div>
          )}

          {/* Hold-to-2x & Gesture Feedback HUD */}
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

          {/* Unlock Padlock when Touch-Locked */}
          {locked && (
            <button
              type="button"
              className="player-ctrl-btn motion-press"
              style={{ position: 'absolute', left: 18, top: '50%', transform: 'translateY(-50%)', zIndex: 30, background: 'rgba(0,0,0,0.76)', border: '1px solid rgba(255,255,255,0.22)' }}
              onClick={(e) => {
                e.stopPropagation();
                setLocked(false);
              }}
            >
              <Unlock size={14} /> 已锁屏 · 点此解锁
            </button>
          )}

          {/* Rendered Live Bilingual Subtitles */}
          <div className="player-subtitle-layer">
            <div className="player-sub-zh">{activeLine.zh}</div>
            {!iosNativeFallback && <div className="player-sub-en">{activeLine.en}</div>}
          </div>

          {/* Contextual Floating Pills above Timeline */}
          <div className="player-float-pills" onPointerDown={(e) => e.stopPropagation()}>
            {prevSec != null ? (
              <button
                type="button"
                className="player-ctrl-btn motion-press"
                style={{ pointerEvents: 'auto', height: 32, background: 'rgba(10,12,18,0.82)' }}
                onClick={() => {
                  const back = prevSec;
                  setPrevSec(null);
                  setCurSec(back);
                  notify('已返回跳转前位置');
                }}
              >
                <RotateCcw size={13} /> 返回 <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{fmtTime(prevSec)}</span>
              </button>
            ) : (
              <span />
            )}

            <button
              type="button"
              className="k-btn-ivory motion-press"
              style={{ pointerEvents: 'auto', height: 32, padding: '0 14px', fontSize: 12 }}
              onClick={() => {
                jumpTo(curSec + 85);
                notify('已跳过片头 +85s（左下角可一键返回）');
              }}
            >
              <SkipForward size={13} /> 跳过片头 OP · +85s
            </button>
          </div>

          {/* Bottom Theater Control Chrome */}
          <div className="player-bottom-bar" onPointerDown={(e) => e.stopPropagation()}>
            {/* Timeline with Smooth Pointer-Capture Scrubbing */}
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
                if (scrubbing) {
                  setCurSec(pct * totalSec);
                }
              }}
              onPointerUp={(e) => {
                if (e.currentTarget.hasPointerCapture(e.pointerId)) {
                  e.currentTarget.releasePointerCapture(e.pointerId);
                }
                if (scrubbing && scrubStartRef.current != null && Math.abs(curSec - scrubStartRef.current) > 3) {
                  setPrevSec(scrubStartRef.current);
                }
                scrubStartRef.current = null;
                setScrubbing(false);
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
                <div
                  className="player-sprite-preview"
                  style={{ left: `${Math.max(10, Math.min(90, hoverPct * 100))}%` }}
                >
                  <img src={work.backdropUrl} alt="" style={{ width: '100%', height: 92, objectFit: 'cover', display: 'block' }} />
                  <div className="k-mono" style={{ padding: '4px 0', textAlign: 'center', fontSize: 11.5 }}>
                    {fmtTime(hoverPct * totalSec)}
                  </div>
                </div>
              )}

              <div className="player-timeline-track">
                <div className="player-timeline-fill" style={{ width: `${(curSec / totalSec) * 100}%` }} />
                <span className="player-timeline-thumb" style={{ left: `${(curSec / totalSec) * 100}%` }} />
                {/* MKV Chapter Notches */}
                {[6, 34, 66, 93].map((p) => (
                  <span key={p} className="player-chapter-tick" style={{ left: `${p}%` }} />
                ))}
                {/* Saved Highlights Gold Pins */}
                {workHighlights.map((h) => (
                  <span
                    key={h.id}
                    className="player-hl-pin"
                    style={{ left: `${Math.min(99, (h.timestampSec / totalSec) * 100)}%` }}
                    title={`${fmtTime(h.timestampSec)} · ${h.quoteZh}`}
                  />
                ))}
              </div>
            </div>

            {/* Restrained Control Buttons Row */}
            <div className="player-controls-row">
              <div className="player-ctrl-group">
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  style={{ width: 38, height: 38, padding: 0 }}
                  onClick={() => setPlaying((p) => !p)}
                  aria-label={playing ? '暂停' : '播放'}
                >
                  {playing ? <Pause size={16} fill="currentColor" stroke="none" /> : <Play size={16} fill="currentColor" stroke="none" />}
                </button>
                <button
                  type="button"
                  className="player-ctrl-btn player-desktop-only motion-press"
                  style={{ width: 34, padding: 0 }}
                  onClick={() => stepFrame(-1)}
                  title="上一帧 (,)"
                  aria-label="上一帧"
                >
                  <ChevronLeft size={15} />
                </button>
                <button
                  type="button"
                  className="player-ctrl-btn player-desktop-only motion-press"
                  style={{ width: 34, padding: 0 }}
                  onClick={() => stepFrame(1)}
                  title="下一帧 (.)"
                  aria-label="下一帧"
                >
                  <ChevronRight size={15} />
                </button>
                <span className="k-mono" style={{ fontSize: 12.5, marginLeft: 4, whiteSpace: 'nowrap' }}>
                  {fmtTime(curSec)}{' '}
                  <span className="player-time-total" style={{ color: 'rgba(255,255,255,0.45)' }}>
                    / {fmtTime(totalSec)}
                  </span>
                </span>
              </div>

              <div className="player-ctrl-group">
                <button
                  type="button"
                  className="player-ctrl-btn motion-press"
                  style={{ background: 'var(--k-gold)', color: '#141008', fontWeight: 600 }}
                  onClick={() => {
                    setPlaying(false);
                    setCaptureFrame(0);
                    setCaptureOpen(true);
                  }}
                >
                  <Bookmark size={13} fill="currentColor" /> 记高光
                </button>

                <button
                  ref={nightBtnRef}
                  type="button"
                  className={`player-ctrl-btn motion-press ${nightPreset || nightComp || sleepMode !== 'off' ? 'is-active' : ''}`}
                  onClick={() => setNightOpen((o) => !o)}
                  title="夜间/躺看模式"
                >
                  <Moon size={14} /> <span className="player-desktop-only">夜间/躺看</span>
                </button>

                <button
                  ref={tracksBtnRef}
                  type="button"
                  className="player-ctrl-btn motion-press"
                  onClick={() => setTracksOpen((o) => !o)}
                  title="清晰度、倍速、音轨与字幕"
                >
                  <Settings2 size={14} /> <span className="player-desktop-only">{quality.label} · {SPEEDS[speedIdx]}x</span>
                </button>

                <button
                  type="button"
                  className="player-ctrl-btn motion-press"
                  style={{ width: 32, padding: 0 }}
                  onClick={() => setLocked(true)}
                  title="锁定触控屏防误触"
                  aria-label="锁定触控屏防误触"
                >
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
                <button
                  key={t}
                  type="button"
                  className={`preset-chip ${mobileTab === t ? 'is-active' : ''}`}
                  style={mobileTab === t ? { background: 'var(--k-ivory)', color: 'var(--k-ivory-fg)' } : undefined}
                  onClick={() => setMobileTab(t)}
                >
                  {label}
                </button>
              ))}
            </div>
            <button
              type="button"
              style={{ fontSize: 11.5, color: 'var(--k-gold)' }}
              onClick={() => setIosNativeFallback((v) => !v)}
            >
              {iosNativeFallback ? '切回容器全屏' : '原生兼容态'}
            </button>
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
              <button
                type="button"
                className={`segmented-btn ${drawerTab === 'lines' ? 'is-active' : ''}`}
                onClick={() => setDrawerTab('lines')}
              >
                台词与对齐
              </button>
              <button
                type="button"
                className={`segmented-btn ${drawerTab === 'hl' ? 'is-active' : ''}`}
                onClick={() => setDrawerTab('hl')}
              >
                高光 ({workHighlights.length})
              </button>
            </div>
            <button type="button" className="k-btn-icon" style={{ width: 30, height: 30 }} onClick={() => setDrawerOpen(false)} aria-label="收起抽屉">
              <X size={14} />
            </button>
          </div>
          {drawerTab === 'lines' ? renderLinesContent() : renderHighlightsList()}
        </div>
      </aside>

      {/* L2 Anchored Popovers right above Bottom Controls (Zero Screen Dimming on Desktop!) */}
      <AnchoredPopover
        open={nightOpen}
        onClose={() => setNightOpen(false)}
        anchorRef={nightBtnRef}
        placement="top"
        align="right"
        width={330}
        sheetTitle="夜间 / 躺看场景联动"
      >
        {renderNightControls()}
      </AnchoredPopover>

      <AnchoredPopover
        open={tracksOpen}
        onClose={() => setTracksOpen(false)}
        anchorRef={tracksBtnRef}
        placement="top"
        align="right"
        width={340}
        sheetTitle="清晰度、倍速、音轨与字幕"
      >
        <div style={{ display: 'flex', flexDirection: 'column', gap: 14, fontSize: 12.5 }}>
          <div>
            <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 6 }}>清晰度与转码路径</div>
            <div className="k-menu-list">
              {QUALITIES.map((q, i) => (
                <button
                  key={q.id}
                  type="button"
                  className="k-menu-item"
                  style={qualityIdx === i ? { background: 'var(--k-accent-soft)', color: '#fff' } : undefined}
                  onClick={() => {
                    setQualityIdx(i);
                    notify(`已切换清晰度：${q.path}`);
                  }}
                >
                  <span>{q.label}</span>
                  <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>{q.bitrate}</span>
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span style={{ color: 'var(--k-text-2)' }}>常驻倍速</span>
            <div style={{ display: 'inline-flex', gap: 4 }}>
              {SPEEDS.map((sp, i) => (
                <button
                  key={sp}
                  type="button"
                  className="k-mono"
                  style={{
                    padding: '4px 8px',
                    borderRadius: 6,
                    fontSize: 11.5,
                    background: speedIdx === i ? 'var(--k-ivory)' : 'var(--k-surface-2)',
                    color: speedIdx === i ? 'var(--k-ivory-fg)' : 'var(--k-text-2)',
                    fontWeight: speedIdx === i ? 600 : 400,
                  }}
                  onClick={() => setSpeedIdx(i)}
                >
                  {sp}x
                </button>
              ))}
            </div>
          </div>

          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <span style={{ color: 'var(--k-text-2)' }}>画面裁切</span>
            <div style={{ display: 'inline-flex', gap: 4 }}>
              {FITS.map((f, i) => (
                <button
                  key={f.id}
                  type="button"
                  style={{
                    padding: '4px 8px',
                    borderRadius: 6,
                    fontSize: 11.5,
                    background: fitIdx === i ? 'var(--k-ivory)' : 'var(--k-surface-2)',
                    color: fitIdx === i ? 'var(--k-ivory-fg)' : 'var(--k-text-2)',
                  }}
                  onClick={() => setFitIdx(i)}
                >
                  {f.label}
                </button>
              ))}
            </div>
          </div>

          {work.media && (
            <>
              <div>
                <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 6 }}>音轨</div>
                <div className="k-menu-list">
                  {work.media.audioTracks.map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      className="k-menu-item"
                      style={audioId === t.id ? { background: 'rgba(255,255,255,0.09)' } : undefined}
                      onClick={() => {
                        setAudioId(t.id);
                        notify(`音轨切换：${t.label}`);
                      }}
                    >
                      <span className="k-truncate">{t.label}</span>
                      <span className="k-mono" style={{ fontSize: 11, color: 'var(--k-text-3)' }}>{t.channels}</span>
                    </button>
                  ))}
                </div>
              </div>

              <div>
                <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginBottom: 6 }}>字幕轨（ASS 前端 libass / PGS 自动切 L3 烧录）</div>
                <div className="k-menu-list">
                  {work.media.subtitles.map((s) => (
                    <button
                      key={s.id}
                      type="button"
                      className="k-menu-item"
                      style={subId === s.id ? { background: 'rgba(255,255,255,0.09)' } : undefined}
                      onClick={() => {
                        setSubId(s.id);
                        notify(s.format === 'PGS' ? '已选 PGS 图形字幕：自动切入 L3 RTX 3070 实时烧录' : `已切换字幕：${s.label}`);
                      }}
                    >
                      <span className="k-truncate">{s.label}</span>
                      <span className="k-mono" style={{ fontSize: 11, color: s.format === 'PGS' ? 'var(--k-accent)' : 'var(--k-text-3)' }}>
                        {s.format}
                      </span>
                    </button>
                  ))}
                </div>
              </div>
            </>
          )}
        </div>
      </AnchoredPopover>

      {/* L4 Bespoke N-Key 5-Frame Filmstrip Capture Workbench */}
      <WorkbenchDialog open={captureOpen} onClose={() => setCaptureOpen(false)} wide>
        <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <div>
              <h3 style={{ fontSize: 15.5, fontWeight: 600 }}>定格原画高光 · 5 帧胶片微调</h3>
              <p style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                后端直接从原件抽帧并强制执行 HDR → SDR 色调映射 · 可按 , / . 键微调
              </p>
            </div>
            <button type="button" className="k-btn-icon" onClick={() => setCaptureOpen(false)} aria-label="关闭">
              <X size={15} />
            </button>
          </div>

          <div style={{ position: 'relative', aspectRatio: '16 / 9', borderRadius: 12, overflow: 'hidden', background: '#000' }}>
            <img
              src={work.backdropUrl}
              alt=""
              style={{
                width: '100%',
                height: '100%',
                objectFit: 'cover',
                objectPosition: `${50 + captureFrame * 1.5}% 35%`,
                transition: 'object-position 150ms ease',
              }}
            />
            <span className="k-mono" style={{ position: 'absolute', top: 10, left: 10, padding: '3px 8px', borderRadius: 6, background: 'rgba(0,0,0,0.72)', color: 'var(--k-gold)', fontSize: 12 }}>
              {fmtTime(curSec)} · {captureFrame >= 0 ? `+${captureFrame}f` : `${captureFrame}f`}
            </span>
            {captureBurnSub && (
              <div className="hl-quote-overlay">
                <div style={{ fontSize: 15, color: 'var(--k-quote-ink)' }}>{activeLine.zh}</div>
                <div style={{ fontSize: 12, color: 'var(--k-quote-sub)', marginTop: 2 }}>{activeLine.en}</div>
              </div>
            )}
          </div>

          {/* 5-Frame Mini Filmstrip */}
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(5, 1fr)', gap: 8 }}>
            {[-2, -1, 0, 1, 2].map((f) => (
              <button
                key={f}
                type="button"
                className="motion-press"
                style={{
                  position: 'relative',
                  aspectRatio: '16 / 9',
                  borderRadius: 8,
                  overflow: 'hidden',
                  boxShadow: captureFrame === f ? '0 0 0 2px var(--k-gold)' : '0 0 0 1px var(--k-hairline)',
                }}
                onClick={() => setCaptureFrame(f)}
              >
                <img
                  src={work.backdropUrl}
                  alt=""
                  style={{ width: '100%', height: '100%', objectFit: 'cover', objectPosition: `${50 + f * 2}% 35%` }}
                />
                <span className="k-mono" style={{ position: 'absolute', right: 5, bottom: 3, fontSize: 11, textShadow: '0 1px 4px #000' }}>
                  {f === 0 ? '0' : f > 0 ? `+${f}` : f}
                </span>
              </button>
            ))}
          </div>

          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', fontSize: 12.5 }}>
            <span style={{ color: 'var(--k-text-2)' }}>截图字幕合成</span>
            <button
              type="button"
              className="preset-chip is-active"
              style={{ height: 30 }}
              onClick={() => setCaptureBurnSub((v) => !v)}
            >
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
            <button type="button" className="k-btn-ghost" onClick={() => setCaptureOpen(false)}>
              取消
            </button>
            <button
              type="button"
              className="k-btn-ivory motion-press"
              onClick={() => {
                addHighlight({
                  workId: work.id,
                  workTitle: work.title,
                  workYear: work.year,
                  timestampSec: Math.round(curSec),
                  stillUrl: work.backdropUrl,
                  quoteZh: activeLine.zh,
                  quoteEn: activeLine.en,
                  note: captureNote.trim() || '原画微调高光定格',
                  tags: ['对白'],
                  starred: true,
                  burnSubtitle: captureBurnSub,
                });
                setCaptureNote('');
                setCaptureOpen(false);
              }}
            >
              保存高光
            </button>
          </div>
        </div>
      </WorkbenchDialog>

      {/* L4 Dialogue Long-Strip Preview from Selected Subtitle Lines */}
      <DialogueStitchDialog
        open={stitchOpen}
        onClose={() => setStitchOpen(false)}
        workTitle={work.title}
        frames={DUNE_SUBTITLE_LINES.filter((l) => selectedLineIds.includes(l.id)).map((l) => ({
          stillUrl: work.backdropUrl,
          zh: l.zh,
          en: l.en,
        }))}
      />
    </div>
  );
}
