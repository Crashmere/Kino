import { useEffect, useMemo, useRef, useState } from 'react';
import { Film, MessageSquareQuote, Search, User } from 'lucide-react';
import { kinoApi } from '../api/client';
import { useKino } from '../core/store';
import type { SearchResult } from '../types';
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
  const [remoteResult, setRemoteResult] = useState<SearchResult | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!commandOpen) {
      setQuery('');
      setActiveIdx(0);
      setRemoteResult(null);
      return;
    }
    const id = window.setTimeout(() => inputRef.current?.focus(), 30);
    return () => window.clearTimeout(id);
  }, [commandOpen]);

  // Debounced live SQLite FTS5 trigram (+ <3 rune LIKE fallback) search
  useEffect(() => {
    if (!commandOpen) return;
    const q = query.trim();
    if (!q) {
      setRemoteResult(null);
      return;
    }
    const ctrl = new AbortController();
    const timer = window.setTimeout(() => {
      kinoApi
        .search(q, ctrl.signal)
        .then((res) => setRemoteResult(res))
        .catch(() => {});
    }, 150);
    return () => {
      window.clearTimeout(timer);
      ctrl.abort();
    };
  }, [commandOpen, query]);

  const hitWorks = useMemo(
    () => (remoteResult ? (remoteResult.works ?? []).slice(0, 6) : works.slice(0, 5)),
    [remoteResult, works],
  );
  const hitPersons = useMemo(
    () => (remoteResult ? (remoteResult.persons ?? []).slice(0, 4) : persons.slice(0, 3)),
    [remoteResult, persons],
  );
  const hitHighlights = useMemo(
    () => (remoteResult ? (remoteResult.highlights ?? []).slice(0, 4) : highlights.slice(0, 3)),
    [remoteResult, highlights],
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
        navigate({ page: 'player', id: h.workId, episodeId: h.episodeId, startSec: h.timestampSec });
      }),
    );
    return actions;
  }, [hitWorks, hitPersons, hitHighlights, setCommandOpen, navigate]);

  useEffect(() => {
    setActiveIdx(0);
  }, [query]);

  const handleInputKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing || e.keyCode === 229) return;
    if (flatActions.length === 0) return;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      setActiveIdx((i) => (i + 1) % flatActions.length);
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setActiveIdx((i) => (i - 1 + flatActions.length) % flatActions.length);
    } else if (e.key === 'Enter' && !e.nativeEvent.isComposing) {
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
                const cover = w.posterUrl || w.backdropUrl;
                return (
                  <button
                    key={w.id}
                    type="button"
                    className={`k-menu-item ${activeIdx === idx ? 'is-kbd-active' : ''}`}
                    onMouseEnter={() => setActiveIdx(idx)}
                    onClick={() => flatActions[idx]?.()}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 11, minWidth: 0 }}>
                      <div
                        style={{
                          width: 32,
                          height: 44,
                          borderRadius: 5,
                          overflow: 'hidden',
                          flexShrink: 0,
                          background: `linear-gradient(145deg, ${w.posterTone[0]}, ${w.posterTone[1]})`,
                        }}
                      >
                        {cover && <img src={cover} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} />}
                      </div>
                      <div style={{ minWidth: 0 }}>
                        <div className="k-truncate" style={{ fontWeight: 600 }}>
                          {w.title} <span style={{ fontWeight: 400, color: 'var(--k-text-3)', marginLeft: 4 }}>{w.year || ''}</span>
                        </div>
                        <div className="k-truncate" style={{ fontSize: 12, color: 'var(--k-text-2)' }}>
                          {w.originalTitle || w.region} · {w.hasMedia ? w.media?.resolution : '仅档案'}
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
                      <div className="k-truncate" style={{ color: 'var(--k-ivory)' }}>“{h.quoteZh || h.note}”</div>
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
              {query.trim() ? `没有找到与 “${query}” 匹配的作品、影人或高光台词` : '暂无片库内容，请先前往导入中心建档或导片'}
            </div>
          )}
        </div>
      </div>
    </WorkbenchDialog>
  );
}
