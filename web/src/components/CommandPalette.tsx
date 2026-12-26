import { useEffect, useMemo, useRef, useState } from 'react';
import { Film, MessageSquareQuote, Search, User } from 'lucide-react';
import { useKino } from '../core/store';
import { WorkbenchDialog } from './WorkbenchDialog';

function fmtTime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export function CommandPalette() {
  const { commandOpen, setCommandOpen, works, persons, highlights, navigate } = useKino();
  const [query, setQuery] = useState('');
  const [activeIdx, setActiveIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!commandOpen) {
      setQuery('');
      setActiveIdx(0);
      return;
    }
    const id = window.setTimeout(() => inputRef.current?.focus(), 30);
    return () => window.clearTimeout(id);
  }, [commandOpen]);

  const q = query.trim().toLowerCase();

  const hitWorks = useMemo(
    () =>
      works
        .filter(
          (w) =>
            !q ||
            w.title.toLowerCase().includes(q) ||
            w.originalTitle.toLowerCase().includes(q) ||
            w.sortTitle.includes(q) ||
            w.tags.some((t) => t.toLowerCase().includes(q)),
        )
        .slice(0, 5),
    [works, q],
  );

  const hitPersons = useMemo(
    () =>
      persons
        .filter(
          (p) =>
            !q ||
            p.name.toLowerCase().includes(q) ||
            p.originalName.toLowerCase().includes(q) ||
            p.aliases.some((a) => a.toLowerCase().includes(q)),
        )
        .slice(0, 3),
    [persons, q],
  );

  const hitHighlights = useMemo(
    () =>
      highlights
        .filter(
          (h) =>
            !q ||
            h.quoteZh.toLowerCase().includes(q) ||
            h.quoteEn.toLowerCase().includes(q) ||
            h.note.toLowerCase().includes(q) ||
            h.workTitle.toLowerCase().includes(q),
        )
        .slice(0, 4),
    [highlights, q],
  );

  const flatActions = useMemo(() => {
    const actions: (() => void)[] = [];
    hitWorks.forEach((w) =>
      actions.push(() => {
        setCommandOpen(false);
        navigate({ page: 'detail', id: w.id });
      }),
    );
    hitPersons.forEach((p) =>
      actions.push(() => {
        setCommandOpen(false);
        navigate({ page: 'person', id: p.id });
      }),
    );
    hitHighlights.forEach((h) =>
      actions.push(() => {
        setCommandOpen(false);
        navigate({ page: 'player', id: h.workId, startSec: h.timestampSec });
      }),
    );
    return actions;
  }, [hitWorks, hitPersons, hitHighlights, setCommandOpen, navigate]);

  useEffect(() => {
    setActiveIdx(0);
  }, [q]);

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (flatActions.length === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActiveIdx((i) => (i + 1) % flatActions.length);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActiveIdx((i) => (i - 1 + flatActions.length) % flatActions.length);
    } else if (e.key === 'Enter') {
      e.preventDefault();
      flatActions[activeIdx]?.();
    }
  };

  let rowCursor = 0;

  return (
    <WorkbenchDialog open={commandOpen} onClose={() => setCommandOpen(false)} topAligned>
      <div style={{ display: 'flex', flexDirection: 'column' }}>
        <div
          style={{
            display: 'flex',
            alignItems: 'center',
            gap: 10,
            padding: '14px 18px',
            borderBottom: '1px solid var(--k-hairline)',
          }}
        >
          <Search size={17} color="var(--k-text-3)" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={handleInputKeyDown}
            placeholder="全站 FTS5 检索：片名、原名、影人、单集或高光台词…"
            style={{ flex: 1, background: 'transparent', border: 0, fontSize: 14, color: 'var(--k-text)' }}
          />
          <span className="kino-kbd">↑↓</span>
          <span className="kino-kbd">ESC</span>
        </div>

        <div style={{ padding: '12px 10px', maxHeight: 460, overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: 14 }}>
          {hitWorks.length > 0 && (
            <div>
              <div style={{ padding: '0 10px 6px', fontSize: 11.5, color: 'var(--k-text-3)', display: 'flex', alignItems: 'center', gap: 6 }}>
                <Film size={12} /> 作品 ({hitWorks.length})
              </div>
              {hitWorks.map((w) => {
                const idx = rowCursor++;
                return (
                  <button
                    key={w.id}
                    type="button"
                    className={`k-menu-item ${activeIdx === idx ? 'is-kbd-active' : ''}`}
                    onMouseEnter={() => setActiveIdx(idx)}
                    onClick={() => flatActions[idx]?.()}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 11, minWidth: 0 }}>
                      <img
                        src={w.backdropUrl}
                        alt=""
                        style={{ width: 32, height: 44, objectFit: 'cover', borderRadius: 5, flexShrink: 0 }}
                      />
                      <div style={{ minWidth: 0 }}>
                        <div className="k-truncate" style={{ fontWeight: 600 }}>
                          {w.title} <span style={{ fontWeight: 400, color: 'var(--k-text-3)', marginLeft: 4 }}>{w.year}</span>
                        </div>
                        <div className="k-truncate" style={{ fontSize: 12, color: 'var(--k-text-2)' }}>
                          {w.originalTitle} · {w.hasMedia ? w.media?.resolution : '仅档案'}
                        </div>
                      </div>
                    </div>
                    {w.rating != null && (
                      <span className="k-nums" style={{ fontSize: 12, color: 'var(--k-gold)', flexShrink: 0 }}>
                        ★ {w.rating.toFixed(1)}
                      </span>
                    )}
                  </button>
                );
              })}
            </div>
          )}

          {hitPersons.length > 0 && (
            <div>
              <div style={{ padding: '0 10px 6px', fontSize: 11.5, color: 'var(--k-text-3)', display: 'flex', alignItems: 'center', gap: 6 }}>
                <User size={12} /> 影人 ({hitPersons.length})
              </div>
              {hitPersons.map((p) => {
                const idx = rowCursor++;
                return (
                  <button
                    key={p.id}
                    type="button"
                    className={`k-menu-item ${activeIdx === idx ? 'is-kbd-active' : ''}`}
                    onMouseEnter={() => setActiveIdx(idx)}
                    onClick={() => flatActions[idx]?.()}
                  >
                    <span>
                      <strong>{p.name}</strong> <span style={{ color: 'var(--k-text-3)', marginLeft: 6 }}>{p.originalName}</span>
                    </span>
                    <span style={{ fontSize: 12, color: 'var(--k-text-2)' }}>影人聚合页 →</span>
                  </button>
                );
              })}
            </div>
          )}

          {hitHighlights.length > 0 && (
            <div>
              <div style={{ padding: '0 10px 6px', fontSize: 11.5, color: 'var(--k-text-3)', display: 'flex', alignItems: 'center', gap: 6 }}>
                <MessageSquareQuote size={12} /> 高光与台词 ({hitHighlights.length})
              </div>
              {hitHighlights.map((h) => {
                const idx = rowCursor++;
                return (
                  <button
                    key={h.id}
                    type="button"
                    className={`k-menu-item ${activeIdx === idx ? 'is-kbd-active' : ''}`}
                    onMouseEnter={() => setActiveIdx(idx)}
                    onClick={() => flatActions[idx]?.()}
                  >
                    <div style={{ minWidth: 0 }}>
                      <div className="k-truncate" style={{ color: 'var(--k-ivory)' }}>“{h.quoteZh}”</div>
                      <div style={{ fontSize: 12, color: 'var(--k-text-3)' }}>{h.workTitle}</div>
                    </div>
                    <span className="k-mono" style={{ fontSize: 12, color: 'var(--k-accent)', flexShrink: 0 }}>
                      {fmtTime(h.timestampSec)}
                    </span>
                  </button>
                );
              })}
            </div>
          )}

          {hitWorks.length === 0 && hitPersons.length === 0 && hitHighlights.length === 0 && (
            <div style={{ padding: '32px 16px', textAlign: 'center', color: 'var(--k-text-3)', fontSize: 13 }}>
              没有找到与 “{query}” 匹配的作品、影人或高光台词
            </div>
          )}
        </div>
      </div>
    </WorkbenchDialog>
  );
}
