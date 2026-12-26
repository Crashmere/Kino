import { useMemo, useRef, useState } from 'react';
import { ChevronDown, Plus } from 'lucide-react';
import { AnchoredPopover } from '../components/AnchoredPopover';
import { KinoSelect } from '../components/KinoSelect';
import { CollapsibleRegion, RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';

function monthHeading(dateStr: string): string {
  const [y, m] = dateStr.split('-');
  const names = ['', '一月', '二月', '三月', '四月', '五月', '六月', '七月', '八月', '九月', '十月', '十一月', '十二月'];
  return `${y} · ${names[Number(m)] ?? m}`;
}

export function DiaryView() {
  const { logs, works, highlights, navigate, addWatchLog } = useKino();
  const [subView, setSubView] = useState<'timeline' | 'annual'>('timeline');
  const [year, setYear] = useState<2026 | 2025>(2026);
  const [yearOpen, setYearOpen] = useState(false);
  const [composerOpen, setComposerOpen] = useState(false);

  // Inline composer fields
  const [titleIn, setTitleIn] = useState('');
  const [sourceIn, setSourceIn] = useState<'cinema' | 'external' | 'rewatch'>('cinema');
  const [ratingIn, setRatingIn] = useState(4.5);
  const [noteIn, setNoteIn] = useState('');

  const yearBtnRef = useRef<HTMLButtonElement>(null);
  const subPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(subPillRef, subView);

  const groupedByMonth = useMemo(() => {
    const map = new Map<string, typeof logs>();
    for (const log of logs) {
      const key = monthHeading(log.date);
      const bucket = map.get(key) ?? [];
      bucket.push(log);
      map.set(key, bucket);
    }
    return [...map.entries()];
  }, [logs]);

  const ratingHistogram = year === 2026 ? [0, 1, 1, 2, 3, 5, 7, 10, 14, 9] : [0, 0, 2, 3, 4, 6, 8, 9, 10, 5];
  const histMax = Math.max(...ratingHistogram, 1);

  return (
    <div className="kino-container view-enter" style={{ maxWidth: 1180, display: 'flex', flexDirection: 'column', gap: 28 }}>
      {/* Clean Magazine Header */}
      <div className="page-header-row">
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 14, flexWrap: 'wrap' }}>
            <h1 className="page-title-serif">观影档案</h1>
            <div ref={subPillRef} className="segmented-pill motion-tabs">
              <button
                type="button"
                className={`segmented-btn ${subView === 'timeline' ? 'is-active' : ''}`}
                onClick={() => setSubView('timeline')}
              >
                时间线日记
              </button>
              <button
                type="button"
                className={`segmented-btn ${subView === 'annual' ? 'is-active' : ''}`}
                onClick={() => setSubView('annual')}
              >
                年度回顾
              </button>
            </div>
          </div>
          <p style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>
            以完播与影院补录日志为权威统计口径，与临时续播断点完全解耦
          </p>
        </div>

        <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
          <button
            ref={yearBtnRef}
            type="button"
            className="k-btn-glass motion-press"
            onClick={() => setYearOpen((o) => !o)}
          >
            <span className="k-nums">{year} 年</span>
            <ChevronDown size={14} color="var(--k-text-3)" />
          </button>

          <button
            type="button"
            className="k-btn-ivory motion-press"
            onClick={() => setComposerOpen((o) => !o)}
          >
            <Plus size={14} /> 补录观影
          </button>
        </div>
      </div>

      {/* L1 Smooth In-Place Log Composer (Zero Modal Interruption!) */}
      <CollapsibleRegion open={composerOpen}>
        <div
          style={{
            padding: 20,
            borderRadius: 'var(--k-radius-lg)',
            background: 'var(--k-surface)',
            border: '1px solid var(--k-hairline-strong)',
            display: 'flex',
            flexDirection: 'column',
            gap: 14,
          }}
        >
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <strong style={{ fontSize: 13.5 }}>就地补录观影记录（影院观影将自动创建「仅档案」条目）</strong>
            <button type="button" style={{ fontSize: 12, color: 'var(--k-text-3)' }} onClick={() => setComposerOpen(false)}>
              收起
            </button>
          </div>
          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))', gap: 10 }}>
            <input
              type="text"
              className="k-input"
              placeholder="作品片名（如：阿诺拉）"
              value={titleIn}
              onChange={(e) => setTitleIn(e.target.value)}
            />
            <KinoSelect
              variant="field"
              ariaLabel="观影来源"
              sheetTitle="选择观影来源"
              width={260}
              value={sourceIn}
              onChange={(v) => setSourceIn(v)}
              options={[
                { value: 'cinema', label: '影院观影（同步建仅档案）' },
                { value: 'external', label: '外部播放器回填' },
                { value: 'rewatch', label: '馆藏二刷补录' },
              ]}
            />
            <KinoSelect
              variant="field"
              ariaLabel="观影评分"
              sheetTitle="选择个人评分"
              width={200}
              value={ratingIn}
              textColor="var(--k-gold)"
              onChange={(v) => setRatingIn(v)}
              options={[5.0, 4.5, 4.0, 3.5, 3.0, 2.5].map((r) => ({
                value: r,
                label: `★ ${r.toFixed(1)} 星`,
              }))}
            />
          </div>
          <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center' }}>
            <input
              type="text"
              className="k-input"
              style={{ flex: '1 1 240px' }}
              placeholder="写一句当时的观影短评…"
              value={noteIn}
              onChange={(e) => setNoteIn(e.target.value)}
            />
            <button
              type="button"
              className="k-btn-ivory motion-press"
              onClick={() => {
                const title = titleIn.trim() || '阿诺拉';
                const existing = works.find((w) => w.title === title);
                addWatchLog(
                  {
                    workId: existing?.id ?? '',
                    workTitle: title,
                    workYear: existing?.year ?? 2024,
                    date: '2026-12-25',
                    roundLabel: sourceIn === 'rewatch' ? '二刷补录' : '首刷',
                    sourceLabel:
                      sourceIn === 'cinema'
                        ? '影院观影补录'
                        : sourceIn === 'external'
                          ? '外部播放器回填'
                          : '馆藏重温',
                    rating: ratingIn,
                    note: noteIn.trim() || '刚记录的一条观影日志。',
                    archiveOnly: sourceIn === 'cinema' && !existing?.hasMedia,
                    durationMin: existing?.runtimeMin ?? 138,
                    isEstimatedRuntime: !existing?.hasMedia,
                  },
                  sourceIn === 'cinema' && !existing ? { title, year: 2024 } : undefined,
                );
                setTitleIn('');
                setNoteIn('');
                setComposerOpen(false);
              }}
            >
              写入时间线
            </button>
          </div>
        </div>
      </CollapsibleRegion>

      {subView === 'timeline' ? (
        /* ================= EDITORIAL MAGAZINE TIMELINE ================= */
        <div style={{ display: 'flex', flexDirection: 'column', gap: 30 }}>
          {groupedByMonth.map(([month, items]) => (
            <section key={month} style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 14, marginBottom: 4 }}>
                <h2 style={{ fontSize: 12, fontWeight: 600, letterSpacing: '0.14em', color: 'var(--k-text-3)', textTransform: 'uppercase' }}>
                  {month}
                </h2>
                <div style={{ flex: 1, height: 1, background: 'var(--k-hairline)' }} />
                <span className="k-nums" style={{ fontSize: 12, color: 'var(--k-text-3)' }}>{items.length} 条</span>
              </div>

              <div>
                {items.map((log) => {
                  const matchedWork = works.find((w) => w.id === log.workId);
                  return (
                    <article
                      key={log.id}
                      className="k-diary-row"
                      onClick={() => matchedWork && navigate({ page: 'detail', id: matchedWork.id })}
                    >
                      <div style={{ width: 40, textAlign: 'right', flexShrink: 0, paddingTop: 2 }}>
                        <div className="k-serif k-nums" style={{ fontSize: 26, fontWeight: 600, lineHeight: 1 }}>
                          {log.date.slice(8)}
                        </div>
                      </div>

                      <img
                        src={matchedWork?.backdropUrl ?? '/mock/still-dawn.jpg'}
                        alt=""
                        style={{ width: 46, height: 68, objectFit: 'cover', borderRadius: 7, flexShrink: 0 }}
                      />

                      <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 5 }}>
                        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
                          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                            <strong style={{ fontSize: 15 }}>{log.workTitle}</strong>
                            <span style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>{log.workYear}</span>
                            {log.archiveOnly && <span className="k-badge-archive">仅档案</span>}
                          </div>
                          {log.rating != null && (
                            <span className="k-nums" style={{ fontSize: 13, fontWeight: 600, color: 'var(--k-gold)' }}>
                              ★ {log.rating.toFixed(1)}
                            </span>
                          )}
                        </div>
                        <div style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
                          {log.roundLabel} · {log.sourceLabel} · {log.durationMin} 分钟
                          {log.isEstimatedRuntime ? '（参考片长）' : '（实测时长）'}
                        </div>
                        <p style={{ fontSize: 13.5, color: 'var(--k-text-2)', lineHeight: 1.6, marginTop: 2 }}>
                          {log.note}
                        </p>
                      </div>
                    </article>
                  );
                })}
              </div>
            </section>
          ))}
        </div>
      ) : (
        /* ================= ANNUAL CINEMA REPORT BENTO SPREAD ================= */
        <div style={{ display: 'flex', flexDirection: 'column', gap: 22 }}>
          <div
            style={{
              padding: 'clamp(22px, 3vw, 34px)',
              borderRadius: 'var(--k-radius-xl)',
              background: 'linear-gradient(135deg, #171210 0%, #241612 46%, #10131c 100%)',
              border: '1px solid var(--k-hairline)',
              display: 'flex',
              flexDirection: 'column',
              gap: 22,
            }}
          >
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8 }}>
              <span style={{ fontSize: 11.5, letterSpacing: '0.2em', textTransform: 'uppercase', color: 'var(--k-gold)' }}>
                Kino · {year} Annual Cinema Report
              </span>
              <span className="k-nums" style={{ fontSize: 12, color: 'var(--k-text-2)' }}>
                时长口径：实测片源 {year === 2026 ? '112h' : '89h'} + 仅档案参考片长 {year === 2026 ? '26h' : '20h'}
              </span>
            </div>

            <div className="annual-kpi-grid">
              <div>
                <div className="k-serif k-nums" style={{ fontSize: 44, fontWeight: 600, lineHeight: 1 }}>
                  <RollingNumber value={year === 2026 ? 42 : 35} />
                </div>
                <div style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 8 }}>观看电影（含 7 次多刷）</div>
              </div>
              <div>
                <div className="k-serif k-nums" style={{ fontSize: 44, fontWeight: 600, lineHeight: 1 }}>
                  <RollingNumber value={year === 2026 ? 5 : 4} />{' '}
                  <span style={{ fontSize: 18, fontFamily: 'var(--k-font-sans)', fontWeight: 400, color: 'var(--k-text-3)' }}>
                    / <RollingNumber value={year === 2026 ? 94 : 68} />集
                  </span>
                </div>
                <div style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 8 }}>追完剧集季数与集数</div>
              </div>
              <div>
                <div className="k-serif k-nums" style={{ fontSize: 44, fontWeight: 600, lineHeight: 1, color: 'var(--k-gold)' }}>
                  <RollingNumber value={year === 2026 ? 138 : 109} />
                  <span style={{ fontSize: 18, fontFamily: 'var(--k-font-sans)', fontWeight: 400, marginLeft: 4 }}>h</span>
                </div>
                <div style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 8 }}>年度累计观影时长</div>
              </div>
              <div>
                <div className="k-serif k-nums" style={{ fontSize: 44, fontWeight: 600, lineHeight: 1 }}>
                  <RollingNumber value={year === 2026 ? 86 : 62} />
                </div>
                <div style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 8 }}>原画高光与台词沉淀</div>
              </div>
            </div>
          </div>

          <div className="annual-bento">
            <div style={{ padding: 24, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 16 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>个人评分分布（0.5 星步进）</h3>
                <span className="k-nums" style={{ fontSize: 12.5, color: 'var(--k-gold)' }}>年度均分 ★ 4.18</span>
              </div>
              <div style={{ height: 150, display: 'flex', alignItems: 'flex-end', gap: 8, paddingTop: 18 }}>
                {ratingHistogram.map((count, i) => {
                  const star = ((i + 1) * 0.5).toFixed(1);
                  const hPct = Math.max(8, Math.round((count / histMax) * 100));
                  const isPeak = count === histMax;
                  return (
                    <div
                      key={star}
                      style={{ flex: 1, height: '100%', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'flex-end', gap: 6 }}
                    >
                      <span className="k-nums" style={{ fontSize: 11, color: isPeak ? 'var(--k-gold)' : 'var(--k-text-3)' }}>
                        {count > 0 ? count : ''}
                      </span>
                      <div
                        style={{
                          width: '100%',
                          height: `${hPct}%`,
                          borderRadius: '6px 6px 2px 2px',
                          background: isPeak ? 'var(--k-accent)' : 'rgba(243, 239, 230, 0.22)',
                          transition: 'height 320ms var(--k-ease)',
                        }}
                      />
                      <span className="k-nums" style={{ fontSize: 11, color: 'var(--k-text-3)' }}>
                        {star.endsWith('.0') ? `${star[0]}★` : '·'}
                      </span>
                    </div>
                  );
                })}
              </div>
            </div>

            <div style={{ padding: 24, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 16 }}>
              <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>年度常看导演与类型</h3>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 14, fontSize: 13 }}>
                {[
                  { id: 'p_dv', name: '丹尼斯·维伦纽瓦', sub: '5 部 · 均分 4.8', pct: 92, color: 'var(--k-accent)' },
                  { id: 'p_wkw', name: '王家卫', sub: '4 部 · 均分 4.7', pct: 76, color: 'var(--k-gold)' },
                  { id: 'p_ww', name: '维姆·文德斯', sub: '3 部 · 均分 4.5', pct: 58, color: 'rgba(243,239,230,0.65)' },
                ].map((d) => (
                  <button
                    key={d.id}
                    type="button"
                    className="k-interactive-row"
                    style={{ display: 'flex', flexDirection: 'column', gap: 6, textAlign: 'left', padding: '7px 10px', margin: '0 -10px' }}
                    onClick={() => navigate({ page: 'person', id: d.id })}
                  >
                    <div style={{ display: 'flex', justifyContent: 'space-between', width: '100%' }}>
                      <span style={{ fontWeight: 500 }}>{d.name}</span>
                      <span className="k-nums" style={{ fontSize: 12, color: 'var(--k-text-2)' }}>{d.sub}</span>
                    </div>
                    <div style={{ width: '100%', height: 5, borderRadius: 99, background: 'rgba(255,255,255,0.08)', overflow: 'hidden' }}>
                      <div style={{ width: `${d.pct}%`, height: '100%', borderRadius: 99, background: d.color }} />
                    </div>
                  </button>
                ))}
              </div>
              <div style={{ paddingTop: 12, borderTop: '1px solid var(--k-hairline)', fontSize: 12, color: 'var(--k-text-2)', display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                <span>科幻 34%</span><span>·</span><span>剧情 28%</span><span>·</span><span>悬疑 19%</span><span>·</span><span>番剧 19%</span>
              </div>
            </div>
          </div>

          <div className="section-block">
            <div className="section-head">
              <h3 className="section-title">{year} 年度精选高光墙</h3>
              <button type="button" className="k-btn-ghost" onClick={() => navigate({ page: 'highlights' })}>
                查看全部高光 →
              </button>
            </div>
            <div className="highlights-grid">
              {highlights.filter((h) => h.starred).slice(0, 3).map((h) => (
                <article
                  key={h.id}
                  className="hl-still-card"
                  onClick={() => navigate({ page: 'player', id: h.workId, startSec: h.timestampSec })}
                >
                  <div className="hl-still-frame">
                    <img src={h.stillUrl} alt={h.quoteZh} />
                    <div className="hl-quote-overlay">
                      <div style={{ fontSize: 13.5, color: 'var(--k-quote-ink)' }}>“{h.quoteZh}”</div>
                      <div style={{ fontSize: 11.5, color: 'rgba(255,255,255,0.6)', marginTop: 4 }}>{h.workTitle}</div>
                    </div>
                  </div>
                </article>
              ))}
            </div>
          </div>
        </div>
      )}

      {/* L2 Anchored Year Popover */}
      <AnchoredPopover
        open={yearOpen}
        onClose={() => setYearOpen(false)}
        anchorRef={yearBtnRef}
        align="right"
        width={170}
        sheetTitle="选择年份"
      >
        <div className="k-menu-list">
          {([2026, 2025] as const).map((y) => (
            <button
              key={y}
              type="button"
              className="k-menu-item"
              style={year === y ? { background: 'var(--k-accent-soft)', color: '#fff' } : undefined}
              onClick={() => {
                setYear(y);
                setYearOpen(false);
              }}
            >
              <span className="k-nums">{y} 年</span>
              <span className="k-nums" style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
                {y === 2026 ? '47 条' : '38 条'}
              </span>
            </button>
          ))}
        </div>
      </AnchoredPopover>
    </div>
  );
}
