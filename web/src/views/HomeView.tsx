import { useMemo, useState } from 'react';
import { ArrowRight, Dices, Play, Plus, Upload, X } from 'lucide-react';
import { PosterCard } from '../components/PosterCard';
import { BlurSwap } from '../core/motion';
import { useKino } from '../core/store';

function formatClock(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

function calcEndsAt(remainMin: number): string {
  const end = new Date(Date.now() + Math.max(1, remainMin) * 60_000);
  return `${String(end.getHours()).padStart(2, '0')}:${String(end.getMinutes()).padStart(2, '0')}`;
}

export function HomeView() {
  const { works, logs, loading, navigate, removeFromContinue, openRoll } = useKino();
  const [heroIdx, setHeroIdx] = useState(0);
  const [quickRollIdx, setQuickRollIdx] = useState(0);

  const continueQueue = useMemo(
    () =>
      works.filter(
        (w) =>
          w.hasMedia &&
          !w.hiddenFromContinue &&
          (w.activeProgressSec > 0 || w.status === 'watching'),
      ),
    [works],
  );

  const heroSlides = useMemo(() => {
    const out = [...continueQueue.slice(0, 3)];
    const seen = new Set(out.map((w) => w.id));
    for (const w of works) {
      if (out.length >= 3) break;
      if (!seen.has(w.id)) {
        out.push(w);
        seen.add(w.id);
      }
    }
    return out;
  }, [continueQueue, works]);

  const quickRollCandidates = useMemo(() => {
    const wantMedia = works.filter((w) => w.hasMedia && w.status === 'want');
    return wantMedia.length ? wantMedia : works;
  }, [works]);

  const recentWorks = useMemo(() => works.slice(0, 6), [works]);

  const currentYear = String(new Date().getFullYear());
  const yearLogs = useMemo(() => logs.filter((l) => l.date.startsWith(currentYear)), [logs, currentYear]);
  const yearHours = Math.round(yearLogs.reduce((s, l) => s + (l.durationMin || 0), 0) / 60);

  if (!loading && works.length === 0) {
    return (
      <div className="kino-container view-enter" style={{ paddingTop: 120, paddingBottom: 80 }}>
        <div
          style={{
            maxWidth: 620,
            margin: '0 auto',
            padding: '44px 32px',
            borderRadius: 'var(--k-radius-xl)',
            background: 'var(--k-surface)',
            border: '1px solid var(--k-hairline)',
            textAlign: 'center',
            display: 'flex',
            flexDirection: 'column',
            alignItems: 'center',
            gap: 16,
          }}
        >
          <span style={{ fontSize: 11.5, letterSpacing: '0.2em', textTransform: 'uppercase', color: 'var(--k-gold)' }}>
            Kino · Private Screening Room
          </span>
          <h1 className="page-title-serif">片库还是空的</h1>
          <p style={{ fontSize: 13.5, color: 'var(--k-text-2)', lineHeight: 1.7 }}>
            可直接从 nas 本地 / 外接移动硬盘读取视频原件、通过浏览器 64 MiB 断点分片上传，或先在片库/时间线创建「仅档案」观影记录。
          </p>
          <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', justifyContent: 'center', marginTop: 8 }}>
            <button type="button" className="k-btn-ivory motion-press" onClick={() => navigate({ page: 'ops' })}>
              <Upload size={14} /> 前往直接导入
            </button>
            <button type="button" className="k-btn-glass motion-press" onClick={() => navigate({ page: 'library' })}>
              <Plus size={14} /> 创建仅档案条目
            </button>
          </div>
        </div>
      </div>
    );
  }

  const hero = heroSlides[heroIdx % Math.max(1, heroSlides.length)];
  const quickPick = quickRollCandidates[quickRollIdx % Math.max(1, quickRollCandidates.length)];

  if (!hero) {
    return <div className="kino-container" style={{ paddingTop: 120, color: 'var(--k-text-3)', fontSize: 13 }}>正在载入放映厅…</div>;
  }

  const heroDirector = (hero.credits ?? []).find((c) => c.role === '导演');
  const heroRuntimeSec = Math.max(60, (hero.media?.durationSec || hero.runtimeMin * 60 || 7200));
  const heroRemainMin =
    hero.activeProgressSec > 0
      ? Math.max(1, Math.round((heroRuntimeSec - hero.activeProgressSec) / 60))
      : Math.max(1, Math.round(heroRuntimeSec / 60));

  return (
    <div className="view-enter">
      <section className="hero-billboard">
        {heroSlides.map((slide, idx) =>
          slide.backdropUrl ? (
            <img
              key={slide.id}
              src={slide.backdropUrl}
              alt={idx === heroIdx % heroSlides.length ? slide.title : ''}
              className={`hero-bg-img ${idx === heroIdx % heroSlides.length ? 'is-active' : ''}`}
            />
          ) : (
            <div
              key={slide.id}
              className={`hero-bg-img ${idx === heroIdx % heroSlides.length ? 'is-active' : ''}`}
              style={{
                background: `radial-gradient(circle at 68% 30%, ${slide.posterTone[1]}, ${slide.posterTone[0]} 55%, var(--k-bg))`,
              }}
            />
          ),
        )}
        <div className="hero-vignette-bottom" />
        <div className="hero-vignette-left" />

        <div className="hero-content-wrap">
          <div className="hero-copy">
            <BlurSwap swapKey={hero.id}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div className="hero-eyebrow k-nums">
                  <span className="hero-accent-tag">
                    {hero.isRewatching
                      ? `二刷中 · ${Math.round((hero.activeProgressSec / heroRuntimeSec) * 100)}%`
                      : hero.activeProgressSec > 0
                        ? '正在续播'
                        : '馆藏精选'}
                  </span>
                  <span>{hero.hasMedia ? (hero.media?.resolution ?? '有片源') : '仅档案'}</span>
                  <span>·</span>
                  <span>剩余 {heroRemainMin} 分钟 · 预计 {calcEndsAt(heroRemainMin)} 结束</span>
                </div>

                <h1 className="hero-title">{hero.title}</h1>

                <p className="hero-meta-line">
                  {hero.originalTitle || hero.region} {hero.year > 0 ? `(${hero.year})` : ''}
                  {heroDirector && (
                    <>
                      {' · '}
                      <button
                        type="button"
                        style={{ textDecoration: 'underline', textUnderlineOffset: 3, textDecorationColor: 'rgba(255,255,255,0.28)' }}
                        onClick={() => navigate({ page: 'person', id: heroDirector.personId })}
                      >
                        {heroDirector.name}
                      </button>
                    </>
                  )}
                  {hero.rating != null && <span style={{ color: 'var(--k-gold)', marginLeft: 8 }}>★ {hero.rating.toFixed(1)}</span>}
                  {(hero.shortReview || hero.synopsis) && (
                    <>
                      <br />
                      <span style={{ color: 'var(--k-text-2)' }}>{hero.shortReview || hero.synopsis}</span>
                    </>
                  )}
                </p>
              </div>
            </BlurSwap>

            <div className="hero-actions">
              {hero.hasMedia ? (
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  onClick={() =>
                    navigate({
                      page: 'player',
                      id: hero.id,
                      episodeId: hero.kind === 'series' ? hero.activeEpisodeId || undefined : undefined,
                      startSec: hero.activeProgressSec,
                    })
                  }
                >
                  <Play size={14} fill="currentColor" stroke="none" />
                  {hero.activeProgressSec > 0 ? `从 ${formatClock(hero.activeProgressSec)} 继续` : '开始放映'}
                </button>
              ) : (
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  onClick={() => navigate({ page: 'detail', id: hero.id })}
                >
                  查看档案详情
                </button>
              )}
              <button
                type="button"
                className="k-btn-glass motion-press"
                onClick={() => navigate({ page: 'detail', id: hero.id })}
              >
                作品详情
              </button>
              {heroSlides.length > 1 && (
                <div className="hero-dots" aria-label="切换焦点影片">
                  {heroSlides.map((s, i) => (
                    <button
                      key={s.id}
                      type="button"
                      className={`hero-dot ${heroIdx % heroSlides.length === i ? 'is-active' : ''}`}
                      style={{ width: heroIdx % heroSlides.length === i ? 24 : 7 }}
                      onClick={() => setHeroIdx(i)}
                      aria-label={s.title}
                    />
                  ))}
                </div>
              )}
            </div>
          </div>

          {quickPick && (
            <div className="hero-roll-card">
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--k-text)' }}>今晚看什么 · Roll</span>
                <button
                  type="button"
                  style={{ fontSize: 12, color: 'var(--k-accent)', fontWeight: 500 }}
                  onClick={() => openRoll(quickRollCandidates)}
                >
                  挑片器 →
                </button>
              </div>
              <BlurSwap swapKey={quickPick.id}>
                <div style={{ display: 'flex', gap: 12, alignItems: 'center', width: '100%' }}>
                  <div
                    onClick={() => navigate({ page: 'detail', id: quickPick.id })}
                    style={{
                      width: 52,
                      height: 74,
                      borderRadius: 7,
                      overflow: 'hidden',
                      cursor: 'pointer',
                      flexShrink: 0,
                      background: `linear-gradient(145deg, ${quickPick.posterTone[0]}, ${quickPick.posterTone[1]})`,
                    }}
                  >
                    {(quickPick.posterUrl || quickPick.backdropUrl) && (
                      <img
                        src={quickPick.posterUrl || quickPick.backdropUrl}
                        alt={quickPick.title}
                        style={{ width: '100%', height: '100%', objectFit: 'cover' }}
                      />
                    )}
                  </div>
                  <div style={{ minWidth: 0, flex: 1 }}>
                    <button
                      type="button"
                      className="k-truncate"
                      style={{ fontSize: 13.5, fontWeight: 600, color: '#fff', display: 'block', maxWidth: '100%', textAlign: 'left' }}
                      onClick={() => navigate({ page: 'detail', id: quickPick.id })}
                    >
                      {quickPick.title}
                    </button>
                    <div className="k-nums" style={{ fontSize: 12, color: 'var(--k-text-2)', marginTop: 3 }}>
                      {quickPick.year || '—'} · {quickPick.runtimeMin || 0}m · {quickPick.hasMedia ? quickPick.media?.resolution : '仅档案'}
                    </div>
                    <button
                      type="button"
                      style={{ marginTop: 6, fontSize: 12, color: 'var(--k-gold)', display: 'inline-flex', alignItems: 'center', gap: 5 }}
                      onClick={() => setQuickRollIdx((n) => n + 1)}
                    >
                      <Dices size={12} /> 换一部试试
                    </button>
                  </div>
                </div>
              </BlurSwap>
            </div>
          )}
        </div>
      </section>

      <div className="kino-container" style={{ display: 'flex', flexDirection: 'column', gap: 44 }}>
        <section className="section-block">
          <div className="section-head">
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 10 }}>
              <h2 className="section-title">继续观看与下一集</h2>
              <span className="section-sub k-nums">{continueQueue.length} 部进行中</span>
            </div>
            <button type="button" className="k-btn-ghost" onClick={() => openRoll(quickRollCandidates)}>
              <Dices size={14} /> 今晚看什么
            </button>
          </div>

          {continueQueue.length === 0 ? (
            <div style={{ padding: '28px 20px', borderRadius: 'var(--k-radius-md)', background: 'var(--k-surface)', textAlign: 'center', color: 'var(--k-text-2)', fontSize: 13 }}>
              当前没有进行中的观影队列，点击右上角「今晚看什么」从片库挑一部吧。
            </div>
          ) : (
            <div className="continue-rail">
              {continueQueue.map((w) => {
                const durSec = Math.max(60, w.media?.durationSec || w.runtimeMin * 60 || 3600);
                const pct = Math.min(99, Math.round((w.activeProgressSec / durSec) * 100));
                const remainMin = Math.max(1, Math.round((durSec - w.activeProgressSec) / 60));
                return (
                  <article key={w.id} className="continue-card">
                    <div
                      className="continue-thumb"
                      style={{ background: `linear-gradient(145deg, ${w.posterTone[0]}, ${w.posterTone[1]})` }}
                      onClick={() =>
                        navigate({
                          page: 'player',
                          id: w.id,
                          episodeId: w.kind === 'series' ? w.activeEpisodeId || undefined : undefined,
                          startSec: w.activeProgressSec,
                        })
                      }
                    >
                      {w.backdropUrl && <img src={w.backdropUrl} alt={w.title} loading="lazy" />}
                      <div className="continue-thumb-grad" />

                      <div style={{ position: 'absolute', top: 10, left: 10, display: 'flex', gap: 6 }}>
                        {w.isRewatching && (
                          <span style={{ padding: '2px 7px', borderRadius: 6, background: 'var(--k-gold)', color: '#141008', fontSize: 11.5, fontWeight: 600 }}>
                            二刷
                          </span>
                        )}
                        <span className="k-badge-spec">{w.media?.resolution ?? '已入库'}</span>
                      </div>

                      <button
                        type="button"
                        aria-label={`将《${w.title}》移出继续观看`}
                        title="移出继续观看（保留观影记录）"
                        onClick={(e) => {
                          e.stopPropagation();
                          void removeFromContinue(w.id);
                        }}
                        style={{
                          position: 'absolute',
                          top: 8,
                          right: 8,
                          width: 30,
                          height: 30,
                          borderRadius: 999,
                          background: 'rgba(8, 10, 14, 0.65)',
                          color: 'rgba(255,255,255,0.85)',
                          display: 'inline-flex',
                          alignItems: 'center',
                          justifyContent: 'center',
                          backdropFilter: 'blur(8px)',
                        }}
                      >
                        <X size={14} />
                      </button>

                      <div style={{ position: 'absolute', left: 12, right: 12, bottom: 11, display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                        <span className="k-nums k-truncate" style={{ fontSize: 12, color: 'rgba(255,255,255,0.88)' }}>
                          剩余 {remainMin}m · 预计 {calcEndsAt(remainMin)}
                        </span>
                        <span style={{ width: 30, height: 30, borderRadius: '50%', background: 'var(--k-ivory)', color: 'var(--k-ivory-fg)', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', flexShrink: 0 }}>
                          <Play size={12} fill="currentColor" stroke="none" />
                        </span>
                      </div>

                      {pct > 0 && (
                        <div className="continue-progress-track">
                          <div className="continue-progress-fill" style={{ width: `${pct}%` }} />
                        </div>
                      )}
                    </div>

                    <div style={{ padding: '12px 14px 14px', display: 'flex', flexDirection: 'column', gap: 4 }}>
                      <button
                        type="button"
                        className="k-truncate"
                        style={{ textAlign: 'left', fontSize: 14.5, fontWeight: 600, color: 'var(--k-text)' }}
                        onClick={() => navigate({ page: 'detail', id: w.id })}
                      >
                        {w.title}
                      </button>
                      <div className="k-truncate" style={{ fontSize: 12.5, color: 'var(--k-text-2)' }}>
                        {w.isRewatching ? '二刷中 · ' : ''}{formatClock(w.activeProgressSec)} / {formatClock(durSec)}
                      </div>
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        <section className="section-block">
          <div className="section-head">
            <h2 className="section-title">最近入库与影院建档</h2>
            <button type="button" className="k-btn-ghost" onClick={() => navigate({ page: 'library' })}>
              全部 {works.length} 部 <ArrowRight size={14} />
            </button>
          </div>
          <div className="poster-grid-6">
            {recentWorks.map((w) => (
              <PosterCard
                key={w.id}
                work={w}
                onOpen={(id) => navigate({ page: 'detail', id })}
                onOpenPerson={(personId) => navigate({ page: 'person', id: personId })}
              />
            ))}
          </div>
        </section>

        <section className="section-block">
          <div className="section-head">
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 10 }}>
              <h2 className="section-title">近期观影日记</h2>
              <span className="section-sub k-nums">{currentYear} 已记录 {yearLogs.length} 条 · {yearHours} 小时</span>
            </div>
            <button type="button" className="k-btn-ghost" onClick={() => navigate({ page: 'diary' })}>
              时间线与年度回顾 <ArrowRight size={14} />
            </button>
          </div>
          {logs.length === 0 ? (
            <div style={{ padding: '24px 20px', borderRadius: 'var(--k-radius-md)', background: 'var(--k-surface)', color: 'var(--k-text-3)', fontSize: 13 }}>
              暂无观影日志，播放完播或在时间线补录后将自动呈现。
            </div>
          ) : (
            <div className="diary-strip-grid">
              {logs.slice(0, 3).map((log) => (
                <article
                  key={log.id}
                  className="diary-strip-card"
                  onClick={() => navigate({ page: 'detail', id: log.workId })}
                >
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8, minWidth: 0 }}>
                      <span className="k-mono" style={{ fontSize: 12, color: 'var(--k-text-3)', flexShrink: 0 }}>
                        {log.date.slice(5)}
                      </span>
                      <strong className="k-truncate" style={{ fontSize: 13.5 }}>{log.workTitle}</strong>
                      {log.archiveOnly && <span className="k-badge-archive">仅档案</span>}
                    </div>
                    {log.rating != null && (
                      <span className="k-nums" style={{ fontSize: 12.5, fontWeight: 600, color: 'var(--k-gold)', flexShrink: 0 }}>
                        ★ {log.rating.toFixed(1)}
                      </span>
                    )}
                  </div>
                  <div style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
                    {log.roundLabel} · {log.sourceLabel}
                  </div>
                  <p className="k-clamp-2" style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 2 }}>
                    {log.note || '已完成观影记录'}
                  </p>
                </article>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
