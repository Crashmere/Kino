import { useMemo, useState } from 'react';
import { Download, Play, Search, Send, Sparkles, Star, X } from 'lucide-react';
import { kinoApi } from '../api/client';
import { DialogueStitchDialog } from '../components/DialogueStitchDialog';
import { SlideOverInspector } from '../components/SlideOverInspector';
import { useKino } from '../core/store';

function fmtTime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export function HighlightsView() {
  const { highlights, telemetry, navigate, updateHighlightNote, notify } = useKino();
  const [query, setQuery] = useState('');
  const [activeTag, setActiveTag] = useState('all');
  const [starOnly, setStarOnly] = useState(false);

  const [inspectId, setInspectId] = useState<string | null>(null);
  const [draftNote, setDraftNote] = useState('');
  const [stitchWorkId, setStitchWorkId] = useState<string | null>(null);

  const inspected = highlights.find((h) => h.id === inspectId) ?? null;
  const inspectedSameWorkCount = inspected
    ? highlights.filter((h) => h.workId === inspected.workId).length
    : 0;

  const allTags = useMemo(() => {
    const set = new Set<string>();
    highlights.forEach((h) => (h.tags ?? []).forEach((t) => set.add(t)));
    return ['all', ...set];
  }, [highlights]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return highlights.filter((h) => {
      if (starOnly && !h.starred) return false;
      if (activeTag !== 'all' && !(h.tags ?? []).includes(activeTag)) return false;
      if (
        q &&
        !(
          h.quoteZh.toLowerCase().includes(q) ||
          h.quoteEn.toLowerCase().includes(q) ||
          h.note.toLowerCase().includes(q) ||
          h.workTitle.toLowerCase().includes(q)
        )
      ) {
        return false;
      }
      return true;
    });
  }, [highlights, query, activeTag, starOnly]);

  const stitchFrames = useMemo(
    () =>
      stitchWorkId
        ? highlights
            .filter((h) => h.workId === stitchWorkId)
            .map((h) => ({ stillUrl: h.stillUrl, zh: h.quoteZh, en: h.quoteEn, highlightId: h.id }))
        : [],
    [highlights, stitchWorkId],
  );
  const stitchTitle = stitchWorkId ? highlights.find((h) => h.workId === stitchWorkId)?.workTitle ?? '' : '';

  const handleCurioOrDownload = async (hlId: string, fallbackUrl: string) => {
    if (!telemetry?.curioEnabled) {
      window.open(fallbackUrl, '_blank');
      return;
    }
    try {
      const res = await kinoApi.pushHighlightCurio(hlId);
      notify(res.message);
      if (!res.pushed && res.downloadUrl) {
        window.open(res.downloadUrl, '_blank');
      }
    } catch (e) {
      notify(e instanceof Error ? e.message : '操作失败');
    }
  };

  return (
    <div className="kino-container view-enter" style={{ display: 'flex', flexDirection: 'column', gap: 24 }}>
      <div className="page-header-row">
        <div>
          <h1 className="page-title-serif">高光与台词</h1>
          <p style={{ fontSize: 13, color: 'var(--k-text-3)', marginTop: 4 }}>
            跨影片原画剧照与双语台词联系表 · 点击任意剧照滑出检视器编辑批注或精准回跳原片
          </p>
        </div>

        <div className="hl-toolbar-actions" style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
          <div className="hl-search-box">
            <Search size={14} color="var(--k-text-3)" />
            <input
              type="text"
              aria-label="搜索台词、批注或片名"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜台词、批注或片名…"
              style={{ flex: 1, minWidth: 0, background: 'transparent', border: 0, fontSize: 13, color: 'var(--k-text)' }}
            />
          </div>
          <button
            type="button"
            className="k-btn-glass motion-press"
            style={starOnly ? { background: 'var(--k-gold-soft)', color: 'var(--k-gold)' } : undefined}
            onClick={() => setStarOnly((v) => !v)}
          >
            <Star size={14} fill={starOnly ? 'currentColor' : 'none'} /> 仅精选
          </button>
        </div>
      </div>

      <div className="preset-rail">
        {allTags.map((t) => (
          <button key={t} type="button" className={`preset-chip ${activeTag === t ? 'is-active' : ''}`} onClick={() => setActiveTag(t)}>
            {t === 'all' ? '全部' : `#${t}`}
          </button>
        ))}
      </div>

      {filtered.length === 0 ? (
        <div style={{ padding: 56, textAlign: 'center', color: 'var(--k-text-3)', fontSize: 13.5 }}>
          {highlights.length === 0 ? '暂无高光时刻，在播放器中按 N 键即可抓取原画 HDR→SDR 高光剧照' : '没有找到匹配的高光台词'}
        </div>
      ) : (
        <div className="highlights-grid">
          {filtered.map((h) => (
            <article
              key={h.id}
              className="hl-still-card"
              onClick={() => {
                setInspectId(h.id);
                setDraftNote(h.note);
              }}
            >
              <div className="hl-still-frame">
                <img src={h.stillUrl} alt={h.quoteZh} loading="lazy" />
                {h.starred && (
                  <span style={{ position: 'absolute', top: 10, right: 10, color: 'var(--k-gold)', filter: 'drop-shadow(0 1px 4px #000)' }}>
                    <Star size={14} fill="currentColor" />
                  </span>
                )}
                {!h.burnSubtitle && (h.quoteZh || h.quoteEn) && (
                  <div className="hl-quote-overlay">
                    <div style={{ fontSize: 13.5, fontWeight: 500, color: 'var(--k-quote-ink)', lineHeight: 1.45, textShadow: '0 2px 8px #000' }}>
                      “{h.quoteZh}”
                    </div>
                    {h.quoteEn && <div className="k-truncate" style={{ fontSize: 11.5, color: 'var(--k-quote-sub)', marginTop: 3 }}>{h.quoteEn}</div>}
                  </div>
                )}
              </div>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, padding: '0 2px', fontSize: 12.5 }}>
                <div className="k-truncate" style={{ fontWeight: 500 }}>
                  {h.workTitle}{' '}
                  <span style={{ color: 'var(--k-text-3)', fontWeight: 400 }}>{h.episodeLabel ?? h.workYear}</span>
                </div>
                <span className="k-mono" style={{ color: 'var(--k-text-3)', fontSize: 12, flexShrink: 0 }}>{fmtTime(h.timestampSec)}</span>
              </div>
            </article>
          ))}
        </div>
      )}

      <SlideOverInspector open={Boolean(inspected)} onClose={() => setInspectId(null)}>
        {inspected && (
          <div style={{ flex: 1, overflowY: 'auto', padding: 22, display: 'flex', flexDirection: 'column', gap: 18 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8 }}>
              <div style={{ fontSize: 13, color: 'var(--k-text-2)' }}>
                <button
                  type="button"
                  style={{ color: '#fff', fontWeight: 600 }}
                  onClick={() => {
                    const wid = inspected.workId;
                    setInspectId(null);
                    navigate({ page: 'detail', id: wid });
                  }}
                >
                  {inspected.workTitle}
                </button>{' '}
                · <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{fmtTime(inspected.timestampSec)}</span>
              </div>
              <button type="button" className="k-btn-icon" onClick={() => setInspectId(null)} aria-label="关闭检视器">
                <X size={16} />
              </button>
            </div>

            <div style={{ position: 'relative', aspectRatio: '16 / 9', borderRadius: 14, overflow: 'hidden', background: '#000' }}>
              <img src={inspected.stillUrl} alt={inspected.quoteZh} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
              {!inspected.burnSubtitle && inspected.quoteZh && (
                <div className="hl-quote-overlay">
                  <div style={{ fontSize: 15, color: 'var(--k-quote-ink)' }}>{inspected.quoteZh}</div>
                  {inspected.quoteEn && <div style={{ fontSize: 12, color: 'var(--k-quote-sub)', marginTop: 3 }}>{inspected.quoteEn}</div>}
                </div>
              )}
            </div>

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 12.5 }}>
              <span style={{ color: 'var(--k-text-3)' }}>截图渲染方式</span>
              <button
                type="button"
                className="preset-chip is-active"
                style={{ height: 28 }}
                onClick={() => void updateHighlightNote(inspected.id, draftNote, inspected.starred, !inspected.burnSubtitle)}
              >
                {inspected.burnSubtitle ? '已合成字幕（切回纯原画）' : '纯原画（点击合成字幕）'}
              </button>
            </div>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>个人批注（就地编辑）</span>
                <button
                  type="button"
                  style={{ fontSize: 12, color: inspected.starred ? 'var(--k-gold)' : 'var(--k-text-3)', display: 'inline-flex', alignItems: 'center', gap: 4 }}
                  onClick={() => void updateHighlightNote(inspected.id, draftNote, !inspected.starred)}
                >
                  <Star size={13} fill={inspected.starred ? 'currentColor' : 'none'} />
                  {inspected.starred ? '已精选置顶' : '设为精选'}
                </button>
              </div>
              <textarea
                rows={3}
                aria-label="个人批注"
                value={draftNote}
                onChange={(e) => setDraftNote(e.target.value)}
                onBlur={() => {
                  if (draftNote !== inspected.note) void updateHighlightNote(inspected.id, draftNote);
                }}
                style={{ width: '100%', padding: 12, borderRadius: 12, background: 'var(--k-surface-2)', border: '1px solid var(--k-hairline)', color: 'var(--k-text)', resize: 'vertical', fontSize: 13.5, lineHeight: 1.6 }}
              />
            </div>

            <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {(inspected.tags ?? []).map((t) => (
                <span key={t} style={{ padding: '4px 10px', borderRadius: 999, background: 'var(--k-surface-2)', fontSize: 12, color: 'var(--k-text-2)' }}>#{t}</span>
              ))}
            </div>

            <div style={{ marginTop: 'auto', paddingTop: 16, borderTop: '1px solid var(--k-hairline)', display: 'flex', flexDirection: 'column', gap: 10 }}>
              <button
                type="button"
                className="k-btn-ivory motion-press"
                style={{ width: '100%' }}
                onClick={() => {
                  const wid = inspected.workId;
                  const ep = inspected.episodeId;
                  const sec = inspected.timestampSec;
                  setInspectId(null);
                  navigate({ page: 'player', id: wid, episodeId: ep, startSec: sec });
                }}
              >
                <Play size={14} fill="currentColor" stroke="none" /> 跳回原片 {fmtTime(inspected.timestampSec)}
              </button>
              <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 8 }}>
                <button
                  type="button"
                  className="k-btn-glass motion-press"
                  onClick={() => void handleCurioOrDownload(inspected.id, inspected.stillUrl)}
                >
                  {telemetry?.curioEnabled ? <><Send size={13} /> 转存 Curio</> : <><Download size={13} /> 下载原画</>}
                </button>
                <button
                  type="button"
                  className="k-btn-glass motion-press"
                  disabled={inspectedSameWorkCount < 2}
                  title={inspectedSameWorkCount < 2 ? '至少需要 2 条高光才可拼图' : undefined}
                  onClick={() => {
                    if (inspectedSameWorkCount < 2) {
                      notify('至少需要 2 条高光才可拼图');
                      return;
                    }
                    const wid = inspected.workId;
                    setInspectId(null);
                    setStitchWorkId(wid);
                  }}
                >
                  <Sparkles size={13} /> {inspectedSameWorkCount < 2 ? '同片拼长图 (需≥2条)' : '同片拼长图'}
                </button>
              </div>
            </div>
          </div>
        )}
      </SlideOverInspector>

      <DialogueStitchDialog open={Boolean(stitchWorkId)} onClose={() => setStitchWorkId(null)} workTitle={stitchTitle} frames={stitchFrames} />
    </div>
  );
}
