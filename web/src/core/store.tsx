import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { kinoApi } from '../api/client';
import type {
  BackgroundJob,
  Collection,
  ExportTask,
  ExternalToken,
  FontItem,
  Highlight,
  Person,
  RouteState,
  SystemTelemetry,
  TrashItem,
  WatchLog,
  WatchStatus,
  Work,
} from '../types';

export interface ToastMessage {
  id: number;
  text: string;
  undoLabel?: string;
  onUndo?: () => void;
}

interface KinoStoreValue {
  route: RouteState;
  navigate: (next: RouteState) => void;
  goBack: () => void;
  loading: boolean;
  works: Work[];
  persons: Person[];
  collections: Collection[];
  logs: WatchLog[];
  highlights: Highlight[];
  exports: ExportTask[];
  tokens: ExternalToken[];
  trash: TrashItem[];
  fonts: FontItem[];
  jobs: BackgroundJob[];
  telemetry: SystemTelemetry | null;
  toast: ToastMessage | null;
  notify: (text: string, undo?: { label: string; action: () => void }) => void;
  dismissToast: () => void;
  refreshAll: () => Promise<void>;
  refreshWork: (workId: string) => Promise<Work | null>;
  refreshOps: () => Promise<void>;
  // Work & Episode Mutations
  createWork: (payload: Record<string, unknown>) => Promise<Work | null>;
  setWorkStatus: (workId: string, status: WatchStatus) => Promise<void>;
  setWorkRating: (workId: string, rating: number) => Promise<void>;
  updateWorkMetadata: (workId: string, patch: Record<string, unknown>) => Promise<void>;
  setSeasonRating: (workId: string, seasonId: string, seasonNum: number, rating: number) => Promise<void>;
  removeFromContinue: (workId: string) => Promise<void>;
  releaseWorkMedia: (workIds: string[]) => Promise<void>;
  toggleEpisodeWatched: (workId: string, epId: string, nextWatched: boolean) => Promise<void>;
  markEpisodesUpTo: (workId: string, seasonId: string, epNum: number) => Promise<void>;
  markSeasonWatched: (workId: string, seasonId: string, seasonNum: number) => Promise<void>;
  setEpisodeRating: (workId: string, epId: string, rating: number) => Promise<void>;
  batchAddTag: (workIds: string[], tag: string) => Promise<void>;
  batchAddToCollection: (workIds: string[], colId: string) => Promise<void>;
  batchRetryPrep: (workIds: string[]) => Promise<void>;
  // Collections & Persons
  createCollection: (name: string, kind: 'ordered' | 'curated', description: string) => Promise<void>;
  reorderCollectionItem: (colId: string, workId: string, dir: -1 | 1) => Promise<void>;
  mergeDuplicatePerson: (targetPersonId: string, sourcePersonId: string) => Promise<void>;
  // Diary & Highlights
  addWatchLog: (entry: Record<string, unknown>) => Promise<void>;
  updateHighlightNote: (id: string, note: string, starred?: boolean, burnSubtitle?: boolean) => Promise<void>;
  // Exports, Tokens, Trash
  submitExportTask: (workId: string, profile: string, subMode?: string, subtitleId?: string, episodeId?: string, audioTrackId?: string) => Promise<void>;
  deleteExportTask: (exportId: string) => Promise<void>;
  revokeAllTokens: () => Promise<void>;
  restoreTrashItem: (trashId: string) => Promise<void>;
  emptyTrash: () => Promise<void>;
  // Command Palette & Global Roll Modal
  commandOpen: boolean;
  setCommandOpen: (open: boolean) => void;
  rollPool: Work[] | null;
  openRoll: (pool: Work[]) => void;
  closeRoll: () => void;
}

const KinoStoreContext = createContext<KinoStoreValue | null>(null);

