import { ChevronLeft, ChevronRight, Star } from 'lucide-react';
import type { Work } from '../types';

interface PosterCardProps {
  work: Work;
  onOpen: (workId: string) => void;
  onOpenPerson?: (personId: string) => void;
  orderNumber?: number;
  reorderMode?: boolean;
  onMove?: (dir: -1 | 1) => void;
  subtitleOverride?: string;
}

const STATUS_LABEL: Record<Work['status'], string> = {
  want: '想看',
  watching: '在看',
  watched: '已看',
  dropped: '搁置',
};

export function PosterCard({
  work,
  onOpen,
  onOpenPerson,
  orderNumber,
  reorderMode,
  onMove,
  subtitleOverride,
}: PosterCardProps) {
  const credits = work.credits ?? [];
  const director = credits.find((c) => c.role === '导演') ?? credits[0];
  const specLabel = work.hasMedia ? (work.media?.resolution ?? '已入库') : '仅档案';
  const coverSrc = work.posterUrl || work.backdropUrl;

  return (
    <article className="poster-card-root">
      <div
        className="poster-frame"
        role="button"
        onClick={() => onOpen(work.id)}
        style={{
          background: `linear-gradient(155deg, ${work.posterTone[0]}, ${work.posterTone[1]} 58%, ${work.posterTone[2]})`,
        }}
      >
        {coverSrc && (
          <img
            src={coverSrc}
            alt={work.title}
            className="poster-img"
            loading="lazy"
          />
        )}
        <div className="poster-scrim" />

        <div className="poster-top-bar">
          <div style={{ display: 'flex', alignItems: 'center', gap: 5, minWidth: 0 }}>
            {orderNumber != null && (
              <span className="poster-order-pill k-mono">#{String(orderNumber).padStart(2, '0')}</span>
            )}
            <span className={work.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>
              {specLabel}
            </span>
          </div>
          {work.rating != null && (
            <span className="poster-rating-pill k-nums">
              <Star size={10} fill="var(--k-gold)" stroke="none" />
              {work.rating.toFixed(1)}
            </span>
          )}
        </div>

        <div className="poster-art-footer">
          <div className="poster-en-title k-serif k-truncate">{work.originalTitle || work.title}</div>
        </div>
      </div>

      <div className="poster-meta">
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 6 }}>
          <button
            type="button"
            className="poster-title k-truncate"
            onClick={() => onOpen(work.id)}
          >
            {work.title}
          </button>
          {reorderMode && onMove && (
            <div style={{ display: 'inline-flex', gap: 4, flexShrink: 0 }}>
              <button
                type="button"
                className="poster-reorder-btn motion-press"
                aria-label="前移"
                onClick={(e) => {
                  e.stopPropagation();
                  onMove(-1);
                }}
              >
                <ChevronLeft size={13} />
              </button>
              <button
                type="button"
                className="poster-reorder-btn motion-press"
                aria-label="后移"
                onClick={(e) => {
                  e.stopPropagation();
                  onMove(1);
                }}
              >
                <ChevronRight size={13} />
              </button>
            </div>
          )}
        </div>

        <div className="poster-sub k-nums k-truncate">
          <span>{work.year || '—'}</span>
          <span>·</span>
          {subtitleOverride ? (
            <span>{subtitleOverride}</span>
          ) : director && onOpenPerson ? (
            <button
              type="button"
              className="poster-person-link k-truncate"
              onClick={(e) => {
                e.stopPropagation();
                onOpenPerson(director.personId);
              }}
            >
              {director.name}
            </button>
          ) : (
            <span>{STATUS_LABEL[work.status]}</span>
          )}
          <span>·</span>
          <span>{STATUS_LABEL[work.status]}</span>
        </div>
      </div>
    </article>
  );
}
