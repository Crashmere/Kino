import { useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import {
  Check,
  Dices,
  FolderPlus,
  HardDriveDownload,
  LayoutGrid,
  List,
  Plus,
  RefreshCw,
  SlidersHorizontal,
  Tag,
  X,
} from 'lucide-react';
import { AnchoredPopover } from '../components/AnchoredPopover';
import { KinoSelect } from '../components/KinoSelect';
import { PosterCard } from '../components/PosterCard';
import { WorkbenchDialog } from '../components/WorkbenchDialog';
import { CollapsibleRegion, MotionPresence, RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import type { WatchStatus, WorkKind } from '../types';

type PresetId = 'all' | 'under120' | 'archiveWant' | 'noSub' | 'releasable';
type SortKey = 'sort_title' | 'rating' | 'year' | 'size';

const PRESETS: { id: PresetId; label: string }[] = [
  { id: 'all', label: '全部馆藏' },
  { id: 'under120', label: '2 小时内未看' },
  { id: 'archiveWant', label: '缺片源想看' },
  { id: 'noSub', label: '缺中字' },
  { id: 'releasable', label: '大体积已看可释放' },
];

const STATUS_LABEL: Record<WatchStatus, string> = {
  want: '想看',
  watching: '在看',
  watched: '已看',
  dropped: '搁置',
};

export function LibraryView() {
  const {
    works,
    collections,
    navigate,
    openRoll,
    createWork,
    releaseWorkMedia,
    batchAddTag,
    batchAddToCollection,
    batchRetryPrep,
    setWorkStatus,
  } = useKino();

  const [kind, setKind] = useState<'all' | WorkKind>('all');
  const [preset, setPreset] = useState<PresetId>('all');
  const [filterOpen, setFilterOpen] = useState(false);
  const [composerOpen, setComposerOpen] = useState(false);
  const [statusFilter, setStatusFilter] = useState<'all' | WatchStatus>('all');
  const [qualityFilter, setQualityFilter] = useState<'all' | '4k' | 'hdr' | 'archive'>('all');
  const [sortKey, setSortKey] = useState<SortKey>('sort_title');
  const [viewMode, setViewMode] = useState<'poster' | 'table'>('poster');
  const [selectedIds, setSelectedIds] = useState<string[]>([]);

  // L1 inline new archive-only work composer
  const [newTitle, setNewTitle] = useState('');
  const [newOrig, setNewOrig] = useState('');
  const [newKind, setNewKind] = useState<WorkKind>('movie');
  const [newYear, setNewYear] = useState(String(new Date().getFullYear()));
  const [newDirector, setNewDirector] = useState('');
  const [newRuntime, setNewRuntime] = useState('120');

  // L2 Popovers inside Batch Dock + L4 Release Confirm Dialog
  const [tagPopoverOpen, setTagPopoverOpen] = useState(false);
  const [colPopoverOpen, setColPopoverOpen] = useState(false);
  const [releaseDialogOpen, setReleaseDialogOpen] = useState(false);
  const tagBtnRef = useRef<HTMLButtonElement>(null);
  const colBtnRef = useRef<HTMLButtonElement>(null);

  const kindPillRef = useRef<HTMLDivElement>(null);
  const viewPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(kindPillRef, kind);
  useSlidingIndicator(viewPillRef, viewMode);

  const filtered = useMemo(() => {
    const list = works.filter((w) => {
      if (kind !== 'all' && w.kind !== kind) return false;
      if (preset === 'under120' && !(w.status === 'want' && w.runtimeMin > 0 && w.runtimeMin <= 120 && w.hasMedia)) return false;
      if (preset === 'archiveWant' && !(!w.hasMedia && w.status === 'want')) return false;
      if (preset === 'noSub' && !(w.hasMedia && !w.hasZhSub)) return false;
      if (preset === 'releasable' && !(w.status === 'watched' && w.hasMedia && (w.totalSizeGB || w.media?.fileSizeGB || 0) >= 10)) return false;
      if (statusFilter !== 'all' && w.status !== statusFilter) return false;
      if (qualityFilter === '4k' && !w.media?.resolution.includes('4K')) return false;
      if (qualityFilter === 'hdr' && !(w.media?.hdrType && w.media.hdrType !== 'sdr')) return false;
      if (qualityFilter === 'archive' && w.hasMedia) return false;
      return true;
    });

    return [...list].sort((a, b) => {
      if (sortKey === 'rating') return (b.rating ?? 0) - (a.rating ?? 0);
      if (sortKey === 'year') return b.year - a.year;
      if (sortKey === 'size') return (b.totalSizeGB || b.media?.fileSizeGB || 0) - (a.totalSizeGB || a.media?.fileSizeGB || 0);
      return a.sortTitle.localeCompare(b.sortTitle);
    });
  }, [works, kind, preset, statusFilter, qualityFilter, sortKey]);

  const activeSelected = useMemo(
    () => filtered.filter((w) => selectedIds.includes(w.id)),
    [filtered, selectedIds],
  );
  const releasableWorks = activeSelected.filter((w) => w.hasMedia);
  const releasableGB = releasableWorks.reduce((sum, w) => sum + (w.totalSizeGB || w.media?.fileSizeGB || 0), 0);

  const toggleSelect = (id: string) => {
    setSelectedIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const allSelected = filtered.length > 0 && filtered.every((w) => selectedIds.includes(w.id));
  const toggleAll = () => {
    if (allSelected) setSelectedIds([]);
    else setSelectedIds(filtered.map((w) => w.id));
  };

  const resetFilters = () => {
    setKind('all');
    setPreset('all');
    setStatusFilter('all');
    setQualityFilter('all');
  };

  const hasExtraFilter = statusFilter !== 'all' || qualityFilter !== 'all';

  const submitNewWork = async () => {
    const t = newTitle.trim();
    if (!t) return;
    const credits = newDirector.trim() ? [{ name: newDirector.trim(), role: '导演' }] : [];
    const created = await createWork({
      kind: newKind,
      title: t,
      originalTitle: newOrig.trim(),
      year: Number(newYear) || new Date().getFullYear(),
      runtimeMin: Number(newRuntime) || 120,
      status: 'want',
      credits,
      seasons: newKind === 'series' ? [{ seasonNumber: 1, title: '第 1 季', year: Number(newYear) || 0, episodes: [] }] : undefined,
    });
    if (created) {
      setNewTitle('');
      setNewOrig('');
      setNewDirector('');
      setComposerOpen(false);
    }
  };

  return (
    <div className="kino-container view-enter" style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
      <div className="page-header-row">
        <div style={{ display: 'flex', alignItems: 'center', gap: 14, flexWrap: 'wrap' }}>
          <h1 className="page-title-serif">片库</h1>
          <div ref={kindPillRef} className="segmented-pill motion-tabs">
            {(
              [
                ['all', '全部'],
                ['movie', '电影'],
                ['series', '剧集'],
              ] as const
            ).map(([k, label]) => (
              <button
                key={k}
                type="button"
                className={`segmented-btn ${kind === k ? 'is-active' : ''}`}
                onClick={() => setKind(k)}
              >
                {label}
              </button>
            ))}
          </div>
          <span className="k-nums" style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>
            <RollingNumber value={filtered.length} /> 部
          </span>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <button
            type="button"
            className="k-btn-glass motion-press"
            onClick={() => setComposerOpen((o) => !o)}
          >
            <Plus size={14} /> 建仅档案
          </button>

          <button
            type="button"
            className="k-btn-glass motion-press"
            style={
              filterOpen || hasExtraFilter
                ? { background: 'var(--k-accent-soft)', color: '#ffb199' }
                : undefined
            }
            onClick={() => setFilterOpen((o) => !o)}
          >
            <SlidersHorizontal size={14} /> 筛选{hasExtraFilter ? ' · 已启用' : ''}
          </button>

          <button
            type="button"
            className="k-btn-ghost motion-press"
            onClick={() => openRoll(filtered)}
            title="在当前筛选范围内随机挑一部"
          >
            <Dices size={15} /> Roll
          </button>

          <div ref={viewPillRef} className="segmented-pill motion-tabs">
            <button
              type="button"
              className={`segmented-btn ${viewMode === 'poster' ? 'is-active' : ''}`}
              onClick={() => setViewMode('poster')}
              aria-label="海报墙"
              style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}
            >
              <LayoutGrid size={13} /> 海报
            </button>
            <button
              type="button"
              className={`segmented-btn ${viewMode === 'table' ? 'is-active' : ''}`}
              onClick={() => setViewMode('table')}
              aria-label="紧凑表格"
              style={{ display: 'inline-flex', alignItems: 'center', gap: 5 }}
            >
              <List size={13} /> 表格
            </button>
          </div>
        </div>
      </div>

      {/* L1 In-place New Archive-Only Work Composer */}
      <CollapsibleRegion open={composerOpen}>
        <div
          style={{
            padding: 18,
            borderRadius: 'var(--k-radius-lg)',
            background: 'var(--k-surface)',
            border: '1px solid var(--k-hairline-strong)',
            display: 'flex',
            flexDirection: 'column',
            gap: 12,
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <strong style={{ fontSize: 13.5 }}>新建「仅档案」条目（日后随时可补绑视频原件）</strong>
            <button type="button" style={{ fontSize: 12, color: 'var(--k-text-3)' }} onClick={() => setComposerOpen(false)}>
              收起
            </button>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))', gap: 10 }}>
            <input type="text" className="k-input" placeholder="作品标题（必填）" value={newTitle} onChange={(e) => setNewTitle(e.target.value)} />
            <input type="text" className="k-input" placeholder="原名（可选）" value={newOrig} onChange={(e) => setNewOrig(e.target.value)} />
            <input type="text" className="k-input" placeholder="导演（可选）" value={newDirector} onChange={(e) => setNewDirector(e.target.value)} />
            <input type="number" className="k-input k-nums" placeholder="年份" value={newYear} onChange={(e) => setNewYear(e.target.value)} />
            <input type="number" className="k-input k-nums" placeholder="参考片长(分钟)" value={newRuntime} onChange={(e) => setNewRuntime(e.target.value)} />
          </div>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
            <div style={{ display: 'inline-flex', gap: 6 }}>
              <button type="button" className={`preset-chip ${newKind === 'movie' ? 'is-active' : ''}`} onClick={() => setNewKind('movie')}>电影</button>
              <button type="button" className={`preset-chip ${newKind === 'series' ? 'is-active' : ''}`} onClick={() => setNewKind('series')}>剧集 / 番剧</button>
            </div>
            <button type="button" className="k-btn-ivory motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => void submitNewWork()}>
              确认建档
            </button>
          </div>
        </div>
      </CollapsibleRegion>

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
        <div className="preset-rail">
          {PRESETS.map((p) => (
            <button
              key={p.id}
              type="button"
              className={`preset-chip motion-press ${preset === p.id ? 'is-active' : ''}`}
              onClick={() => setPreset(p.id)}
            >
              {p.label}
            </button>
          ))}
        </div>

        <KinoSelect
          ariaLabel="排序方式"
          sheetTitle="排序方式"
          align="right"
          width={210}
          className="lib-sort-desktop"
          value={sortKey}
          onChange={(v) => setSortKey(v)}
          options={[
            { value: 'sort_title', label: '按拼音 / 标题自然序' },
            { value: 'rating', label: '按个人评分' },
            { value: 'year', label: '按首映年份' },
            { value: 'size', label: '按文件体积' },
          ]}
        />
      </div>

      <CollapsibleRegion open={filterOpen}>
        <div
          style={{
            padding: '16px 18px',
            borderRadius: 'var(--k-radius-lg)',
            background: 'var(--k-surface)',
            display: 'flex',
            flexWrap: 'wrap',
            alignItems: 'center',
            gap: '14px 24px',
            fontSize: 12.5,
          }}
        >
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ color: 'var(--k-text-3)' }}>状态</span>
            {(['all', 'want', 'watching', 'watched', 'dropped'] as const).map((s) => (
              <button
                key={s}
                type="button"
                className={`preset-chip ${statusFilter === s ? 'is-active' : ''}`}
                style={{ height: 28, padding: '0 11px' }}
                onClick={() => setStatusFilter(s)}
              >
                {s === 'all' ? '全部' : STATUS_LABEL[s]}
              </button>
            ))}
          </div>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span style={{ color: 'var(--k-text-3)' }}>画质与片源</span>
            {(
              [
                ['all', '不限'],
                ['4k', '4K'],
                ['hdr', 'HDR / DV'],
                ['archive', '仅档案'],
              ] as const
            ).map(([q, label]) => (
              <button
                key={q}
                type="button"
                className={`preset-chip ${qualityFilter === q ? 'is-active' : ''}`}
                style={{ height: 28, padding: '0 11px' }}
                onClick={() => setQualityFilter(q)}
              >
                {label}
              </button>
            ))}
          </div>

          {(hasExtraFilter || preset !== 'all' || kind !== 'all') && (
            <button
              type="button"
              style={{ marginLeft: 'auto', fontSize: 12.5, color: 'var(--k-text-2)', textDecoration: 'underline' }}
              onClick={resetFilters}
            >
              重置筛选
            </button>
          )}
        </div>
      </CollapsibleRegion>

      {filtered.length === 0 ? (
        <div
          style={{
            padding: '56px 24px',
            borderRadius: 'var(--k-radius-lg)',
            background: 'var(--k-surface)',
            textAlign: 'center',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            gap: 12,
          }}
        >
          <div style={{ fontSize: 15, fontWeight: 600 }}>当前筛选条件下没有匹配作品</div>
          <p style={{ fontSize: 13, color: 'var(--k-text-2)' }}>可以放宽筛选条件，或前往导入中心添加新片源。</p>
          <div style={{ display: 'flex', gap: 10 }}>
            <button type="button" className="k-btn-glass" onClick={resetFilters}>清空筛选条件</button>
            <button type="button" className="k-btn-ivory motion-press" onClick={() => navigate({ page: 'ops' })}>前往导入中心</button>
          </div>
        </div>
      ) : viewMode === 'poster' ? (
        <div className="poster-grid-6">
          {filtered.map((w) => (
            <PosterCard
              key={w.id}
              work={w}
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
                  <th style={{ width: 42 }}>
                    <button
                      type="button"
                      className={`k-checkbox ${allSelected ? 'is-checked' : ''}`}
                      onClick={toggleAll}
                      aria-label="全选"
                    >
                      {allSelected && <Check size={12} strokeWidth={3} />}
                    </button>
                  </th>
                  <th>作品 / 导演</th>
                  <th>状态</th>
                  <th>片源与规格</th>
                  <th>字幕</th>
                  <th>标签</th>
                  <th style={{ textAlign: 'right' }}>体积</th>
                  <th style={{ textAlign: 'right' }}>评分</th>
                </tr>
              </thead>
              <tbody>
                {filtered.map((w) => {
                  const checked = selectedIds.includes(w.id);
                  const dir = (w.credits ?? []).find((c) => c.role === '导演');
                  const gb = w.totalSizeGB || w.media?.fileSizeGB || 0;
                  return (
                    <tr key={w.id} className={checked ? 'is-selected' : ''} onClick={() => toggleSelect(w.id)}>
                      <td>
                        <span className={`k-checkbox ${checked ? 'is-checked' : ''}`}>
                          {checked && <Check size={12} strokeWidth={3} />}
                        </span>
                      </td>
                      <td>
                        <button
                          type="button"
                          style={{ fontWeight: 600, color: 'var(--k-text)', textAlign: 'left' }}
                          onClick={(e) => {
                            e.stopPropagation();
                            navigate({ page: 'detail', id: w.id });
                          }}
                        >
                          {w.title}{' '}
                          <span style={{ fontWeight: 400, color: 'var(--k-text-3)', marginLeft: 4 }}>{w.year || ''}</span>
                        </button>
                        <div style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                          {dir ? dir.name : w.region || '—'} · {w.kind === 'movie' ? `${w.runtimeMin || 0} 分钟` : '剧集'}
                        </div>
                      </td>
                      <td>
                        <span style={{ padding: '3px 9px', borderRadius: 999, background: 'rgba(255,255,255,0.06)', fontSize: 12, color: 'var(--k-text-2)' }}>
                          {STATUS_LABEL[w.status]}
                        </span>
                      </td>
                      <td>
                        <span className={w.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>
                          {w.hasMedia ? (w.media?.resolution ?? '已入库') : '仅档案'}
                        </span>
                      </td>
                      <td style={{ color: w.hasMedia && !w.hasZhSub ? 'var(--k-danger)' : 'var(--k-text-2)' }}>
                        {!w.hasMedia ? '—' : w.hasZhSub ? `${w.media?.subtitles?.[0]?.format ?? 'UTF-8'} 中字` : '缺中字'}
                      </td>
                      <td>
                        <div style={{ display: 'flex', gap: 5, flexWrap: 'wrap' }}>
                          {(w.tags ?? []).slice(0, 2).map((t) => (
                            <span key={t} style={{ padding: '2px 7px', borderRadius: 5, background: 'var(--k-surface-2)', fontSize: 11.5, color: 'var(--k-text-2)' }}>
                              {t}
                            </span>
                          ))}
                        </div>
                      </td>
                      <td className="k-mono" style={{ textAlign: 'right', color: 'var(--k-text-2)' }}>
                        {w.hasMedia ? `${gb.toFixed(2)} GB` : '—'}
                      </td>
                      <td className="k-nums" style={{ textAlign: 'right', color: 'var(--k-gold)', fontWeight: 600 }}>
                        {w.rating != null ? `★ ${w.rating.toFixed(1)}` : '—'}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>

          <div className="mobile-compact-list">
            {filtered.map((w) => {
              const checked = selectedIds.includes(w.id);
              const gb = w.totalSizeGB || w.media?.fileSizeGB || 0;
              const cover = w.posterUrl || w.backdropUrl;
              return (
                <div key={w.id} className={`mobile-compact-row ${checked ? 'is-selected' : ''}`} onClick={() => toggleSelect(w.id)}>
                  <span className={`k-checkbox ${checked ? 'is-checked' : ''}`} style={{ flexShrink: 0 }}>
                    {checked && <Check size={12} strokeWidth={3} />}
                  </span>
                  <div
                    style={{
                      width: 42,
                      height: 58,
                      borderRadius: 6,
                      overflow: 'hidden',
                      flexShrink: 0,
                      background: `linear-gradient(145deg, ${w.posterTone[0]}, ${w.posterTone[1]})`,
                    }}
                    onClick={(e) => {
                      e.stopPropagation();
                      navigate({ page: 'detail', id: w.id });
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
                      <span style={{ fontSize: 12, color: 'var(--k-text-2)' }}>{STATUS_LABEL[w.status]}</span>
                      {w.hasMedia && !w.hasZhSub && <span style={{ fontSize: 12, color: 'var(--k-danger)' }}>缺中字</span>}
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

      {typeof document !== 'undefined' &&
        createPortal(
          <MotionPresence
            present={viewMode === 'table' && activeSelected.length > 0}
            variant="dock"
            exitMs={160}
            className="batch-dock-wrap"
          >
            <div className="batch-dock">
              <div style={{ display: 'flex', alignItems: 'center', gap: 10, fontSize: 13 }}>
                <span style={{ padding: '3px 10px', borderRadius: 999, background: 'var(--k-accent)', color: '#fff', fontWeight: 600, display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                  已选 <RollingNumber value={activeSelected.length} /> 部
                </span>
                <span className="k-nums" style={{ color: 'var(--k-text-2)' }}>
                  占用 <RollingNumber value={releasableGB.toFixed(1)} /> GB
                </span>
              </div>

              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <button ref={tagBtnRef} type="button" className="k-btn-glass motion-press" style={{ height: 34, padding: '0 12px', fontSize: 12.5 }} onClick={() => setTagPopoverOpen((o) => !o)}>
                  <Tag size={13} /> 标签
                </button>
                <button ref={colBtnRef} type="button" className="k-btn-glass motion-press" style={{ height: 34, padding: '0 12px', fontSize: 12.5 }} onClick={() => setColPopoverOpen((o) => !o)}>
                  <FolderPlus size={13} /> 合集
                </button>
                <button
                  type="button"
                  className="k-btn-glass motion-press"
                  style={{ height: 34, padding: '0 12px', fontSize: 12.5 }}
                  onClick={async () => {
                    for (const w of activeSelected) await setWorkStatus(w.id, 'watched');
                    setSelectedIds([]);
                  }}
                >
                  标已看
                </button>
                <button
                  type="button"
                  className="k-btn-glass motion-press"
                  style={{ height: 34, padding: '0 12px', fontSize: 12.5 }}
                  onClick={async () => {
                    await batchRetryPrep(activeSelected.map((w) => w.id));
                    setSelectedIds([]);
                  }}
                >
                  <RefreshCw size={13} /> 重跑预处理
                </button>
                {releasableWorks.length > 0 && (
                  <button type="button" className="k-btn-danger-solid motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => setReleaseDialogOpen(true)}>
                    <HardDriveDownload size={13} /> 释放片源
                  </button>
                )}
                <button type="button" className="k-btn-icon" style={{ width: 32, height: 32 }} onClick={() => setSelectedIds([])} aria-label="取消多选">
                  <X size={14} />
                </button>
              </div>
            </div>
          </MotionPresence>,
          document.body,
        )}

      <AnchoredPopover open={tagPopoverOpen} onClose={() => setTagPopoverOpen(false)} anchorRef={tagBtnRef} placement="top" align="center" width={220} sheetTitle="批量打标签">
        <div className="k-menu-list">
          {['年度重温', '4K典藏', '深夜片单', '配乐佳作'].map((t) => (
            <button
              key={t}
              type="button"
              className="k-menu-item"
              onClick={async () => {
                await batchAddTag(activeSelected.map((w) => w.id), t);
                setTagPopoverOpen(false);
                setSelectedIds([]);
              }}
            >
              <span>#{t}</span>
              <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>添加</span>
            </button>
          ))}
        </div>
      </AnchoredPopover>

      <AnchoredPopover open={colPopoverOpen} onClose={() => setColPopoverOpen(false)} anchorRef={colBtnRef} placement="top" align="center" width={260} sheetTitle="批量加入合集">
        <div className="k-menu-list">
          {collections.length === 0 ? (
            <div style={{ padding: 12, fontSize: 12, color: 'var(--k-text-3)' }}>请先在合集页创建合集</div>
          ) : (
            collections.map((c) => (
              <button
                key={c.id}
                type="button"
                className="k-menu-item"
                onClick={async () => {
                  await batchAddToCollection(activeSelected.map((w) => w.id), c.id);
                  setColPopoverOpen(false);
                  setSelectedIds([]);
                }}
              >
                <span className="k-truncate">{c.name}</span>
                <span style={{ fontSize: 11.5, color: 'var(--k-text-3)', flexShrink: 0 }}>{c.kind === 'ordered' ? '系列' : '片单'}</span>
              </button>
            ))
          )}
        </div>
      </AnchoredPopover>

      <WorkbenchDialog open={releaseDialogOpen} onClose={() => setReleaseDialogOpen(false)}>
        <div style={{ padding: 24, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <h3 style={{ fontSize: 16, fontWeight: 600 }}>释放片源（转为仅档案）</h3>
          <p style={{ fontSize: 13, color: 'var(--k-text-2)', lineHeight: 1.65 }}>
            将 <strong style={{ color: '#fff' }}>{releasableWorks.length} 部</strong> 作品的视频原件移入回收站，预计腾出{' '}
            <strong className="k-nums" style={{ color: '#fff' }}>{releasableGB.toFixed(1)} GB</strong> nas 空间，条目自动转为「仅档案」态。
          </p>
          <div style={{ padding: 14, borderRadius: 'var(--k-radius-md)', background: 'var(--k-success-soft)', color: 'var(--k-success)', fontSize: 12.5, display: 'flex', flexDirection: 'column', gap: 6 }}>
            <div>✓ 完整保留：元数据、海报、5 星评分、多刷观影日志</div>
            <div>✓ 完整保留：原画高光截图、台词笔记与外挂字幕</div>
            <div>✓ 可逆兜底：原件先在 data/trash/ 保留 14 天，随时一键还原</div>
          </div>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10, marginTop: 4 }}>
            <button type="button" className="k-btn-ghost" onClick={() => setReleaseDialogOpen(false)}>取消</button>
            <button
              type="button"
              className="k-btn-danger-solid motion-press"
              onClick={async () => {
                await releaseWorkMedia(releasableWorks.map((w) => w.id));
                setReleaseDialogOpen(false);
                setSelectedIds([]);
              }}
            >
              确认释放 {releasableGB.toFixed(1)} GB
            </button>
          </div>
        </div>
      </WorkbenchDialog>
    </div>
  );
}
