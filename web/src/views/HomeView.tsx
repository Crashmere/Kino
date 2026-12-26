import { useMemo, useState } from 'react';
import { ArrowRight, Dices, Play, X } from 'lucide-react';
import { PosterCard } from '../components/PosterCard';
import { BlurSwap } from '../core/motion';
import { useKino } from '../core/store';
import type { Work } from '../types';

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
  const { works, logs, navigate, removeFromContinue, openRoll } = useKino();
  const [heroIdx, setHeroIdx] = useState(0);
  const [quickRollIdx, setQuickRollIdx] = useState(0);

  const heroSlides = useMemo(() => {
    const picked = [
      works.find((w) => w.id === 'work_8f2a9c'),
      works.find((w) => w.id === 'work_5c1d7e'),
      works.find((w) => w.id === 'work_7a2f04'),
    ].filter((x): x is Work => Boolean(x));
    return picked.length ? picked : works.slice(0, 2);
  }, [works]);

  const hero = heroSlides[heroIdx % heroSlides.length];
  const heroDirector = hero.credits.find((c) => c.role === '导演');
  const heroRemainMin = hero.activeProgressSec > 0
    ? Math.max(1, Math.round((hero.runtimeMin * 60 - hero.activeProgressSec) / 60))
    : hero.runtimeMin;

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

  const quickRollCandidates = useMemo(
    () => works.filter((w) => w.hasMedia && w.status === 'want'),
    [works],
  );
  const quickPick = quickRollCandidates[quickRollIdx % Math.max(1, quickRollCandidates.length)] ?? works[0];

  const recentWorks = useMemo(() => works.slice(0, 6), [works]);

  return (
    <div className="view-enter">
      {/* 21:9 Full-Bleed Cinema Spotlight Hero (Smooth Crossfade Layers) */}
      <section className="hero-billboard">
        {heroSlides.map((slide, idx) => (
          <img
            key={slide.id}
            src={slide.backdropUrl}
            alt={idx === heroIdx % heroSlides.length ? slide.title : ''}
            className={`hero-bg-img ${idx === heroIdx % heroSlides.length ? 'is-active' : ''}`}
          />
        ))}
        <div className="hero-vignette-bottom" />
        <div className="hero-vignette-left" />

        <div className="hero-content-wrap">
          <div className="hero-copy">
            <BlurSwap swapKey={hero.id}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
                <div className="hero-eyebrow k-nums">
                  <span className="hero-accent-tag">
                    {hero.isRewatching
                      ? `二刷中 · ${Math.round((hero.activeProgressSec / (hero.runtimeMin * 60)) * 100)}%`
                      : hero.activeProgressSec > 0
                        ? '正在续播'
                        : '馆藏精选'}
                  </span>
                  <span>{hero.media?.resolution ?? '仅档案'}</span>
                  <span>·</span>
                  <span>剩余 {heroRemainMin} 分钟 · 预计 {calcEndsAt(heroRemainMin)} 结束</span>
                </div>

                <h1 className="hero-title">{hero.title}</h1>

                <p className="hero-meta-line">
                  {hero.originalTitle} ({hero.year})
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
                  <br />
                  <span style={{ color: 'var(--k-text-2)' }}>{hero.shortReview ?? hero.synopsis}</span>
                </p>
              </div>
            </BlurSwap>

            {/* Restrained Action Bar: 1 Ivory Primary CTA + 1 Subtle Glass Link */}
            <div className="hero-actions">
              <button
                type="button"
                className="k-btn-ivory motion-press"
                onClick={() => navigate({ page: 'player', id: hero.id, startSec: hero.activeProgressSec })}
              >
                <Play size={14} fill="currentColor" stroke="none" />
                {hero.activeProgressSec > 0 ? `从 ${formatClock(hero.activeProgressSec)} 继续` : '开始放映'}
              </button>
              <button
                type="button"
                className="k-btn-glass motion-press"
                onClick={() => navigate({ page: 'detail', id: hero.id })}
              >
                作品详情
              </button>
              <div className="hero-dots" aria-label="切换焦点影片">
                {heroSlides.map((s, i) => (
                  <button
                    key={s.id}
                    type="button"
                    className={`hero-dot ${heroIdx === i ? 'is-active' : ''}`}
                    style={{ width: heroIdx === i ? 24 : 7 }}
                    onClick={() => setHeroIdx(i)}
                    aria-label={s.title}
                  />
                ))}
              </div>
            </div>
          </div>

          {/* Quiet Floating Tonight's Roll Card (Desktop) */}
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
                <img
                  src={quickPick.backdropUrl}
                  alt={quickPick.title}
                  onClick={() => navigate({ page: 'detail', id: quickPick.id })}
                  style={{ width: 52, height: 74, objectFit: 'cover', borderRadius: 7, cursor: 'pointer', flexShrink: 0 }}
                />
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
                    {quickPick.year} · {quickPick.runtimeMin}m · {quickPick.media?.resolution}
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
        </div>
      </section>

      {/* Main Screening Room Rails */}
      <div className="kino-container" style={{ display: 'flex', flexDirection: 'column', gap: 44 }}>
        {/* Continue Watching & Next Episode Rail (Zero Spoiler Blur!) */}
        <section className="section-block">
          <div className="section-head">
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 10 }}>
              <h2 className="section-title">继续观看与下一集</h2>
              <span className="section-sub k-nums">{continueQueue.length} 部进行中</span>
            </div>
            <button
              type="button"
              className="k-btn-ghost"
              onClick={() => openRoll(quickRollCandidates)}
            >
              <Dices size={14} /> 今晚看什么
            </button>
          </div>

          {continueQueue.length === 0 ? (
            <div style={{ padding: '28px 20px', borderRadius: 'var(--k-radius-md)', background: 'var(--k-surface)', textAlign: 'center', color: 'var(--k-text-2)', fontSize: 13 }}>
              当前没有进行中的观影队列，点击右上角「今晚看什么」从想看清单挑一部吧。
            </div>
          ) : (
            <div className="continue-rail">
              {continueQueue.map((w) => {
                const nextEp = w.seasons?.[0]?.episodes.find((e) => !e.watched);
                const pct =
                  w.kind === 'movie'
                    ? Math.round((w.activeProgressSec / (w.runtimeMin * 60)) * 100)
                    : nextEp && nextEp.progressSec > 0
                      ? Math.round((nextEp.progressSec / (nextEp.runtimeMin * 60)) * 100)
                      : 0;
                const remainMin =
                  w.kind === 'movie'
                    ? Math.max(1, Math.round((w.runtimeMin * 60 - w.activeProgressSec) / 60))
                    : nextEp
                      ? Math.max(1, Math.round((nextEp.runtimeMin * 60 - nextEp.progressSec) / 60))
                      : w.runtimeMin;
                const subtitle =
                  w.kind === 'series' && nextEp
                    ? `S${nextEp.seasonNumber} · E${nextEp.episodeNumber} ${nextEp.title}`
                    : `${w.isRewatching ? '二刷中 · ' : ''}${formatClock(w.activeProgressSec)} / ${formatClock(w.runtimeMin * 60)}`;

                return (
                  <article key={w.id} className="continue-card">
                    <div
                      className="continue-thumb"
                      onClick={() =>
                        navigate({
                          page: 'player',
                          id: w.id,
                          episodeId: nextEp?.id,
                          startSec: w.kind === 'movie' ? w.activeProgressSec : nextEp?.progressSec ?? 0,
                        })
                      }
                    >
                      <img src={nextEp?.stillUrl ?? w.backdropUrl} alt={w.title} loading="lazy" />
                      <div className="continue-thumb-grad" />

                      <div style={{ position: 'absolute', top: 10, left: 10, display: 'flex', gap: 6 }}>
                        {w.isRewatching && (
                          <span style={{ padding: '2px 7px', borderRadius: 6, background: 'var(--k-gold)', color: '#141008', fontSize: 11.5, fontWeight: 600 }}>
                            二刷
                          </span>
                        )}
                        <span className="k-badge-spec">{nextEp?.specLabel ?? w.media?.resolution}</span>
                      </div>

                      <button
                        type="button"
                        aria-label={`将《${w.title}》移出继续观看`}
                        title="移出继续观看（保留观影记录）"
                        onClick={(e) => {
                          e.stopPropagation();
                          removeFromContinue(w.id);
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
                          {pct > 0 ? `剩余 ${remainMin}m` : `下一集 · ${remainMin}m`} · 预计 {calcEndsAt(remainMin)}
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
                        {subtitle}
                      </div>
                      {nextEp && (
                        <p className="k-clamp-2" style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 3 }}>
                          {nextEp.synopsis}
                        </p>
                      )}
                    </div>
                  </article>
                );
              })}
            </div>
          )}
        </section>

        {/* Recently Added Poster Wall */}
        <section className="section-block">
          <div className="section-head">
            <h2 className="section-title">最近入库与影院建档</h2>
            <button
              type="button"
              className="k-btn-ghost"
              onClick={() => navigate({ page: 'library' })}
            >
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

        {/* Recent Watch Diary Strip */}
        <section className="section-block">
          <div className="section-head">
            <div style={{ display: 'flex', alignItems: 'baseline', gap: 10 }}>
              <h2 className="section-title">近期观影日记</h2>
              <span className="section-sub k-nums">2026 已看 42 部 · 138 小时</span>
            </div>
            <button
              type="button"
              className="k-btn-ghost"
              onClick={() => navigate({ page: 'diary' })}
            >
              时间线与年度回顾 <ArrowRight size={14} />
            </button>
          </div>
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
                  {log.note}
                </p>
              </article>
            ))}
          </div>
        </section>
      </div>
    </div>
  );
}
