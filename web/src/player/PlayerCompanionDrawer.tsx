import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Bookmark,
  Check,
  CheckCircle2,
  Compass,
  Play,
  Search,
  Sparkles,
  X,
} from 'lucide-react';
import { RollingNumber, useSlidingIndicator } from '../core/motion';
import { fmtTime } from './format';
import { NightControlsSection, type NightControlProps } from './PlayerDockMenus';
import type { ChapterItem, Episode, Highlight, SubtitleLine, Work } from '../types';

export type CompanionTab = 'lines' | 'hl' | 'chapters' | 'episodes' | 'night';

interface PlayerCompanionDrawerProps {
  mode: 'overlay' | 'mobile-inline';
  open: boolean;
  activeTab: CompanionTab;
  onChangeTab: (tab: CompanionTab) => void;
  onClose?: () => void;
  work?: Work;
  activeEpisodeId?: string;
  curSec: number;
  totalSec: number;
  cues: SubtitleLine[];
  subOffset: number;
  followCues: boolean;
  onToggleFollowCues: (next: boolean) => void;
  selectedLineIds: string[];
  onToggleLineSelect: (id: string) => void;
  onClearLineSelection: () => void;
  onOpenStitch: () => void;
  onJumpTo: (sec: number) => void;
  onAlignSubToFrame: (lineSec: number) => void;
  onNudgeSubOffset: (nextOffset: number) => void;
  highlights: Highlight[];
  onOpenCapture: () => void;
  chapters: ChapterItem[];
  onSelectEpisode: (ep: Episode) => void;
  nightProps?: NightControlProps;
}

const WINDOW_RADIUS = 90;

