import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Check,
  Copy,
  Download,
  ExternalLink,
  HardDriveDownload,
  MoreHorizontal,
  Play,
  Plus,
  Send,
  Sparkles,
  Upload,
} from 'lucide-react';
import { API_PREFIX, kinoApi } from '../api/client';
import { AnchoredPopover } from '../components/AnchoredPopover';
import { DialogueStitchDialog } from '../components/DialogueStitchDialog';
import { HalfStarRating } from '../components/HalfStarRating';
import { WorkbenchDialog } from '../components/WorkbenchDialog';
import { BlurSwap, CollapsibleRegion, useSlidingIndicator } from '../core/motion';
import { useKino } from '../core/store';
import type { ExternalTokenIssueResponse, Highlight, WatchLog, WatchStatus, Work } from '../types';

function fmtTime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`;
}

export function WorkDetailView({ workId }: { workId?: string }) {
  const {
    works,
    collections,
    logs,
    highlights,
    telemetry,
    navigate,
    refreshWork,
    refreshAll,
    setWorkStatus,
    setWorkRating,
    updateWorkMetadata,
    setSeasonRating,
    releaseWorkMedia,
    toggleEpisodeWatched,
    markEpisodesUpTo,
    markSeasonWatched,
    setEpisodeRating,
    addWatchLog,
    submitExportTask,
    notify,
  } = useKino();

  const resolvedId = workId || works[0]?.id;
  const [detailWork, setDetailWork] = useState<Work | null>(null);
  const [detailLogs, setDetailLogs] = useState<WatchLog[] | null>(null);
  const [detailHighlights, setDetailHighlights] = useState<Highlight[] | null>(null);
  const [detailRefreshTick, setDetailRefreshTick] = useState(0);

  const storeWork = useMemo(() => works.find((w) => w.id === resolvedId), [works, resolvedId]);
  const work = useMemo(() => {
    if (!detailWork || detailWork.id !== resolvedId) return storeWork;
    if (!storeWork || storeWork.id !== detailWork.id) return detailWork;
    return {
      ...detailWork,
      ...storeWork,
      seasons: (storeWork.seasons ?? []).length > 0 ? storeWork.seasons : detailWork.seasons,
      media: storeWork.media ?? detailWork.media,
    };
  }, [detailWork, storeWork, resolvedId]);

  const workLogs = useMemo(
    () => detailLogs ?? logs.filter((l) => l.workId === work?.id),
    [detailLogs, logs, work?.id],
  );
  const workHighlights = useMemo(
    () => detailHighlights ?? highlights.filter((h) => h.workId === work?.id),
    [detailHighlights, highlights, work?.id],
  );
  const workCollections = useMemo(
    () => (work ? collections.filter((c) => (c.workIds ?? []).includes(work.id)) : []),
    [collections, work],
  );

  // Fetch authoritative full detail (including seasons/episodes/media/chapters)
  useEffect(() => {
    if (!resolvedId) return;
    const ctrl = new AbortController();
    kinoApi
      .getWorkDetail(resolvedId, ctrl.signal)
      .then((res) => {
        setDetailWork(res.work);
        setDetailLogs(res.logs ?? []);
        setDetailHighlights(res.highlights ?? []);
      })
      .catch(() => {});
    return () => ctrl.abort();
  }, [resolvedId, detailRefreshTick]);

  const [selectedHlIds, setSelectedHlIds] = useState<string[]>([]);
  const [stitchOpen, setStitchOpen] = useState(false);
  const [logComposerOpen, setLogComposerOpen] = useState(false);
  const [logNote, setLogNote] = useState('');
  const [batchSubOpen, setBatchSubOpen] = useState(false);
  const [batchSubReport, setBatchSubReport] = useState<string[]>([]);
  const [copiedId, setCopiedId] = useState(false);

  // L1 In-place Metadata Editor
  const [metaEditorOpen, setMetaEditorOpen] = useState(false);
  const [metaTitle, setMetaTitle] = useState('');
  const [metaOrig, setMetaOrig] = useState('');
  const [metaSort, setMetaSort] = useState('');
  const [metaYear, setMetaYear] = useState('');
  const [metaSynopsis, setMetaSynopsis] = useState('');

  // File pickers for artwork & subtitles
  const posterInputRef = useRef<HTMLInputElement>(null);
  const backdropInputRef = useRef<HTMLInputElement>(null);
  const singleSubInputRef = useRef<HTMLInputElement>(null);
  const batchSubInputRef = useRef<HTMLInputElement>(null);

  // Live 12h external player token state
  const [extInfo, setExtInfo] = useState<ExternalTokenIssueResponse | null>(null);
  const [extLoading, setExtLoading] = useState(false);

  // Series active season & target episode
  const seasons = work?.seasons ?? [];
  const [activeSeasonNum, setActiveSeasonNum] = useState<number>(1);
  const activeSeason = seasons.find((s) => s.seasonNumber === activeSeasonNum) ?? seasons[0];
  const hlInitWorkRef = useRef<string>('');

  const allEpisodes = useMemo(
    () => seasons.flatMap((s) => s.episodes ?? []),
    [seasons],
  );

  const targetEp = useMemo(() => {
    if (!work || work.kind !== 'series') return undefined;
    return (
      allEpisodes.find((e) => e.id === work.activeEpisodeId && e.hasMedia) ??
      allEpisodes.find((e) => e.seasonNumber > 0 && !e.watched && e.hasMedia) ??
      allEpisodes.find((e) => e.hasMedia) ??
      allEpisodes.find((e) => e.id === work.activeEpisodeId) ??
      allEpisodes[0]
    );
  }, [work, allEpisodes]);

  const targetMedia = work?.kind === 'series' ? targetEp?.media : work?.media;

  useEffect(() => {
    if (!work) return;
    const firstSeason = (work.seasons ?? [])[0]?.seasonNumber ?? 1;
    setActiveSeasonNum(firstSeason);
    hlInitWorkRef.current = '';
    setSelectedHlIds(workHighlights.map((h) => h.id));
    setMetaEditorOpen(false);
    setMetaTitle(work.title);
    setMetaOrig(work.originalTitle);
    setMetaSort(work.sortTitle);
    setMetaYear(String(work.year || ''));
    setMetaSynopsis(work.synopsis);
    setExtInfo(null);
  }, [work?.id]);

  useEffect(() => {
    if (!work) return;
    if (hlInitWorkRef.current !== work.id && workHighlights.length > 0) {
      hlInitWorkRef.current = work.id;
      setSelectedHlIds(workHighlights.map((h) => h.id));
    }
  }, [work?.id, workHighlights]);

  useEffect(() => {
    setExtInfo(null);
  }, [targetEp?.id]);

  // L2 Anchored Popovers
  const [extOpen, setExtOpen] = useState(false);
  const [exportOpen, setExportOpen] = useState(false);
  const [exportAudioId, setExportAudioId] = useState('');
  const [exportSubMode, setExportSubMode] = useState<'none' | 'soft' | 'burn'>('soft');
  const [exportSubId, setExportSubId] = useState('');

  const exportAudioTracks = targetMedia?.audioTracks ?? [];
  const exportAllSubs = targetMedia?.subtitles ?? [];
  const exportTextSubs = useMemo(
    () => exportAllSubs.filter((s) => s.format !== 'PGS' && s.format !== 'VOBSUB'),
    [exportAllSubs],
  );

  useEffect(() => {
    if (!exportOpen) return;
    const defAudio = exportAudioTracks.find((a) => a.default)?.id ?? exportAudioTracks[0]?.id ?? '';
    setExportAudioId(defAudio);
    if (exportTextSubs.length > 0) {
      setExportSubMode('soft');
      setExportSubId(exportTextSubs[0].id);
    } else {
      setExportSubMode('none');
      setExportSubId(exportAllSubs[0]?.id ?? '');
    }
  }, [exportOpen, targetMedia?.mediaId]);
  const [moreOpen, setMoreOpen] = useState(false);
  const [mdPopoverOpen, setMdPopoverOpen] = useState(false);
  const [releaseConfirmOpen, setReleaseConfirmOpen] = useState(false);

  const extBtnRef = useRef<HTMLButtonElement>(null);
  const exportBtnRef = useRef<HTMLButtonElement>(null);
  const moreBtnRef = useRef<HTMLButtonElement>(null);
  const mdBtnRef = useRef<HTMLButtonElement>(null);

  const statusPillRef = useRef<HTMLDivElement>(null);
  const seasonPillRef = useRef<HTMLDivElement>(null);
  useSlidingIndicator(statusPillRef, work?.status ?? 'want');
  useSlidingIndicator(seasonPillRef, activeSeason?.seasonNumber ?? 1);

  if (!work) {
    return (
      <div className="kino-container view-enter" style={{ paddingTop: 120, color: 'var(--k-text-3)', fontSize: 13 }}>
        未找到作品档案
      </div>
    );
  }

  const nextEpisode = targetEp;
  const spList = seasons.find((s) => s.seasonNumber === 0)?.episodes ?? [];
  const stitchFrames = workHighlights
    .filter((h) => selectedHlIds.includes(h.id))
    .map((h) => ({ stillUrl: h.stillUrl, zh: h.quoteZh, en: h.quoteEn, highlightId: h.id }));

  const toggleHlSelection = (id: string) => {
    setSelectedHlIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const openExternalPopover = async () => {
    const nextOpen = !extOpen;
    setExtOpen(nextOpen);
    if (nextOpen && !extInfo && !extLoading) {
      setExtLoading(true);
      try {
        const targetSubs = targetMedia?.subtitles ?? [];
        const subId = targetSubs.find((s) => s.external)?.id ?? targetSubs[0]?.id;
        const issued = await kinoApi.createExternalToken({
          workId: work.id,
          episodeId: work.kind === 'series' ? targetEp?.id : undefined,
          subtitleId: subId,
          playerHint: '外部播放器直链',
        });
        setExtInfo(issued);
      } catch (e) {
        notify(e instanceof Error ? e.message : '签发 12h 直链失败');
      } finally {
        setExtLoading(false);
      }
    }
  };

  const handleUploadArtwork = async (kind: 'poster' | 'backdrop', files: File[]) => {
    if (files.length === 0) return;
    try {
      await kinoApi.uploadWorkArtwork(work.id, kind, files[0]);
      const fresh = await refreshWork(work.id);
      if (fresh) setDetailWork(fresh);
      notify(`已更新本地${kind === 'poster' ? '海报' : '横版背景图'}`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '上传封面失败');
    }
  };

  const handleUploadSingleSubtitle = async (files: File[]) => {
    if (files.length === 0) return;
    try {
      const sub = await kinoApi.uploadSubtitle(work.id, files[0]);
      const fresh = await refreshWork(work.id);
      if (fresh) setDetailWork(fresh);
      notify(`已挂载外挂字幕「${sub.label}」（${sub.origEncoding ?? 'UTF-8'} → UTF-8）`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '上传字幕失败');
    }
  };

  const handleBatchSeasonSubtitles = async (files: File[]) => {
    if (files.length === 0 || !activeSeason) return;
    try {
      const res = await kinoApi.uploadSeasonSubtitlesBatch(activeSeason.id, files);
      setBatchSubReport(
        (res.results ?? []).map((r) =>
          r.matched
            ? `[E${String(r.episodeNumber ?? 0).padStart(2, '0')}] ${r.filename} ← ${r.origEncoding} → UTF-8`
            : `[未匹配] ${r.filename} (${r.reason})`,
        ),
      );
      const fresh = await refreshWork(work.id);
      if (fresh) setDetailWork(fresh);
      notify(`整季字幕批量挂载完成：成功配对 ${res.matched}/${res.total} 个文件`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '整季字幕配对失败');
    }
  };

  const handlePushYuyan = async () => {
    setMdPopoverOpen(false);
    if (!telemetry?.yuyanEnabled) {
      window.location.href = kinoApi.workMarkdownExportUrl(work.id);
      notify('未启用 Yuyan 回环地址，已自动下载本地 Markdown 资源包');
      return;
    }
    try {
      const res = await kinoApi.pushWorkYuyan(work.id);
      notify(res.message);
      if (!res.pushed) {
        window.location.href = res.downloadUrl;
      }
    } catch (e) {
      notify(e instanceof Error ? e.message : '发送 Yuyan 草稿失败');
    }
  };

  const coverPoster = work.posterUrl || work.backdropUrl;

  return (
    <div className="view-enter">
      <section className="detail-hero">
        {work.backdropUrl ? (
          <img
            src={work.backdropUrl}
            alt={work.title}
            style={{ position: 'absolute', inset: 0, width: '100%', height: '100%', objectFit: 'cover', objectPosition: 'center 32%' }}
          />
        ) : (
          <div
            style={{
              position: 'absolute',
              inset: 0,
              background: `radial-gradient(circle at 65% 28%, ${work.posterTone[1]}, ${work.posterTone[0]} 52%, var(--k-bg))`,
            }}
          />
        )}
        <div className="hero-vignette-bottom" />
        <div className="hero-vignette-left" />

        <div className="detail-hero-inner">
          <div
            className="detail-poster"
            style={{ background: `linear-gradient(155deg, ${work.posterTone[0]}, ${work.posterTone[1]}, ${work.posterTone[2]})` }}
          >
            {coverPoster && <img src={coverPoster} alt={work.title} style={{ width: '100%', height: '100%', objectFit: 'cover' }} />}
          </div>

          <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div className="detail-meta-strip">
              <span className={work.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>
                {work.hasMedia
                  ? `${work.media?.resolution ?? '已入库'} · ${(work.totalSizeGB || work.media?.fileSizeGB || 0).toFixed(2)} GB`
                  : '仅档案（暂无视频原件）'}
              </span>
              {work.year > 0 && <span className="detail-meta-chip">{work.year}{work.region ? ` · ${work.region}` : ''}</span>}
              {(work.genres ?? []).length > 0 && <span className="detail-meta-chip">{(work.genres ?? []).join(' / ')}</span>}
              {work.runtimeMin > 0 && (
                <span className="detail-meta-chip k-nums">
                  {work.kind === 'movie' ? `${work.runtimeMin} 分钟` : `单集约 ${work.runtimeMin} 分钟`}
                </span>
              )}
            </div>

            <div>
              <h1 className="hero-title" style={{ fontSize: 'clamp(30px, 3.8vw, 48px)' }}>{work.title}</h1>
              <p style={{ fontSize: 13.5, color: 'var(--k-text-2)', marginTop: 6 }}>
                {work.originalTitle}
                {(work.credits ?? []).length > 0 && (
                  <>
                    {work.originalTitle ? ' · ' : ''}
                    {(work.credits ?? []).slice(0, 4).map((c, idx) => (
                      <span key={`${c.personId}-${c.role}-${idx}`}>
                        {idx > 0 && '、'}
                        <button
                          type="button"
                          style={{ color: 'var(--k-text)', textDecoration: 'underline', textDecorationColor: 'rgba(255,255,255,0.22)', textUnderlineOffset: 3 }}
                          onClick={() => navigate({ page: 'person', id: c.personId })}
                        >
                          {c.name}
                        </button>
                        <span style={{ color: 'var(--k-text-3)', fontSize: 12 }}> ({c.role})</span>
                      </span>
                    ))}
                  </>
                )}
              </p>
            </div>

            <div style={{ display: 'flex', alignItems: 'center', gap: 18, flexWrap: 'wrap', paddingTop: 2 }}>
              <div ref={statusPillRef} className="segmented-pill is-subtle motion-tabs">
                {(
                  [
                    ['want', '想看'],
                    ['watching', '在看'],
                    ['watched', '已看'],
                    ['dropped', '搁置'],
                  ] as [WatchStatus, string][]
                ).map(([s, label]) => (
                  <button key={s} type="button" className={`segmented-btn ${work.status === s ? 'is-active' : ''}`} onClick={() => void setWorkStatus(work.id, s)}>
                    {label}
                  </button>
                ))}
              </div>
              <HalfStarRating value={work.rating} onChange={(next) => void setWorkRating(work.id, next)} size={19} />
            </div>

            <div className={`detail-action-row ${work.hasMedia ? 'has-media' : ''}`}>
              {work.hasMedia ? (
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  onClick={() =>
                    navigate({
                      page: 'player',
                      id: work.id,
                      episodeId: work.kind === 'series' ? nextEpisode?.id : undefined,
                      startSec: work.kind === 'movie' ? work.activeProgressSec : nextEpisode?.progressSec ?? 0,
                    })
                  }
                >
                  <Play size={14} fill="currentColor" stroke="none" />
                  {work.kind === 'series' && nextEpisode
                    ? `续播 S${nextEpisode.seasonNumber} · E${nextEpisode.episodeNumber}`
                    : work.activeProgressSec > 0
                      ? `继续放映 · ${fmtTime(work.activeProgressSec)}`
                      : '开始放映'}
                </button>
              ) : (
                <button type="button" className="k-btn-ivory motion-press" onClick={() => navigate({ page: 'ops' })}>
                  <Upload size={14} /> 导入并绑定视频原件
                </button>
              )}

              <div className="detail-secondary-group">
                {work.hasMedia && (
                  <>
                    <button ref={extBtnRef} type="button" className="k-btn-glass motion-press" onClick={() => void openExternalPopover()}>
                      <ExternalLink size={14} /> 外部播放器
                    </button>
                    <button ref={exportBtnRef} type="button" className="k-btn-glass motion-press" onClick={() => setExportOpen((o) => !o)}>
                      <Download size={14} /> 离线导出
                    </button>
                  </>
                )}

                <button ref={moreBtnRef} type="button" className="k-btn-icon motion-press" aria-label="更多作品与文件操作" onClick={() => setMoreOpen((o) => !o)}>
                  <MoreHorizontal size={17} />
                </button>
              </div>
            </div>
          </div>
        </div>
      </section>

      <div className="kino-container">
        <input
          ref={posterInputRef}
          type="file"
          accept="image/*"
          style={{ display: 'none' }}
          onChange={(e) => {
            const list = Array.from(e.target.files ?? []);
            e.target.value = '';
            void handleUploadArtwork('poster', list);
          }}
        />
        <input
          ref={backdropInputRef}
          type="file"
          accept="image/*"
          style={{ display: 'none' }}
          onChange={(e) => {
            const list = Array.from(e.target.files ?? []);
            e.target.value = '';
            void handleUploadArtwork('backdrop', list);
          }}
        />
        <input
          ref={singleSubInputRef}
          type="file"
          accept=".ass,.ssa,.srt,.vtt"
          style={{ display: 'none' }}
          onChange={(e) => {
            const list = Array.from(e.target.files ?? []);
            e.target.value = '';
            void handleUploadSingleSubtitle(list);
          }}
        />

        <CollapsibleRegion open={metaEditorOpen}>
          <div style={{ marginBottom: 24, padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', border: '1px solid var(--k-hairline-strong)', display: 'flex', flexDirection: 'column', gap: 14 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 10 }}>
              <div>
                <strong style={{ fontSize: 14 }}>就地编辑作品元数据</strong>
                <span style={{ fontSize: 12, color: 'var(--k-text-3)', marginLeft: 10 }}>修改直接写入本地 SQLite 档案</span>
              </div>
              <button type="button" style={{ fontSize: 12, color: 'var(--k-text-3)' }} onClick={() => setMetaEditorOpen(false)}>收起</button>
            </div>
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fit, minmax(190px, 1fr))', gap: 10 }}>
              <input type="text" className="k-input" aria-label="中文片名" placeholder="中文片名" value={metaTitle} onChange={(e) => setMetaTitle(e.target.value)} />
              <input type="text" className="k-input" aria-label="原名" placeholder="原名" value={metaOrig} onChange={(e) => setMetaOrig(e.target.value)} />
              <input type="text" className="k-input" aria-label="排序名" placeholder="排序名（如 sha qiu 2）" value={metaSort} onChange={(e) => setMetaSort(e.target.value)} />
              <input type="number" className="k-input k-nums" aria-label="上映年份" placeholder="年份" value={metaYear} onChange={(e) => setMetaYear(e.target.value)} />
            </div>
            <textarea
              rows={3}
              aria-label="剧情简介"
              value={metaSynopsis}
              onChange={(e) => setMetaSynopsis(e.target.value)}
              style={{ width: '100%', padding: '10px 14px', borderRadius: 'var(--k-radius-sm)', background: 'var(--k-input-bg)', border: '1px solid var(--k-hairline-strong)', color: 'var(--k-text)', fontSize: 13, lineHeight: 1.6, resize: 'vertical' }}
            />
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10 }}>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <button type="button" className="k-btn-glass motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => posterInputRef.current?.click()}>
                  <Upload size={13} /> 替换海报
                </button>
                <button type="button" className="k-btn-glass motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => backdropInputRef.current?.click()}>
                  <Upload size={13} /> 替换背景图
                </button>
                {work.kind === 'movie' && (
                  <button type="button" className="k-btn-glass motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => singleSubInputRef.current?.click()}>
                    <Upload size={13} /> 上传外挂字幕
                  </button>
                )}
              </div>
              <div style={{ display: 'flex', gap: 8 }}>
                <button type="button" className="k-btn-ghost" style={{ height: 34 }} onClick={() => setMetaEditorOpen(false)}>取消</button>
                <button
                  type="button"
                  className="k-btn-ivory motion-press"
                  style={{ height: 34, fontSize: 12.5 }}
                  onClick={async () => {
                    const parsedYear = Number(metaYear);
                    await updateWorkMetadata(work.id, {
                      title: metaTitle.trim() || work.title,
                      originalTitle: metaOrig.trim(),
                      sortTitle: metaSort.trim() || undefined,
                      year: Number.isFinite(parsedYear) && parsedYear > 1880 ? parsedYear : work.year,
                      synopsis: metaSynopsis.trim(),
                    });
                    const fresh = await refreshWork(work.id);
                    if (fresh) setDetailWork(fresh);
                    setMetaEditorOpen(false);
                  }}
                >
                  保存元数据
                </button>
              </div>
            </div>
          </div>
        </CollapsibleRegion>

        {work.kind === 'series' && seasons.length > 0 && (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 26, marginBottom: 34 }}>
            <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 14, flexWrap: 'wrap' }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 14, flexWrap: 'wrap' }}>
                <div ref={seasonPillRef} className="segmented-pill motion-tabs">
                  {seasons.map((s) => (
                    <button key={s.id} type="button" className={`segmented-btn ${activeSeason?.seasonNumber === s.seasonNumber ? 'is-active' : ''}`} onClick={() => setActiveSeasonNum(s.seasonNumber)}>
                      {s.title}
                    </button>
                  ))}
                </div>
                {activeSeason && (
                  <HalfStarRating
                    value={activeSeason.rating}
                    onChange={(val) => void setSeasonRating(work.id, activeSeason.id, activeSeason.seasonNumber, val)}
                    size={15}
                  />
                )}
              </div>

              <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>
                  语言继承：{activeSeason?.defaultAudioLang || work.defaultAudioPref || '默认'} · {activeSeason?.defaultSubLang || work.defaultSubPref || '中字优先'}
                </span>
                <button type="button" className="k-btn-ghost motion-press" onClick={() => setBatchSubOpen((o) => !o)}>
                  <Upload size={13} /> 整季批量传字幕
                </button>
                {activeSeason && activeSeason.seasonNumber > 0 && (
                  <button type="button" className="k-btn-glass motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => void markSeasonWatched(work.id, activeSeason.id, activeSeason.seasonNumber)}>
                    标整季已看
                  </button>
                )}
              </div>
            </div>

            <CollapsibleRegion open={batchSubOpen}>
              <div
                onDragOver={(e) => e.preventDefault()}
                onDrop={(e) => {
                  e.preventDefault();
                  void handleBatchSeasonSubtitles(Array.from(e.dataTransfer.files ?? []));
                }}
                style={{ padding: 18, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', border: '1px dashed var(--k-hairline-strong)', display: 'flex', flexDirection: 'column', gap: 12 }}
              >
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                  <strong style={{ fontSize: 13.5 }}>整季拖拽或选择批量配对外挂字幕（自动识别集号并转无 BOM UTF-8）</strong>
                  <button type="button" style={{ fontSize: 12, color: 'var(--k-text-3)' }} onClick={() => setBatchSubOpen(false)}>收起</button>
                </div>
                <input
                  ref={batchSubInputRef}
                  type="file"
                  multiple
                  accept=".ass,.ssa,.srt,.vtt"
                  style={{ display: 'none' }}
                  onChange={(e) => {
                    const list = Array.from(e.target.files ?? []);
                    e.target.value = '';
                    void handleBatchSeasonSubtitles(list);
                  }}
                />
                {batchSubReport.length > 0 && (
                  <div className="k-mono" style={{ fontSize: 12, color: 'var(--k-text-2)', display: 'flex', flexDirection: 'column', gap: 5 }}>
                    {batchSubReport.map((line, i) => <div key={i}>{line}</div>)}
                  </div>
                )}
                <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                  <button type="button" className="k-btn-ivory motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => batchSubInputRef.current?.click()}>
                    选择多份字幕文件自动配对
                  </button>
                </div>
              </div>
            </CollapsibleRegion>

            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {(activeSeason?.episodes ?? []).map((ep) => {
                const insertedSp =
                  activeSeason.seasonNumber > 0
                    ? spList.find((sp) => sp.insertAfter?.season === activeSeason.seasonNumber && sp.insertAfter.episode === ep.episodeNumber)
                    : undefined;

                return (
                  <div key={ep.id} style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                    <article className="episode-row">
                      <div
                        className="episode-thumb"
                        style={{ background: `linear-gradient(145deg, ${work.posterTone[0]}, ${work.posterTone[1]})` }}
                        onClick={() => ep.hasMedia && navigate({ page: 'player', id: work.id, episodeId: ep.id, startSec: ep.progressSec })}
                      >
                        {(ep.stillUrl || work.backdropUrl) && <img src={ep.stillUrl || work.backdropUrl} alt={ep.title} loading="lazy" />}
                        <span className="k-mono" style={{ position: 'absolute', top: 8, left: 8, padding: '2px 7px', borderRadius: 5, background: 'rgba(0,0,0,0.7)', fontSize: 11.5 }}>
                          {ep.seasonNumber === 0 ? `SP${String(ep.episodeNumber).padStart(2, '0')}` : `E${String(ep.episodeNumber).padStart(2, '0')}`}
                        </span>
                        {ep.runtimeMin > 0 && (
                          <span className="k-nums" style={{ position: 'absolute', bottom: 8, right: 8, padding: '2px 6px', borderRadius: 5, background: 'rgba(0,0,0,0.7)', fontSize: 11.5 }}>
                            {ep.runtimeMin}m
                          </span>
                        )}
                      </div>

                      <div style={{ flex: 1, minWidth: 0, display: 'flex', flexDirection: 'column', gap: 6 }}>
                        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
                          <h3 style={{ fontSize: 15, fontWeight: 600 }}>{ep.title}</h3>
                          <span className={ep.hasMedia ? 'k-badge-spec' : 'k-badge-archive'}>{ep.specLabel}</span>
                          {ep.insertAfter && (
                            <span style={{ padding: '2px 8px', borderRadius: 6, background: 'var(--k-accent-soft)', color: 'var(--k-accent-text)', fontSize: 11.5 }}>
                              {ep.insertAfter.label}
                            </span>
                          )}
                        </div>
                        {ep.synopsis && <p style={{ fontSize: 13, color: 'var(--k-text-2)', lineHeight: 1.55 }}>{ep.synopsis}</p>}
                        <div style={{ display: 'flex', alignItems: 'center', gap: 12, flexWrap: 'wrap', paddingTop: 4 }}>
                          <button
                            type="button"
                            className="motion-press"
                            style={{
                              height: 30,
                              padding: '0 12px',
                              borderRadius: 999,
                              fontSize: 12,
                              fontWeight: 500,
                              display: 'inline-flex',
                              alignItems: 'center',
                              gap: 5,
                              background: ep.watched ? 'var(--k-success-soft)' : 'rgba(255,255,255,0.07)',
                              color: ep.watched ? 'var(--k-success)' : 'var(--k-text-2)',
                            }}
                            onClick={() => void toggleEpisodeWatched(work.id, ep.id, !ep.watched)}
                          >
                            {ep.watched && <Check size={12} />}
                            {ep.watched ? '已看' : '标为已看'}
                          </button>

                          {ep.seasonNumber > 0 && !ep.watched && (
                            <button type="button" style={{ fontSize: 12, color: 'var(--k-text-2)' }} onClick={() => void markEpisodesUpTo(work.id, activeSeason.id, ep.episodeNumber)}>
                              标至此集已看
                            </button>
                          )}

                          <HalfStarRating value={ep.rating} size={14} onChange={(val) => void setEpisodeRating(work.id, ep.id, val)} />
                        </div>
                      </div>
                    </article>

                    {insertedSp && (
                      <div style={{ padding: '12px 16px', borderRadius: 'var(--k-radius-md)', background: 'rgba(217, 104, 70, 0.09)', border: '1px dashed rgba(217, 104, 70, 0.36)', display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
                        <div style={{ fontSize: 12.5, color: 'var(--k-text)' }}>
                          <span style={{ padding: '2px 7px', borderRadius: 5, background: 'var(--k-accent)', color: '#fff', fontSize: 11, fontWeight: 600, marginRight: 8 }}>Season 0 穿插提示</span>
                          <strong>{insertedSp.title}</strong> 推荐在本集之后顺路观看
                        </div>
                        {insertedSp.hasMedia && (
                          <button type="button" className="k-btn-ivory motion-press" style={{ height: 32, padding: '0 14px', fontSize: 12 }} onClick={() => navigate({ page: 'player', id: work.id, episodeId: insertedSp.id })}>
                            顺路播放 SP
                          </button>
                        )}
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        )}

        <div className="detail-grid">
          <div style={{ display: 'flex', flexDirection: 'column', gap: 32, minWidth: 0 }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
              <p style={{ fontSize: 14.5, color: 'var(--k-text-2)', lineHeight: 1.72 }}>{work.synopsis || '暂无剧情简介，可在管理菜单中就地编辑补充。'}</p>

              {work.hasMedia && targetMedia && (
                <div className="tech-spec-strip">
                  <div>
                    <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>
                      {work.kind === 'series' && targetEp
                        ? `视频流 (S${targetEp.seasonNumber}E${String(targetEp.episodeNumber).padStart(2, '0')})`
                        : '视频流'}
                    </div>
                    <div style={{ fontSize: 13, fontWeight: 500, marginTop: 4 }}>{targetMedia.videoCodec || targetMedia.resolution}</div>
                  </div>
                  <div>
                    <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>音轨 ({(targetMedia.audioTracks ?? []).length})</div>
                    <div className="k-truncate" style={{ fontSize: 13, fontWeight: 500, marginTop: 4 }}>
                      {(targetMedia.audioTracks ?? [])[0]?.label ?? '—'}
                    </div>
                  </div>
                  <div>
                    <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>字幕 ({(targetMedia.subtitles ?? []).length})</div>
                    <div className="k-truncate" style={{ fontSize: 13, fontWeight: 500, marginTop: 4 }}>
                      {(targetMedia.subtitles ?? []).length > 0 ? (targetMedia.subtitles ?? []).map((s) => s.format).slice(0, 3).join(' · ') : '暂无字幕'}
                    </div>
                  </div>
                  <div>
                    <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>默认播放策略</div>
                    <div style={{ fontSize: 13, fontWeight: 500, color: 'var(--k-success)', marginTop: 4 }}>
                      {targetMedia.reusableExportLabel ?? (targetMedia.playTier === 'L1' ? 'L1 原件直出' : targetMedia.playTier === 'L2' ? 'L2 无损重封装' : 'L3 RTX 3070 转码')}
                    </div>
                  </div>
                </div>
              )}
            </div>

              <div style={{ display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
                  <div>
                    <h2 className="section-title">本片高光剧照 ({workHighlights.length})</h2>
                    <p style={{ fontSize: 12, color: 'var(--k-text-3)', marginTop: 2 }}>
                      原画抽帧 + 自动 HDR→SDR 色调映射 · 勾选多张可生成电影台词拼接长图
                    </p>
                  </div>
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                    {workHighlights.length >= 2 && (
                      <button
                        type="button"
                        className="k-btn-glass motion-press"
                        style={{ height: 34, fontSize: 12.5, background: 'var(--k-accent-soft)', color: 'var(--k-accent-text)' }}
                        onClick={() => {
                          if (stitchFrames.length < 2) {
                            notify('请至少勾选 2 张高光剧照');
                            return;
                          }
                          setStitchOpen(true);
                        }}
                      >
                        <Sparkles size={13} /> 拼台词长图 ({stitchFrames.length})
                      </button>
                    )}
                    <button ref={mdBtnRef} type="button" className="k-btn-ghost motion-press" style={{ height: 34, fontSize: 12.5 }} onClick={() => setMdPopoverOpen((o) => !o)}>
                      导出笔记
                    </button>
                  </div>
                </div>

                {workHighlights.length === 0 ? (
                  <div style={{ padding: 28, borderRadius: 'var(--k-radius-md)', background: 'var(--k-surface)', textAlign: 'center', fontSize: 13, color: 'var(--k-text-3)' }}>
                    暂无本片高光，在播放器中按 N 键即可定格原画剧照与台词
                  </div>
                ) : (
                  <div className="highlights-grid" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))', gap: 16 }}>
                    {workHighlights.map((h) => {
                      const sel = selectedHlIds.includes(h.id);
                      return (
                        <article key={h.id} className="hl-still-card">
                          <div
                            className="hl-still-frame"
                            style={sel ? { boxShadow: '0 0 0 2px var(--k-accent), var(--k-shadow-card)' } : undefined}
                            onClick={() => navigate({ page: 'player', id: work.id, episodeId: h.episodeId, startSec: h.timestampSec })}
                          >
                            <img src={h.stillUrl} alt={h.quoteZh} />
                            <button
                              type="button"
                              aria-label="勾选加入台词长图"
                              onClick={(e) => {
                                e.stopPropagation();
                                toggleHlSelection(h.id);
                              }}
                              style={{ position: 'absolute', top: 9, left: 9, width: 24, height: 24, borderRadius: 6, background: sel ? 'var(--k-accent)' : 'rgba(8,10,14,0.68)', color: '#fff', display: 'inline-flex', alignItems: 'center', justifyContent: 'center', backdropFilter: 'blur(8px)' }}
                            >
                              {sel && <Check size={13} strokeWidth={3} />}
                            </button>
                            <span className="k-mono" style={{ position: 'absolute', top: 9, right: 9, padding: '2px 7px', borderRadius: 5, background: 'rgba(8,10,14,0.72)', color: 'var(--k-gold)', fontSize: 11.5 }}>
                              {fmtTime(h.timestampSec)}
                            </span>
                            {!h.burnSubtitle && h.quoteZh && (
                              <div className="hl-quote-overlay">
                                <div className="k-truncate" style={{ fontSize: 12.5, color: 'var(--k-quote-ink)' }}>{h.quoteZh}</div>
                              </div>
                            )}
                          </div>
                          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, fontSize: 12 }}>
                            <span className="k-truncate" style={{ color: 'var(--k-text-2)' }}>{h.note || h.quoteZh}</span>
                            {telemetry?.curioEnabled && (
                              <button
                                type="button"
                                style={{ color: 'var(--k-gold)', flexShrink: 0 }}
                                onClick={async () => {
                                  try {
                                    const r = await kinoApi.pushHighlightCurio(h.id);
                                    notify(r.message);
                                    if (!r.pushed && r.downloadUrl) {
                                      window.open(r.downloadUrl, '_blank');
                                    }
                                  } catch (e) {
                                    notify(e instanceof Error ? e.message : '转存 Curio 失败');
                                  }
                                }}
                              >
                                存 Curio
                              </button>
                            )}
                          </div>
                        </article>
                      );
                    })}
                  </div>
                )}
              </div>
            </div>

            <aside style={{ display: 'flex', flexDirection: 'column', gap: 18 }}>
              <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 14 }}>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between' }}>
                  <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>观影与多刷日志</h3>
                  <button type="button" style={{ fontSize: 12.5, color: 'var(--k-gold)', display: 'inline-flex', alignItems: 'center', gap: 4 }} onClick={() => setLogComposerOpen((o) => !o)}>
                    <Plus size={13} /> 补录
                  </button>
                </div>

                <CollapsibleRegion open={logComposerOpen}>
                  <div style={{ display: 'flex', flexDirection: 'column', gap: 10, paddingBottom: 12, borderBottom: '1px solid var(--k-hairline)' }}>
                    <input type="text" className="k-input" placeholder="记录本次重温感受…" value={logNote} onChange={(e) => setLogNote(e.target.value)} />
                    <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 8 }}>
                      <button type="button" className="k-btn-ghost" style={{ height: 32 }} onClick={() => setLogComposerOpen(false)}>取消</button>
                      <button
                        type="button"
                        className="k-btn-ivory motion-press"
                        style={{ height: 32, padding: '0 14px', fontSize: 12 }}
                        onClick={async () => {
                          await addWatchLog({
                            workId: work.id,
                            sourceType: work.hasMedia ? 'manual' : 'cinema',
                            rating: work.rating,
                            note: logNote.trim() || '完成一次观影记录。',
                          });
                          setLogNote('');
                          setLogComposerOpen(false);
                          setDetailRefreshTick((t) => t + 1);
                        }}
                      >
                        保存日志
                      </button>
                    </div>
                  </div>
                </CollapsibleRegion>

                <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
                  {workLogs.length === 0 ? (
                    <div style={{ fontSize: 12.5, color: 'var(--k-text-3)' }}>暂无完播日志</div>
                  ) : (
                    workLogs.map((l) => (
                      <div key={l.id} style={{ padding: 12, borderRadius: 'var(--k-radius-sm)', background: 'var(--k-surface-2)', display: 'flex', flexDirection: 'column', gap: 4 }}>
                        <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12.5 }}>
                          <span>
                            <strong>{l.roundLabel}</strong> <span className="k-mono" style={{ color: 'var(--k-text-3)', marginLeft: 4 }}>{l.date}</span>
                          </span>
                          {l.rating != null && <span style={{ color: 'var(--k-gold)' }}>★ {l.rating.toFixed(1)}</span>}
                        </div>
                        <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>{l.sourceLabel}</div>
                        {l.note && <p style={{ fontSize: 12.5, color: 'var(--k-text-2)', lineHeight: 1.55, marginTop: 2 }}>{l.note}</p>}
                      </div>
                    ))
                  )}
                </div>
              </div>

              {workCollections.length > 0 && (
                <div style={{ padding: 20, borderRadius: 'var(--k-radius-lg)', background: 'var(--k-surface)', display: 'flex', flexDirection: 'column', gap: 12 }}>
                  <h3 style={{ fontSize: 14.5, fontWeight: 600 }}>所属合集</h3>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8 }}>
                    {workCollections.map((c) => (
                      <button key={c.id} type="button" className="preset-chip" onClick={() => navigate({ page: 'collection', id: c.id })}>
                        {c.name}
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </aside>
        </div>
      </div>

      {/* L2 External Player 12h Signed Direct Link Popover */}
      <AnchoredPopover open={extOpen} onClose={() => setExtOpen(false)} anchorRef={extBtnRef} align="left" width={340} sheetTitle="外部播放器 · 12h 签名直链">
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div style={{ padding: 11, borderRadius: 10, background: 'var(--k-surface-2)', fontSize: 12 }}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <strong style={{ color: 'var(--k-text)' }}>入口：{extInfo?.gateway ?? telemetry?.gateway ?? 'nas LAN'}</strong>
              <span style={{ color: extInfo?.isPublic ? 'var(--k-gold)' : 'var(--k-success)', fontSize: 11.5 }}>
                {extInfo?.isPublic ? '公网注意带宽' : '局域网直连'}
              </span>
            </div>
            <div style={{ color: 'var(--k-text-3)', marginTop: 3 }}>
              {work.kind === 'series' && targetEp ? `S${targetEp.seasonNumber}E${String(targetEp.episodeNumber).padStart(2, '0')} · ` : ''}
              原画 {(extInfo?.bitrateMbps || targetMedia?.bitrateMbps || 0).toFixed(1)} Mbps · 自动附带当前外挂字幕签名链
            </div>
          </div>

          {extLoading ? (
            <div style={{ padding: 14, textAlign: 'center', fontSize: 12.5, color: 'var(--k-text-3)' }}>正在签发 12h 单文件签名令牌…</div>
          ) : extInfo ? (
            <div className="k-menu-list">
              <a href={extInfo.protocols.iina} className="k-menu-item" style={{ textDecoration: 'none' }} onClick={() => setExtOpen(false)}>
                <span>在 IINA 中打开</span>
                <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>iina:// 含字幕</span>
              </a>
              <a href={extInfo.protocols.infuse} className="k-menu-item" style={{ textDecoration: 'none' }} onClick={() => setExtOpen(false)}>
                <span>在 Infuse 中打开</span>
                <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>x-callback-url</span>
              </a>
              <a href={extInfo.protocols.potplayer} className="k-menu-item" style={{ textDecoration: 'none' }} onClick={() => setExtOpen(false)}>
                <span>在 PotPlayer 中打开</span>
                <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>potplayer://</span>
              </a>
              <a href={extInfo.m3uUrl} className="k-menu-item" style={{ textDecoration: 'none' }} onClick={() => setExtOpen(false)}>
                <span>下载 .m3u 播放列表</span>
                <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>mpv · VLC</span>
              </a>
              <button
                type="button"
                className="k-menu-item"
                onClick={() => {
                  navigator.clipboard?.writeText(extInfo.mediaUrl).catch(() => {});
                  setExtOpen(false);
                  notify('已复制 12h 原画签名直链');
                }}
              >
                <span>复制原画签名直链 URL</span>
                <span className="k-mono" style={{ fontSize: 11, color: 'var(--k-text-3)' }}>{extInfo.token.shortCode}</span>
              </button>
            </div>
          ) : null}

          <button
            type="button"
            style={{ padding: '9px 12px', borderRadius: 10, border: '1px dashed var(--k-gold-border)', color: 'var(--k-gold)', fontSize: 12, textAlign: 'center' }}
            onClick={async () => {
              setExtOpen(false);
              await addWatchLog({
                workId: work.id,
                episodeId: work.kind === 'series' ? targetEp?.id : undefined,
                scope: work.kind === 'series' ? 'episode' : 'work',
                sourceType: 'external',
                sourceLabel: '外部播放器 · 快捷已看回填',
                rating: work.rating,
                note:
                  work.kind === 'series' && targetEp
                    ? `使用外部播放器看完 S${targetEp.seasonNumber}E${String(targetEp.episodeNumber).padStart(2, '0')} 后一键回填。`
                    : '使用外部播放器看完后一键回填。',
              });
              setDetailRefreshTick((t) => t + 1);
            }}
          >
            ✓ 已用外部播放器看完 → 一键标已看写日志
          </button>
        </div>
      </AnchoredPopover>

      {/* L2 Offline Export Popover */}
      <AnchoredPopover open={exportOpen} onClose={() => setExportOpen(false)} anchorRef={exportBtnRef} align="left" width={340} sheetTitle="RTX 3070 离线轻量导出">
        <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
          <p style={{ fontSize: 12, color: 'var(--k-text-2)', lineHeight: 1.55 }}>
            无硬烧字幕的轻量 MP4 同时可供 vps / ali 公网在线播放 L1 零转码直接复用（保留 7 天）。
          </p>
          {exportAudioTracks.length > 1 && (
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--k-text-3)' }}>
              <span>导出音轨</span>
              <select
                className="k-input"
                style={{ height: 34, fontSize: 12.5, padding: '0 10px' }}
                value={exportAudioId}
                onChange={(e) => setExportAudioId(e.target.value)}
              >
                {exportAudioTracks.map((a) => (
                  <option key={a.id} value={a.id}>
                    {a.label} ({a.codec} · {a.channels})
                  </option>
                ))}
              </select>
            </label>
          )}
          <div style={{ display: 'grid', gridTemplateColumns: exportSubMode !== 'none' && (exportSubMode === 'soft' ? exportTextSubs.length : exportAllSubs.length) > 0 ? '110px 1fr' : '1fr', gap: 8 }}>
            <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--k-text-3)' }}>
              <span>字幕处理</span>
              <select
                className="k-input"
                style={{ height: 34, fontSize: 12.5, padding: '0 10px' }}
                value={exportSubMode}
                onChange={(e) => {
                  const next = e.target.value as 'none' | 'soft' | 'burn';
                  setExportSubMode(next);
                  if (next === 'soft') {
                    if (!exportTextSubs.some((s) => s.id === exportSubId)) {
                      setExportSubId(exportTextSubs[0]?.id ?? '');
                    }
                  } else if (next === 'burn') {
                    if (!exportAllSubs.some((s) => s.id === exportSubId)) {
                      setExportSubId(exportAllSubs[0]?.id ?? '');
                    }
                  }
                }}
              >
                <option value="none">不封装字幕</option>
                <option value="soft" disabled={exportTextSubs.length === 0}>软字幕</option>
                <option value="burn" disabled={exportAllSubs.length === 0}>硬烧字幕</option>
              </select>
            </label>
            {exportSubMode !== 'none' && (exportSubMode === 'soft' ? exportTextSubs : exportAllSubs).length > 0 && (
              <label style={{ display: 'flex', flexDirection: 'column', gap: 4, fontSize: 11.5, color: 'var(--k-text-3)', minWidth: 0 }}>
                <span>选择字幕轨</span>
                <select
                  className="k-input"
                  style={{ height: 34, fontSize: 12.5, padding: '0 10px' }}
                  value={exportSubId}
                  onChange={(e) => setExportSubId(e.target.value)}
                >
                  {(exportSubMode === 'soft' ? exportTextSubs : exportAllSubs).map((s) => (
                    <option key={s.id} value={s.id}>
                      {s.label} ({s.format})
                    </option>
                  ))}
                </select>
              </label>
            )}
          </div>
          <div className="k-menu-list">
            <button
              type="button"
              className="k-menu-item"
              onClick={async () => {
                const subPool = exportSubMode === 'soft' ? exportTextSubs : exportAllSubs;
                const resolvedSubId =
                  exportSubMode === 'none'
                    ? undefined
                    : subPool.find((s) => s.id === exportSubId)?.id ?? subPool[0]?.id;
                const mode = exportSubMode !== 'none' && !resolvedSubId ? 'none' : exportSubMode;
                await submitExportTask(
                  work.id,
                  '1080p_5m',
                  mode,
                  resolvedSubId,
                  work.kind === 'series' ? targetEp?.id : undefined,
                  exportAudioId || undefined,
                );
                setExportOpen(false);
              }}
            >
              <div>
                <div style={{ fontWeight: 600 }}>1080p · 5 Mbps</div>
                <div style={{ fontSize: 11.5, color: exportSubMode === 'burn' ? 'var(--k-text-3)' : 'var(--k-success)' }}>
                  {exportSubMode === 'burn' ? '含硬烧字幕（仅离线下载）' : '公网 L1 零转码可复用'}
                </div>
              </div>
              <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>提交</span>
            </button>
            <button
              type="button"
              className="k-menu-item"
              onClick={async () => {
                const subPool = exportSubMode === 'soft' ? exportTextSubs : exportAllSubs;
                const resolvedSubId =
                  exportSubMode === 'none'
                    ? undefined
                    : subPool.find((s) => s.id === exportSubId)?.id ?? subPool[0]?.id;
                const mode = exportSubMode !== 'none' && !resolvedSubId ? 'none' : exportSubMode;
                await submitExportTask(
                  work.id,
                  '720p_2.5m',
                  mode,
                  resolvedSubId,
                  work.kind === 'series' ? targetEp?.id : undefined,
                  exportAudioId || undefined,
                );
                setExportOpen(false);
              }}
            >
              <div>
                <div style={{ fontWeight: 600 }}>720p · 2.5 Mbps (手机离线)</div>
                <div style={{ fontSize: 11.5, color: exportSubMode === 'burn' ? 'var(--k-text-3)' : 'var(--k-success)' }}>
                  {exportSubMode === 'burn' ? '含硬烧字幕（仅离线下载）' : '公网 L1 零转码可复用'}
                </div>
              </div>
              <span style={{ fontSize: 12, color: 'var(--k-text-3)' }}>提交</span>
            </button>
            {targetMedia && (
              <a
                href={`${API_PREFIX}/api/playback/direct/${encodeURIComponent(targetMedia.mediaId)}?download=1`}
                className="k-menu-item"
                style={{ textDecoration: 'none' }}
                onClick={() => setExportOpen(false)}
              >
                <div>
                  <div style={{ fontWeight: 500 }}>
                    {work.kind === 'series' && targetEp
                      ? `直接下载 S${targetEp.seasonNumber}E${String(targetEp.episodeNumber).padStart(2, '0')} 原件`
                      : '直接下载原始视频原件'}
                  </div>
                  <div style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>{targetMedia.fileSizeGB.toFixed(2)} GB</div>
                </div>
                <Download size={13} />
              </a>
            )}
          </div>
        </div>
      </AnchoredPopover>

      <AnchoredPopover open={moreOpen} onClose={() => setMoreOpen(false)} anchorRef={moreBtnRef} align="left" width={290} sheetTitle="作品与原件管理">
        <div className="k-menu-list">
          <button
            type="button"
            className="k-menu-item"
            onClick={() => {
              navigator.clipboard?.writeText(work.id).catch(() => {});
              setCopiedId(true);
              window.setTimeout(() => setCopiedId(false), 1800);
              notify(`已复制条目 ID：${work.id}（可交给 Agent 精准定位补片/补字幕）`);
            }}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}><Copy size={14} /> 复制条目 ID</span>
            <BlurSwap swapKey={copiedId ? 'done' : work.id}>
              <span className="k-mono" style={{ fontSize: 12, color: copiedId ? 'var(--k-success)' : 'var(--k-text-3)' }}>
                {copiedId ? '已复制' : work.id}
              </span>
            </BlurSwap>
          </button>
          <button
            type="button"
            className="k-menu-item"
            onClick={() => {
              setMoreOpen(false);
              setMetaEditorOpen(true);
            }}
          >
            <span>编辑元数据、封面与外挂字幕</span>
          </button>
          {work.hasMedia && (
            <>
              <button
                type="button"
                className="k-menu-item"
                onClick={() => {
                  setMoreOpen(false);
                  navigate({
                    page: 'ops',
                    opsTab: 'upload',
                    opsTargetWorkId: work.id,
                    opsReplace: true,
                  });
                }}
              >
                <span>显式替换视频原件</span>
                <span style={{ fontSize: 11.5, color: 'var(--k-text-3)' }}>保留笔记</span>
              </button>
              <button type="button" className="k-menu-item is-danger" onClick={() => { setMoreOpen(false); setReleaseConfirmOpen(true); }}>
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}><HardDriveDownload size={14} /> 释放片源（转仅档案）</span>
                <span className="k-mono" style={{ fontSize: 12 }}>{(work.totalSizeGB || work.media?.fileSizeGB || 0).toFixed(1)}G</span>
              </button>
            </>
          )}
        </div>
      </AnchoredPopover>

      <AnchoredPopover open={mdPopoverOpen} onClose={() => setMdPopoverOpen(false)} anchorRef={mdBtnRef} align="right" width={260} sheetTitle="导出单片笔记与高光">
        <div className="k-menu-list">
          {telemetry?.yuyanEnabled && (
            <button type="button" className="k-menu-item" onClick={() => void handlePushYuyan()}>
              <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}><Send size={14} color="var(--k-gold)" /> 发送到本机 Yuyan 草稿</span>
            </button>
          )}
          <a href={kinoApi.workMarkdownExportUrl(work.id)} className="k-menu-item" style={{ textDecoration: 'none' }} onClick={() => setMdPopoverOpen(false)}>
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: 7 }}><Download size={14} /> 下载 Markdown + 原画图集 ZIP</span>
          </a>
        </div>
      </AnchoredPopover>

      <DialogueStitchDialog open={stitchOpen} onClose={() => setStitchOpen(false)} workTitle={work.title} frames={stitchFrames} />

      <WorkbenchDialog open={releaseConfirmOpen} onClose={() => setReleaseConfirmOpen(false)}>
        <div style={{ padding: 24, display: 'flex', flexDirection: 'column', gap: 16 }}>
          <h3 style={{ fontSize: 16, fontWeight: 600 }}>释放《{work.title}》片源（转为仅档案）</h3>
          <p style={{ fontSize: 13, color: 'var(--k-text-2)', lineHeight: 1.65 }}>
            底层原件（<strong className="k-nums" style={{ color: '#fff' }}>{(work.totalSizeGB || work.media?.fileSizeGB || 0).toFixed(2)} GB</strong>）将先移入回收站保留 14 天，全部评分、多刷日志、原画高光与外挂字幕完整保留。
          </p>
          <div style={{ display: 'flex', justifyContent: 'flex-end', gap: 10 }}>
            <button type="button" className="k-btn-ghost" onClick={() => setReleaseConfirmOpen(false)}>取消</button>
            <button
              type="button"
              className="k-btn-danger-solid motion-press"
              onClick={async () => {
                await releaseWorkMedia([work.id]);
                await refreshAll();
                const fresh = await refreshWork(work.id);
                if (fresh) setDetailWork(fresh);
                setReleaseConfirmOpen(false);
              }}
            >
              确认释放片源
            </button>
          </div>
        </div>
      </WorkbenchDialog>
    </div>
  );
}
