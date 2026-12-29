import { useEffect, useMemo, useRef, useState } from 'react';
import {
  CheckCircle2,
  Download,
  FolderOpen,
  HardDrive,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Sparkles,
  Trash2,
  Upload,
} from 'lucide-react';
import { kinoApi } from '../api/client';
import { BlurSwap, CollapsibleRegion, RollingNumber, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import { uploadFileResumable } from '../core/uploader';
import type { BackgroundJob, LocalMountItem, Work } from '../types';

function bytesToGB(b?: number): number {
  return (b ?? 0) / (1024 ** 3);
}

export function OperationsView() {
  const {
    route,
    loading,
    works,
    exports,
    tokens,
    trash,
    fonts,
    jobs,
    telemetry,
    navigate,
    refreshAll,
    refreshOps,
    releaseWorkMedia,
    deleteExportTask,
    revokeAllTokens,
    restoreTrashItem,
    emptyTrash,
    notify,
  } = useKino();

  const [tab, setTab] = useState<'import' | 'tasks' | 'storage' | 'trash'>(() =>
    route.opsTab && route.opsTab !== 'upload' ? route.opsTab : 'import',
  );
  const [importSource, setImportSource] = useState<'local' | 'remote'>(() =>
    route.opsTab === 'upload' ? 'remote' : 'local',
  );
  const [mountPathInput, setMountPathInput] = useState('/mnt');
  const [localItems, setLocalItems] = useState<LocalMountItem[]>([]);
  const [localReplaceMap, setLocalReplaceMap] = useState<Record<string, boolean>>({});
  const [scanning, setScanning] = useState(false);
  const [expandedMountId, setExpandedMountId] = useState<string | null>(null);

  // Remote browser 64 MiB chunked upload state
  const [remoteUpload, setRemoteUpload] = useState<{ name: string; pct: number; speed: number; stage: string } | null>(null);
  const [targetWorkId, setTargetWorkId] = useState(() => route.opsTargetWorkId ?? '');
  const [targetEpisodeId, setTargetEpisodeId] = useState('');
  const [targetSeriesDetail, setTargetSeriesDetail] = useState<Work | null>(null);
  const [loadingTargetDetail, setLoadingTargetDetail] = useState(false);
  const [replaceMode, setReplaceMode] = useState(() => Boolean(route.opsReplace));
  const uploadAbortRef = useRef<AbortController | null>(null);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const fontInputRef = useRef<HTMLInputElement>(null);

  // Live SHA-256 audit
  const [auditJob, setAuditJob] = useState<BackgroundJob | null>(null);
  const [auditOpen, setAuditOpen] = useState(false);
  const [normalizingReq, setNormalizingReq] = useState(false);

  // Inline 2-step armed Trash Empty confirmation
  const [emptyArmed, setEmptyArmed] = useState(false);
  const armTimerRef = useRef<number | null>(null);

  const opsPillRef = useRef<HTMLDivElement>(null);
  const srcPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(opsPillRef, tab);
  useSlidingIndicator(srcPillRef, importSource);

  // Sync route pre-selection (e.g. "显式替换视频原件" from WorkDetailView)
  useEffect(() => {
    if (route.page !== 'ops') return;
    if (route.opsTab === 'upload') {
      setTab('import');
      setImportSource('remote');
    } else if (route.opsTab) {
      setTab(route.opsTab);
    }
    if (route.opsTargetWorkId !== undefined) {
      setTargetWorkId(route.opsTargetWorkId);
    }
    if (route.opsReplace !== undefined) {
      setReplaceMode(route.opsReplace);
    }
  }, [route.page, route.opsTab, route.opsTargetWorkId, route.opsReplace]);

  // Cleanup in-flight upload & timers on unmount
  useEffect(() => {
    return () => {
      uploadAbortRef.current?.abort();
      if (armTimerRef.current) window.clearTimeout(armTimerRef.current);
    };
  }, []);

  // Load full series detail when a series work is selected for remote upload
  const selectedTargetWork = useMemo(
    () => works.find((w) => w.id === targetWorkId) ?? null,
    [works, targetWorkId],
  );
  const targetSeriesEpisodes = useMemo(
    () =>
      (targetSeriesDetail?.seasons ?? [])
        .slice()
        .sort((a, b) => a.seasonNumber - b.seasonNumber)
        .flatMap((s) => s.episodes ?? []),
    [targetSeriesDetail],
  );

  useEffect(() => {
    setTargetEpisodeId('');
    setTargetSeriesDetail(null);
    if (!targetWorkId || selectedTargetWork?.kind !== 'series') {
      setLoadingTargetDetail(false);
      return;
    }
    const ctrl = new AbortController();
    setLoadingTargetDetail(true);
    kinoApi
      .getWorkDetail(targetWorkId, ctrl.signal)
      .then((res) => {
        setTargetSeriesDetail(res.work);
      })
      .catch(() => {})
      .finally(() => {
        if (!ctrl.signal.aborted) setLoadingTargetDetail(false);
      });
    return () => ctrl.abort();
  }, [targetWorkId, selectedTargetWork?.kind]);

  useEffect(() => {
    void refreshOps();
    kinoApi.latestShaAudit().then((r) => setAuditJob(r.job)).catch(() => {});
  }, [refreshOps]);

  // Refresh full catalog when local_import or preprocess jobs transition to succeeded
  const jobTrackerInitRef = useRef(false);
  const prevJobStatusRef = useRef<Map<string, string>>(new Map());
  useEffect(() => {
    if (loading) return;
    if (!jobTrackerInitRef.current) {
      jobTrackerInitRef.current = true;
      const init = new Map<string, string>();
      for (const j of jobs) init.set(j.id, j.status);
      prevJobStatusRef.current = init;
      return;
    }
    const prev = prevJobStatusRef.current;
    let transitionedToSucceeded = false;
    for (const j of jobs) {
      if (
        (j.kind === 'local_import' || j.kind === 'preprocess') &&
        j.status === 'succeeded' &&
        prev.get(j.id) !== 'succeeded'
      ) {
        transitionedToSucceeded = true;
      }
    }
    const next = new Map<string, string>();
    for (const j of jobs) next.set(j.id, j.status);
    prevJobStatusRef.current = next;
    if (transitionedToSucceeded) {
      void refreshAll();
    }
  }, [loading, jobs, refreshAll]);

  // Poll ops while any background job (including SHA audit) is queued/running
  const hasActiveJobs = useMemo(
    () =>
      jobs.some((j) => j.status === 'queued' || j.status === 'running') ||
      exports.some((e) => e.status === 'encoding') ||
      auditJob?.status === 'queued' ||
      auditJob?.status === 'running',
    [jobs, exports, auditJob?.status],
  );
  useEffect(() => {
    if (!hasActiveJobs) return;
    const id = window.setInterval(() => {
      void refreshOps();
      kinoApi
        .latestShaAudit()
        .then((r) => {
          setAuditJob(r.job);
          if (r.job && r.job.status !== 'queued' && r.job.status !== 'running') {
            void refreshOps();
          }
        })
        .catch(() => {});
    }, 2000);
    return () => window.clearInterval(id);
  }, [hasActiveJobs, refreshOps]);

  const dirs = telemetry?.dirs;
  const mediaGB = bytesToGB(dirs?.mediaBytes);
  const catalogGB = bytesToGB(dirs?.catalogBytes);
  const cacheGB = bytesToGB(dirs?.cacheBytes);
  const trashGB = bytesToGB(dirs?.trashBytes);
  const uploadsGB = bytesToGB(dirs?.uploadsBytes);
  const totalUsedGB = mediaGB + catalogGB + cacheGB + trashGB + uploadsGB;
  const freeTB = (dirs?.diskFreeBytes ?? 0) / (1024 ** 4);
  const freeLabel = freeTB >= 1 ? `${freeTB.toFixed(2)} TB` : `${bytesToGB(dirs?.diskFreeBytes).toFixed(0)} GB`;

  const heavyWorks = useMemo(
    () =>
      [...works]
        .filter((w) => w.hasMedia)
        .sort((a, b) => (b.totalSizeGB || b.media?.fileSizeGB || 0) - (a.totalSizeGB || a.media?.fileSizeGB || 0))
        .slice(0, 10),
    [works],
  );

  const failedPrepJobs = useMemo(
    () => jobs.filter((j) => j.kind === 'preprocess' && j.status === 'failed'),
    [jobs],
  );

  const activePrepJobs = useMemo(
    () => jobs.filter((j) => j.kind === 'preprocess' && (j.status === 'running' || j.status === 'queued')),
    [jobs],
  );
  const runningPrepJob = useMemo(
    () => activePrepJobs.find((j) => j.status === 'running') ?? null,
    [activePrepJobs],
  );
  const queuedPrepCount = useMemo(
    () => activePrepJobs.filter((j) => j.status === 'queued').length,
    [activePrepJobs],
  );

  const activeImportJobs = useMemo(
    () => jobs.filter((j) => j.kind === 'local_import').slice(0, 5),
    [jobs],
  );

  const handleScanLocal = async () => {
    setScanning(true);
    try {
      const res = await kinoApi.scanLocal(mountPathInput.trim() || '/mnt');
      setLocalItems(res.items ?? []);
      setExpandedMountId(res.items?.[0]?.id ?? null);
      notify(`扫描完成：检测到 ${res.items?.length ?? 0} 项可导入媒体`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '扫描路径失败');
    } finally {
      setScanning(false);
    }
  };

  const handleCommitLocal = async (item: LocalMountItem) => {
    try {
      await kinoApi.commitLocalImport({
        path: item.path,
        targetWorkId: item.targetWorkId || undefined,
        title: item.detectedTitle,
        year: item.detectedYear,
        transferMode: 'copy', // Default read-only streaming copy to protect external drives
        replace: Boolean(localReplaceMap[item.id]),
      });
      setLocalItems((prev) => prev.filter((x) => x.id !== item.id));
      await refreshOps();
      notify(`已提交服务端后台直导与 SHA-256 校验：${item.label}`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '提交导入失败');
    }
  };

  const seriesEpisodeMissing = selectedTargetWork?.kind === 'series' && !targetEpisodeId;

  const handleSelectRemoteFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0 || remoteUpload) return;
    const file = fileList[0];
    if (fileInputRef.current) fileInputRef.current.value = '';
    if (selectedTargetWork?.kind === 'series' && !targetEpisodeId) {
      notify('剧集绑定或替换上传前，请先选择目标单集');
      return;
    }
    const ctrl = new AbortController();
    uploadAbortRef.current = ctrl;
    setRemoteUpload({ name: file.name, pct: 0, speed: 0, stage: '初始化断点分片会话…' });
    try {
      await uploadFileResumable({
        file,
        targetWorkId: targetWorkId || undefined,
        targetEpisodeId: selectedTargetWork?.kind === 'series' ? targetEpisodeId : undefined,
        mode: targetWorkId ? (replaceMode ? 'replace' : 'bind') : 'create',
        signal: ctrl.signal,
        onProgress: ({ pct, speedMBps, stage }) => {
          setRemoteUpload({ name: file.name, pct, speed: speedMBps, stage });
        },
      });
      setRemoteUpload(null);
      await refreshAll();
      notify(`分片上传完成并通过完整 SHA-256 校验：${file.name}`);
    } catch (e) {
      setRemoteUpload(null);
      if (ctrl.signal.aborted || (e instanceof DOMException && e.name === 'AbortError')) {
        notify('已取消分片上传（重选同一文件可从断点继续）');
      } else {
        notify(e instanceof Error ? e.message : '分片上传中断（可重选同一文件从断点续传）');
      }
    } finally {
      if (uploadAbortRef.current === ctrl) uploadAbortRef.current = null;
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  };

  const handleUploadFonts = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0) return;
    try {
      const res = await kinoApi.uploadFonts(Array.from(fileList), 'global');
      await refreshOps();
      notify(`已归档 ${res.added?.length ?? 0} 套字体至 data/catalog/fonts/global/`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '字体上传失败');
    } finally {
      if (fontInputRef.current) fontInputRef.current.value = '';
    }
  };

  const triggerNormalizeLibrary = async () => {
    setNormalizingReq(true);
    try {
      const res = await kinoApi.normalizeLibrary();
      await refreshOps();
      if (res.enqueued > 0) {
        notify(`已将 ${res.enqueued} 项未规范化媒体加入后台 MP4 转码队列（已规范化 ${res.alreadyNormalized} 项）`);
      } else if (res.skippedActive > 0) {
        notify(`已有 ${res.skippedActive} 项规范化任务正在排队或执行中`);
      } else {
        notify(`全库 ${res.alreadyNormalized} 项媒体均已是通用 MP4 标准格式`);
      }
    } catch (e) {
      notify(e instanceof Error ? e.message : '触发全库规范化失败');
    } finally {
      setNormalizingReq(false);
    }
  };

  const triggerShaAudit = async () => {
    setAuditOpen(true);
    try {
      const job = await kinoApi.startShaAudit();
      setAuditJob(job);
      const [latest] = await Promise.all([
        kinoApi.latestShaAudit().catch(() => null),
        refreshOps(),
      ]);
      if (latest?.job) setAuditJob(latest.job);
      notify('已启动 nas 原件存在性与 SHA-256 完整性巡检');
    } catch (e) {
      notify(e instanceof Error ? e.message : '启动巡检失败');
    }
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
    void emptyTrash();
  };

  const segPct = (gb: number) => (totalUsedGB > 0 ? Math.max(gb > 0 ? 1.5 : 0, Math.min(85, (gb / totalUsedGB) * 100)) : 0);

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
          RTX 3070 · 实时槽 {telemetry?.liveGpuSlotsUsed ?? 0}/{telemetry?.liveGpuSlotsMax ?? 2} · 后台 {telemetry?.bgGpuSlotsUsed ?? 0}/{telemetry?.bgGpuSlotsMax ?? 1}
        </span>
      </div>

      {/* 5-Directory Storage Telemetry Ribbon (ZERO inbox directory) */}
      <section style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'baseline', flexWrap: 'wrap', gap: 8 }}>
          <div style={{ display: 'flex', alignItems: 'baseline', flexWrap: 'wrap', gap: '4px 10px', fontSize: 14, fontWeight: 600 }}>
            <span>nas 根分区 5 目录占用</span>
            <span className="k-nums" style={{ fontWeight: 400, color: 'var(--k-text-2)', fontSize: 13, display: 'inline-flex', flexWrap: 'wrap', gap: '2px 8px' }}>
              <span style={{ whiteSpace: 'nowrap' }}>
                Kino 合计 <RollingNumber value={totalUsedGB.toFixed(2)} /> GB
              </span>
              <span style={{ opacity: 0.45 }}>·</span>
              <span style={{ whiteSpace: 'nowrap' }}>剩余 {freeLabel}</span>
            </span>
          </div>
          <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
            仅 catalog/ 纳入 T7 整机冷备 · media/ 独立 rsync 增量
          </span>
        </div>

        <div style={{ height: 11, borderRadius: 999, overflow: 'hidden', display: 'flex', gap: 2, background: 'rgba(255,255,255,0.08)' }}>
          {mediaGB > 0 && <div style={{ width: `${segPct(mediaGB)}%`, background: 'var(--k-bar-media)' }} title="data/media/" />}
          {catalogGB > 0 && <div style={{ width: `${segPct(catalogGB)}%`, background: 'var(--k-bar-catalog)' }} title="data/catalog/" />}
          {cacheGB > 0 && <div style={{ width: `${segPct(cacheGB)}%`, background: 'var(--k-bar-cache)' }} title="data/cache/" />}
          {trashGB > 0 && <div style={{ width: `${segPct(trashGB)}%`, background: 'var(--k-bar-trash)' }} title="data/trash/" />}
          {uploadsGB > 0 && <div style={{ width: `${segPct(uploadsGB)}%`, background: 'var(--k-bar-uploads)' }} title="data/uploads/" />}
        </div>

        <div className="k-nums" style={{ display: 'flex', flexWrap: 'wrap', gap: '8px 20px', fontSize: 12, color: 'var(--k-text-2)' }}>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-media)', display: 'inline-block' }} />
            media/ 原件 <strong style={{ color: '#fff' }}>{mediaGB.toFixed(2)} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-catalog)', display: 'inline-block' }} />
            catalog/ 核心档案 <strong style={{ color: '#fff' }}>{catalogGB.toFixed(2)} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-cache)', display: 'inline-block' }} />
            cache/ 缓存与导出 <strong style={{ color: '#fff' }}>{cacheGB.toFixed(2)} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-trash)', display: 'inline-block' }} />
            trash/ 回收站 <strong style={{ color: '#fff' }}>{trashGB.toFixed(2)} GB</strong>
          </span>
          <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
            <i style={{ width: 8, height: 8, borderRadius: '50%', background: 'var(--k-bar-uploads)', display: 'inline-block' }} />
            uploads/ 分片暂存 <strong style={{ color: '#fff' }}>{uploadsGB.toFixed(2)} GB</strong>
          </span>
        </div>
      </section>

      <div ref={opsPillRef} className="segmented-pill motion-tabs ops-tabs-rail">
        {(
          [
            ['import', '直接导入'],
            ['tasks', '任务与令牌'],
            ['storage', '空间与巡检'],
            ['trash', `回收站 (${trash.length})`],
          ] as const
        ).map(([id, label]) => (
          <button key={id} type="button" className={`segmented-btn ${tab === id ? 'is-active' : ''}`} onClick={() => setTab(id)}>
            {label}
          </button>
        ))}
      </div>

      {tab === 'import' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
          <div style={{ padding: 22, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 18 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
              <div>
                <h2 style={{ fontSize: 15.5, fontWeight: 600 }}>统一导入工作台</h2>
                <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                  nas 本地 / 外接硬盘直读与浏览器分片续传共用查重、字幕 UTF-8 归一化与集号配对逻辑
                </p>
              </div>
              <div ref={srcPillRef} className="segmented-pill is-subtle motion-tabs">
                <button type="button" className={`segmented-btn ${importSource === 'local' ? 'is-active' : ''}`} onClick={() => setImportSource('local')}>
                  nas 本地 / 外接硬盘
                </button>
                <button type="button" className={`segmented-btn ${importSource === 'remote' ? 'is-active' : ''}`} onClick={() => setImportSource('remote')}>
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
                  <button type="button" className="k-btn-ivory motion-press" disabled={scanning} onClick={() => void handleScanLocal()}>
                    <FolderOpen size={14} /> {scanning ? '扫描中…' : '扫描路径'}
                  </button>
                </div>

                {localItems.length === 0 ? (
                  <div style={{ padding: 26, textAlign: 'center', fontSize: 13, color: 'var(--k-text-3)', borderRadius: 12, background: 'var(--k-surface-2)' }}>
                    输入 nas 本机或移动硬盘挂载路径并点击「扫描路径」，即可自动识别电影、整季剧集、外挂字幕与配套字体
                  </div>
                ) : (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    {localItems.map((item) => {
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
                                <span className="k-mono">{item.sizeGB.toFixed(2)} GB</span> ·{' '}
                                <span style={{ color: 'var(--k-gold)' }}>{item.matchHint}</span>
                              </div>
                            </div>
                            <span style={{ fontSize: 12, color: 'var(--k-text-2)', flexShrink: 0 }}>{open ? '收起' : '展开确认'}</span>
                          </div>

                          <CollapsibleRegion open={open}>
                            <div style={{ padding: '12px 16px 16px', borderTop: '1px solid var(--k-hairline)', display: 'flex', flexDirection: 'column', gap: 12, fontSize: 12.5 }}>
                              <div className="k-mono" style={{ color: 'var(--k-text-3)', fontSize: 11.5 }}>{item.path}</div>
                              <div style={{ color: 'var(--k-text-2)' }}>
                                同目录检测：{(item.subtitlesDetected ?? []).length > 0 ? (item.subtitlesDetected ?? []).join(' · ') : '无同目录外挂字幕'}
                                {item.fontsDetected && ' · 检测到配套 ASS 字体目录'}
                              </div>
                              <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12, color: item.targetWorkId ? 'var(--k-gold)' : 'var(--k-text-2)' }}>
                                <input
                                  type="checkbox"
                                  checked={Boolean(localReplaceMap[item.id])}
                                  onChange={(e) => setLocalReplaceMap((prev) => ({ ...prev, [item.id]: e.target.checked }))}
                                />
                                {item.targetWorkId ? '显式替换已匹配作品的旧原件（保留高光/评分/字幕）' : '若目标已有原件则显式替换（保留高光/评分/字幕）'}
                              </label>
                              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 10 }}>
                                <span style={{ fontSize: 12, color: 'var(--k-success)' }}>
                                  {item.sameFs ? '同文件系统：支持流式拷入并校验 SHA-256' : '跨盘只读流式拷入 data/media/ 并校验 SHA-256（外接硬盘保持只读）'}
                                </span>
                                <button type="button" className="k-btn-ivory motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => void handleCommitLocal(item)}>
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

                {activeImportJobs.length > 0 && (
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                    <div style={{ fontSize: 12, color: 'var(--k-text-3)' }}>近期直导任务</div>
                    {activeImportJobs.map((j) => (
                      <div key={j.id} style={{ padding: '10px 14px', borderRadius: 10, background: 'var(--k-surface-2)', fontSize: 12.5, display: 'flex', justifyContent: 'space-between', gap: 12 }}>
                        <span className="k-truncate">{j.stageText}{j.errorMsg ? ` · ${j.errorMsg}` : ''}</span>
                        <span className="k-mono" style={{ color: j.status === 'succeeded' ? 'var(--k-success)' : j.status === 'failed' ? 'var(--k-danger)' : 'var(--k-gold)' }}>
                          {j.status === 'running' ? `${j.progressPct}%` : j.status}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ) : (
              <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div style={{ display: 'flex', gap: 10, flexWrap: 'wrap', alignItems: 'center' }}>
                  <select
                    aria-label="绑定目标作品"
                    className="k-input"
                    style={{ maxWidth: 320 }}
                    value={targetWorkId}
                    onChange={(e) => setTargetWorkId(e.target.value)}
                  >
                    <option value="">新建作品并直接导入</option>
                    {works.map((w) => (
                      <option key={w.id} value={w.id}>
                        {w.title} ({w.kind === 'series' ? '剧集 · ' : ''}{w.hasMedia ? '已有片源' : '仅档案'})
                      </option>
                    ))}
                  </select>
                  {selectedTargetWork?.kind === 'series' && (
                    <select
                      aria-label="绑定目标单集"
                      className="k-input"
                      style={{ maxWidth: 300 }}
                      value={targetEpisodeId}
                      disabled={loadingTargetDetail}
                      onChange={(e) => setTargetEpisodeId(e.target.value)}
                    >
                      <option value="">
                        {loadingTargetDetail
                          ? '正在加载剧集分集…'
                          : targetSeriesEpisodes.length > 0
                            ? '请选择目标单集（必选）'
                            : '该剧集暂无单集，请改用本地整季直导'}
                      </option>
                      {targetSeriesEpisodes.map((ep) => (
                        <option key={ep.id} value={ep.id}>
                          {ep.seasonNumber === 0
                            ? `SP${String(ep.episodeNumber).padStart(2, '0')}`
                            : `S${ep.seasonNumber}E${String(ep.episodeNumber).padStart(2, '0')}`}{' '}
                          · {ep.title} ({ep.hasMedia ? '已有片源' : '缺片源'})
                        </option>
                      ))}
                    </select>
                  )}
                  {targetWorkId && (
                    <label style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 12.5, color: 'var(--k-text-2)' }}>
                      <input type="checkbox" checked={replaceMode} onChange={(e) => setReplaceMode(e.target.checked)} />
                      显式替换已有原件（保留高光/评分/字幕）
                    </label>
                  )}
                </div>

                <div
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={(e) => {
                    e.preventDefault();
                    void handleSelectRemoteFiles(e.dataTransfer.files);
                  }}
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
                  <div style={{ fontSize: 14.5, fontWeight: 600 }}>拖拽超大电影原件至此，或点击选择文件</div>
                  <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', maxWidth: 480 }}>
                    启用 64 MiB 断点分片续传（Nginx 禁缓冲 + 放宽超时），中断重选同一文件自动从服务端权威偏移续传，落盘前校验完整 SHA-256。
                  </p>
                  <input
                    ref={fileInputRef}
                    type="file"
                    accept="video/*,.mkv,.mp4,.mov,.webm,.m4v,.ts,.m2ts,.avi,.flv,.wmv,.mpg,.mpeg"
                    style={{ display: 'none' }}
                    onChange={(e) => void handleSelectRemoteFiles(e.target.files)}
                  />
                  {remoteUpload ? (
                    <div style={{ width: '100%', maxWidth: 460, display: 'flex', flexDirection: 'column', gap: 8, marginTop: 6 }}>
                      <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12 }}>
                        <span className="k-truncate">{remoteUpload.name}</span>
                        <span className="k-mono" style={{ color: 'var(--k-gold)' }}>
                          {remoteUpload.pct}%{remoteUpload.speed > 0 ? ` · ${remoteUpload.speed.toFixed(1)} MB/s` : ''}
                        </span>
                      </div>
                      <div style={{ height: 6, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                        <div style={{ width: `${remoteUpload.pct}%`, height: '100%', background: 'var(--k-accent)', transition: 'width 200ms ease' }} />
                      </div>
                      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10 }}>
                        <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>{remoteUpload.stage}</span>
                        <button
                          type="button"
                          className="k-btn-danger-soft motion-press"
                          style={{ height: 30, padding: '0 12px', fontSize: 12 }}
                          onClick={() => uploadAbortRef.current?.abort()}
                        >
                          取消上传
                        </button>
                      </div>
                    </div>
                  ) : (
                    <div style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 6 }}>
                      <button
                        type="button"
                        className="k-btn-ivory motion-press"
                        disabled={seriesEpisodeMissing}
                        onClick={() => fileInputRef.current?.click()}
                      >
                        选择本地视频文件分片上传
                      </button>
                      {seriesEpisodeMissing && (
                        <span style={{ fontSize: 12, color: 'var(--k-gold)' }}>
                          请先在上方选择该剧集的目标单集后再上传
                        </span>
                      )}
                    </div>
                  )}
                </div>
              </div>
            )}
          </div>

          <div style={{ padding: '16px 20px', borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 12 }}>
            <div>
              <div style={{ fontSize: 14, fontWeight: 600 }}>全局外挂字体库 · data/catalog/fonts/</div>
              <div style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                已归档 <strong style={{ color: '#fff' }}>{fonts.length}</strong> 套字体文件，供浏览器端 libass ASS 渲染共享与中文回退（推荐 .ttf / .otf / .ttc）
              </div>
            </div>
            <input ref={fontInputRef} type="file" multiple accept=".ttf,.otf,.ttc,.woff,.woff2" style={{ display: 'none' }} onChange={(e) => void handleUploadFonts(e.target.files)} />
            <button type="button" className="k-btn-glass motion-press" onClick={() => fontInputRef.current?.click()}>
              上传字体包
            </button>
          </div>
        </div>
      )}

      {tab === 'tasks' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12 }}>
              <div>
                <h2 style={{ fontSize: 15, fontWeight: 600 }}>全库统一通用 MP4 规范化</h2>
                <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                  保留原分辨率（含 4K）转码为 MP4 (H.264 8-bit SDR + AAC 2.0 + faststart)，外挂归档文字字幕与图形字幕 OCR，局域网 100% L1 零转码直出
                </p>
              </div>
              <button
                type="button"
                className="k-btn-ivory motion-press"
                disabled={
                  normalizingReq ||
                  ((telemetry?.totalMediaCount ?? 0) > 0 &&
                    (telemetry?.normalizedMediaCount ?? 0) >= (telemetry?.totalMediaCount ?? 0) &&
                    activePrepJobs.length === 0 &&
                    failedPrepJobs.length === 0)
                }
                onClick={() => void triggerNormalizeLibrary()}
              >
                <Sparkles size={14} />
                {(telemetry?.totalMediaCount ?? 0) > 0 &&
                (telemetry?.normalizedMediaCount ?? 0) >= (telemetry?.totalMediaCount ?? 0) &&
                activePrepJobs.length === 0
                  ? '全库已规范化'
                  : activePrepJobs.length > 0
                    ? `规范化进行中 (${activePrepJobs.length})`
                    : '一键规范化未转码媒体'}
              </button>
            </div>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', fontSize: 12.5 }}>
                <span style={{ color: 'var(--k-text-2)' }}>
                  已完成 <strong style={{ color: '#fff' }}>{telemetry?.normalizedMediaCount ?? 0}</strong> /{' '}
                  <strong style={{ color: '#fff' }}>{telemetry?.totalMediaCount ?? 0}</strong> 个媒体文件
                  {queuedPrepCount > 0 ? ` · 队列等待 ${queuedPrepCount} 项` : ''}
                </span>
                <span className="k-mono" style={{ color: 'var(--k-success)' }}>
                  {(telemetry?.totalMediaCount ?? 0) > 0
                    ? `${Math.round(((telemetry?.normalizedMediaCount ?? 0) / (telemetry?.totalMediaCount ?? 1)) * 100)}%`
                    : '0%'}
                </span>
              </div>
              <div style={{ height: 6, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                <div
                  style={{
                    width: `${
                      (telemetry?.totalMediaCount ?? 0) > 0
                        ? Math.min(100, Math.round(((telemetry?.normalizedMediaCount ?? 0) / (telemetry?.totalMediaCount ?? 1)) * 100))
                        : 0
                    }%`,
                    height: '100%',
                    background: 'var(--k-success)',
                    transition: 'width 300ms ease',
                  }}
                />
              </div>
            </div>
            {runningPrepJob && (
              <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-surface-2)', display: 'flex', flexDirection: 'column', gap: 8 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10, fontSize: 12.5 }}>
                  <span className="k-truncate">
                    当前处理 <strong style={{ color: '#fff' }}>{runningPrepJob.targetId}</strong> · {runningPrepJob.stageText || '执行中…'}
                  </span>
                  <span className="k-mono" style={{ color: 'var(--k-gold)', flexShrink: 0 }}>
                    {runningPrepJob.progressPct}%
                  </span>
                </div>
                <div style={{ height: 5, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                  <div style={{ width: `${runningPrepJob.progressPct}%`, height: '100%', background: 'var(--k-gold)', transition: 'width 300ms ease' }} />
                </div>
              </div>
            )}
          </div>

          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 8 }}>
              <h2 style={{ fontSize: 15, fontWeight: 600 }}>RTX 3070 后台离线导出队列</h2>
              <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>并发上限 1 · 实时在线播放活跃时自动让路</span>
            </div>
            {exports.length === 0 ? (
              <div style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>暂无离线轻量导出任务，可在任意作品详情页提交。</div>
            ) : (
              exports.map((ex) => (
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
                    <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      {ex.status === 'ready' && ex.downloadUrl ? (
                        <a href={ex.downloadUrl} className="k-btn-ivory motion-press" style={{ height: 34, fontSize: 12.5, textDecoration: 'none' }}>
                          <Download size={13} /> 下载 ({ex.sizeGB.toFixed(2)} GB)
                        </a>
                      ) : (
                        <span className="k-mono" style={{ fontSize: 12, color: 'var(--k-gold)' }}>
                          {ex.status === 'failed' ? '压制失败' : `NVENC ${ex.progressPct}% · ${ex.etaText || '排队中'}`}
                        </span>
                      )}
                      <button type="button" className="k-btn-ghost" style={{ height: 32 }} onClick={() => void deleteExportTask(ex.id)}>删除</button>
                    </div>
                  </div>
                  {ex.status === 'encoding' && (
                    <div style={{ height: 5, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                      <div style={{ width: `${ex.progressPct}%`, height: '100%', background: 'var(--k-gold)' }} />
                    </div>
                  )}
                </div>
              ))
            )}
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(300px, 1fr))', gap: 18 }}>
            <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 12 }}>
              <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>异步预处理异常 ({failedPrepJobs.length})</h3>
              {failedPrepJobs.length === 0 ? (
                <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-success-soft)', color: 'var(--k-success)', fontSize: 13, display: 'flex', alignItems: 'center', gap: 8 }}>
                  <CheckCircle2 size={15} /> 所有预处理任务均健康完成
                </div>
              ) : (
                failedPrepJobs.map((j) => (
                  <div key={j.id} style={{ padding: 14, borderRadius: 12, background: 'var(--k-danger-soft)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
                    <div style={{ fontSize: 12.5, minWidth: 0 }}>
                      <div style={{ fontWeight: 600 }}>{j.targetId} · {j.stageText}</div>
                      <div className="k-truncate" style={{ color: 'var(--k-danger-text)', marginTop: 2 }}>{j.errorMsg}</div>
                    </div>
                    <button
                      type="button"
                      className="k-btn-glass motion-press"
                      style={{ height: 34, flexShrink: 0 }}
                      onClick={async () => {
                        try {
                          await kinoApi.retryJob(j.id);
                          await refreshOps();
                          notify('已重新入队预处理');
                        } catch (e) {
                          notify(e instanceof Error ? e.message : '重跑预处理失败');
                        }
                      }}
                    >
                      <RefreshCw size={13} /> 重试
                    </button>
                  </div>
                ))
              )}
            </div>

            <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 12 }}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>外部播放器有效令牌 ({tokens.length})</h3>
                {tokens.length > 0 && (
                  <button type="button" style={{ fontSize: 12.5, color: 'var(--k-danger-text)' }} onClick={() => void revokeAllTokens()}>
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
                        {t.gateway} · {t.playerHint || '直链'} · {t.expiresIn}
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

      {tab === 'storage' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 20 }}>
          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 12 }}>
              <div>
                <h2 style={{ fontSize: 15, fontWeight: 600 }}>按需原件 SHA-256 完整性巡检</h2>
                <p style={{ fontSize: 12.5, color: 'var(--k-text-3)', marginTop: 3 }}>
                  针对 nas 无 RAID 环境核对 MediaFile 存在性与完整哈希
                  {telemetry?.lastAuditSummary ? `（上次：${telemetry.lastAuditSummary}）` : ''}
                </p>
              </div>
              <button type="button" className="k-btn-ivory motion-press" onClick={() => void triggerShaAudit()}>
                <ShieldCheck size={14} /> 立即巡检
              </button>
            </div>
            <CollapsibleRegion open={auditOpen || Boolean(auditJob && auditJob.status === 'running')}>
              <div style={{ padding: 14, borderRadius: 12, background: 'var(--k-surface-2)', display: 'flex', flexDirection: 'column', gap: 8, fontSize: 12.5 }}>
                <div style={{ display: 'flex', justifyContent: 'space-between' }}>
                  <span>{auditJob?.stageText ?? '准备巡检…'}</span>
                  <span className="k-mono" style={{ color: 'var(--k-success)' }}>{auditJob?.progressPct ?? 0}%</span>
                </div>
                <div style={{ height: 5, borderRadius: 99, background: 'rgba(255,255,255,0.1)', overflow: 'hidden' }}>
                  <div style={{ width: `${auditJob?.progressPct ?? 0}%`, height: '100%', background: 'var(--k-success)', transition: 'width 240ms ease' }} />
                </div>
              </div>
            </CollapsibleRegion>
          </div>

          <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 4 }}>
            <h3 style={{ fontSize: 15, fontWeight: 600, marginBottom: 8 }}>单作空间占用排行（看完可一键释放转仅档案）</h3>
            {heavyWorks.length === 0 ? (
              <div style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>暂无绑定视频原件的作品</div>
            ) : (
              heavyWorks.map((w) => (
                <div key={w.id} className="k-interactive-row" style={{ padding: '13px 10px', margin: '0 -10px', borderBottom: '1px solid var(--k-hairline)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12 }}>
                  <button type="button" style={{ minWidth: 0, textAlign: 'left', flex: 1 }} onClick={() => navigate({ page: 'detail', id: w.id })}>
                    <div className="k-truncate" style={{ fontSize: 14, fontWeight: 600 }}>{w.title}</div>
                    <div style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                      {w.media?.resolution ?? '已入库'} · {w.status === 'watched' ? `已看 ${w.watchCount} 次` : w.status === 'watching' ? '在看' : '想看'}
                    </div>
                  </button>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 14, flexShrink: 0 }}>
                    <span className="k-mono" style={{ fontSize: 13.5, fontWeight: 600 }}>
                      {(w.totalSizeGB || w.media?.fileSizeGB || 0).toFixed(2)} GB
                    </span>
                    <button type="button" className="k-btn-danger-soft motion-press" style={{ height: 32, fontSize: 12 }} onClick={() => void releaseWorkMedia([w.id])}>
                      释放片源
                    </button>
                  </div>
                </div>
              ))
            )}
          </div>
        </div>
      )}

      {tab === 'trash' && (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
            <span style={{ fontSize: 12.5, color: 'var(--k-text-2)' }}>
              已删除或释放的视频原件在 data/trash/ 保留 14 天，宽限期内可随时一键还原
            </span>
            <button type="button" className={`${emptyArmed ? 'k-btn-danger-solid' : 'k-btn-danger-soft'} motion-press`} disabled={trash.length === 0} onClick={onClickEmptyTrash}>
              <Trash2 size={14} />
              <BlurSwap swapKey={emptyArmed ? 'armed' : 'idle'}>
                {emptyArmed ? `再次点击确认物理删除 (${trashGB.toFixed(2)} GB)` : '清空回收站'}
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
                <div key={t.id} style={{ padding: '15px 18px', borderRadius: 'var(--k-radius-md)', background: 'var(--k-surface)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 14, flexWrap: 'wrap' }}>
                  <div style={{ minWidth: 0 }}>
                    <div style={{ fontSize: 14, fontWeight: 600 }}>{t.title}</div>
                    <div style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 3 }}>
                      {t.originNote} · <span className="k-mono">{t.sizeGB.toFixed(2)} GB</span> · 剩 {t.daysLeft} 天
                    </div>
                  </div>
                  <button type="button" className="k-btn-glass motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => void restoreTrashItem(t.id)}>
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
