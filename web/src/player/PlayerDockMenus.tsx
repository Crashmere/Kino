import { useMemo, useState } from 'react';
import {
  Check,
  ChevronLeft,
  ChevronRight,
  Gauge,
  HelpCircle,
  Layers,
  Moon,
  PictureInPicture2,
  Search,
  Subtitles,
  Volume2,
} from 'lucide-react';
import { isEnSubtitle, isGraphicSubtitle, isZhSubtitle, sortSubtitlesSmart } from './format';
import type { PlaybackPlan, SubtitleTrack } from '../types';

export const SPEEDS = [0.5, 0.75, 1.0, 1.25, 1.5, 2.0, 3.0] as const;

export const FITS = [
  { id: 'fit', label: '适应 Fit' },
  { id: 'cover', label: '填充 Cover' },
  { id: 'crop219', label: '裁切 21:9' },
] as const;

export type SleepMode = 'off' | '15' | '30' | '60' | 'ep_end';
export type DrillPage = 'root' | 'subs' | 'audio' | 'quality' | 'speed' | 'night';

export interface NightControlProps {
  nightPreset: boolean;
  nightComp: boolean;
  gainPct: number;
  dimPct: number;
  sleepMode: SleepMode;
  supportsWebkitFs: boolean;
  iosNativeFallback: boolean;
  onToggleNightPreset: () => void;
  onToggleNightComp: () => void;
  onChangeGainPct: (v: number) => void;
  onChangeDimPct: (v: number) => void;
  onChangeSleepMode: (m: SleepMode) => void;
  onToggleIosNative: () => void;
}

export function NightControlsSection({
  nightPreset,
  nightComp,
  gainPct,
  dimPct,
  sleepMode,
  supportsWebkitFs,
  iosNativeFallback,
  onToggleNightPreset,
  onToggleNightComp,
  onChangeGainPct,
  onChangeDimPct,
  onChangeSleepMode,
  onToggleIosNative,
}: NightControlProps) {
  return (
    <div className="td-night-stack">
      <div className="td-night-banner">
        <div>
          <div className="td-night-banner-title">一键夜间 / 躺看预设</div>
          <div className="td-night-banner-sub">深夜响度压缩 + 柔和降亮 + 本集播完停</div>
        </div>
        <button
          type="button"
          className={`td-pill-toggle motion-press ${nightPreset ? 'is-gold' : ''}`}
          onClick={onToggleNightPreset}
        >
          {nightPreset ? '已开启' : '开启'}
        </button>
      </div>

      <div className="td-setting-row">
        <div>
          <div className="td-setting-title">深夜动态响度压缩</div>
          <div className="td-setting-desc">抬升轻声对白，压低爆炸峰值</div>
        </div>
        <button
          type="button"
          className={`td-pill-toggle motion-press ${nightComp ? 'is-accent' : ''}`}
          onClick={onToggleNightComp}
        >
          {nightComp ? '开' : '关'}
        </button>
      </div>

      <div className="td-slider-block">
        <div className="td-slider-head">
          <span>Web Audio 音量增益</span>
          <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{gainPct}%</span>
        </div>
        <input
          type="range"
          min={100}
          max={300}
          step={10}
          value={gainPct}
          onChange={(e) => onChangeGainPct(Number(e.target.value))}
          className="k-slider"
        />
      </div>

      <div className="td-slider-block">
        <div className="td-slider-head">
          <span>夜间画面柔和降亮</span>
          <span className="k-mono" style={{ color: 'var(--k-text-2)' }}>-{dimPct}%</span>
        </div>
        <input
          type="range"
          min={0}
          max={50}
          step={5}
          value={dimPct}
          onChange={(e) => onChangeDimPct(Number(e.target.value))}
          className="k-slider"
        />
      </div>

      <div className="td-slider-block">
        <div className="td-setting-title">睡眠定时（本集播完停将压制连播并释放 nas GPU）</div>
        <div className="td-chip-row">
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
              className={`td-chip motion-press ${sleepMode === id ? 'is-active' : ''}`}
              onClick={() => onChangeSleepMode(id)}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      {supportsWebkitFs && (
        <div className="td-setting-row" style={{ paddingTop: 8, borderTop: '1px solid var(--k-hairline)' }}>
          <div>
            <div className="td-setting-title">iOS 系统原生全屏兼容态</div>
            <div className="td-setting-desc">降级为单轨 WebVTT 字幕与系统音频</div>
          </div>
          <button
            type="button"
            className={`td-pill-toggle motion-press ${iosNativeFallback ? 'is-gold' : ''}`}
            onClick={onToggleIosNative}
          >
            {iosNativeFallback ? '已切入' : '切换'}
          </button>
        </div>
      )}
    </div>
  );
}

