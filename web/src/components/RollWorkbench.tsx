import { useEffect, useState } from 'react';
import { Dices, Play, X } from 'lucide-react';
import { BlurSwap } from '../core/motion';
import { useKino } from '../core/store';
import { WorkbenchDialog } from './WorkbenchDialog';

export function RollWorkbench() {
  const { rollPool, closeRoll, navigate } = useKino();
  const [idx, setIdx] = useState(0);

  useEffect(() => {
    if (rollPool && rollPool.length > 0) {
      setIdx(Math.floor(Math.random() * rollPool.length));
    }
  }, [rollPool]);

  const pick = rollPool && rollPool.length > 0 ? rollPool[idx % rollPool.length] : null;
  const coverSrc = pick ? pick.posterUrl || pick.backdropUrl : '';

  const endTimeText = (() => {
    if (!pick) return '';
    const d = new Date(Date.now() + Math.max(1, pick.runtimeMin || 110) * 60_000);
    return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
  })();

  const isOpen = Boolean(rollPool && rollPool.length > 0 && pick);

  return (
    <WorkbenchDialog open={isOpen} onClose={closeRoll}>
      {pick && (
        <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 18 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
            <div style={{ display: 'flex', alignItems: 'center', gap: 9 }}>
              <Dices size={17} color="var(--k-accent)" />
              <div>
                <h3 style={{ fontSize: 15, fontWeight: 600 }}>今晚看什么 · 随机挑片</h3>
                <p style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
                  当前上下文候选池 {rollPool?.length ?? 0} 部
                </p>
              </div>
            </div>
            <button type="button" className="k-btn-icon" onClick={closeRoll} aria-label="关闭">
              <X size={16} />
            </button>
          </div>

          <BlurSwap swapKey={pick.id}>
            <div
              style={{
                width: '100%',
                display: 'flex',
                gap: 16,
                padding: 14,
                borderRadius: 'var(--k-radius-md)',
                background: 'var(--k-bg)',
              }}
            >
              <div
                style={{
                  width: 96,
                  height: 142,
                  borderRadius: 10,
                  overflow: 'hidden',
                  flexShrink: 0,
                  background: `linear-gradient(155deg, ${pick.posterTone[0]}, ${pick.posterTone[1]})`,
                }}
              >
                {coverSrc && (
                  <img src={coverSrc} alt={pick.title} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
                )}
              </div>
              <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', justifyContent: 'space-between', gap: 8 }}>
                <div>
                  <span className={pick.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>
                    {pick.hasMedia ? pick.media?.resolution : '仅档案'}
                  </span>
                  <h4 className="k-serif" style={{ fontSize: 22, fontWeight: 600, marginTop: 8 }}>
                    {pick.title}
                  </h4>
                  <p style={{ fontSize: 12.5, color: 'var(--k-text-2)', marginTop: 4 }}>
                    {pick.year || '—'} · {pick.region || '未知地区'} · {pick.runtimeMin || 0} 分钟
                  </p>
                  <p className="k-clamp-2" style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 6 }}>
                    {pick.synopsis || '暂无简介'}
                  </p>
                </div>
                <div className="k-nums" style={{ fontSize: 12, color: 'var(--k-gold)' }}>
                  {pick.hasMedia ? `现在开始放映，预计 ${endTimeText} 结束` : '暂未绑定视频原件（仅档案条目）'}
                </div>
              </div>
            </div>
          </BlurSwap>

          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 10 }}>
            <button
              type="button"
              className="k-btn-glass motion-press"
              onClick={() => setIdx((n) => n + 1)}
            >
              <Dices size={14} /> 换一部
            </button>
            <button
              type="button"
              className="k-btn-ivory motion-press"
              onClick={() => {
                const id = pick.id;
                const playable = pick.hasMedia;
                const epId = playable && pick.kind === 'series' ? pick.activeEpisodeId || undefined : undefined;
                const start = playable && pick.activeProgressSec > 0 ? pick.activeProgressSec : undefined;
                closeRoll();
                navigate({ page: playable ? 'player' : 'detail', id, episodeId: epId, startSec: start });
              }}
            >
              <Play size={13} fill="currentColor" stroke="none" />
              {pick.hasMedia ? '立即放映' : '查看档案'}
            </button>
          </div>
        </div>
      )}
    </WorkbenchDialog>
  );
}
