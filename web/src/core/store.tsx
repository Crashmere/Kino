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
import {
  INITIAL_COLLECTIONS,
  INITIAL_EXPORTS,
  INITIAL_HIGHLIGHTS,
  INITIAL_LOCAL_MOUNTS,
  INITIAL_LOGS,
  INITIAL_PERSONS,
  INITIAL_TOKENS,
  INITIAL_TRASH,
  INITIAL_WORKS,
  MERGED_DUPLICATE_WORKS,
} from '../data/mockData';
import type {
  Collection,
  ExportTask,
  ExternalToken,
  Highlight,
  LocalMountItem,
  Person,
  RouteState,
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
  works: Work[];
  persons: Person[];
  collections: Collection[];
  logs: WatchLog[];
  highlights: Highlight[];
  localMounts: LocalMountItem[];
  exports: ExportTask[];
  tokens: ExternalToken[];
  trash: TrashItem[];
  toast: ToastMessage | null;
  notify: (text: string, undo?: { label: string; action: () => void }) => void;
  dismissToast: () => void;
  // Work & Episode Mutations
  setWorkStatus: (workId: string, status: WatchStatus) => void;
  setWorkRating: (workId: string, rating: number) => void;
  updateWorkMetadata: (workId: string, patch: Partial<Pick<Work, 'title' | 'originalTitle' | 'sortTitle' | 'year' | 'synopsis' | 'tags'>>) => void;
  setSeasonRating: (workId: string, seasonNum: number, rating: number) => void;
  removeFromContinue: (workId: string) => void;
  releaseWorkMedia: (workIds: string[]) => void;
  toggleEpisodeWatched: (workId: string, seasonNum: number, epId: string) => void;
  markEpisodesUpTo: (workId: string, seasonNum: number, epNum: number) => void;
  markSeasonWatched: (workId: string, seasonNum: number) => void;
  setEpisodeRating: (workId: string, seasonNum: number, epId: string, rating: number) => void;
  updatePlaybackProgress: (workId: string, sec: number) => void;
  // Collections & Persons
  createCollection: (name: string, kind: 'ordered' | 'curated', description: string) => void;
  reorderCollectionItem: (colId: string, workId: string, dir: -1 | 1) => void;
  batchAddTag: (workIds: string[], tag: string) => void;
  batchAddToCollection: (workIds: string[], colId: string) => void;
  mergeDuplicatePerson: (personId: string) => void;
  // Diary & Highlights
  addWatchLog: (entry: Omit<WatchLog, 'id'>, createArchiveWork?: { title: string; year: number }) => void;
  addHighlight: (hl: Omit<Highlight, 'id' | 'createdAt'>) => void;
  updateHighlightNote: (id: string, note: string, starred?: boolean) => void;
  // Direct Import (Local / External Drive + Remote), Exports, Tokens, Trash
  importLocalMount: (mountId: string) => void;
  submitExportTask: (workId: string, profile: string, sizeGB: number) => void;
  revokeAllTokens: () => void;
  restoreTrashItem: (trashId: string) => void;
  emptyTrash: () => void;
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
  const [seg, id] = raw.split('/');
  const valid = new Set(['home', 'library', 'collections', 'collection', 'person', 'detail', 'player', 'diary', 'highlights', 'ops']);
  if (valid.has(seg)) {
    return { page: seg as RouteState['page'], id: id ? decodeURIComponent(id) : undefined };
  }
  return { page: 'home' };
}

function serializeHashRoute(r: RouteState): string {
  if (r.page === 'home') return '#/';
  return r.id ? `#/${r.page}/${encodeURIComponent(r.id)}` : `#/${r.page}`;
}