function parseHashRoute(): RouteState {
  if (typeof window === 'undefined') return { page: 'home' };
  const raw = window.location.hash.replace(/^#\/?/, '').trim();
  if (!raw) return { page: 'home' };
  const [pathPart, queryPart] = raw.split('?');
  const [seg, id] = pathPart.split('/');
  const valid = new Set(['home', 'library', 'collections', 'collection', 'person', 'detail', 'player', 'diary', 'highlights', 'ops']);
  if (!valid.has(seg)) return { page: 'home' };
  const sp = new URLSearchParams(queryPart ?? '');
  const ep = sp.get('ep') || undefined;
  const tRaw = sp.get('t');
  const startSec = tRaw != null && Number.isFinite(Number(tRaw)) ? Number(tRaw) : undefined;
  const tabRaw = sp.get('tab');
  const validOpsTabs = new Set(['import', 'upload', 'tasks', 'storage', 'trash']);
  const opsTab = tabRaw && validOpsTabs.has(tabRaw) ? (tabRaw as RouteState['opsTab']) : undefined;
  const opsTargetWorkId = sp.get('workId') || undefined;
  const opsReplace = sp.get('replace') === '1' ? true : undefined;
  return {
    page: seg as RouteState['page'],
    id: id ? decodeURIComponent(id) : undefined,
    episodeId: ep,
    startSec,
    opsTab,
    opsTargetWorkId,
    opsReplace,
  };
}

function serializeHashRoute(r: RouteState): string {
  if (r.page === 'home') return '#/';
  let out = r.id ? `#/${r.page}/${encodeURIComponent(r.id)}` : `#/${r.page}`;
  const sp = new URLSearchParams();
  if (r.episodeId) sp.set('ep', r.episodeId);
  if (r.startSec != null && r.startSec > 0) sp.set('t', String(Math.floor(r.startSec)));
  if (r.page === 'ops') {
    if (r.opsTab) sp.set('tab', r.opsTab);
    if (r.opsTargetWorkId) sp.set('workId', r.opsTargetWorkId);
    if (r.opsReplace) sp.set('replace', '1');
  }
  const qs = sp.toString();
  if (qs) out += `?${qs}`;
  return out;
}

export function KinoStoreProvider({ children }: { children: ReactNode }) {
  const [route, setRoute] = useState<RouteState>(parseHashRoute);
  const routeRef = useRef<RouteState>(route);
  routeRef.current = route;
  const historyRef = useRef<RouteState[]>([]);

  useEffect(() => {
    const onHash = () => {
      const next = parseHashRoute();
      routeRef.current = next;
      setRoute(next);
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const [loading, setLoading] = useState(true);
  const [works, setWorks] = useState<Work[]>([]);
  const [persons, setPersons] = useState<Person[]>([]);
  const [collections, setCollections] = useState<Collection[]>([]);
  const [logs, setLogs] = useState<WatchLog[]>([]);
  const [highlights, setHighlights] = useState<Highlight[]>([]);
  const [exports, setExports] = useState<ExportTask[]>([]);
  const [tokens, setTokens] = useState<ExternalToken[]>([]);
  const [trash, setTrash] = useState<TrashItem[]>([]);
  const [fonts, setFonts] = useState<FontItem[]>([]);
  const [jobs, setJobs] = useState<BackgroundJob[]>([]);
  const [telemetry, setTelemetry] = useState<SystemTelemetry | null>(null);

  const [toast, setToast] = useState<ToastMessage | null>(null);
  const toastTimerRef = useRef<number | null>(null);

  const [commandOpen, setCommandOpen] = useState(false);
  const [rollPool, setRollPool] = useState<Work[] | null>(null);

  const notify = useCallback((text: string, undo?: { label: string; action: () => void }) => {
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    setToast({ id: Date.now(), text, undoLabel: undo?.label, onUndo: undo?.action });
    toastTimerRef.current = window.setTimeout(() => setToast(null), 4600);
  }, []);

  const dismissToast = useCallback(() => setToast(null), []);

  const refreshOps = useCallback(async () => {
    try {
      const [expRes, tokRes, trRes, fntRes, jobRes, telRes] = await Promise.all([
        kinoApi.listExports(),
        kinoApi.listExternalTokens(),
        kinoApi.listTrash(),
        kinoApi.listFonts(),
        kinoApi.listJobs(),
        kinoApi.getTelemetry(),
      ]);
      setExports(expRes.exports ?? []);
      setTokens(tokRes.tokens ?? []);
      setTrash(trRes.items ?? []);
      setFonts(fntRes.fonts ?? []);
      setJobs(jobRes.jobs ?? []);
      setTelemetry(telRes);
    } catch {
      // Keep existing rendered state on transient errors
    }
  }, []);

  const refreshAll = useCallback(async () => {
    try {
      const [wRes, pRes, cRes, lRes, hRes] = await Promise.all([
        kinoApi.listWorks({ sort: 'recent' }),
        kinoApi.listPersons(),
        kinoApi.listCollections(),
        kinoApi.listLogs(),
        kinoApi.listHighlights(),
      ]);
      setWorks(wRes.works ?? []);
      setPersons(pRes.persons ?? []);
      setCollections(cRes.collections ?? []);
      setLogs(lRes.logs ?? []);
      setHighlights(hRes.highlights ?? []);
      await refreshOps();
    } catch (e) {
      notify(e instanceof Error ? e.message : '加载片库数据失败');
    } finally {
      setLoading(false);
    }
  }, [notify, refreshOps]);

  const refreshWork = useCallback(async (workId: string): Promise<Work | null> => {
    try {
      const res = await kinoApi.getWorkDetail(workId);
      setWorks((prev) => {
        const exists = prev.some((w) => w.id === workId);
        return exists ? prev.map((w) => (w.id === workId ? res.work : w)) : [res.work, ...prev];
      });
      return res.work;
    } catch {
      return null;
    }
  }, []);

  useEffect(() => {
    void refreshAll();
  }, [refreshAll]);

  const navigate = useCallback((next: RouteState) => {
    const prev = routeRef.current;
    if (prev.page !== next.page || prev.id !== next.id || prev.episodeId !== next.episodeId) {
      historyRef.current = [...historyRef.current.slice(-15), prev];
    }
    routeRef.current = next;
    setRoute(next);
    const targetHash = serializeHashRoute(next);
    if (window.location.hash !== targetHash) {
      window.history.pushState(null, '', targetHash);
    }
    window.scrollTo({ top: 0, behavior: 'instant' as ScrollBehavior });
  }, []);

  const goBack = useCallback(() => {
    const prev = historyRef.current.pop();
    const target = prev ?? { page: 'home' };
    routeRef.current = target;
    setRoute(target);
    window.history.replaceState(null, '', serializeHashRoute(target));
  }, []);

  const createWork = useCallback(
    async (payload: Record<string, unknown>) => {
      try {
        const created = await kinoApi.createWork(payload);
        setWorks((prev) => [created, ...prev]);
        void refreshOps();
        notify(`已建档：《${created.title}》`);
        return created;
      } catch (e) {
        notify(e instanceof Error ? e.message : '创建作品失败');
        return null;
      }
    },
    [notify, refreshOps],
  );

  const setWorkStatus = useCallback(
    async (workId: string, status: WatchStatus) => {
      const labels: Record<WatchStatus, string> = { want: '想看', watching: '在看', watched: '已看', dropped: '搁置' };
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, status } : w)));
      try {
        const updated = await kinoApi.patchWork(workId, { status });
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify(`观影状态已更新为「${labels[status]}」`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '更新状态失败');
        void refreshAll();
      }
    },
    [notify, refreshAll],
  );

  const setWorkRating = useCallback(
    async (workId: string, rating: number) => {
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, rating } : w)));
      try {
        const updated = await kinoApi.patchWork(workId, { rating });
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify(`已保存个人评分：★ ${rating.toFixed(1)}`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '保存评分失败');
      }
    },
    [notify],
  );

  const updateWorkMetadata = useCallback(
    async (workId: string, patch: Record<string, unknown>) => {
      try {
        const updated = await kinoApi.patchWork(workId, patch);
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify('作品元数据已就地保存');
      } catch (e) {
        notify(e instanceof Error ? e.message : '保存元数据失败');
      }
    },
    [notify],
  );

  const setSeasonRating = useCallback(
    async (workId: string, seasonId: string, seasonNum: number, rating: number) => {
      try {
        const updated = await kinoApi.patchSeason(seasonId, { rating });
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify(`第 ${seasonNum === 0 ? '0 (特别篇)' : seasonNum} 季评分已保存：★ ${rating.toFixed(1)}`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '保存单季评分失败');
      }
    },
    [notify],
  );

  const removeFromContinue = useCallback(
    async (workId: string) => {
      const target = works.find((w) => w.id === workId);
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, hiddenFromContinue: true } : w)));
      try {
        await kinoApi.patchWork(workId, { hiddenFromContinue: true });
        notify(`已将《${target?.title ?? ''}》移出继续观看（保留观看历史）`, {
          label: '撤销',
          action: () => {
            setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, hiddenFromContinue: false } : w)));
            void kinoApi.patchWork(workId, { hiddenFromContinue: false });
            dismissToast();
          },
        });
      } catch (e) {
        notify(e instanceof Error ? e.message : '操作失败');
      }
    },
    [works, notify, dismissToast],
  );

  const releaseWorkMedia = useCallback(
    async (workIds: string[]) => {
      try {
        const res = await kinoApi.batchWorks(workIds, 'release_media');
        await refreshAll();
        notify(`已释放 ${(res.freedGB ?? 0).toFixed(1)} GB 原件至回收站，条目转为「仅档案」`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '释放片源失败');
      }
    },
    [notify, refreshAll],
  );

  const toggleEpisodeWatched = useCallback(
    async (workId: string, epId: string, nextWatched: boolean) => {
      try {
        const updated = await kinoApi.patchEpisode(epId, { watched: nextWatched });
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
      } catch (e) {
        notify(e instanceof Error ? e.message : '更新单集状态失败');
      }
    },
    [notify],
  );

  const markEpisodesUpTo = useCallback(
    async (workId: string, seasonId: string, epNum: number) => {
      try {
        const updated = await kinoApi.markEpisodesUpTo(seasonId, epNum);
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify(`已将本季第 1 集至 E${epNum} 全部标为已看`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '标记失败');
      }
    },
    [notify],
  );

  const markSeasonWatched = useCallback(
    async (workId: string, seasonId: string, seasonNum: number) => {
      try {
        const updated = await kinoApi.markSeasonWatched(seasonId, true);
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify(`已将第 ${seasonNum} 季全部正片集标为已看`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '标整季已看失败');
      }
    },
    [notify],
  );

  const setEpisodeRating = useCallback(
    async (workId: string, epId: string, rating: number) => {
      try {
        const updated = await kinoApi.patchEpisode(epId, { rating });
        setWorks((prev) => prev.map((w) => (w.id === workId ? updated : w)));
        notify(`单集评分已保存：★ ${rating.toFixed(1)}`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '保存单集评分失败');
      }
    },
    [notify],
  );

  const batchAddTag = useCallback(
    async (workIds: string[], tag: string) => {
      try {
        await kinoApi.batchWorks(workIds, 'add_tag', tag);
        await refreshAll();
        notify(`已为 ${workIds.length} 部作品添加标签「#${tag}」`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '批量打标签失败');
      }
    },
    [notify, refreshAll],
  );

  const batchAddToCollection = useCallback(
    async (workIds: string[], colId: string) => {
      try {
        await kinoApi.batchWorks(workIds, 'add_collection', colId);
        await refreshAll();
        const target = collections.find((c) => c.id === colId);
        notify(`已将 ${workIds.length} 部作品加入「${target?.name ?? '合集'}」`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '加入合集失败');
      }
    },
    [collections, notify, refreshAll],
  );

  const batchRetryPrep = useCallback(
    async (workIds: string[]) => {
      try {
        const res = await kinoApi.batchWorks(workIds, 'retry_prep');
        void refreshOps();
        notify(`已将 ${res.queued ?? workIds.length} 项媒体重新入队预处理`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '重跑预处理失败');
      }
    },
    [notify, refreshOps],
  );

  const createCollection = useCallback(
    async (name: string, kind: 'ordered' | 'curated', description: string) => {
      try {
        const col = await kinoApi.createCollection(name, kind, description);
        setCollections((prev) => [col, ...prev]);
        notify(`已创建${kind === 'ordered' ? '有序系列' : '主题片单'}「${col.name}」`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '创建合集失败');
      }
    },
    [notify],
  );

  const reorderCollectionItem = useCallback(
    async (colId: string, workId: string, dir: -1 | 1) => {
      const target = collections.find((c) => c.id === colId);
      if (!target) return;
      const idx = target.workIds.indexOf(workId);
      const nextIdx = idx + dir;
      if (idx < 0 || nextIdx < 0 || nextIdx >= target.workIds.length) return;
      const copy = [...target.workIds];
      [copy[idx], copy[nextIdx]] = [copy[nextIdx], copy[idx]];
      setCollections((prev) => prev.map((c) => (c.id === colId ? { ...c, workIds: copy } : c)));
      try {
        await kinoApi.reorderCollection(colId, copy);
      } catch (e) {
        notify(e instanceof Error ? e.message : '重排失败');
        void refreshAll();
      }
    },
    [collections, notify, refreshAll],
  );

  const mergeDuplicatePerson = useCallback(
    async (targetPersonId: string, sourcePersonId: string) => {
      try {
        await kinoApi.mergePerson(targetPersonId, sourcePersonId);
        await refreshAll();
        notify('已完成原子合并：作品关联与别名已归拢至主影人档案');
      } catch (e) {
        notify(e instanceof Error ? e.message : '影人合并失败');
      }
    },
    [notify, refreshAll],
  );

  const addWatchLog = useCallback(
    async (entry: Record<string, unknown>) => {
      try {
        const created = await kinoApi.createLog(entry);
        setLogs((prev) => [created, ...prev]);
        await refreshAll();
        notify(`已写入观影时间线：《${created.workTitle}》`);
      } catch (e) {
        notify(e instanceof Error ? e.message : '保存观影日志失败');
      }
    },
    [notify, refreshAll],
  );

  const updateHighlightNote = useCallback(
    async (id: string, note: string, starred?: boolean, burnSubtitle?: boolean) => {
      try {
        const updated = await kinoApi.patchHighlight(id, { note, starred, burnSubtitle });
        setHighlights((prev) => prev.map((h) => (h.id === id ? updated : h)));
        notify('高光批注已就地保存');
      } catch (e) {
        notify(e instanceof Error ? e.message : '保存高光失败');
      }
    },
    [notify],
  );

  const submitExportTask = useCallback(
    async (workId: string, profile: string, subMode = 'soft', subtitleId?: string, episodeId?: string, audioTrackId?: string) => {
      try {
        await kinoApi.createExport({ workId, episodeId, profile, subMode, subtitleId, audioTrackId });
        await refreshOps();
        notify('已提交 RTX 3070 后台轻量导出任务（不抢占实时播放）');
      } catch (e) {
        notify(e instanceof Error ? e.message : '提交导出任务失败');
      }
    },
    [notify, refreshOps],
  );

  const deleteExportTask = useCallback(
    async (exportId: string) => {
      try {
        await kinoApi.deleteExport(exportId);
        await refreshOps();
        notify('已删除离线导出文件');
      } catch (e) {
        notify(e instanceof Error ? e.message : '删除导出失败');
      }
    },
    [notify, refreshOps],
  );

  const revokeAllTokens = useCallback(async () => {
    try {
      await kinoApi.revokeAllTokens();
      setTokens([]);
      notify('已吊销全部外部播放器 12h 签名直链令牌');
    } catch (e) {
      notify(e instanceof Error ? e.message : '吊销令牌失败');
    }
  }, [notify]);

  const restoreTrashItem = useCallback(
    async (trashId: string) => {
      try {
        await kinoApi.restoreTrash(trashId);
        await refreshAll();
        notify('已从回收站一键还原');
      } catch (e) {
        notify(e instanceof Error ? e.message : '还原失败');
      }
    },
    [notify, refreshAll],
  );

  const emptyTrash = useCallback(async () => {
    try {
      const res = await kinoApi.emptyTrash();
      await refreshAll();
      notify(`已物理清空回收站，释放 ${(res.freedGB ?? 0).toFixed(1)} GB nas 空间`);
    } catch (e) {
      notify(e instanceof Error ? e.message : '清空回收站失败');
    }
  }, [notify, refreshAll]);

  const value = useMemo<KinoStoreValue>(
    () => ({
      route,
      navigate,
      goBack,
      loading,
      works,
      persons,
      collections,
      logs,
      highlights,
      exports,
      tokens,
      trash,
      fonts,
      jobs,
      telemetry,
      toast,
      notify,
      dismissToast,
      refreshAll,
      refreshWork,
      refreshOps,
      createWork,
      setWorkStatus,
      setWorkRating,
      updateWorkMetadata,
      setSeasonRating,
      removeFromContinue,
      releaseWorkMedia,
      toggleEpisodeWatched,
      markEpisodesUpTo,
      markSeasonWatched,
      setEpisodeRating,
      batchAddTag,
      batchAddToCollection,
      batchRetryPrep,
      createCollection,
      reorderCollectionItem,
      mergeDuplicatePerson,
      addWatchLog,
      updateHighlightNote,
      submitExportTask,
      deleteExportTask,
      revokeAllTokens,
      restoreTrashItem,
      emptyTrash,
      commandOpen,
      setCommandOpen,
      rollPool,
      openRoll: (pool) => {
        const candidates = pool.length ? pool : works;
        if (candidates.length === 0) {
          notify('片库暂无可摇号作品');
          return;
        }
        setRollPool(candidates);
      },
      closeRoll: () => setRollPool(null),
    }),
    [
      route,
      navigate,
      goBack,
      loading,
      works,
      persons,
      collections,
      logs,
      highlights,
      exports,
      tokens,
      trash,
      fonts,
      jobs,
      telemetry,
      toast,
      notify,
      dismissToast,
      refreshAll,
      refreshWork,
      refreshOps,
      createWork,
      setWorkStatus,
      setWorkRating,
      updateWorkMetadata,
      setSeasonRating,
      removeFromContinue,
      releaseWorkMedia,
      toggleEpisodeWatched,
      markEpisodesUpTo,
      markSeasonWatched,
      setEpisodeRating,
      batchAddTag,
      batchAddToCollection,
      batchRetryPrep,
      createCollection,
      reorderCollectionItem,
      mergeDuplicatePerson,
      addWatchLog,
      updateHighlightNote,
      submitExportTask,
      deleteExportTask,
      revokeAllTokens,
      restoreTrashItem,
      emptyTrash,
      commandOpen,
      rollPool,
    ],
  );

  return <KinoStoreContext.Provider value={value}>{children}</KinoStoreContext.Provider>;
}

export function useKino(): KinoStoreValue {
  const ctx = useContext(KinoStoreContext);
  if (!ctx) throw new Error('useKino must be used inside KinoStoreProvider');
  return ctx;
}
