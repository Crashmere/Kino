import { useEffect, useMemo, useRef, useState } from 'react';
import { Dices, GitMerge, LayoutGrid, List } from 'lucide-react';
import { kinoApi } from '../api/client';
import { KinoSelect } from '../components/KinoSelect';
import { PosterCard } from '../components/PosterCard';
import { WorkbenchDialog } from '../components/WorkbenchDialog';
import { RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import type { Person, Work } from '../types';

export function PersonHubView({ personId }: { personId?: string }) {
  const { persons, works, navigate, openRoll, mergeDuplicatePerson } = useKino();
  const [detail, setDetail] = useState<{ person: Person; works: Work[] } | null>(null);

  const [roleFilter, setRoleFilter] = useState<'all' | '导演' | '编剧' | '主演'>('all');
  const [sortBy, setSortBy] = useState<'year' | 'rating'>('year');
  const [viewMode, setViewMode] = useState<'poster' | 'table'>('poster');
  const [mergeOpen, setMergeOpen] = useState(false);

  const viewPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(viewPillRef, viewMode);

  const resolvedId = personId || persons[0]?.id;

  useEffect(() => {
    if (!resolvedId) return;
    const ctrl = new AbortController();
    kinoApi
      .getPerson(resolvedId, ctrl.signal)
      .then((res) => setDetail(res))
      .catch(() => {});
    return () => ctrl.abort();
  }, [resolvedId, persons, works]);

  const person = detail?.person ?? persons.find((p) => p.id === resolvedId);
  const allPersonWorks = useMemo(
    () => detail?.works ?? works.filter((w) => (w.credits ?? []).some((c) => c.personId === resolvedId)),
    [detail, works, resolvedId],
  );

  const visibleWorks = useMemo(() => {
    if (!person) return [];
    const list = allPersonWorks.filter((w) =>
      roleFilter === 'all' ? true : (w.credits ?? []).some((c) => c.personId === person.id && c.role === roleFilter),
    );
    return [...list].sort((a, b) =>
      sortBy === 'rating' ? (b.rating ?? 0) - (a.rating ?? 0) : b.year - a.year,
    );
  }, [allPersonWorks, roleFilter, person, sortBy]);

  if (!person) {
    return (
      <div className="kino-container view-enter" style={{ paddingTop: 120, color: 'var(--k-text-3)', fontSize: 13 }}>
        暂无影人信息
      </div>
    );
  }

  const total = allPersonWorks.length;
  const watched = allPersonWorks.filter((w) => w.status === 'watched').length;
  const pct = total > 0 ? Math.round((watched / total) * 100) : 0;

  return (
    <div className="view-enter">
      <section className="person-hero">
        {person.backdropUrl && (
          <img
            src={person.backdropUrl}
            alt=""
            style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover', opacity: 0.28 }}
          />
        )}
        <div
          style={{
            position: 'absolute',
            inset: 0,
            background: 'linear-gradient(180deg, rgba(8,9,12,0.5) 0%, rgba(8,9,12,0.88) 72%, var(--k-bg) 100%)',
          }}
        />

        <div className="person-hero-inner">
          <div style={{ display: 'flex', alignItems: 'center', gap: 20, minWidth: 0 }}>
            <div className="person-avatar">{person.initials}</div>
            <div style={{ minWidth: 0 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 12, color: 'var(--k-text-3)' }}>
                <span>影人聚合页 · Person Hub</span>
                {person.tmdbId && (
                  <>
                    <span>·</span>
                    <span className="k-mono">TMDB #{person.tmdbId}</span>
                  </>
                )}
              </div>
              <h1 className="page-title-serif" style={{ marginTop: 4 }}>{person.name}</h1>
              <p style={{ fontSize: 13, color: 'var(--k-text-2)', marginTop: 4 }}>
                {person.originalName}
                {(person.aliases ?? []).length > 0 && ` · 别名：${(person.aliases ?? []).join(' / ')}`}
              </p>
            </div>
          </div>

          <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'flex-end', gap: 12 }}>
            <div
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 16,
                padding: '12px 18px',
                borderRadius: 'var(--k-radius-lg)',
                background: 'rgba(17, 19, 25, 0.84)',
                backdropFilter: 'blur(16px)',
              }}
            >
              <div>
                <div style={{ fontSize: 12, color: 'var(--k-text-3)' }}>馆藏已看进度</div>
                <div className="k-nums" style={{ fontSize: 19, fontWeight: 600, marginTop: 2, display: 'flex', alignItems: 'baseline', gap: 4 }}>
                  <span>已看</span>
                  <RollingNumber value={watched} />
                  <span style={{ fontSize: 13, fontWeight: 400, color: 'var(--k-text-3)' }}>
                    / <RollingNumber value={total} /> 部
                  </span>
                </div>
              </div>
              <div
                className="k-nums"
                style={{
                  width: 50,
                  height: 50,
                  borderRadius: '50%',
                  background: `conic-gradient(var(--k-accent) ${pct * 3.6}deg, rgba(255,255,255,0.12) 0deg)`,
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'center',
                }}
              >
                <div style={{ width: 38, height: 38, borderRadius: '50%', background: 'var(--k-surface)', display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 12, fontWeight: 600 }}>
                  <RollingNumber value={`${pct}%`} />
                </div>
              </div>
            </div>

            {person.duplicateCandidate && (
              <button
                type="button"
                className="k-btn-glass motion-press"
                style={{ background: 'var(--k-accent-soft)', color: 'var(--k-accent-text)', height: 34, fontSize: 12.5 }}
                onClick={() => setMergeOpen(true)}
              >
                <GitMerge size={13} />
                合并疑似重复影人「{person.duplicateCandidate.name}」({person.duplicateCandidate.workCount}部)
              </button>
            )}
          </div>
        </div>
      </section>

      <div className="kino-container" style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
          <div style={{ display: 'flex', gap: 8 }}>
            {(['all', '导演', '编剧', '主演'] as const).map((r) => (
              <button key={r} type="button" className={`preset-chip ${roleFilter === r ? 'is-active' : ''}`} onClick={() => setRoleFilter(r)}>
                {r === 'all' ? `全部参演 (${total})` : r}
              </button>
            ))}
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            <KinoSelect
              ariaLabel="作品排序"
              sheetTitle="作品排序"
              align="right"
              width={180}
              value={sortBy}
              onChange={(v) => setSortBy(v)}
              options={[
                { value: 'year', label: '按首映年份' },
                { value: 'rating', label: '按个人评分' },
              ]}
            />
            <button type="button" className="k-btn-ghost" onClick={() => openRoll(visibleWorks)}>
              <Dices size={14} /> Roll
            </button>
            <div ref={viewPillRef} className="segmented-pill motion-tabs">
              <button type="button" aria-label="海报墙视图" className={`segmented-btn ${viewMode === 'poster' ? 'is-active' : ''}`} onClick={() => setViewMode('poster')}>
                <LayoutGrid size={13} />
              </button>
              <button type="button" aria-label="紧凑表格视图" className={`segmented-btn ${viewMode === 'table' ? 'is-active' : ''}`} onClick={() => setViewMode('table')}>
                <List size={13} />
              </button>
            </div>
          </div>
        </div>

        {viewMode === 'poster' ? (
          <div className="poster-grid-5">
            {visibleWorks.map((w) => {
              const roles = (w.credits ?? []).filter((c) => c.personId === person.id).map((c) => c.role).join(' / ');
              return <PosterCard key={w.id} work={w} subtitleOverride={roles} onOpen={(id) => navigate({ page: 'detail', id })} />;
            })}
          </div>
        ) : (
          <>
            <div className="compact-table-wrap">
              <table className="compact-table">
                <thead>
                  <tr>
                    <th>作品</th>
                    <th>职务</th>
                    <th>片源规格</th>
                    <th style={{ textAlign: 'right' }}>评分</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleWorks.map((w) => (
                    <tr key={w.id} onClick={() => navigate({ page: 'detail', id: w.id })}>
                      <td>
                        <strong>{w.title}</strong> <span style={{ color: 'var(--k-text-3)', marginLeft: 4 }}>{w.year || ''}</span>
                      </td>
                      <td style={{ color: 'var(--k-text-2)' }}>
                        {(w.credits ?? []).filter((c) => c.personId === person.id).map((c) => c.role).join(' / ')}
                      </td>
                      <td>
                        <span className={w.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>{w.hasMedia ? (w.media?.resolution ?? '已入库') : '仅档案'}</span>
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
              {visibleWorks.map((w) => {
                const roles = (w.credits ?? []).filter((c) => c.personId === person.id).map((c) => c.role).join(' / ');
                const cover = w.posterUrl || w.backdropUrl;
                return (
                  <div key={w.id} className="mobile-compact-row" onClick={() => navigate({ page: 'detail', id: w.id })}>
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
                        {roles && <span style={{ fontSize: 12, color: 'var(--k-text-2)' }}>{roles}</span>}
                      </div>
                    </div>
                    <div style={{ textAlign: 'right', flexShrink: 0 }}>
                      <div className="k-nums" style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--k-gold)' }}>
                        {w.rating != null ? `★ ${w.rating.toFixed(1)}` : '—'}
                      </div>
                    </div>
                  </div>
                );
              })}
            </div>
          </>
        )}
      </div>

      <WorkbenchDialog open={mergeOpen} onClose={() => setMergeOpen(false)}>
        {person.duplicateCandidate && (
          <div style={{ padding: 24, display: 'flex', flexDirection: 'column', gap: 18 }}>
            <h3 style={{ fontSize: 16, fontWeight: 600 }}>合并重复影人 · Merge Person</h3>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 12 }}>
              <div style={{ padding: 14, borderRadius: 'var(--k-radius-md)', background: 'var(--k-bg)', border: '1px solid var(--k-accent-border)' }}>
                <span style={{ padding: '2px 7px', borderRadius: 5, background: 'var(--k-accent)', color: '#fff', fontSize: 11.5, fontWeight: 600 }}>保留主影人</span>
                <div style={{ fontSize: 15, fontWeight: 600, marginTop: 10 }}>{person.name}</div>
                <div style={{ fontSize: 12, color: 'var(--k-text-2)', marginTop: 4 }}>现有 {total} 部作品</div>
              </div>
              <div style={{ padding: 14, borderRadius: 'var(--k-radius-md)', background: 'var(--k-bg)', border: '1px solid var(--k-hairline)' }}>
                <span style={{ padding: '2px 7px', borderRadius: 5, background: 'rgba(255,255,255,0.08)', color: 'var(--k-text-2)', fontSize: 11.5 }}>待合并来源</span>
                <div style={{ fontSize: 15, fontWeight: 600, marginTop: 10 }}>{person.duplicateCandidate.name}</div>
                <div style={{ fontSize: 12, color: 'var(--k-text-2)', marginTop: 4 }}>
                  {(person.duplicateCandidate.sampleTitles ?? []).join('、') || `${person.duplicateCandidate.workCount} 部作品`}
                </div>
              </div>
            </div>
            <p style={{ fontSize: 12.5, color: 'var(--k-text-2)', lineHeight: 1.6 }}>
              原子迁移全部 WorkCredit 关联至主影人、自动合并别名与外部参考 ID，并移除重复行。
            </p>
            <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
              <button type="button" className="k-btn-ghost" onClick={() => setMergeOpen(false)}>取消</button>
              <button
                type="button"
                className="k-btn-ivory motion-press"
                onClick={async () => {
                  const srcId = person.duplicateCandidate!.id;
                  await mergeDuplicatePerson(person.id, srcId);
                  setMergeOpen(false);
                }}
              >
                确认原子合并
              </button>
            </div>
          </div>
        )}
      </WorkbenchDialog>
    </div>
  );
}
