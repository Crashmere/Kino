import { useEffect, useMemo, useRef, useState } from 'react';
import { findSpriteAt, type SpriteCue } from './sprites';
import { fmtTime } from './format';
import type { ChapterItem, Highlight } from '../types';

interface PlayerTimelineProps {
  curSec: number;
  totalSec: number;
  bufferedEndSec: number;
  chapters: ChapterItem[];
  highlights: Highlight[];
  spriteCues: SpriteCue[];
  disabled?: boolean;
  onScrubStart: () => void;
  onScrubMove: (sec: number) => void;
  onScrubCommit: (sec: number, prevSec: number | null) => void;
  onScrubCancel: () => void;
  onHoverChange?: (hovering: boolean) => void;
}

export function PlayerTimeline({
  curSec,
  totalSec,
  bufferedEndSec,
  chapters,
  highlights,
  spriteCues,
  disabled = false,
  onScrubStart,
  onScrubMove,
  onScrubCommit,
  onScrubCancel,
  onHoverChange,
}: PlayerTimelineProps) {
  const [hoverPct, setHoverPct] = useState<number | null>(null);
  const [scrubbing, setScrubbing] = useState(false);
  const scrubStartRef = useRef<number | null>(null);
  const trackRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (disabled) {
      setHoverPct(null);
      setScrubbing(false);
      onHoverChange?.(false);
    }
  }, [disabled, onHoverChange]);

  const safeTotal = Math.max(1, totalSec);
  const playedPct = Math.max(0, Math.min(100, (curSec / safeTotal) * 100));
  const bufferedPct = Math.max(playedPct, Math.min(100, (bufferedEndSec / safeTotal) * 100));

  const hoverSec = hoverPct != null ? hoverPct * safeTotal : null;
  const hoveredSprite = useMemo(
    () => (hoverSec != null ? findSpriteAt(spriteCues, hoverSec) : null),
    [spriteCues, hoverSec],
  );
  const hoveredChapter = useMemo(() => {
    if (hoverSec == null || !chapters.length) return null;
    return chapters.find((c) => hoverSec >= c.startSec && hoverSec < c.endSec) ?? chapters[chapters.length - 1] ?? null;
  }, [chapters, hoverSec]);

  // Avoid noisy zebra stripes when > 24 chapters (e.g., LOTR 48-78 chapters)
  const showTicks = chapters.length > 1 && chapters.length <= 24;

  const updateHover = (pct: number | null) => {
    setHoverPct(pct);
    onHoverChange?.(pct != null);
  };

  const pctFromClientX = (clientX: number): number => {
    const rect = trackRef.current?.getBoundingClientRect();
    if (!rect || rect.width <= 0) return 0;
    return Math.max(0, Math.min(1, (clientX - rect.left) / rect.width));
  };

  return (
    <div
      ref={trackRef}
      className={`td-timeline ${scrubbing ? 'is-scrubbing' : ''}`}
      onPointerDown={(e) => {
        e.stopPropagation();
        if (disabled) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        const pct = pctFromClientX(e.clientX);
        scrubStartRef.current = curSec;
        setScrubbing(true);
        updateHover(pct);
        onScrubStart();
        onScrubMove(pct * safeTotal);
      }}
      onPointerMove={(e) => {
        e.stopPropagation();
        if (disabled) return;
        const pct = pctFromClientX(e.clientX);
        updateHover(pct);
        if (scrubbing) {
          onScrubMove(pct * safeTotal);
        }
      }}
      onPointerUp={(e) => {
        e.stopPropagation();
        if (e.currentTarget.hasPointerCapture(e.pointerId)) {
          e.currentTarget.releasePointerCapture(e.pointerId);
        }
        if (scrubbing) {
          const pct = pctFromClientX(e.clientX);
          const target = pct * safeTotal;
          const prev = scrubStartRef.current;
          scrubStartRef.current = null;
          setScrubbing(false);
          if (e.pointerType !== 'mouse') {
            updateHover(null);
          }
          onScrubCommit(target, prev);
        }
      }}
      onPointerCancel={(e) => {
        e.stopPropagation();
        scrubStartRef.current = null;
        setScrubbing(false);
        updateHover(null);
        onScrubCancel();
      }}
      onPointerLeave={(e) => {
        e.stopPropagation();
        if (!scrubbing) {
          updateHover(null);
        }
      }}
    >
      {hoverPct != null && hoverSec != null && (
        <div
          className="td-sprite-card"
          style={{ left: `${Math.max(12, Math.min(88, hoverPct * 100))}%` }}
        >
          {hoveredSprite && (
            <div
              className="td-sprite-img"
              style={{
                width: hoveredSprite.w,
                height: hoveredSprite.h,
                backgroundImage: `url(${hoveredSprite.url})`,
                backgroundPosition: `-${hoveredSprite.x}px -${hoveredSprite.y}px`,
              }}
            />
          )}
          <div className="td-sprite-meta">
            <span className="k-mono">{fmtTime(hoverSec, safeTotal >= 3600)}</span>
            {hoveredChapter?.title && (
              <span className="td-sprite-chap k-truncate">{hoveredChapter.title}</span>
            )}
          </div>
        </div>
      )}

      <div className="td-timeline-track">
        <div className="td-timeline-buffered" style={{ width: `${bufferedPct}%` }} />
        <div className="td-timeline-fill" style={{ width: `${playedPct}%` }} />
        {showTicks &&
          chapters.slice(1).map((ch) => (
            <span
              key={ch.index}
              className="td-chapter-tick"
              style={{ left: `${Math.min(99.5, (ch.startSec / safeTotal) * 100)}%` }}
            />
          ))}
        {highlights.map((h) => (
          <span
            key={h.id}
            className="td-hl-pin"
            style={{ left: `${Math.min(99.5, (h.timestampSec / safeTotal) * 100)}%` }}
            title={`${fmtTime(h.timestampSec, safeTotal >= 3600)}${h.quoteZh ? ` · ${h.quoteZh}` : ''}`}
          />
        ))}
        <span className="td-timeline-thumb" style={{ left: `${playedPct}%` }} />
      </div>
    </div>
  );
}
