import { useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  Download,
  FolderOpen,
  HardDrive,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Trash2,
  Upload,
} from 'lucide-react';
import { BlurSwap, CollapsibleRegion, RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';

export function OperationsView() {
  const {
    works,
    localMounts,
    exports,
    tokens,
    trash,
    navigate,
    importLocalMount,
    releaseWorkMedia,
    revokeAllTokens,
    restoreTrashItem,
    emptyTrash,
    notify,
  } = useKino();

  const [tab, setTab] = useState<'import' | 'tasks' | 'storage' | 'trash'>('import');
  const [importSource, setImportSource] = useState<'local' | 'remote'>('local');
  const [mountPathInput, setMountPathInput] = useState('/mnt/usb-t7-movies/');
  const [expandedMountId, setExpandedMountId] = useState<string | null>(localMounts[0]?.id ?? null);

  // Remote chunked upload live simulation
  const [remoteUploading, setRemoteUploading] = useState<{ name: string; pct: number } | null>(null);
  const [prepRetried, setPrepRetried] = useState(false);

  // On-demand SHA-256 audit
  const [auditOpen, setAuditOpen] = useState(false);
  const [auditPct, setAuditPct] = useState(0);

  // Inline 2-step armed Trash Empty confirmation (zero modal popup!)
  const [emptyArmed, setEmptyArmed] = useState(false);
  const armTimerRef = useRef<number | null>(null);

  const opsPillRef = useRef<HTMLDivElement>(null);
  const srcPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(opsPillRef, tab);
  useSlidingIndicator(srcPillRef, importSource);

  // 5-Directory Live Storage Telemetry (ZERO inbox directory!)
  const mediaGB = useMemo(
    () => works.reduce((s, w) => s + (w.hasMedia && w.media ? w.media.fileSizeGB : 0), 0) + 298,
    [works],
  );
  const catalogGB = 4.8;
  const cacheGB = 18.4;
  const trashGB = useMemo(() => trash.reduce((s, t) => s + t.sizeGB, 0), [trash]);
  const uploadsGB = remoteUploading ? 2.4 : 0;
  const totalUsedGB = mediaGB + catalogGB + cacheGB + trashGB + uploadsGB;

  const heavyWorks = useMemo(
    () =>
      [...works]
        .filter((w) => w.hasMedia && w.media)
        .sort((a, b) => (b.media?.fileSizeGB ?? 0) - (a.media?.fileSizeGB ?? 0))
        .slice(0, 6),
    [works],
  );

  const triggerRemoteChunkDemo = () => {
    if (remoteUploading) return;
    setRemoteUploading({ name: 'Past.Lives.2023.2160p.REMUX.mkv (64 MiB 分片)', pct: 16 });
    let p = 16;
    const id = window.setInterval(() => {
      p = Math.min(100, p + 28);
      setRemoteUploading({ name: 'Past.Lives.2023.2160p.REMUX.mkv (64 MiB 分片)', pct: p });
      if (p >= 100) {
        window.clearInterval(id);
        window.setTimeout(() => {
          setRemoteUploading(null);
          notify('浏览器分片上传完成并通过 SHA-256 完整校验，已进入异步预处理');
        }, 500);
      }
    }, 450);
  };

  const triggerShaAudit = () => {
    setAuditOpen(true);
    setAuditPct(12);
    let p = 12;
    const id = window.setInterval(() => {
      p = Math.min(100, p + 22);
      setAuditPct(p);
      if (p >= 100) {
        window.clearInterval(id);
        notify('nas 原件 SHA-256 完整性巡检全部通过（114/114）');
      }
    }, 320);
  };

  const onClickEmptyTrash = () => {
    if (trash.length === 0) return;
    if (!emptyArmed) {
      setEmptyArmed(true);
      if (armTimerRef.current) window.clearTimeout(armTimerRef.current);
      armTimerRef.current = window.setTimeout(() => setEmptyArmed(false), 4000);
      return;
    }
    if (armTimerRef.current) window.clearTimeout(armTimerRef.current);
    setEmptyArmed(false);
    emptyTrash();
  };

  return (
    <div className="kino-container view-enter" style={{ maxWidth: 1180, display: 'flex', flexDirection: 'column', gap: 26 }}>
      <div className="page-header-row">
        <div>
          <h1 className="page-title-serif">导入与存储中心</h1>
          <p style={{ fontSize: 13, color: 'var(--k-text-3)', marginTop: 4 }}>
            nas 本地 / 外接移动硬盘直导与远端大文件分片续传 · 5 目录空间分层 · RTX 3070 队列与回收站
          </p>
        </div>
        <span style={{ padding: '6px 13px', borderRadius: 999, background: 'var(--k-success-soft)', color: 'var(--k-success)', fontSize: 12.5, fontWeight: 500 }}>
          RTX 3070 · 实时槽 0/2 空闲 · 后台 1/1
        </span>
      </div>

      {/* 5-Directory Storage Telemetry Ribbon (No Inbox!) */}
      <section style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', flexWrap: 'wrap', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'baseline', flexWrap: 'wrap', gap: '4px 10px', fontSize: 14, fontWeight: 600 }}>
            <span>nas 根分区 5 目录占用</span>
            <span className="k-nums" style={{ fontWeight: 400, color: 'var(--k-text-2)', fontSize: 13, display: 'inline-flex', flexWrap: 'wrap', gap: '2px 8px' }}>
              <span style={{ whiteSpace: 'nowrap' }}>
                Kino 合计 <RollingNumber value={totalUsedGB.toFixed(1)} /> GB
              </span>
              <span style={{ opacity: 0.45 }}>·</span>
              <span style={{ whiteSpace: 'nowrap' }}>剩余 1.21 TB</span>
            </span>
          </div>
          <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
            仅 catalog/ 纳入 T7 整机冷备 · media/ 独立 rsync 增量
          </span>
        </div>

        <div style={{ height: 11, borderRadius: 999, overflow: 'hidden', display: 'flex', gap: 2, background: 'rgba(255,255,255,0.08)' }}>
          <div style={{ width: `${Math.min(72, mediaGB / 8)}%`, background: 'var(--k-bar-media)', transition: 'width 300ms var(--k-ease)' }} title="data/media/ 视频原件" />
          <div style={{ width: '2.5%', background: 'var(--k-bar-catalog)' }} title="data/catalog/ 不可再生核心档案" />
          <div style={{ width: '6%', background: 'var(--k-bar-cache)' }} title="data/cache/ 导出与雪碧图缓存" />
          {trashGB > 0 && <div style={{ width: `${Math.min(16, trashGB / 2.5)}%`, background: 'var(--k-bar-trash)', transition: 'width 300ms var(--k-ease)' }} title="data/trash/ 回收站" />}
          {uploadsGB > 0 && <div style={{ width: '3%', background: 'var(--k-bar-uploads)' }} title="data/uploads/ 进行中远端分片" />}
        </div>

        <div className="k-nums" style={{ display: 'flex', flexWrap: 'wrap', gap: '8px 20px', fontSize: 12, color: 'var(--k-text-2)' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-media)', display: 'inline-block' }} />
            media/ 原件 <strong style={{ color: '#fff' }}>{mediaGB.toFixed(0)} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-catalog)', display: 'inline-block' }} />
            catalog/ 核心档案 <strong style={{ color: '#fff' }}>{catalogGB} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-cache)', display: 'inline-block' }} />
            cache/ 缓存与导出 <strong style={{ color: '#fff' }}>{cacheGB} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-trash)', display: 'inline-block' }} />
            trash/ 回收站 <strong style={{ color: '#fff' }}>{trashGB.toFixed(1)} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-uploads)', display: 'inline-block' }} />
            uploads/ 分片暂存 <strong style={{ color: '#fff' }}>{uploadsGB.toFixed(1)} GB</strong>
          </span>
        </div>
      </section>

      {/* 4-Tab Operations Switcher */}
      <div ref={opsPillRef} className="segmented-pill motion-tabs ops-tabs-rail">
        {(
          [
            ['import', '直接导入'],
            ['tasks', '任务与令牌'],
            ['storage', '空间与巡检'],
            ['trash', `回收站 (${trash.length})`],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            className={`segmented-btn ${tab === id ? 'is-active' : ''}`}
            onClick={() => setTab(id)}
          >
            {label}
          </button>
        ))}
      </div>

      {/* ================= TAB 1: UNIFIED DIRECT IMPORT (LOCAL DRIVE + REMOTE CHUNKED) ================= */}
      {tab === 'import' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
          <div style={{ padding: 22, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 18 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
              <div>
                <h2 style={{ fontSize: 15.5, fontWeight: 600 }}>统一导入工作台</h2>
                <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                  本地移动硬盘与远端上传共用同一套匹配、字幕 UTF-8 归一化与集号配对逻辑；本地路径直读不受浏览器分片与超时限制
                </p>
              </div>
              <div ref={srcPillRef} className="segmented-pill is-subtle motion-tabs">
                <button
                  type="button"
                  className={`segmented-btn ${importSource === 'local' ? 'is-active' : ''}`}
                  onClick={() => setImportSource('local')}
                >
                  nas 本地 / 外接硬盘
                </button>
                <button
                  type="button"
                  className={`segmented-btn ${importSource === 'remote' ? 'is-active' : ''}`}
                  onClick={() => setImportSource('remote')}
                >
                  浏览器分片上传
                </button>
              </div>
            </div>

            {importSource === 'local' ? (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap' }}>
                  <div style={{ flex: '1 1 280px', display: 'flex', alignItems: 'center', gap: 8, padding: '0 14px', height: 42, borderRadius: 12, background: 'var(--k-input-bg)', border: '1px solid var(--k-hairline-strong)' }}>
                    <HardDrive size={15} color="var(--k-gold)" />
                    <input
                      type="text"
                      aria-label="nas 本地或外接硬盘挂载路径"
                      className="k-mono"
                      value={mountPathInput}
                      onChange={(e) => setMountPathInput(e.target.value)}
                      style={{ flex: 1, background: 'transparent', border: 0, fontSize: 13, color: '#fff' }}
                      placeholder="输入 nas 已挂载路径，如 /mnt/usb-t7-movies/"
                    />
                  </div>
                  <button
                    type="button"
                    className="k-btn-glass motion-press"
                    onClick={() => notify(`已扫描 ${mountPathInput}，检测到 ${localMounts.length} 项待导入媒体`)}
                  >
                    <FolderOpen size={14} /> 刷新目录
                  </button>
                </div>

                {localMounts.length === 0 ? (
                  <div style={{ padding: 28, textAlign: 'center', fontSize: 13, color: 'var(--k-text-3)', borderRadius: 12, background: 'var(--k-surface-2)' }}>
                    当前挂载目录下所有识别到的影片与剧集已完成导入
                  </div>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    {localMounts.map((item) => {
                      const open = expandedMountId === item.id;
                      return (
                        <div key={item.id} style={{ borderRadius: 14, background: 'var(--k-surface-2)', overflow: 'hidden' }}>
                          <div
                            role="button"
                            className="k-interactive-row"
                            onClick={() => setExpandedMountId(open ? null : item.id)}
                            style={{ padding: '14px 16px', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, cursor: 'pointer', borderRadius: 0 }}
                          >
                            <div style={{ minWidth: 0 }}>
                              <div className="k-truncate" style={{ fontSize: 14, fontWeight: 600 }}>{item.label}</div>
                              <div style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 3 }}>
                                <span className="k-mono">{item.sizeGB.toFixed(1)} GB</span> ·{' '}
                                <span style={{ color: 'var(--k-gold)' }}>{item.matchHint}</span>
                              </div>
                            </div>
                            <span style={{ fontSize: 12, color: 'var(--k-text-2)', flexShrink: 0 }}>
                              {open ? '收起' : '展开确认'}
                            </span>
                          </div>

                          <CollapsibleRegion open={open}>
                            <div style={{ padding: '12px 16px 16px', borderTop: '1px solid var(--k-hairline)', display: 'flex', flexDirection: 'column', gap: 12, fontSize: 12.5 }}>
                              <div className="k-mono" style={{ color: 'var(--k-text-3)', fontSize: 11.5 }}>{item.path}</div>
                              <div style={{ color: 'var(--k-text-2)' }}>
                                同目录检测：{item.subtitlesDetected.join(' · ')}
                                {item.fontsDetected && ' · 检测到配套 ASS 字体目录'}
                              </div>
                              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
                                <span style={{ fontSize: 12, color: 'var(--k-success)' }}>
                                  跨盘导入策略：服务端后台流式拷入 data/media/ 并校验 SHA-256（外接硬盘保持只读）
                                </span>
                                <button
                                  type="button"
                                  className="k-btn-ivory motion-press"
                                  style={{ height: 34, fontSize: 12.5 }}
                                  onClick={() => importLocalMount(item.id)}
                                >
                                  确认直接导入
                                </button>
                              </div>
                            </div>
                          </CollapsibleRegion>
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            ) : (
              /* Remote Browser Chunked Upload */
              <div
                style={{
                  padding: '32px 24px',
                  borderRadius: 16,
                  border: '1px dashed var(--k-hairline-strong)',
                  background: 'var(--k-bg)',
                  display: 'flex',
                  flexDirection: 'column',
                  alignItems: 'center',
                  textAlign: 'center',
                  gap: 12,
                }}
              >
                <Upload size={26} color="var(--k-text-2)" />
                <div style={{ fontSize: 14.5, fontWeight: 600 }}>拖拽超大电影原件、整季剧集或外挂字幕至此</div>
                <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', maxWidth: 480 }}>
                  自动启用 64–128 MiB 断点分片续传（Nginx 禁缓冲 + 放宽超时），网络中断可从权威偏移无缝续传，落盘前校验完整 SHA-256。
                </p>
                {remoteUploading ? (
                  <div style={{ width: '100%', maxWidth: 440, display: 'flex', flexDirection: 'column', gap: 8, marginTop: 6 }}>
                    <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                      <span className="k-truncate">{remoteUploading.name}</span>
                      <span className="k-mono" style={{ color: 'var(--k-gold)' }}>{remoteUploading.pct}%</span>
                    </div>
                    <div style={{ height: 6, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                      <div style={{ width: `${remoteUploading.pct}%`, height: '100%', background: 'var(--k-accent)', transition: 'width 260ms ease' }} />
                    </div>
                  </div>
                ) : (
                  <button type="button" className="k-btn-ivory motion-press" onClick={triggerRemoteChunkDemo}>
                    模拟选择 24 GB 原件分片上传
                  </button>
                )}
              </div>
            )}
          </div>

          {/* Global External Fonts Repository */}
          <div style={{ padding: '16px 20px', borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
            <div>
              <div style={{ fontSize: 14, fontWeight: 600 }}>全局外挂字体库 · data/catalog/fonts/</div>
              <div style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                已归档 18 套中文字体（思源黑体 / 方正准圆 / 华康少女 / 霞鹜文楷等）供浏览器端 libass ASS 渲染共享与回退
              </div>
            </div>
            <button
              type="button"
              className="k-btn-glass motion-press"
              onClick={() => notify('已上传配套 TTF/OTF 字体包至 data/catalog/fonts/')}
            >
              补充字体包
            </button>
          </div>
        </div>
      )}

      {/* ================= TAB 2: RTX 3070 TASKS, RETRY & EXTERNAL TOKENS ================= */}
      {tab === 'tasks' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <h2 style={{ fontSize: 15, fontWeight: 600 }}>RTX 3070 后台离线导出队列</h2>
              <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>并发上限 1 · 实时在线播放活跃时自动让路</span>
            </div>
            {exports.map((ex) => (
              <div key={ex.id} style={{ padding: 14, borderRadius: 12, background: 'var(--k-surface-2)', display: 'flex', flexDirection: 'column', gap: 10 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
                  <div>
                    <div style={{ fontSize: 13.5, fontWeight: 600 }}>
                      {ex.workTitle}{' '}
                      <span style={{ fontWeight: 400, color: 'var(--k-text-2)', marginLeft: 6, fontSize: 12.5 }}>{ex.profile}</span>
                    </div>
                    <div style={{ fontSize: 12, color: ex.publicReusable ? 'var(--k-success)' : 'var(--k-text-3)', marginTop: 3 }}>
                      {ex.publicReusable ? '✓ 可供 vps/ali 公网在线播放 L1 零转码复用' : '含硬烧字幕，仅用于离线下载'} · 剩 {ex.daysLeft} 天自动清理
                    </div>
                  </div>
                  {ex.status === 'ready' ? (
                    <button
                      type="button"
                      className="k-btn-ivory motion-press"
                      style={{ height: 34, fontSize: 12.5 }}
                      onClick={() => notify(`开始下载轻量 MP4（${ex.sizeGB} GB，含 faststart）`)}
                    >
                      <Download size={13} /> 下载 ({ex.sizeGB} GB)
                    </button>
                  ) : (
                    <span className="k-mono" style={{ fontSize: 12, color: 'var(--k-gold)' }}>
                      NVENC {ex.progressPct}% · {ex.etaText}
                    </span>
                  )}
                </div>
                {ex.status === 'encoding' && (
                  <div style={{ height: 5, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                    <div style={{ width: `${ex.progressPct}%`, height: '100%', background: 'var(--k-gold)' }} />
                  </div>
                )}
              </div>
            ))}
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: 18 }}>
            <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 12 }}>
              <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>异步预处理异常</h3>
              {prepRetried ? (
                <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-success-soft)', color: 'var(--k-success)', fontSize: 13, display: 'flex', alignItems: 'center', gap: 8 }}>
                  <CheckCircle2 size={15} /> 所有预处理任务均已健康完成
                </div>
              ) : (
                <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-danger-soft)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
                  <div style={{ fontSize: 12.5 }}>
                    <div style={{ fontWeight: 600 }}>黑道家族 S2E06 · 雪碧图抽帧中断</div>
                    <div style={{ color: 'var(--k-danger-text)', marginTop: 2 }}>nas 维护重启导致中断，不影响在线播放</div>
                  </div>
                  <button
                    type="button"
                    className="k-btn-glass motion-press"
                    style={{ height: 34, flexShrink: 0 }}
                    onClick={() => {
                      setPrepRetried(true);
                      notify('已重跑《黑道家族 S2E06》雪碧图抽帧并成功生成');
                    }}
                  >
                    <RefreshCw size={13} /> 重试
                  </button>
                </div>
              )}
            </div>

            <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>外部播放器有效令牌 ({tokens.length})</h3>
                {tokens.length > 0 && (
                  <button type="button" style={{ fontSize: 12.5, color: 'var(--k-danger-text)' }} onClick={revokeAllTokens}>
                    全部吊销
                  </button>
                )}
              </div>
              {tokens.length === 0 ? (
                <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-surface-2)', fontSize: 12.5, color: 'var(--k-text-3)' }}>
                  当前无活跃外部签名直链令牌
                </div>
              ) : (
                tokens.map((t) => (
                  <div key={t.id} style={{ padding: 12, borderRadius: 12, background: 'var(--k-surface-2)', display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 12.5 }}>
                    <div>
                      <div style={{ fontWeight: 500 }}>{t.workTitle}</div>
                      <div style={{ fontSize: 11.5, color: 'var(--k-text-3)', marginTop: 2 }}>
                        {t.gateway} · {t.playerHint} · {t.expiresIn}
                      </div>
                    </div>
                    <span className="k-mono" style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>{t.shortCode}</span>
                  </div>
                ))
              )}
            </div>
          </div>
        </div>
      )}

      {/* ================= TAB 3: VOLUME TOP OFFENDERS & SHA-256 AUDIT ================= */}
      {tab === 'storage' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12 }}>
              <div>
                <h2 style={{ fontSize: 15, fontWeight: 600 }}>按需原件 SHA-256 完整性巡检</h2>
                <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                  针对 nas 无 RAID 环境核对 MediaFile 存在性与完整哈希（上次巡检：2026-12-18 全部健康）
                </p>
              </div>
              <button type="button" className="k-btn-ivory motion-press" onClick={triggerShaAudit}>
                <ShieldCheck size={14} /> 立即巡检
              </button>
            </div>
            <CollapsibleRegion open={auditOpen}>
              <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-surface-2)', display: 'flex', flexDirection: 'column', gap: 8, fontSize: 12.5 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span>{auditPct >= 100 ? '✓ 巡检完成：全部视频原件 SHA-256 与 SQLite 记录完全一致' : '正在分批校验 /opt/kino/data/media/…'}</span>
                  <span className="k-mono" style={{ color: 'var(--k-success)' }}>{auditPct}%</span>
                </div>
                <div style={{ height: 5, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                  <div style={{ width: `${auditPct}%`, height: '100%', background: 'var(--k-success)', transition: 'width 240ms ease' }} />
                </div>
              </div>
            </CollapsibleRegion>
          </div>

          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 4 }}>
            <h3 style={{ fontSize: 15, fontWeight: 600, marginBottom: 8 }}>单作空间占用排行（看完可一键释放转仅档案）</h3>
            {heavyWorks.map((w) => (
              <div
                key={w.id}
                className="k-interactive-row"
                style={{
                  padding: '13px 10px',
                  margin: '0 -10px',
                  borderBottom: '1px solid var(--k-hairline)',
                  display: 'flex',
                  alignItems: 'center',
                  justifyContent: 'space-between',
                  gap: 12,
                }}
              >
                <button
                  type="button"
                  style={{ minWidth: 0, textAlign: 'left', flex: 1 }}
                  onClick={() => navigate({ page: 'detail', id: w.id })}
                >
                  <div className="k-truncate" style={{ fontSize: 14, fontWeight: 600 }}>{w.title}</div>
                  <div style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                    {w.media?.resolution} · {w.status === 'watched' ? `已看 ${w.watchCount} 次` : w.status === 'watching' ? '在看' : '想看'}
                  </div>
                </button>
                <div style={{ display: 'flex', alignItems: 'center', gap: 14, flexShrink: 0 }}>
                  <span className="k-mono" style={{ fontSize: 13.5, fontWeight: 600 }}>
                    {w.media?.fileSizeGB.toFixed(1)} GB
                  </span>
                  <button
                    type="button"
                    className="k-btn-danger-soft motion-press"
                    style={{ height: 32, fontSize: 12 }}
                    onClick={() => releaseWorkMedia([w.id])}
                  >
                    释放片源
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {/* ================= TAB 4: TRASH (1-CLICK RESTORE + ARMED INLINE EMPTY) ================= */}
      {tab === 'trash' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 12.5, color: 'var(--k-text-2)' }}>
              已删除或释放的视频原件在 data/trash/ 保留 14 天，宽限期内可随时一键还原
            </span>
            <button
              type="button"
              className={`${emptyArmed ? 'k-btn-danger-solid' : 'k-btn-danger-soft'} motion-press`}
              disabled={trash.length === 0}
              onClick={onClickEmptyTrash}
            >
              <Trash2 size={14} />
              <BlurSwap swapKey={emptyArmed ? 'armed' : 'idle'}>
                {emptyArmed ? `再次点击确认物理删除 (${trashGB.toFixed(1)} GB)` : '清空回收站'}
              </BlurSwap>
            </button>
          </div>

          {trash.length === 0 ? (
            <div style={{ padding: 48, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', textAlign: 'center', fontSize: 13, color: 'var(--k-text-3)' }}>
              回收站已清空
            </div>
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {trash.map((t) => (
                <div
                  key={t.id}
                  style={{
                    padding: '15px 18px',
                    borderRadius: 'var(--k-radius-md)',
                    background: 'var(--k-surface)',
                    display: 'flex',
                    alignItems: 'center',
                    justifyContent: 'space-between',
                    gap: 14,
                    flexWrap: 'wrap',
                  }}
                >
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontSize: 14, fontWeight: 600 }}>{t.title}</div>
                    <div style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 3 }}>
                      {t.originNote} · <span className="k-mono">{t.sizeGB.toFixed(1)} GB</span> · 剩 {t.daysLeft} 天
                    </div>
                  </div>
                  <button
                    type="button"
                    className="k-btn-glass motion-press"
                    style={{ height: 34, fontSize: 12.5 }}
                    onClick={() => restoreTrashItem(t.id)}
                  >
                    <RotateCcw size={13} /> 一键还原
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