export function PlayerCompanionDrawer({
  mode,
  open,
  activeTab,
  onChangeTab,
  onClose,
  work,
  activeEpisodeId,
  curSec,
  totalSec,
  cues,
  subOffset,
  followCues,
  onToggleFollowCues,
  selectedLineIds,
  onToggleLineSelect,
  onClearLineSelection,
  onOpenStitch,
  onJumpTo,
  onAlignSubToFrame,
  onNudgeSubOffset,
  highlights,
  onOpenCapture,
  chapters,
  onSelectEpisode,
  nightProps,
}: PlayerCompanionDrawerProps) {
  const [subQuery, setSubQuery] = useState('');
  const [manualAnchorIdx, setManualAnchorIdx] = useState<number | null>(null);
  const [userScrolledAway, setUserScrolledAway] = useState(false);
  const cuesScrollRef = useRef<HTMLDivElement>(null);
  const activeCueElRef = useRef<HTMLDivElement>(null);
  const programmaticScrollRef = useRef(false);
  const tabsRef = useRef<HTMLDivElement>(null);

  const isSeries = work?.kind === 'series' && (work.seasons?.length ?? 0) > 0;
  const hasChapters = chapters.length > 0;

  const tabs = useMemo(() => {
    const out: { id: CompanionTab; label: string }[] = [
      { id: 'lines', label: '台词' },
      { id: 'hl', label: `高光${highlights.length > 0 ? ` (${highlights.length})` : ''}` },
    ];
    if (hasChapters) out.push({ id: 'chapters', label: `章节 (${chapters.length})` });
    if (isSeries) out.push({ id: 'episodes', label: '选集' });
    if (mode === 'mobile-inline' && nightProps) out.push({ id: 'night', label: '夜间' });
    return out;
  }, [highlights.length, hasChapters, chapters.length, isSeries, mode, nightProps]);

  const effectiveTab: CompanionTab = tabs.some((t) => t.id === activeTab) ? activeTab : 'lines';
  useSlidingIndicator(tabsRef, open ? effectiveTab : null);

  // Binary search current cue index across FULL cue dataset (zero 400-line truncation)
  const activeCueIdx = useMemo(() => {
    if (!cues.length) return -1;
    const eff = curSec - subOffset;
    let lo = 0;
    let hi = cues.length - 1;
    let best = 0;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (cues[mid].sec <= eff) {
        best = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    return best;
  }, [cues, curSec, subOffset]);

  // Search full movie or windowed slice around current / manual anchor
  const { visibleCues, windowStart, windowEnd } = useMemo(() => {
    const q = subQuery.trim().toLowerCase();
    if (q) {
      const hits = cues.filter(
        (l) =>
          l.zh.toLowerCase().includes(q) ||
          l.en.toLowerCase().includes(q) ||
          (l.text ?? '').toLowerCase().includes(q),
      );
      return { visibleCues: hits.slice(0, 300), windowStart: 0, windowEnd: hits.length };
    }
    const anchor = manualAnchorIdx ?? Math.max(0, activeCueIdx);
    const start = Math.max(0, anchor - WINDOW_RADIUS);
    const end = Math.min(cues.length, anchor + WINDOW_RADIUS + 1);
    return { visibleCues: cues.slice(start, end), windowStart: start, windowEnd: end };
  }, [cues, subQuery, manualAnchorIdx, activeCueIdx]);

  // Auto-center active cue when following playback
  useEffect(() => {
    if (!open || effectiveTab !== 'lines' || !followCues || subQuery.trim() || userScrolledAway) return;
    if (manualAnchorIdx != null) setManualAnchorIdx(null);
    const el = activeCueElRef.current;
    const container = cuesScrollRef.current;
    if (!el || !container) return;
    programmaticScrollRef.current = true;
    const targetTop = el.offsetTop - container.clientHeight / 2 + el.clientHeight / 2;
    container.scrollTo({ top: Math.max(0, targetTop), behavior: 'smooth' });
    const tid = window.setTimeout(() => {
      programmaticScrollRef.current = false;
    }, 360);
    return () => window.clearTimeout(tid);
  }, [activeCueIdx, open, effectiveTab, followCues, subQuery, userScrolledAway, manualAnchorIdx]);

  // Series seasons sorted (1, 2, 3... then Season 0 SP at end)
  const sortedSeasons = useMemo(() => {
    const list = [...(work?.seasons ?? [])];
    return list.sort((a, b) => {
      if (a.seasonNumber === 0) return 1;
      if (b.seasonNumber === 0) return -1;
      return a.seasonNumber - b.seasonNumber;
    });
  }, [work?.seasons]);

  const activeSeasonDefault = useMemo(() => {
    for (const s of sortedSeasons) {
      if ((s.episodes ?? []).some((e) => e.id === activeEpisodeId)) return s.seasonNumber;
    }
    return sortedSeasons[0]?.seasonNumber ?? 1;
  }, [sortedSeasons, activeEpisodeId]);

  const [selectedSeasonNum, setSelectedSeasonNum] = useState<number>(activeSeasonDefault);
  useEffect(() => {
    setSelectedSeasonNum(activeSeasonDefault);
  }, [activeSeasonDefault]);

  const activeSeason = sortedSeasons.find((s) => s.seasonNumber === selectedSeasonNum) ?? sortedSeasons[0];

  const activeChapter = useMemo(() => {
    if (!chapters.length) return null;
    return chapters.find((c) => curSec >= c.startSec && curSec < c.endSec) ?? null;
  }, [chapters, curSec]);

  const bodyContent = (
    <>
      {effectiveTab === 'lines' && (
        <div className="td-comp-col">
          <div className="td-comp-toolbar">
            <div className="td-comp-search">
              <Search size={14} color="var(--k-text-3)" />
              <input
                type="text"
                value={subQuery}
                onChange={(e) => setSubQuery(e.target.value)}
                placeholder={cues.length > 0 ? `搜索全片 ${cues.length} 句台词…` : '当前影片暂无文本字幕'}
              />
              {subQuery && (
                <button type="button" className="td-clear-x" onClick={() => setSubQuery('')} aria-label="清空搜索">
                  <X size={12} />
                </button>
              )}
              {cues.length > 0 && !subQuery && (
                <button
                  type="button"
                  className={`td-follow-pill ${followCues && !userScrolledAway ? 'is-on' : ''}`}
                  onClick={() => {
                    setManualAnchorIdx(null);
                    setUserScrolledAway(false);
                    onToggleFollowCues(!followCues || userScrolledAway);
                  }}
                  title="自动跟随当前播放台词"
                >
                  {followCues && !userScrolledAway ? '● 跟随' : '跟随'}
                </button>
              )}
            </div>

            {cues.length > 0 && (
              <div className="td-offset-strip">
                <span style={{ color: 'var(--k-text-2)' }}>
                  偏移 <strong className="k-mono" style={{ color: 'var(--k-text)' }}>{subOffset >= 0 ? `+${subOffset.toFixed(1)}` : subOffset.toFixed(1)}s</strong>
                </span>
                <div className="td-chip-row">
                  {[-0.5, -0.1, 0.1, 0.5].map((d) => (
                    <button
                      key={d}
                      type="button"
                      className="td-offset-btn k-mono motion-press"
                      onClick={() => onNudgeSubOffset(subOffset + d)}
                    >
                      {d > 0 ? `+${d}` : d}
                    </button>
                  ))}
                </div>
              </div>
            )}
          </div>

          <div
            ref={cuesScrollRef}
            className="td-comp-scroll"
            onScroll={() => {
              if (!programmaticScrollRef.current && followCues && !subQuery) {
                setUserScrolledAway(true);
              }
            }}
          >
            {!subQuery && windowStart > 0 && (
              <button
                type="button"
                className="td-window-btn"
                onClick={() => {
                  setUserScrolledAway(true);
                  setManualAnchorIdx(Math.max(0, windowStart - WINDOW_RADIUS));
                }}
              >
                ↑ 查看更早台词（前 {windowStart} 句）
              </button>
            )}

            {visibleCues.length === 0 ? (
              <div className="td-empty-block">
                <div className="td-empty-hint">
                  {cues.length === 0 ? '当前影片暂无可检索的文本字幕' : '未匹配到相关台词'}
                </div>
              </div>
            ) : (
              visibleCues.map((line, i) => {
                const realIdx = subQuery ? -1 : windowStart + i;
                const isCurrent =
                  subQuery
                    ? Math.abs(line.sec + subOffset - curSec) < 3
                    : realIdx === activeCueIdx && Math.abs(line.sec + subOffset - curSec) < 8;
                const isSel = selectedLineIds.includes(line.id);
                return (
                  <div
                    key={line.id}
                    ref={isCurrent ? activeCueElRef : undefined}
                    className={`td-cue-row ${isCurrent ? 'is-current' : ''} ${isSel ? 'is-selected' : ''}`}
                  >
                    <button
                      type="button"
                      aria-label="勾选台词用于拼接长图"
                      className={`k-checkbox ${isSel ? 'is-checked' : ''}`}
                      style={{ marginTop: 2, flexShrink: 0 }}
                      onClick={() => onToggleLineSelect(line.id)}
                    >
                      {isSel && <Check size={11} strokeWidth={3} />}
                    </button>
                    <div className="td-cue-body">
                      <div className="td-cue-top">
                        <button
                          type="button"
                          className="k-mono td-cue-time"
                          onClick={() => onJumpTo(line.sec + subOffset)}
                        >
                          {fmtTime(line.sec, totalSec >= 3600)}
                        </button>
                        <button
                          type="button"
                          className="td-cue-align motion-press"
                          onClick={() => onAlignSubToFrame(line.sec)}
                        >
                          对齐到此帧
                        </button>
                      </div>
                      <button
                        type="button"
                        className="td-cue-text-btn"
                        onClick={() => onJumpTo(line.sec + subOffset)}
                      >
                        <div className="td-cue-zh">{line.zh || line.text}</div>
                        {line.en && <div className="td-cue-en">{line.en}</div>}
                      </button>
                    </div>
                  </div>
                );
              })
            )}

            {!subQuery && windowEnd < cues.length && (
              <button
                type="button"
                className="td-window-btn"
                onClick={() => {
                  setUserScrolledAway(true);
                  setManualAnchorIdx(Math.min(cues.length - 1, windowEnd + WINDOW_RADIUS));
                }}
              >
                ↓ 查看后续台词（剩余 {cues.length - windowEnd} 句）
              </button>
            )}
          </div>

          {userScrolledAway && !subQuery && cues.length > 0 && (
            <button
              type="button"
              className="td-recenter-pill motion-press"
              onClick={() => {
                setManualAnchorIdx(null);
                setUserScrolledAway(false);
                onToggleFollowCues(true);
              }}
            >
              <Compass size={13} /> 回到当前台词
            </button>
          )}

          {selectedLineIds.length >= 2 && (
            <div className="td-stitch-dock">
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12 }}>
                <span>
                  已选 <strong style={{ color: 'var(--k-gold)' }}><RollingNumber value={selectedLineIds.length} /></strong> 句
                </span>
                <button type="button" className="td-link-muted" onClick={onClearLineSelection}>
                  清空
                </button>
              </div>
              <button type="button" className="k-btn-ivory motion-press" style={{ height: 34, padding: '0 14px', fontSize: 12 }} onClick={onOpenStitch}>
                <Sparkles size={12} /> 拼接长图
              </button>
            </div>
          )}
        </div>
      )}

      {effectiveTab === 'hl' && (
        <div className="td-comp-scroll">
          {highlights.length === 0 ? (
            <div className="td-empty-block">
              <div className="td-empty-hint">按 N 键定格画面，自动原画抽帧 + HDR→SDR 色调映射</div>
              <button type="button" className="td-gold-cta motion-press" onClick={onOpenCapture}>
                <Bookmark size={13} fill="currentColor" /> 定格当前高光 (N)
              </button>
            </div>
          ) : (
            highlights.map((h) => (
              <button key={h.id} type="button" className="player-hl-row" onClick={() => onJumpTo(h.timestampSec)}>
                <img src={h.stillUrl} alt="" className="td-hl-thumb" />
                <div style={{ minWidth: 0, flex: 1 }}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 11.5 }}>
                    <span className="k-mono" style={{ color: 'var(--k-gold)' }}>
                      {fmtTime(h.timestampSec, totalSec >= 3600)}
                    </span>
                    <span style={{ color: 'var(--k-text-3)' }}>跳回</span>
                  </div>
                  <div className="k-truncate" style={{ fontSize: 12.5, color: '#fff', marginTop: 3 }}>
                    {h.quoteZh || h.note || '高光帧'}
                  </div>
                  {h.note && h.quoteZh && (
                    <div className="k-truncate" style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 2 }}>
                      {h.note}
                    </div>
                  )}
                </div>
              </button>
            ))
          )}
        </div>
      )}

      {effectiveTab === 'chapters' && (
        <div className="td-comp-scroll">
          {chapters.map((ch) => {
            const isCur = activeChapter?.index === ch.index;
            return (
              <button
                key={ch.index}
                type="button"
                className={`td-chapter-row ${isCur ? 'is-current' : ''}`}
                onClick={() => onJumpTo(ch.startSec)}
              >
                <span className="td-chapter-main k-truncate">
                  <span className="k-mono td-chapter-idx">{String(ch.index + 1).padStart(2, '0')}</span>
                  <span className="k-truncate">{ch.title || `Chapter ${ch.index + 1}`}</span>
                  {(ch.kind === 'op' || ch.kind === 'ed') && (
                    <span className="td-op-badge">{ch.kind.toUpperCase()}</span>
                  )}
                </span>
                <span className="k-mono td-chapter-time">{fmtTime(ch.startSec, totalSec >= 3600)}</span>
              </button>
            );
          })}
        </div>
      )}

      {effectiveTab === 'episodes' && isSeries && (
        <div className="td-comp-col">
          {sortedSeasons.length > 1 && (
            <div className="td-season-rail">
              {sortedSeasons.map((s) => (
                <button
                  key={s.id}
                  type="button"
                  className={`td-chip motion-press ${activeSeason?.seasonNumber === s.seasonNumber ? 'is-active' : ''}`}
                  onClick={() => setSelectedSeasonNum(s.seasonNumber)}
                >
                  {s.seasonNumber === 0 ? '特别篇 SP' : s.title || `第 ${s.seasonNumber} 季`}
                </button>
              ))}
            </div>
          )}
          <div className="td-comp-scroll">
            {(activeSeason?.episodes ?? []).map((ep) => {
              const isCur = ep.id === activeEpisodeId;
              const code =
                ep.seasonNumber === 0
                  ? `SP${String(ep.episodeNumber).padStart(2, '0')}`
                  : `E${String(ep.episodeNumber).padStart(2, '0')}`;
              return (
                <button
                  key={ep.id}
                  type="button"
                  disabled={!ep.hasMedia}
                  className={`td-ep-row ${isCur ? 'is-current' : ''}`}
                  onClick={() => {
                    if (ep.hasMedia && !isCur) onSelectEpisode(ep);
                  }}
                >
                  <div className="td-ep-top">
                    <span className="k-mono td-ep-code">{code}</span>
                    <span className="td-ep-title k-truncate">{ep.title || `第 ${ep.episodeNumber} 集`}</span>
                    {isCur ? (
                      <span className="td-ep-playing">
                        <Play size={10} fill="currentColor" stroke="none" /> 播放中
                      </span>
                    ) : ep.watched ? (
                      <CheckCircle2 size={14} color="var(--k-success)" />
                    ) : null}
                  </div>
                  <div className="td-ep-meta">
                    {ep.runtimeMin > 0 && <span className="k-mono">{ep.runtimeMin}m</span>}
                    {ep.specLabel && <span>{ep.specLabel}</span>}
                    {ep.insertAfter && (
                      <span style={{ color: 'var(--k-gold)' }}>建议接 S{ep.insertAfter.season}E{ep.insertAfter.episode} 后</span>
                    )}
                    {!ep.hasMedia && <span style={{ color: 'var(--k-text-3)' }}>暂无片源</span>}
                  </div>
                </button>
              );
            })}
          </div>
        </div>
      )}

      {effectiveTab === 'night' && nightProps && (
        <div className="td-comp-scroll" style={{ padding: 14 }}>
          <NightControlsSection {...nightProps} />
        </div>
      )}
    </>
  );

  if (mode === 'mobile-inline') {
    return (
      <div className="td-mobile-companion">
        <div className="td-mobile-tabs-head">
          <div ref={tabsRef} className="td-tab-strip motion-tabs">
            {tabs.map((t) => (
              <button
                key={t.id}
                type="button"
                className={`td-tab-btn ${effectiveTab === t.id ? 'is-active' : ''}`}
                onClick={() => onChangeTab(t.id)}
              >
                {t.label}
              </button>
            ))}
          </div>
        </div>
        {bodyContent}
      </div>
    );
  }

  // Desktop Always-Overlay Translucent Companion Sidebar (NEVER squishes video canvas!)
  return (
    <aside
      className={`td-overlay-drawer ${open ? 'is-open' : ''}`}
      aria-hidden={!open || undefined}
      inert={!open || undefined}
      onPointerDown={(e) => e.stopPropagation()}
      onPointerUp={(e) => e.stopPropagation()}
    >
      <div className="td-overlay-drawer-head">
        <div ref={tabsRef} className="td-tab-strip motion-tabs">
          {tabs.map((t) => (
            <button
              key={t.id}
              type="button"
              className={`td-tab-btn ${effectiveTab === t.id ? 'is-active' : ''}`}
              onClick={() => onChangeTab(t.id)}
            >
              {t.label}
            </button>
          ))}
        </div>
        {onClose && (
          <button type="button" className="td-icon-close motion-press" onClick={onClose} aria-label="收起边栏">
            <X size={15} />
          </button>
        )}
      </div>
      {bodyContent}
    </aside>
  );
}