interface QuickTracksPanelProps {
  plan: PlaybackPlan | null;
  activeAudioId: string;
  subId: string;
  secondarySubId: string;
  subScale: number;
  subOffset: number;
  onSelectAudio: (id: string, label: string) => void;
  onSelectSub: (sub: SubtitleTrack | 'off') => void;
  onSelectSecondarySub: (id: string) => void;
  onChangeSubScale: (scale: number) => void;
  onNudgeSubOffset: (nextOffset: number) => void;
  compact?: boolean;
}

export function QuickTracksPanel({
  plan,
  activeAudioId,
  subId,
  secondarySubId,
  subScale,
  subOffset,
  onSelectAudio,
  onSelectSub,
  onSelectSecondarySub,
  onChangeSubScale,
  onNudgeSubOffset,
  compact = false,
}: QuickTracksPanelProps) {
  const [langFilter, setLangFilter] = useState<'all' | 'zh' | 'en'>('all');
  const [query, setQuery] = useState('');
  const [secondaryPickerOpen, setSecondaryPickerOpen] = useState(false);

  const sortedSubs = useMemo(() => sortSubtitlesSmart(plan?.subtitles ?? []), [plan?.subtitles]);
  const zhCount = useMemo(() => sortedSubs.filter(isZhSubtitle).length, [sortedSubs]);
  const enCount = useMemo(() => sortedSubs.filter(isEnSubtitle).length, [sortedSubs]);

  const filteredSubs = useMemo(() => {
    let list = sortedSubs;
    if (langFilter === 'zh') list = list.filter(isZhSubtitle);
    else if (langFilter === 'en') list = list.filter(isEnSubtitle);
    const q = query.trim().toLowerCase();
    if (q) {
      list = list.filter(
        (s) =>
          s.label.toLowerCase().includes(q) ||
          s.lang.toLowerCase().includes(q) ||
          s.format.toLowerCase().includes(q),
      );
    }
    return list;
  }, [sortedSubs, langFilter, query]);

  const textSubsForSecondary = useMemo(
    () => sortedSubs.filter((s) => !isGraphicSubtitle(s) && s.id !== subId),
    [sortedSubs, subId],
  );
  const secondarySubObj = textSubsForSecondary.find((s) => s.id === secondarySubId);
  const showFilters = sortedSubs.length > 5;

  return (
    <div className="td-tracks-panel">
      {/* Audio Tracks */}
      {!compact && (plan?.audioTracks ?? []).length > 0 && (
        <div className="td-menu-section">
          <div className="td-menu-label">音轨（自动继承至后续集）</div>
          <div className="td-audio-list">
            {(plan?.audioTracks ?? []).map((t) => {
              const active = activeAudioId === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  className={`td-menu-item ${active ? 'is-selected' : ''}`}
                  onClick={() => {
                    if (!active) onSelectAudio(t.id, t.label);
                  }}
                >
                  <span className="td-menu-item-main k-truncate">
                    {active && <Check size={13} color="var(--k-accent-text)" />}
                    <span className="k-truncate">{t.label}</span>
                  </span>
                  <span className="k-mono td-menu-badge">{t.channels}</span>
                </button>
              );
            })}
          </div>
        </div>
      )}

      {/* Subtitles */}
      <div className="td-menu-section">
        <div className="td-menu-head">
          <span className="td-menu-label">字幕轨道</span>
          <span className="td-menu-count k-mono">共 {sortedSubs.length} 条</span>
        </div>

        {showFilters && (
          <div className="td-sub-filter-bar">
            <div className="td-chip-row">
              <button
                type="button"
                className={`td-chip-xs ${langFilter === 'all' ? 'is-active' : ''}`}
                onClick={() => setLangFilter('all')}
              >
                全部
              </button>
              {zhCount > 0 && (
                <button
                  type="button"
                  className={`td-chip-xs ${langFilter === 'zh' ? 'is-active' : ''}`}
                  onClick={() => setLangFilter('zh')}
                >
                  中文 ({zhCount})
                </button>
              )}
              {enCount > 0 && (
                <button
                  type="button"
                  className={`td-chip-xs ${langFilter === 'en' ? 'is-active' : ''}`}
                  onClick={() => setLangFilter('en')}
                >
                  EN ({enCount})
                </button>
              )}
            </div>
            <div className="td-mini-search">
              <Search size={12} color="var(--k-text-3)" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder="筛选语言 / 格式…"
              />
            </div>
          </div>
        )}

        <div className="td-sub-scroll">
          <button
            type="button"
            className={`td-menu-item ${subId === 'off' || !subId ? 'is-selected' : ''}`}
            onClick={() => onSelectSub('off')}
          >
            <span className="td-menu-item-main">
              {(subId === 'off' || !subId) && <Check size={13} color="var(--k-accent-text)" />}
              <span>关闭字幕</span>
            </span>
          </button>

          {filteredSubs.map((s) => {
            const active = subId === s.id;
            const graphic = isGraphicSubtitle(s);
            return (
              <button
                key={s.id}
                type="button"
                className={`td-menu-item ${active ? 'is-selected' : ''}`}
                onClick={() => onSelectSub(s)}
              >
                <span className="td-menu-item-main k-truncate">
                  {active && <Check size={13} color="var(--k-accent-text)" />}
                  <span className="k-truncate">{s.label}</span>
                </span>
                <span
                  className={`k-mono td-menu-badge ${graphic ? 'is-warn' : ''}`}
                  title={graphic ? '图形字幕走 RTX 3070 L3 实时烧录' : undefined}
                >
                  {s.format}
                </span>
              </button>
            );
          })}

          {filteredSubs.length === 0 && sortedSubs.length > 0 && (
            <div className="td-empty-hint">未匹配到该语言或格式的字幕</div>
          )}
          {sortedSubs.length === 0 && (
            <div className="td-empty-hint">当前影片暂无内封或外挂字幕</div>
          )}
        </div>

        {/* Custom Secondary Bilingual Subtitle Picker */}
        {textSubsForSecondary.length > 0 && (
          <div className="td-secondary-sub-box">
            <button
              type="button"
              className="td-secondary-trigger"
              onClick={() => setSecondaryPickerOpen((o) => !o)}
            >
              <span style={{ color: 'var(--k-text-2)' }}>双语副字幕</span>
              <span className="td-secondary-val k-truncate">
                {secondarySubObj ? secondarySubObj.label : '未开启'}
                <ChevronRight
                  size={13}
                  style={{
                    transform: secondaryPickerOpen ? 'rotate(90deg)' : undefined,
                    transition: 'transform 160ms var(--k-ease)',
                  }}
                />
              </span>
            </button>
            {secondaryPickerOpen && (
              <div className="td-secondary-list">
                <button
                  type="button"
                  className={`td-menu-item ${!secondarySubId ? 'is-selected' : ''}`}
                  onClick={() => {
                    onSelectSecondarySub('');
                    setSecondaryPickerOpen(false);
                  }}
                >
                  <span>不开启副字幕</span>
                  {!secondarySubId && <Check size={12} color="var(--k-accent-text)" />}
                </button>
                {textSubsForSecondary.slice(0, 12).map((s) => (
                  <button
                    key={s.id}
                    type="button"
                    className={`td-menu-item ${secondarySubId === s.id ? 'is-selected' : ''}`}
                    onClick={() => {
                      onSelectSecondarySub(s.id);
                      setSecondaryPickerOpen(false);
                    }}
                  >
                    <span className="k-truncate">{s.label}</span>
                    <span className="k-mono td-menu-badge">{s.format}</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}
      </div>

      {/* Live Subtitle Size & Offset Fine-Tune */}
      {subId && subId !== 'off' && (
        <div className="td-sub-style-bar">
          <div className="td-sub-style-row">
            <span className="td-menu-label" style={{ margin: 0 }}>字幕字号</span>
            <div className="td-chip-row">
              {[85, 100, 115, 130].map((sz) => (
                <button
                  key={sz}
                  type="button"
                  className={`td-chip-xs k-mono ${subScale === sz ? 'is-active' : ''}`}
                  onClick={() => onChangeSubScale(sz)}
                >
                  {sz}%
                </button>
              ))}
            </div>
          </div>
          <div className="td-sub-style-row">
            <span className="td-menu-label" style={{ margin: 0 }}>
              偏移 <strong className="k-mono" style={{ color: 'var(--k-text)' }}>{subOffset >= 0 ? `+${subOffset.toFixed(1)}` : subOffset.toFixed(1)}s</strong>
            </span>
            <div className="td-chip-row">
              {[-0.5, -0.1, 0.1, 0.5].map((d) => (
                <button
                  key={d}
                  type="button"
                  className="td-chip-xs k-mono motion-press"
                  onClick={() => onNudgeSubOffset(subOffset + d)}
                >
                  {d > 0 ? `+${d}` : d}
                </button>
              ))}
              {Math.abs(subOffset) >= 0.05 && (
                <button
                  type="button"
                  className="td-chip-xs k-mono"
                  onClick={() => onNudgeSubOffset(0)}
                >
                  归零
                </button>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}

interface TheaterDrillMenuProps extends NightControlProps {
  plan: PlaybackPlan | null;
  activeQuality: string;
  activeAudioId: string;
  subId: string;
  secondarySubId: string;
  subScale: number;
  subOffset: number;
  speedIdx: number;
  fitIdx: number;
  drillPage: DrillPage;
  drillDir: 'fwd' | 'back';
  onChangeDrillPage: (page: DrillPage, dir: 'fwd' | 'back') => void;
  onSelectQuality: (id: string, label: string) => void;
  onSelectAudio: (id: string, label: string) => void;
  onSelectSub: (sub: SubtitleTrack | 'off') => void;
  onSelectSecondarySub: (id: string) => void;
  onChangeSubScale: (scale: number) => void;
  onNudgeSubOffset: (nextOffset: number) => void;
  onSelectSpeedIdx: (idx: number) => void;
  onSelectFitIdx: (idx: number) => void;
  onStepFrame: (dir: -1 | 1) => void;
  onTogglePiP: () => void;
  onOpenShortcuts: () => void;
  hideRootTitle?: boolean;
}

export function TheaterDrillMenu(props: TheaterDrillMenuProps) {
  const {
    plan,
    activeQuality,
    activeAudioId,
    subId,
    secondarySubId,
    subScale,
    subOffset,
    speedIdx,
    fitIdx,
    drillPage,
    drillDir,
    onChangeDrillPage,
    onSelectQuality,
    onSelectAudio,
    onSelectSub,
    onSelectSecondarySub,
    onChangeSubScale,
    onNudgeSubOffset,
    onSelectSpeedIdx,
    onSelectFitIdx,
    onStepFrame,
    onTogglePiP,
    onOpenShortcuts,
  } = props;

  const activeSubObj = (plan?.subtitles ?? []).find((s) => s.id === subId);
  const activeAudioObj = (plan?.audioTracks ?? []).find((a) => a.id === activeAudioId);
  const activeQualityObj = (plan?.qualities ?? []).find((q) => q.id === activeQuality);
  const animClass = drillDir === 'fwd' ? 'td-drill-fwd' : 'td-drill-back';

  if (drillPage === 'root') {
    const nightSummary = props.nightPreset
      ? '夜间预设开'
      : props.sleepMode !== 'off'
        ? props.sleepMode === 'ep_end'
          ? '本集播完停'
          : `${props.sleepMode}m 定时`
        : props.nightComp || props.dimPct > 0 || props.gainPct > 100
          ? '自定义'
          : '关闭';

    return (
      <div key="root" className={`td-drill-view ${animClass}`}>
        {!props.hideRootTitle && (
          <div className="td-drill-title-bar">
            <span>播放控制</span>
            <span className="k-mono td-tier-pill">{plan?.tier ?? 'L1'}</span>
          </div>
        )}
        <div className="td-drill-list">
          <button type="button" className="td-drill-row" onClick={() => onChangeDrillPage('subs', 'fwd')}>
            <span className="td-drill-row-left">
              <Subtitles size={15} />
              <span>字幕</span>
            </span>
            <span className="td-drill-row-right">
              <span className="k-truncate">
                {subId === 'off' || !activeSubObj ? '关闭' : activeSubObj.label}
              </span>
              <span className="k-mono td-count-dot">{(plan?.subtitles ?? []).length}</span>
              <ChevronRight size={14} />
            </span>
          </button>

          <button type="button" className="td-drill-row" onClick={() => onChangeDrillPage('audio', 'fwd')}>
            <span className="td-drill-row-left">
              <Volume2 size={15} />
              <span>音轨</span>
            </span>
            <span className="td-drill-row-right">
              <span className="k-truncate">{activeAudioObj?.label ?? '默认音轨'}</span>
              <ChevronRight size={14} />
            </span>
          </button>

          <button type="button" className="td-drill-row" onClick={() => onChangeDrillPage('quality', 'fwd')}>
            <span className="td-drill-row-left">
              <Layers size={15} />
              <span>清晰度与路径</span>
            </span>
            <span className="td-drill-row-right">
              <span className="k-truncate">{activeQualityObj?.label ?? '自动'}</span>
              <ChevronRight size={14} />
            </span>
          </button>

          <button type="button" className="td-drill-row" onClick={() => onChangeDrillPage('speed', 'fwd')}>
            <span className="td-drill-row-left">
              <Gauge size={15} />
              <span>倍速与画面</span>
            </span>
            <span className="td-drill-row-right">
              <span className="k-mono">{SPEEDS[speedIdx]}x · {FITS[fitIdx].label.split(' ')[0]}</span>
              <ChevronRight size={14} />
            </span>
          </button>

          <button type="button" className="td-drill-row" onClick={() => onChangeDrillPage('night', 'fwd')}>
            <span className="td-drill-row-left">
              <Moon size={15} />
              <span>夜间 / 躺看与睡眠</span>
            </span>
            <span className="td-drill-row-right">
              <span style={{ color: props.nightPreset || props.sleepMode !== 'off' ? 'var(--k-gold)' : undefined }}>
                {nightSummary}
              </span>
              <ChevronRight size={14} />
            </span>
          </button>
        </div>
      </div>
    );
  }

  const renderBack = (title: string) => (
    <button
      type="button"
      className="td-drill-back-btn"
      onClick={() => onChangeDrillPage('root', 'back')}
    >
      <ChevronLeft size={15} />
      <span>{title}</span>
    </button>
  );

  if (drillPage === 'subs') {
    return (
      <div key="subs" className={`td-drill-view ${animClass}`}>
        {renderBack(`字幕 (${(plan?.subtitles ?? []).length})`)}
        <QuickTracksPanel
          plan={plan}
          activeAudioId={activeAudioId}
          subId={subId}
          secondarySubId={secondarySubId}
          subScale={subScale}
          subOffset={subOffset}
          onSelectAudio={onSelectAudio}
          onSelectSub={onSelectSub}
          onSelectSecondarySub={onSelectSecondarySub}
          onChangeSubScale={onChangeSubScale}
          onNudgeSubOffset={onNudgeSubOffset}
          compact
        />
      </div>
    );
  }

  if (drillPage === 'audio') {
    const tracks = plan?.audioTracks ?? [];
    return (
      <div key="audio" className={`td-drill-view ${animClass}`}>
        {renderBack('音轨切换')}
        <div className="td-audio-list">
          {tracks.length === 0 ? (
            <div className="td-empty-hint">仅单音轨直出</div>
          ) : (
            tracks.map((t) => {
              const active = activeAudioId === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  className={`td-menu-item ${active ? 'is-selected' : ''}`}
                  onClick={() => {
                    if (!active) onSelectAudio(t.id, t.label);
                  }}
                >
                  <span className="td-menu-item-main k-truncate">
                    {active && <Check size={13} color="var(--k-accent-text)" />}
                    <span className="k-truncate">{t.label}</span>
                  </span>
                  <span className="k-mono td-menu-badge">{t.channels}</span>
                </button>
              );
            })
          )}
        </div>
      </div>
    );
  }

  if (drillPage === 'quality') {
    const isTranscoding = Boolean(plan?.isTranscoding || plan?.tier === 'L3');
    return (
      <div key="quality" className={`td-drill-view ${animClass}`}>
        {renderBack('清晰度与转码路径')}
        {plan && (
          <div className="td-path-banner">
            <div className="td-path-banner-head">
              <strong>{plan.nerdStats.pathLabel}</strong>
              <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{plan.nerdStats.bitrate}</span>
            </div>
            <div className="td-path-banner-sub">
              {plan.transcodeReason ? `${plan.transcodeReason} · ` : ''}
              {plan.nerdStats.engine}
            </div>
          </div>
        )}
        <div className="td-audio-list">
          {(plan?.qualities ?? []).map((q) => {
            const active = activeQuality === q.id;
            const hint =
              q.bitrateKbps > 0
                ? `${(q.bitrateKbps / 1000).toFixed(1)} Mbps`
                : isTranscoding && active
                  ? '原分辨率 GPU 转码'
                  : '原画直出 / 优先无损';
            return (
              <button
                key={q.id}
                type="button"
                className={`td-menu-item ${active ? 'is-selected' : ''}`}
                onClick={() => {
                  if (!active) onSelectQuality(q.id, q.label);
                }}
              >
                <span className="td-menu-item-main">
                  {active && <Check size={13} color="var(--k-accent-text)" />}
                  <span>{q.label}</span>
                </span>
                <span className="k-mono td-menu-badge">{hint}</span>
              </button>
            );
          })}
        </div>
      </div>
    );
  }

  if (drillPage === 'speed') {
    return (
      <div key="speed" className={`td-drill-view ${animClass}`}>
        {renderBack('倍速、画面与微调')}
        <div className="td-speed-stack">
          <div className="td-menu-section">
            <div className="td-menu-label">常驻倍速（按住画面或 → 临时 2x）</div>
            <div className="td-speed-grid">
              {SPEEDS.map((sp, i) => (
                <button
                  key={sp}
                  type="button"
                  className={`td-speed-btn k-mono motion-press ${speedIdx === i ? 'is-active' : ''}`}
                  onClick={() => onSelectSpeedIdx(i)}
                >
                  {sp}x
                </button>
              ))}
            </div>
          </div>

          <div className="td-menu-section">
            <div className="td-menu-label">画面比例裁切</div>
            <div className="td-fit-grid">
              {FITS.map((f, i) => (
                <button
                  key={f.id}
                  type="button"
                  className={`td-fit-btn motion-press ${fitIdx === i ? 'is-active' : ''}`}
                  onClick={() => onSelectFitIdx(i)}
                >
                  {f.label}
                </button>
              ))}
            </div>
          </div>

          <div className="td-menu-section">
            <div className="td-menu-label">精密步进与工具</div>
            <div className="td-tools-grid">
              <button type="button" className="td-tool-btn motion-press" onClick={() => onStepFrame(-1)}>
                <ChevronLeft size={14} /> 上一帧 (,)
              </button>
              <button type="button" className="td-tool-btn motion-press" onClick={() => onStepFrame(1)}>
                下一帧 (.) <ChevronRight size={14} />
              </button>
              <button type="button" className="td-tool-btn motion-press" onClick={onTogglePiP}>
                <PictureInPicture2 size={14} /> 画中画 PiP
              </button>
              <button type="button" className="td-tool-btn motion-press" onClick={onOpenShortcuts}>
                <HelpCircle size={14} /> 快捷键 (?)
              </button>
            </div>
          </div>
        </div>
      </div>
    );
  }

  return (
    <div key="night" className={`td-drill-view ${animClass}`}>
      {renderBack('夜间 / 躺看与睡眠')}
      <NightControlsSection
        nightPreset={props.nightPreset}
        nightComp={props.nightComp}
        gainPct={props.gainPct}
        dimPct={props.dimPct}
        sleepMode={props.sleepMode}
        supportsWebkitFs={props.supportsWebkitFs}
        iosNativeFallback={props.iosNativeFallback}
        onToggleNightPreset={props.onToggleNightPreset}
        onToggleNightComp={props.onToggleNightComp}
        onChangeGainPct={props.onChangeGainPct}
        onChangeDimPct={props.onChangeDimPct}
        onChangeSleepMode={props.onChangeSleepMode}
        onToggleIosNative={props.onToggleIosNative}
      />
    </div>
  );
}
