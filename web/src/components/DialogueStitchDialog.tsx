import { useState } from 'react';
import { Download, Send, X } from 'lucide-react';
import { kinoApi } from '../api/client';
import { useKino } from '../core/store';
import { WorkbenchDialog } from './WorkbenchDialog';

export interface StitchFrameItem {
  stillUrl: string;
  zh: string;
  en: string;
  highlightId?: string;
  sec?: number;
}

interface DialogueStitchDialogProps {
  open: boolean;
  onClose: () => void;
  workTitle: string;
  mediaId?: string;
  frames: StitchFrameItem[];
}

export function DialogueStitchDialog({ open, onClose, workTitle, mediaId, frames }: DialogueStitchDialogProps) {
  const { notify, telemetry } = useKino();
  const [busy, setBusy] = useState(false);
  const canStitch = frames.length >= 2;

  const buildPayload = () => {
    const highlightIds = frames.map((f) => f.highlightId).filter((x): x is string => Boolean(x));
    if (highlightIds.length >= 2) {
      return { highlightIds, workTitle };
    }
    return {
      mediaId,
      workTitle,
      lines: frames.map((f) => ({ sec: f.sec ?? 0, zh: f.zh, en: f.en })),
    };
  };

  const handleDownload = async () => {
    if (busy || frames.length < 2) return;
    setBusy(true);
    try {
      const blob = await kinoApi.stitchDialogueDownload(buildPayload());
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${workTitle}_台词长图.png`;
      document.body.appendChild(a);
      a.click();
      a.remove();
      URL.revokeObjectURL(url);
      onClose();
      notify(`已生成并下载《${workTitle}》高清台词长图 (${frames.length} 帧 PNG)`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '生成台词长图失败');
    } finally {
      setBusy(false);
    }
  };

  const handleCurio = async () => {
    if (busy || frames.length < 2) return;
    setBusy(true);
    try {
      const res = await kinoApi.stitchDialogueCurio(buildPayload());
      if (res.pushed) {
        onClose();
        notify(res.message);
      } else {
        notify(res.message);
        await handleDownload();
      }
    } catch (e) {
      notify(e instanceof Error ? e.message : '转存 Curio 失败');
    } finally {
      setBusy(false);
    }
  };

  return (
    <WorkbenchDialog open={open} onClose={onClose} wide>
      <div style={{ padding: 22, display: 'flex', flexDirection: 'column', gap: 18 }}>
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
          <div>
            <h3 style={{ fontSize: 15, fontWeight: 600 }}>电影台词拼接长图 · {workTitle}</h3>
            <p style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
              服务端按原画抽帧合成：首张全幅 + 后续帧保留底部字幕条（自动 HDR → SDR 色调映射）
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
          {frames.map((frame, i) => {
            const previewSrc =
              !frame.highlightId && mediaId && frame.sec != null
                ? kinoApi.framePreviewUrl(mediaId, frame.sec)
                : frame.stillUrl;
            return i === 0 ? (
              <div key={i} style={{ position: 'relative', aspectRatio: '16 / 9', overflow: 'hidden' }}>
                {previewSrc && (
                  <img src={previewSrc} alt="" style={{ width: '100%', height: '100%', objectFit: 'cover' }} />
                )}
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
                {previewSrc && (
                  <img
                    src={previewSrc}
                    alt=""
                    style={{
                      width: '100%',
                      height: '100%',
                      objectFit: 'cover',
                      objectPosition: 'center 85%',
                      filter: 'brightness(0.58)',
                    }}
                  />
                )}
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
            );
          })}
        </div>

        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
          <span style={{ fontSize: 12, color: canStitch ? 'var(--k-text-3)' : 'var(--k-gold)' }}>
            {canStitch ? `已选 ${frames.length} 帧参与拼接` : '至少需要 2 条高光才可拼图'}
          </span>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            {telemetry?.curioEnabled && (
              <button type="button" className="k-btn-glass motion-press" disabled={busy || !canStitch} onClick={handleCurio}>
                <Send size={13} /> 转存至 Curio
              </button>
            )}
            <button type="button" className="k-btn-ivory motion-press" disabled={busy || !canStitch} onClick={handleDownload}>
              <Download size={14} /> {busy ? '正在原画合成 PNG…' : '下载高清长图'}
            </button>
          </div>
        </div>
      </div>
    </WorkbenchDialog>
  );
}
