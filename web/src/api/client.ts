import type {
  AnnualReport,
  BackgroundJob,
  Collection,
  ExportTask,
  ExternalToken,
  ExternalTokenIssueResponse,
  FontItem,
  FrameStripItem,
  Highlight,
  LocalEntry,
  LocalMountItem,
  Person,
  PlaybackPlan,
  SearchResult,
  SubtitleLine,
  SubtitleTrack,
  SystemTelemetry,
  TrashItem,
  WatchLog,
  Work,
} from '../types';

export const API_PREFIX = (import.meta.env.BASE_URL || '/kino/').replace(/\/$/, '');

export class ApiError extends Error {
  status: number;
  code: string;
  constructor(status: number, code: string, message: string) {
    super(message);
    this.status = status;
    this.code = code;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const url = `${API_PREFIX}${path}`;
  const headers: Record<string, string> = { ...(init?.headers as Record<string, string> | undefined) };
  if (init?.body && !(init.body instanceof FormData) && !(init.body instanceof Blob) && !(init.body instanceof ArrayBuffer) && !headers['Content-Type']) {
    headers['Content-Type'] = 'application/json';
  }
  const resp = await fetch(url, { ...init, headers, credentials: 'same-origin' });
  const ct = resp.headers.get('content-type') || '';
  if (!resp.ok) {
    if (ct.includes('application/json')) {
      const data = await resp.json().catch(() => null);
      const errObj = data?.error;
      throw new ApiError(resp.status, errObj?.code ?? 'HTTP_ERROR', errObj?.message ?? `请求失败 (${resp.status})`);
    }
    throw new ApiError(resp.status, 'HTTP_ERROR', `请求失败 (${resp.status})`);
  }
  if (resp.status === 204) return undefined as T;
  if (ct.includes('application/json')) {
    return (await resp.json()) as T;
  }
  return (await resp.blob()) as unknown as T;
}

export const kinoApi = {
  // Catalog & Works
  listWorks: (params?: Record<string, string>, signal?: AbortSignal) => {
    const qs = params ? '?' + new URLSearchParams(params).toString() : '';
    return request<{ works: Work[] }>(`/api/works${qs}`, { signal });
  },
  getWorkDetail: (id: string, signal?: AbortSignal) =>
    request<{ work: Work; logs: WatchLog[]; highlights: Highlight[] }>(`/api/works/${encodeURIComponent(id)}`, { signal }),
  createWork: (body: Record<string, unknown>) =>
    request<Work>('/api/works', { method: 'POST', body: JSON.stringify(body) }),
  patchWork: (id: string, body: Record<string, unknown>) =>
    request<Work>(`/api/works/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteWork: (id: string) =>
    request<{ ok: boolean }>(`/api/works/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  batchWorks: (workIds: string[], action: string, value = '') =>
    request<Record<string, number>>('/api/works/batch', {
      method: 'POST',
      body: JSON.stringify({ workIds, action, value }),
    }),
  uploadWorkArtwork: (workId: string, kind: 'poster' | 'backdrop', file: File) => {
    const fd = new FormData();
    fd.append('file', file);
    return request<{ path: string; url: string }>(`/api/works/${encodeURIComponent(workId)}/artwork/${kind}`, {
      method: 'POST',
      body: fd,
    });
  },

  // Seasons & Episodes
  patchSeason: (seasonId: string, body: Record<string, unknown>) =>
    request<Work>(`/api/seasons/${encodeURIComponent(seasonId)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  markSeasonWatched: (seasonId: string, watched = true) =>
    request<Work>(`/api/seasons/${encodeURIComponent(seasonId)}/mark-watched`, {
      method: 'POST',
      body: JSON.stringify({ watched }),
    }),
  markEpisodesUpTo: (seasonId: string, epNum: number) =>
    request<Work>(`/api/seasons/${encodeURIComponent(seasonId)}/mark-up-to/${epNum}`, { method: 'POST' }),
  patchEpisode: (episodeId: string, body: Record<string, unknown>) =>
    request<Work>(`/api/episodes/${encodeURIComponent(episodeId)}`, { method: 'PATCH', body: JSON.stringify(body) }),

  // Persons
  listPersons: () => request<{ persons: Person[] }>('/api/persons'),
  getPerson: (id: string, signal?: AbortSignal) =>
    request<{ person: Person; works: Work[] }>(`/api/persons/${encodeURIComponent(id)}`, { signal }),
  mergePerson: (targetId: string, sourcePersonId: string) =>
    request<{ person: Person; works: Work[] }>(`/api/persons/${encodeURIComponent(targetId)}/merge`, {
      method: 'POST',
      body: JSON.stringify({ sourcePersonId }),
    }),

  // Collections
  listCollections: () => request<{ collections: Collection[] }>('/api/collections'),
  createCollection: (name: string, kind: 'ordered' | 'curated', description: string, workIds: string[] = []) =>
    request<Collection>('/api/collections', {
      method: 'POST',
      body: JSON.stringify({ name, kind, description, workIds }),
    }),
  deleteCollection: (id: string) =>
    request<{ ok: boolean }>(`/api/collections/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  reorderCollection: (id: string, workIds: string[]) =>
    request<Collection>(`/api/collections/${encodeURIComponent(id)}/order`, {
      method: 'PUT',
      body: JSON.stringify({ workIds }),
    }),

  // Search & Roll
  search: (q: string, signal?: AbortSignal) =>
    request<SearchResult>(`/api/search?q=${encodeURIComponent(q)}`, { signal }),
  roll: (poolIds: string[], excludeIds: string[] = []) =>
    request<{ work: Work; poolCount: number }>('/api/roll', {
      method: 'POST',
      body: JSON.stringify({ poolIds, excludeIds }),
    }),

  // Direct Import (nas Local/USB + Subtitles + Fonts)
  browseLocal: (path: string) =>
    request<{ path: string; roots: string[]; entries: LocalEntry[] }>(`/api/import/local/browse?path=${encodeURIComponent(path)}`),
  scanLocal: (path: string) =>
    request<{ path: string; items: LocalMountItem[] }>('/api/import/local/scan', {
      method: 'POST',
      body: JSON.stringify({ path }),
    }),
  commitLocalImport: (body: { path: string; targetWorkId?: string; episodeId?: string; title?: string; year?: number; transferMode?: string; replace?: boolean }) =>
    request<BackgroundJob>('/api/import/local/commit', {
      method: 'POST',
      body: JSON.stringify(body),
    }),
  uploadSubtitle: (workId: string, file: File, episodeId?: string) => {
    const fd = new FormData();
    fd.append('file', file);
    if (episodeId) fd.append('episodeId', episodeId);
    return request<SubtitleTrack>(`/api/targets/${encodeURIComponent(workId)}/subtitles`, {
      method: 'POST',
      body: fd,
    });
  },
  uploadSeasonSubtitlesBatch: (seasonId: string, files: File[]) => {
    const fd = new FormData();
    files.forEach((f) => fd.append('files', f));
    return request<{
      matched: number;
      total: number;
      results: { filename: string; matched: boolean; episodeNumber?: number; origEncoding?: string; reason?: string }[];
    }>(`/api/seasons/${encodeURIComponent(seasonId)}/subtitles/batch`, { method: 'POST', body: fd });
  },
  listFonts: (workId?: string) =>
    request<{ fonts: FontItem[] }>(workId ? `/api/fonts?workId=${encodeURIComponent(workId)}` : '/api/fonts'),
  uploadFonts: (files: File[], scope: 'global' | 'work' = 'global', workId?: string) => {
    const fd = new FormData();
    fd.append('scope', scope);
    if (workId) fd.append('workId', workId);
    files.forEach((f) => fd.append('files', f));
    return request<{ added: FontItem[] }>('/api/fonts', { method: 'POST', body: fd });
  },
  deleteFont: (id: string) =>
    request<{ ok: boolean }>(`/api/fonts/${encodeURIComponent(id)}`, { method: 'DELETE' }),

  // Playback, Subtitles & Sprites
  planPlayback: (body: {
    workId: string;
    episodeId?: string;
    quality?: string;
    audioTrackId?: string;
    subtitleId?: string;
    startSec?: number;
    forceTranscode?: boolean;
    caps: { hevc: boolean; hevc10?: boolean; hev1?: boolean; av1: boolean; hdr: boolean };
  }) => request<PlaybackPlan>('/api/playback/plan', { method: 'POST', body: JSON.stringify(body) }),
  heartbeatSession: (sid: string) =>
    request<{ ok: boolean }>(`/api/playback/sessions/${encodeURIComponent(sid)}/heartbeat`, { method: 'POST' }),
  seekSession: (sid: string, startSec: number, signal?: AbortSignal) =>
    request<{ ok: boolean; startSec: number; streamUrl?: string }>(`/api/playback/sessions/${encodeURIComponent(sid)}/seek`, {
      method: 'POST',
      body: JSON.stringify({ startSec }),
      signal,
    }),
  closeSession: (sid: string) =>
    fetch(`${API_PREFIX}/api/playback/sessions/${encodeURIComponent(sid)}`, {
      method: 'DELETE',
      keepalive: true,
      credentials: 'same-origin',
    }).catch(() => {}),
  savePlaybackProgress: (
    body: {
      workId: string;
      episodeId?: string;
      positionMs: number;
      durationMs: number;
      playedDeltaSec: number;
      audioTrackId?: string;
      primarySubId?: string;
      secondarySubId?: string;
      audioLang?: string;
      subLang?: string;
    },
    opts?: { keepalive?: boolean },
  ) =>
    request<{ completed: boolean; autoLogged: boolean }>('/api/playback/progress', {
      method: 'PUT',
      body: JSON.stringify(body),
      keepalive: opts?.keepalive,
    }),
  getSubtitleCues: (mediaId: string, subId: string, signal?: AbortSignal) =>
    request<{ subtitleId: string; format: string; offsetSec: number; cues: SubtitleLine[] }>(
      `/api/media/${encodeURIComponent(mediaId)}/subtitles/${encodeURIComponent(subId)}/cues`,
      { signal },
    ),
  patchSubtitle: (subId: string, body: { offsetSec?: number; label?: string; default?: boolean }) =>
    request<{ id: string; offsetSec: number }>(`/api/subtitles/${encodeURIComponent(subId)}`, {
      method: 'PATCH',
      body: JSON.stringify(body),
    }),
  deleteSubtitle: (subId: string) =>
    request<{ ok: boolean }>(`/api/subtitles/${encodeURIComponent(subId)}`, { method: 'DELETE' }),

  // Highlights, Filmstrip, Dialogue Stitch, Markdown / Curio / Yuyan
  getFrameStrip: (mediaId: string, tsMs: number) =>
    request<{ frames: FrameStripItem[]; hdrType: string }>(
      `/api/media/${encodeURIComponent(mediaId)}/frame-strip?tsMs=${Math.max(0, Math.round(tsMs))}`,
    ),
  framePreviewUrl: (mediaId: string, sec: number) =>
    `${API_PREFIX}/api/media/${encodeURIComponent(mediaId)}/frame?tsMs=${Math.max(0, Math.round(sec * 1000))}`,

  listHighlights: (params?: { q?: string; tag?: string; starred?: boolean; workId?: string }) => {
    const sp = new URLSearchParams();
    if (params?.q) sp.set('q', params.q);
    if (params?.tag && params.tag !== 'all') sp.set('tag', params.tag);
    if (params?.starred) sp.set('starred', '1');
    if (params?.workId) sp.set('workId', params.workId);
    const qs = sp.toString() ? '?' + sp.toString() : '';
    return request<{ highlights: Highlight[] }>(`/api/highlights${qs}`);
  },
  createHighlight: (body: {
    workId: string;
    episodeId?: string;
    episodeLabel?: string;
    timestampMs: number;
    quoteZh: string;
    quoteEn: string;
    note: string;
    tags: string[];
    starred: boolean;
    burnSubtitle: boolean;
  }) => request<Highlight>('/api/highlights', { method: 'POST', body: JSON.stringify(body) }),
  patchHighlight: (id: string, body: { note?: string; starred?: boolean; burnSubtitle?: boolean; quoteZh?: string; quoteEn?: string }) =>
    request<Highlight>(`/api/highlights/${encodeURIComponent(id)}`, { method: 'PATCH', body: JSON.stringify(body) }),
  deleteHighlight: (id: string) =>
    request<{ ok: boolean }>(`/api/highlights/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  stitchDialogueDownload: async (body: {
    highlightIds?: string[];
    mediaId?: string;
    workTitle: string;
    lines?: { sec: number; zh: string; en: string }[];
  }) => {
    const resp = await fetch(`${API_PREFIX}/api/highlights/stitch`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'same-origin',
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`台词拼图生成失败 (${resp.status})`);
    return await resp.blob();
  },
  stitchDialogueCurio: (body: {
    highlightIds?: string[];
    mediaId?: string;
    workTitle: string;
    lines?: { sec: number; zh: string; en: string }[];
  }) =>
    request<{ pushed: boolean; message: string }>('/api/highlights/stitch', {
      method: 'POST',
      body: JSON.stringify({ ...body, pushCurio: true }),
    }),
  pushHighlightCurio: (id: string) =>
    request<{ pushed: boolean; message: string; downloadUrl: string }>(`/api/highlights/${encodeURIComponent(id)}/curio`, {
      method: 'POST',
    }),
  pushWorkYuyan: (workId: string) =>
    request<{ pushed: boolean; message: string; docUrl: string; downloadUrl: string }>(
      `/api/works/${encodeURIComponent(workId)}/yuyan`,
      { method: 'POST' },
    ),
  workMarkdownExportUrl: (workId: string) => `${API_PREFIX}/api/works/${encodeURIComponent(workId)}/export/markdown`,

  // Diary & Annual
  listLogs: (workId?: string, year?: number) => {
    const sp = new URLSearchParams();
    if (workId) sp.set('workId', workId);
    if (year) sp.set('year', String(year));
    const qs = sp.toString() ? '?' + sp.toString() : '';
    return request<{ logs: WatchLog[] }>(`/api/diary/logs${qs}`);
  },
  createLog: (body: Record<string, unknown>) =>
    request<WatchLog>('/api/diary/logs', { method: 'POST', body: JSON.stringify(body) }),
  deleteLog: (id: string) =>
    request<{ ok: boolean }>(`/api/diary/logs/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  getAnnualReport: (year: number, signal?: AbortSignal) =>
    request<AnnualReport>(`/api/diary/annual?year=${year}`, { signal }),

  // External Tokens, Offline Exports, Jobs, Audit, Trash, Telemetry
  listExternalTokens: () => request<{ tokens: ExternalToken[] }>('/api/external-tokens'),
  createExternalToken: (body: { workId: string; episodeId?: string; subtitleId?: string; playerHint?: string }) =>
    request<ExternalTokenIssueResponse>('/api/external-tokens', { method: 'POST', body: JSON.stringify(body) }),
  revokeAllTokens: () => request<{ ok: boolean }>('/api/external-tokens', { method: 'DELETE' }),
  listExports: () => request<{ exports: ExportTask[] }>('/api/exports'),
  createExport: (body: {
    workId: string;
    episodeId?: string;
    profile: string;
    audioTrackId?: string;
    subMode?: string;
    subtitleId?: string;
  }) =>
    request<{ exportId: string; jobId: string; profile: string }>('/api/exports', { method: 'POST', body: JSON.stringify(body) }),
  deleteExport: (id: string) => request<{ ok: boolean }>(`/api/exports/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  listJobs: (kind?: string) => request<{ jobs: BackgroundJob[] }>(kind ? `/api/jobs?kind=${kind}` : '/api/jobs'),
  retryJob: (id: string) => request<BackgroundJob>(`/api/jobs/${encodeURIComponent(id)}/retry`, { method: 'POST' }),
  startShaAudit: () => request<BackgroundJob>('/api/audit/sha256', { method: 'POST' }),
  latestShaAudit: () => request<{ job: BackgroundJob | null }>('/api/audit/sha256'),
  listTrash: () => request<{ items: TrashItem[] }>('/api/trash'),
  restoreTrash: (id: string) => request<{ ok: boolean }>(`/api/trash/${encodeURIComponent(id)}/restore`, { method: 'POST' }),
  emptyTrash: () => request<{ deleted: number; freedGB: number }>('/api/trash', { method: 'DELETE' }),
  getTelemetry: () => request<SystemTelemetry>('/api/system/telemetry'),
  normalizeLibrary: () =>
    request<{ enqueued: number; alreadyNormalized: number; skippedActive: number }>('/api/ops/normalize-library', {
      method: 'POST',
    }),
};
