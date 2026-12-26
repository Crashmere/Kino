import { Download, Send, X } from 'lucide-react';
import { useKino } from '../core/store';
import { WorkbenchDialog } from './WorkbenchDialog';

export interface StitchFrameItem {
  stillUrl: string;
  zh: string;
  en: string;
}

interface DialogueStitchDialogProps {
  open: boolean;
  onClose: () => void;
  workTitle: string;
  frames: StitchFrameItem[];
}

export function DialogueStitchDialog({ open, onClose, workTitle, frames }: DialogueStitchDialogProps) {
  const { notify } = useKino();

  return (
    <WorkbenchDialog open={open} onClose={onClose} wide>
      <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 18 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <div>
            <h3 style={{ fontSize: 15, fontWeight: 600 }}>电影台词拼接长图 · {workTitle}</h3>
            <p style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
              首张原画全幅 + 后续帧保留底部字幕条（自动 HDR → SDR 色调映射）
            </p>
          </div>
          <button type="button" className="k-btn-icon" onClick={onClose} aria-label="关闭">
            <X size={16} />
          </button>
        </div>

        <div
          style={{
            borderRadius: 'var(--k-radius-md)',
            overflow: 'hidden',
            background: '#050608',
            border: '1px solid var(--k-hairline-strong)',
          }}
        >
          {frames.map((frame, i) =>
            i === 0 ? (
              <div key={i} style={{ position: 'relative', aspectRatio: '16 / 9', overflow: 'hidden' }}>
                <img src={frame.stillUrl} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
                <div className="hl-quote-overlay">
                  <div style={{ fontSize: 15, fontWeight: 500, color: '#fff9ec', textShadow: '0 2px 8px #000' }}>
                    {frame.zh}
                  </div>
                  <div style={{ fontSize: 12, color: 'rgba(232,220,196,0.88)', marginTop: 2 }}>{frame.en}</div>
                </div>
              </div>
            ) : (
              <div
                key={i}
                style={{
                  position: 'relative',
                  height: 68,
                  overflow: 'hidden',
                  borderTop: '1px solid rgba(255,255,255,0.08)',
                }}
              >
                <img
                  src={frame.stillUrl}
                  alt=""
                  style={{
                    width: '100%',
                    height: '100%',
                    objectFit: 'cover',
                    objectPosition: 'center 85%',
                    filter: 'brightness(0.45)',
                  }}
                />
                <div
                  style={{
                    position: 'absolute',
                    inset: 0,
                    display: 'flex',
                    flexDirection: 'column',
                    alignItems: 'center',
                    justifyContent: 'center',
                    padding: '0 18px',
                    textAlign: 'center',
                  }}
                >
                  <div style={{ fontSize: 14, fontWeight: 500, color: '#fff9ec', textShadow: '0 2px 8px #000' }}>
                    {frame.zh}
                  </div>
                  <div style={{ fontSize: 11.5, color: 'rgba(232,220,196,0.86)', marginTop: 2 }}>{frame.en}</div>
                </div>
              </div>
            ),
          )}
        </div>

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'flex-end', gap: 10, flexWrap: 'wrap' }}>
          <button
            type="button"
            className="k-btn-glass motion-press"
            onClick={() => {
              onClose();
              notify('已通过 nas 回环 (127.0.0.1:18088) 转存台词长图至 Curio');
            }}
          >
            <Send size={13} /> 转存至 Curio
          </button>
          <button
            type="button"
            className="k-btn-ivory motion-press"
            onClick={() => {
              onClose();
              notify(`已生成并下载《${workTitle}》高清台词长图 (${frames.length} 帧 PNG)`);
            }}
          >
            <Download size={14} /> 下载高清长图
          </button>
        </div>
      </div>
    </WorkbenchDialog>
  );
}