export function KinoStoreProvider({ children }: { children: ReactNode }) {
  const [route, setRoute] = useState<RouteState>(parseHashRoute);
  const historyRef = useRef<RouteState[]>([]);

  useEffect(() => {
    const onHash = () => {
      const next = parseHashRoute();
      setRoute((prev) => (prev.page === next.page && prev.id === next.id ? prev : next));
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  const [works, setWorks] = useState<Work[]>(INITIAL_WORKS);
  const [persons, setPersons] = useState<Person[]>(INITIAL_PERSONS);
  const [collections, setCollections] = useState<Collection[]>(INITIAL_COLLECTIONS);
  const [logs, setLogs] = useState<WatchLog[]>(INITIAL_LOGS);
  const [highlights, setHighlights] = useState<Highlight[]>(INITIAL_HIGHLIGHTS);
  const [localMounts, setLocalMounts] = useState<LocalMountItem[]>(INITIAL_LOCAL_MOUNTS);
  const [exports, setExports] = useState<ExportTask[]>(INITIAL_EXPORTS);
  const [tokens, setTokens] = useState<ExternalToken[]>(INITIAL_TOKENS);
  const [trash, setTrash] = useState<TrashItem[]>(INITIAL_TRASH);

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

  const navigate = useCallback((next: RouteState) => {
    setRoute((prev) => {
      if (prev.page !== next.page || prev.id !== next.id) {
        historyRef.current = [...historyRef.current.slice(-15), prev];
      }
      return next;
    });
    const targetHash = serializeHashRoute(next);
    if (window.location.hash !== targetHash) {
      window.history.pushState(null, '', targetHash);
    }
    window.scrollTo({ top: 0, behavior: 'instant' as ScrollBehavior });
  }, []);

  const goBack = useCallback(() => {
    const prev = historyRef.current.pop();
    const target = prev ?? { page: 'home' };
    setRoute(target);
    window.history.replaceState(null, '', serializeHashRoute(target));
  }, []);

  const setWorkStatus = useCallback(
    (workId: string, status: WatchStatus) => {
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, status } : w)));
      const labels: Record<WatchStatus, string> = { want: '想看', watching: '在看', watched: '已看', dropped: '搁置' };
      notify(`观影状态已更新为「${labels[status]}」`);
    },
    [notify],
  );

  const setWorkRating = useCallback(
    (workId: string, rating: number) => {
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, rating } : w)));
      notify(`已保存个人评分：★ ${rating.toFixed(1)}`);
    },
    [notify],
  );

  const updateWorkMetadata = useCallback(
    (
      workId: string,
      patch: Partial<Pick<Work, 'title' | 'originalTitle' | 'sortTitle' | 'year' | 'synopsis' | 'tags'>>,
    ) => {
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, ...patch } : w)));
      notify('作品元数据已就地保存');
    },
    [notify],
  );

  const setSeasonRating = useCallback(
    (workId: string, seasonNum: number, rating: number) => {
      setWorks((prev) =>
        prev.map((w) =>
          w.id !== workId || !w.seasons
            ? w
            : {
                ...w,
                seasons: w.seasons.map((s) => (s.seasonNumber === seasonNum ? { ...s, rating } : s)),
              },
        ),
      );
      notify(`第 ${seasonNum === 0 ? '0 (特别篇)' : seasonNum} 季评分已保存：★ ${rating.toFixed(1)}`);
    },
    [notify],
  );

  const removeFromContinue = useCallback(
    (workId: string) => {
      const target = works.find((w) => w.id === workId);
      setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, hiddenFromContinue: true } : w)));
      notify(`已将《${target?.title ?? ''}》移出继续观看（保留观看历史）`, {
        label: '撤销',
        action: () => {
          setWorks((prev) => prev.map((w) => (w.id === workId ? { ...w, hiddenFromContinue: false } : w)));
          dismissToast();
        },
      });
    },
    [works, notify, dismissToast],
  );

  const releaseWorkMedia = useCallback(
    (workIds: string[]) => {
      let totalFreed = 0;
      const newTrash: TrashItem[] = [];
      setWorks((prev) =>
        prev.map((w) => {
          if (!workIds.includes(w.id) || !w.hasMedia || !w.media) return w;
          totalFreed += w.media.fileSizeGB;
          newTrash.push({
            id: `tr_${Date.now()}_${w.id}`,
            title: `${w.title} · ${w.media.resolution} 原件（已转为仅档案）`,
            originNote: `原归属《${w.title}》· 评分、多刷日志、原画高光与外挂字幕全部保留`,
            sizeGB: w.media.fileSizeGB,
            daysLeft: 14,
            workId: w.id,
          });
          return { ...w, hasMedia: false, media: undefined, activeProgressSec: 0 };
        }),
      );
      if (newTrash.length > 0) {
        setTrash((prev) => [...newTrash, ...prev]);
        notify(`已释放 ${totalFreed.toFixed(1)} GB 原件至回收站，条目无缝转为「仅档案」`);
      }
    },
    [notify],
  );

  const toggleEpisodeWatched = useCallback((workId: string, seasonNum: number, epId: string) => {
    setWorks((prev) =>
      prev.map((w) => {
        if (w.id !== workId || !w.seasons) return w;
        return {
          ...w,
          seasons: w.seasons.map((s) =>
            s.seasonNumber !== seasonNum
              ? s
              : {
                  ...s,
                  episodes: s.episodes.map((ep) =>
                    ep.id === epId
                      ? { ...ep, watched: !ep.watched, watchCount: !ep.watched ? Math.max(1, ep.watchCount) : ep.watchCount }
                      : ep,
                  ),
                },
          ),
        };
      }),
    );
  }, []);

  const markEpisodesUpTo = useCallback(
    (workId: string, seasonNum: number, epNum: number) => {
      setWorks((prev) =>
        prev.map((w) => {
          if (w.id !== workId || !w.seasons) return w;
          return {
            ...w,
            seasons: w.seasons.map((s) =>
              s.seasonNumber !== seasonNum
                ? s
                : {
                    ...s,
                    episodes: s.episodes.map((ep) =>
                      ep.episodeNumber <= epNum ? { ...ep, watched: true, watchCount: Math.max(1, ep.watchCount) } : ep,
                    ),
                  },
            ),
          };
        }),
      );
      notify(`已将本季第 1 集至 E${epNum} 全部标为已看`);
    },
    [notify],
  );

  const markSeasonWatched = useCallback(
    (workId: string, seasonNum: number) => {
      setWorks((prev) =>
        prev.map((w) => {
          if (w.id !== workId || !w.seasons) return w;
          return {
            ...w,
            seasons: w.seasons.map((s) =>
              s.seasonNumber !== seasonNum
                ? s
                : {
                    ...s,
                    status: 'watched',
                    episodes: s.episodes.map((ep) => ({ ...ep, watched: true, watchCount: Math.max(1, ep.watchCount) })),
                  },
            ),
          };
        }),
      );
      notify(`已将第 ${seasonNum} 季全部正片集标为已看`);
    },
    [notify],
  );

  const setEpisodeRating = useCallback(
    (workId: string, seasonNum: number, epId: string, rating: number) => {
      setWorks((prev) =>
        prev.map((w) => {
          if (w.id !== workId || !w.seasons) return w;
          return {
            ...w,
            seasons: w.seasons.map((s) =>
              s.seasonNumber !== seasonNum
                ? s
                : {
                    ...s,
                    episodes: s.episodes.map((ep) => (ep.id === epId ? { ...ep, rating } : ep)),
                  },
            ),
          };
        }),
      );
      notify(`单集评分已保存：★ ${rating.toFixed(1)}`);
    },
    [notify],
  );

  const updatePlaybackProgress = useCallback((workId: string, sec: number) => {
    setWorks((prev) =>
      prev.map((w) => (w.id === workId ? { ...w, activeProgressSec: Math.round(sec), hiddenFromContinue: false } : w)),
    );
  }, []);

  const createCollection = useCallback(
    (name: string, kind: 'ordered' | 'curated', description: string) => {
      const id = `col_${Date.now()}`;
      setCollections((prev) => [{ id, name, kind, description, workIds: ['work_8f2a9c', 'work_2e8c10'] }, ...prev]);
      notify(`已创建${kind === 'ordered' ? '有序系列' : '主题片单'}「${name}」`);
    },
    [notify],
  );

  const reorderCollectionItem = useCallback((colId: string, workId: string, dir: -1 | 1) => {
    setCollections((prev) =>
      prev.map((c) => {
        if (c.id !== colId) return c;
        const idx = c.workIds.indexOf(workId);
        const nextIdx = idx + dir;
        if (idx < 0 || nextIdx < 0 || nextIdx >= c.workIds.length) return c;
        const copy = [...c.workIds];
        [copy[idx], copy[nextIdx]] = [copy[nextIdx], copy[idx]];
        return { ...c, workIds: copy };
      }),
    );
  }, []);

  const batchAddTag = useCallback(
    (workIds: string[], tag: string) => {
      setWorks((prev) =>
        prev.map((w) => (workIds.includes(w.id) && !w.tags.includes(tag) ? { ...w, tags: [...w.tags, tag] } : w)),
      );
      notify(`已为 ${workIds.length} 部作品添加标签「#${tag}」`);
    },
    [notify],
  );

  const batchAddToCollection = useCallback(
    (workIds: string[], colId: string) => {
      const target = collections.find((c) => c.id === colId);
      setCollections((prev) =>
        prev.map((c) => (c.id !== colId ? c : { ...c, workIds: [...new Set([...c.workIds, ...workIds])] })),
      );
      notify(`已将 ${workIds.length} 部作品加入「${target?.name ?? '合集'}」`);
    },
    [collections, notify],
  );

  const mergeDuplicatePerson = useCallback(
    (personId: string) => {
      setPersons((prev) =>
        prev.map((p) =>
          p.id !== personId
            ? p
            : {
                ...p,
                aliases: [...new Set([...p.aliases, p.duplicateCandidate?.name ?? ''].filter(Boolean))],
                duplicateCandidate: undefined,
              },
        ),
      );
      setWorks((prev) => {
        const existingIds = new Set(prev.map((w) => w.id));
        const toAdd = MERGED_DUPLICATE_WORKS.filter((w) => !existingIds.has(w.id));
        return [...prev, ...toAdd];
      });
      notify('已完成原子合并：2 部作品与别名已归拢至主影人档案');
    },
    [notify],
  );

  const addWatchLog = useCallback(
    (entry: Omit<WatchLog, 'id'>, createArchiveWork?: { title: string; year: number }) => {
      let resolvedWorkId = entry.workId;
      if (createArchiveWork) {
        resolvedWorkId = `work_arch_${Date.now()}`;
        const newWork: Work = {
          id: resolvedWorkId,
          kind: 'movie',
          title: createArchiveWork.title,
          originalTitle: createArchiveWork.title,
          sortTitle: createArchiveWork.title.toLowerCase(),
          year: createArchiveWork.year,
          region: '美国',
          genres: ['剧情'],
          runtimeMin: entry.durationMin,
          synopsis: '通过影院观影补录创建的「仅档案」条目，后续接入视频原件后可随时一键绑定。',
          backdropUrl: '/mock/still-dawn.jpg',
          posterTone: ['#241926', '#613c52', '#130e14'],
          posterAccent: '#e5b769',
          status: 'watched',
          rating: entry.rating,
          shortReview: entry.note,
          tags: ['影院补录'],
          externalIds: {},
          credits: [],
          hasMedia: false,
          activeProgressSec: 0,
          isRewatching: false,
          hiddenFromContinue: false,
          watchCount: 1,
        };
        setWorks((prev) => [newWork, ...prev]);
      }
      setLogs((prev) => [{ ...entry, id: `log_${Date.now()}`, workId: resolvedWorkId }, ...prev]);
      notify(`已写入观影时间线：《${entry.workTitle}》${createArchiveWork ? '（同步建档为仅档案）' : ''}`);
    },
    [notify],
  );

  const addHighlight = useCallback(
    (hl: Omit<Highlight, 'id' | 'createdAt'>) => {
      const today = '2026-12-25';
      setHighlights((prev) => [{ ...hl, id: `hl_${Date.now()}`, createdAt: today }, ...prev]);
      notify('已抽取原画高光（自动 HDR→SDR 色调映射）并同步打点');
    },
    [notify],
  );

  const updateHighlightNote = useCallback(
    (id: string, note: string, starred?: boolean) => {
      setHighlights((prev) =>
        prev.map((h) => (h.id === id ? { ...h, note, starred: starred ?? h.starred } : h)),
      );
      notify('高光批注已就地保存');
    },
    [notify],
  );

  const importLocalMount = useCallback(
    (mountId: string) => {
      const item = localMounts.find((m) => m.id === mountId);
      if (!item) return;
      setLocalMounts((prev) => prev.filter((m) => m.id !== mountId));
      if (item.targetWorkId) {
        setWorks((prev) =>
          prev.map((w) =>
            w.id !== item.targetWorkId
              ? w
              : {
                  ...w,
                  hasMedia: true,
                  media: {
                    fileSizeGB: item.sizeGB,
                    resolution: item.kind === 'movie' ? '4K HDR10' : '1080p · S1',
                    videoCodec: 'HEVC 10-bit',
                    bitrateMbps: 21.5,
                    audioTracks: [{ id: 'ai1', label: '英语原声 · TrueHD', lang: 'en', codec: 'TrueHD', channels: '7.1' }],
                    subtitles: [{ id: 'si1', label: '中英双字（已自动转 UTF-8）', lang: 'zh', format: 'ASS', external: true, offsetSec: 0 }],
                    playTier: 'L2',
                    hasZhSub: true,
                  },
                },
          ),
        );
      }
      notify(`已从外接硬盘直读导入并校验 SHA-256：${item.label}（原盘保持只读）`);
    },
    [localMounts, notify],
  );

  const submitExportTask = useCallback(
    (workId: string, profile: string, sizeGB: number) => {
      const w = works.find((x) => x.id === workId);
      setExports((prev) => [
        {
          id: `exp_${Date.now()}`,
          workTitle: w?.title ?? '影片',
          profile,
          sizeGB,
          status: 'encoding',
          progressPct: 12,
          etaText: '排队中（低优先级不抢占播放）',
          publicReusable: !profile.includes('硬烧'),
          daysLeft: 7,
        },
        ...prev,
      ]);
      notify(`已提交 RTX 3070 后台轻量导出：${w?.title ?? ''}`);
    },
    [works, notify],
  );

  const revokeAllTokens = useCallback(() => {
    setTokens([]);
    notify('已吊销全部外部播放器 12h 签名直链令牌');
  }, [notify]);

  const restoreTrashItem = useCallback(
    (trashId: string) => {
      const item = trash.find((t) => t.id === trashId);
      if (!item) return;
      setTrash((prev) => prev.filter((t) => t.id !== trashId));
      if (item.workId) {
        setWorks((prev) =>
          prev.map((w) =>
            w.id !== item.workId
              ? w
              : {
                  ...w,
                  hasMedia: true,
                  media: {
                    fileSizeGB: item.sizeGB,
                    resolution: '4K HDR10',
                    videoCodec: 'HEVC 10-bit',
                    bitrateMbps: 22.4,
                    audioTracks: [{ id: 'ar1', label: '原声 · TrueHD', lang: 'en', codec: 'TrueHD', channels: '7.1' }],
                    subtitles: [{ id: 'sr1', label: '中英双字', lang: 'zh', format: 'ASS', external: true, offsetSec: 0 }],
                    playTier: 'L2',
                    hasZhSub: true,
                  },
                },
          ),
        );
      }
      notify(`已从回收站还原：${item.title}`);
    },
    [trash, notify],
  );

  const emptyTrash = useCallback(() => {
    const freed = trash.reduce((s, t) => s + t.sizeGB, 0);
    setTrash([]);
    notify(`已物理清空回收站，释放 ${freed.toFixed(1)} GB nas 空间`);
  }, [trash, notify]);

  const value = useMemo<KinoStoreValue>(
    () => ({
      route,
      navigate,
      goBack,
      works,
      persons,
      collections,
      logs,
      highlights,
      localMounts,
      exports,
      tokens,
      trash,
      toast,
      notify,
      dismissToast,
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
      updatePlaybackProgress,
      createCollection,
      reorderCollectionItem,
      batchAddTag,
      batchAddToCollection,
      mergeDuplicatePerson,
      addWatchLog,
      addHighlight,
      updateHighlightNote,
      importLocalMount,
      submitExportTask,
      revokeAllTokens,
      restoreTrashItem,
      emptyTrash,
      commandOpen,
      setCommandOpen,
      rollPool,
      openRoll: (pool) => setRollPool(pool.length ? pool : works),
      closeRoll: () => setRollPool(null),
    }),
    [
      route,
      navigate,
      goBack,
      works,
      persons,
      collections,
      logs,
      highlights,
      localMounts,
      exports,
      tokens,
      trash,
      toast,
      notify,
      dismissToast,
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
      updatePlaybackProgress,
      createCollection,
      reorderCollectionItem,
      batchAddTag,
      batchAddToCollection,
      mergeDuplicatePerson,
      addWatchLog,
      addHighlight,
      updateHighlightNote,
      importLocalMount,
      submitExportTask,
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
