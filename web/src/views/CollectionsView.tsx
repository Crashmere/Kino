import { useRef, useState } from 'react';
import { ArrowLeft, ArrowUpDown, Dices, LayoutGrid, List, Plus } from 'lucide-react';
import { PosterCard } from '../components/PosterCard';
import { CollapsibleRegion, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import type { Work } from '../types';

export function CollectionsView({ activeCollectionId }: { activeCollectionId?: string }) {
  const { collections, works, navigate, createCollection, reorderCollectionItem, openRoll } = useKino();
  const [composerOpen, setComposerOpen] = useState(false);
  const [newName, setNewName] = useState('');
  const [newKind, setNewKind] = useState<'ordered' | 'curated'>('ordered');
  const [newDesc, setNewDesc] = useState('');

  const [detailView, setDetailView] = useState<'poster' | 'table'>('poster');
  const [reorderMode, setReorderMode] = useState(false);
  const viewPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(viewPillRef, detailView);

  if (activeCollectionId) {
    const col = collections.find((c) => c.id === activeCollectionId);
    if (!col) {
      return (
        <div className="kino-container view-enter" style={{ paddingTop: 40 }}>
          <button type="button" className="k-btn-ghost" onClick={() => navigate({ page: 'collections' })}>
            <ArrowLeft size={15} /> 返回全部合集
          </button>
        </div>
      );
    }
    const items = (col.workIds ?? []).map((id) => works.find((w) => w.id === id)).filter((w): w is Work => Boolean(w));
    const watchedCount = items.filter((w) => w.status === 'watched').length;

    return (
      <div className="kino-container view-enter" style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
          <button type="button" className="k-btn-ghost" onClick={() => navigate({ page: 'collections' })}>
            <ArrowLeft size={15} /> 全部合集与片单
          </button>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            {col.kind === 'ordered' && (
              <button
                type="button"
                className="k-btn-glass motion-press"
                style={reorderMode ? { background: 'var(--k-accent)', color: '#fff' } : undefined}
                onClick={() => setReorderMode((r) => !r)}
              >
                <ArrowUpDown size={13} /> {reorderMode ? '完成排序' : '调整顺序'}
              </button>
            )}
            <button type="button" className="k-btn-ghost" onClick={() => openRoll(items)}>
              <Dices size={14} /> Roll
            </button>
            <div ref={viewPillRef} className="segmented-pill motion-tabs">
              <button type="button" aria-label="海报墙视图" className={`segmented-btn ${detailView === 'poster' ? 'is-active' : ''}`} onClick={() => setDetailView('poster')}>
                <LayoutGrid size={13} />
              </button>
              <button type="button" aria-label="紧凑表格视图" className={`segmented-btn ${detailView === 'table' ? 'is-active' : ''}`} onClick={() => setDetailView('table')}>
                <List size={13} />
              </button>
            </div>
          </div>
        </div>

        <div style={{ padding: '24px 26px', borderRadius: 'var(--k-radius-xl)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <span style={{ padding: '2px 8px', borderRadius: 6, fontSize: 11.5, fontWeight: 600, background: col.kind === 'ordered' ? 'var(--k-accent-soft)' : 'rgba(255,255,255,0.08)', color: col.kind === 'ordered' ? '#ffaa91' : 'var(--k-text-2)' }}>
              {col.kind === 'ordered' ? '有序系列' : '主题片单'}
            </span>
            <span className="k-nums" style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>
              收录 {items.length} 部 · 已看 {watchedCount} 部
            </span>
          </div>
          <h1 className="page-title-serif">{col.name}</h1>
          <p style={{ fontSize: 13.5, color: 'var(--k-text-2)', maxWidth: 680 }}>{col.description}</p>
        </div>

        {items.length === 0 ? (
          <div style={{ padding: 48, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', textAlign: 'center', fontSize: 13, color: 'var(--k-text-3)' }}>
            合集内暂无作品，可在片库紧凑表格视图中勾选作品批量加入此合集。
          </div>
        ) : detailView === 'poster' ? (
          <div className="poster-grid-6">
            {items.map((w, i) => (
              <PosterCard
                key={w.id}
                work={w}
                orderNumber={col.kind === 'ordered' ? i + 1 : undefined}
                reorderMode={reorderMode}
                onMove={(dir) => void reorderCollectionItem(col.id, w.id, dir)}
                onOpen={(id) => navigate({ page: 'detail', id })}
                onOpenPerson={(pid) => navigate({ page: 'person', id: pid })}
              />
            ))}
          </div>
        ) : (
          <>
            <div className="compact-table-wrap">
              <table className="compact-table">
                <thead>
                  <tr>
                    {col.kind === 'ordered' && <th style={{ width: 64 }}>序号</th>}
                    <th>作品</th>
                    <th>片源规格</th>
                    <th style={{ textAlign: 'right' }}>体积</th>
                    <th style={{ textAlign: 'right' }}>评分</th>
                  </tr>
                </thead>
                <tbody>
                  {items.map((w, i) => (
                    <tr key={w.id} onClick={() => navigate({ page: 'detail', id: w.id })}>
                      {col.kind === 'ordered' && <td className="k-mono" style={{ color: 'var(--k-text-2)' }}>#{String(i + 1).padStart(2, '0')}</td>}
                      <td>
                        <strong>{w.title}</strong> <span style={{ color: 'var(--k-text-3)', marginLeft: 4 }}>{w.year || ''}</span>
                      </td>
                      <td>
                        <span className={w.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>{w.hasMedia ? (w.media?.resolution ?? '已入库') : '仅档案'}</span>
                      </td>
                      <td className="k-mono" style={{ textAlign: 'right', color: 'var(--k-text-2)' }}>
                        {w.hasMedia ? `${(w.totalSizeGB || w.media?.fileSizeGB || 0).toFixed(1)} GB` : '—'}
                      </td>
                      <td className="k-nums" style={{ textAlign: 'right', color: 'var(--k-gold)', fontWeight: 600 }}>
                        {w.rating != null ? `★ ${w.rating.toFixed(1)}` : '—'}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>

            <div className="mobile-compact-list">
              {items.map((w, i) => {
                const gb = w.totalSizeGB || w.media?.fileSizeGB || 0;
                const cover = w.posterUrl || w.backdropUrl;
                return (
                  <div key={w.id} className="mobile-compact-row" onClick={() => navigate({ page: 'detail', id: w.id })}>
                    {col.kind === 'ordered' && (
                      <span className="k-mono" style={{ fontSize: 12, color: 'var(--k-text-3)', width: 28, flexShrink: 0 }}>
                        #{String(i + 1).padStart(2, '0')}
                      </span>
                    )}
                    <div
                      style={{
                        width: 42,
                        height: 58,
                        borderRadius: 6,
                        overflow: 'hidden',
                        flexShrink: 0,
                        background: `linear-gradient(145deg, ${w.posterTone?.[0] ?? '#181c26'}, ${w.posterTone?.[1] ?? '#10131a'})`,
                      }}
                    >
                      {cover && <img src={cover} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} />}
                    </div>
                    <div style={{ flex: 1, minWidth: 0 }}>
                      <div className="k-truncate" style={{ fontWeight: 600, fontSize: 14 }}>
                        {w.title} <span style={{ color: 'var(--k-text-3)', fontWeight: 400 }}>{w.year || ''}</span>
                      </div>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginTop: 5, flexWrap: 'wrap' }}>
                        <span className={w.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>
                          {w.hasMedia ? (w.media?.resolution ?? '已入库') : '仅档案'}
                        </span>
                        {col.kind === 'ordered' && reorderMode && (
                          <div style={{ display: 'inline-flex', gap: 4 }} onClick={(e) => e.stopPropagation()}>
                            <button
                              type="button"
                              className="poster-reorder-btn"
                              aria-label="上移"
                              disabled={i === 0}
                              onClick={() => void reorderCollectionItem(col.id, w.id, -1)}
                            >
                              ↑
                            </button>
                            <button
                              type="button"
                              className="poster-reorder-btn"
                              aria-label="下移"
                              disabled={i === items.length - 1}
                              onClick={() => void reorderCollectionItem(col.id, w.id, 1)}
                            >
                              ↓
                            </button>
                          </div>
                        )}
                      </div>
                    </div>
                    <div style={{ textAlign: 'right', flexShrink: 0 }}>
                      <div className="k-nums" style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--k-gold)' }}>
                        {w.rating != null ? `★ ${w.rating.toFixed(1)}` : '—'}
                      </div>
                      <div className="k-mono" style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 4 }}>
                        {w.hasMedia ? `${gb.toFixed(1)}G` : '0G'}
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          </>
        )}
      </div>
    );
  }

  return (
    <div className="kino-container view-enter" style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
      <div className="page-header-row">
        <div>
          <h1 className="page-title-serif">合集与片单</h1>
          <p style={{ fontSize: 13, color: 'var(--k-text-3)', marginTop: 4 }}>
            区分「有序系列」与「主题片单」；一部作品可同时归属多个合集，删除合集保留作品本身
          </p>
        </div>
        <button type="button" className="k-btn-ivory motion-press" onClick={() => setComposerOpen((o) => !o)}>
          <Plus size={15} /> 新建合集
        </button>
      </div>

      <CollapsibleRegion open={composerOpen}>
        <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', border: '1px solid var(--k-hairline-strong)', display: 'flex', flexDirection: 'column', gap: 14 }}>
          <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
            <input type="text" className="k-input" style={{ flex: '1 1 240px' }} placeholder="合集名称（如：指环王三部曲 / 深夜独立电影）" value={newName} onChange={(e) => setNewName(e.target.value)} />
            <div style={{ display: 'inline-flex', gap: 6 }}>
              <button type="button" className={`preset-chip ${newKind === 'ordered' ? 'is-active' : ''}`} style={{ height: 40 }} onClick={() => setNewKind('ordered')}>有序系列 (#01)</button>
              <button type="button" className={`preset-chip ${newKind === 'curated' ? 'is-active' : ''}`} style={{ height: 40 }} onClick={() => setNewKind('curated')}>主题片单</button>
            </div>
          </div>
          <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap', alignItems: 'center' }}>
            <input type="text" className="k-input" style={{ flex: '1 1 260px' }} placeholder="简短说明（可选）" value={newDesc} onChange={(e) => setNewDesc(e.target.value)} />
            <button type="button" className="k-btn-ghost" onClick={() => setComposerOpen(false)}>取消</button>
            <button
              type="button"
              className="k-btn-ivory motion-press"
              onClick={async () => {
                if (!newName.trim()) return;
                await createCollection(newName.trim(), newKind, newDesc.trim());
                setNewName('');
                setNewDesc('');
                setComposerOpen(false);
              }}
            >
              创建
            </button>
          </div>
        </div>
      </CollapsibleRegion>

      {collections.length === 0 ? (
        <div style={{ padding: 56, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', textAlign: 'center', fontSize: 13.5, color: 'var(--k-text-3)' }}>
          暂无合集或主题片单，点击右上角「新建合集」开始策展。
        </div>
      ) : (
        <div className="collections-grid">
          {collections.map((col) => {
            const items = (col.workIds ?? []).map((id) => works.find((w) => w.id === id)).filter((w): w is Work => Boolean(w));
            const watched = items.filter((w) => w.status === 'watched').length;
            return (
              <article key={col.id} className="collection-card" onClick={() => navigate({ page: 'collection', id: col.id })}>
                <div className="collection-fan">
                  {items.slice(0, 3).map((w, idx) => {
                    const cover = w.posterUrl || w.backdropUrl;
                    return (
                      <div
                        key={w.id}
                        className="collection-fan-poster"
                        style={{
                          background: `linear-gradient(145deg, ${w.posterTone[0]}, ${w.posterTone[1]})`,
                          transform: idx === 0 ? 'translateY(6px) rotate(-4deg)' : idx === 2 ? 'translateY(6px) rotate(4deg)' : 'translateY(-4px)',
                        }}
                      >
                        {cover && <img src={cover} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} />}
                      </div>
                    );
                  })}
                </div>
                <div style={{ padding: '16px 18px 20px', display: 'flex', flexDirection: 'column', gap: 8 }}>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                    <span style={{ padding: '2px 7px', borderRadius: 5, fontSize: 11.5, fontWeight: 500, background: col.kind === 'ordered' ? 'var(--k-accent-soft)' : 'rgba(255,255,255,0.07)', color: col.kind === 'ordered' ? '#ffaa91' : 'var(--k-text-2)' }}>
                      {col.kind === 'ordered' ? '有序系列' : '主题片单'}
                    </span>
                    <span className="k-nums" style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
                      已看 {watched} / {items.length}
                    </span>
                  </div>
                  <h3 style={{ fontSize: 16, fontWeight: 600 }}>{col.name}</h3>
                  <p className="k-clamp-2" style={{ fontSize: 12.5, color: 'var(--k-text-2)' }}>{col.description || '个人合集'}</p>
                </div>
              </article>
            );
          })}
        </div>
      )}
    </div>
  );
}
