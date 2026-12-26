import { useId, useState } from 'react';

interface HalfStarRatingProps {
  value: number | null;
  onChange?: (next: number) => void;
  size?: number;
  showValue?: boolean;
  readOnly?: boolean;
}

/**
 * Precision 0.5-step 5-star rating (10 integer grades in DB: 1..10).
 * Clicking left half selects (i - 0.5), clicking right half selects (i).
 */
export function HalfStarRating({
  value,
  onChange,
  size = 18,
  showValue = true,
  readOnly = false,
}: HalfStarRatingProps) {
  const uid = useId();
  const [hoverVal, setHoverVal] = useState<number | null>(null);
  const display = hoverVal ?? value ?? 0;

  return (
    <div
      style={{ display: 'inline-flex', alignItems: 'center', gap: 8 }}
      onMouseLeave={() => setHoverVal(null)}
    >
      <div style={{ display: 'inline-flex', alignItems: 'center', gap: 2 }}>
        {[1, 2, 3, 4, 5].map((star) => {
          const full = display >= star;
          const half = !full && display >= star - 0.5;
          const gradId = `${uid}-s-${star}`;
          return (
            <span
              key={star}
              style={{
                position: 'relative',
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                width: size + 2,
                height: size + 2,
              }}
            >
              <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true">
                {half && (
                  <defs>
                    <linearGradient id={gradId} x1="0%" y1="0%" x2="100%" y2="0%">
                      <stop offset="50%" stopColor="var(--k-gold)" />
                      <stop offset="50%" stopColor="rgba(255,255,255,0.16)" />
                    </linearGradient>
                  </defs>
                )}
                <polygon
                  points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"
                  fill={full ? 'var(--k-gold)' : half ? `url(#${gradId})` : 'rgba(255,255,255,0.16)'}
                  style={{ transition: 'fill 120ms ease' }}
                />
              </svg>
              {!readOnly && onChange && (
                <>
                  <button
                    type="button"
                    aria-label={`${star - 0.5} 星`}
                    onMouseEnter={() => setHoverVal(star - 0.5)}
                    onClick={(e) => {
                      e.stopPropagation();
                      onChange(star - 0.5);
                    }}
                    style={{ position: 'absolute', left: 0, top: 0, bottom: 0, width: '50%' }}
                  />
                  <button
                    type="button"
                    aria-label={`${star} 星`}
                    onMouseEnter={() => setHoverVal(star)}
                    onClick={(e) => {
                      e.stopPropagation();
                      onChange(star);
                    }}
                    style={{ position: 'absolute', right: 0, top: 0, bottom: 0, width: '50%' }}
                  />
                </>
              )}
            </span>
          );
        })}
      </div>
      {showValue && (
        <span
          className="k-nums"
          style={{
            fontSize: 12.5,
            fontWeight: 600,
            color: display > 0 ? 'var(--k-gold)' : 'var(--k-text-3)',
          }}
        >
          {display > 0 ? display.toFixed(1) : '未评分'}
        </span>
      )}
    </div>
  );
}
