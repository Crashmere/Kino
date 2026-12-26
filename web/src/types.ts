export type WorkKind = 'movie' | 'series';
export type WatchStatus = 'want' | 'watching' | 'watched' | 'dropped';
export type PageKind =
  | 'home'
  | 'library'
  | 'collections'
  | 'collection'
  | 'person'
  | 'detail'
  | 'player'
  | 'diary'
  | 'highlights'
  | 'ops';

export interface RouteState {
  page: PageKind;
  id?: string;
  episodeId?: string;
  startSec?: number;
}

export interface MediaInfo {
  fileSizeGB: number;
  resolution: string;       // e.g. '4K HDR10', '4K DV', '1080p'
  videoCodec: string;       // e.g. 'HEVC 10-bit · 23.976fps'
  bitrateMbps: number;
  audioTracks: { id: string; label: string; lang: string; codec: string; channels: string }[];
  subtitles: { id: string; label: string; lang: string; format: 'ASS' | 'SRT' | 'VTT' | 'PGS'; external: boolean; forced?: boolean; offsetSec: number }[];
  playTier: 'L1' | 'L2' | 'L3';
  hasZhSub: boolean;
  reusableExportLabel?: string; // e.g. '1080p 5M 离线导出版可 L1 复用'
}

export interface Episode {
  id: string;
  seasonNumber: number;     // 0 = Season 0 (SP/OVA), 1..N = regular
  episodeNumber: number;
  title: string;
  synopsis: string;
  runtimeMin: number;
  stillUrl: string;
  watched: boolean;
  watchCount: number;
  progressSec: number;
  rating: number | null;    // 0.5..5.0 (stored as 1..10 in DB)
  shortNote?: string;
  hasMedia: boolean;
  specLabel: string;
  insertAfter?: { season: number; episode: number; label: string };
}

export interface Season {
  seasonNumber: number;
  title: string;
  year: number;
  status: WatchStatus;
  rating: number | null;
  defaultAudioLang?: string;
  defaultSubLang?: string;
  episodes: Episode[];
}

export interface WorkCredit {
  personId: string;
  name: string;
  originalName: string;
  role: '导演' | '编剧' | '主演';
  character?: string;
}

export interface Work {
  id: string;
  kind: WorkKind;
  title: string;
  originalTitle: string;
  sortTitle: string;
  year: number;
  region: string;
  genres: string[];
  runtimeMin: number;       // Reference runtime or per-ep avg
  synopsis: string;
  backdropUrl: string;
  posterTone: [string, string, string]; // Editorial poster gradient base + accent
  posterAccent: string;
  status: WatchStatus;
  rating: number | null;    // 0.5..5.0
  shortReview?: string;
  tags: string[];
  externalIds: { tmdb?: string; imdb?: string; douban?: string; bangumi?: string };
  credits: WorkCredit[];
  hasMedia: boolean;
  media?: MediaInfo;
  // Active playback continuity (decoupled from historical watched state for rewatching)
  activeProgressSec: number;
  isRewatching: boolean;
  hiddenFromContinue: boolean;
  watchCount: number;
  // Series only
  seasons?: Season[];
  defaultAudioPref?: string;
  defaultSubPref?: string;
}

export interface Person {
  id: string;
  name: string;
  originalName: string;
  aliases: string[];
  tmdbId: string;
  initials: string;
  backdropUrl: string;
  duplicateCandidate?: {
    id: string;
    name: string;
    workCount: number;
    sampleTitles: string[];
  };
}

export interface Collection {
  id: string;
  name: string;
  kind: 'ordered' | 'curated';
  description: string;
  workIds: string[];
}

export interface WatchLog {
  id: string;
  workId: string;
  workTitle: string;
  workYear: number;
  date: string;             // YYYY-MM-DD
  roundLabel: string;       // e.g. '首刷' / '二刷' / '追剧 S1E14'
  sourceLabel: string;      // e.g. '在线播放' / '影院 IMAX 补录' / '外部播放器回填'
  rating: number | null;
  note: string;
  archiveOnly: boolean;
  durationMin: number;
  isEstimatedRuntime: boolean;
}

export interface Highlight {
  id: string;
  workId: string;
  workTitle: string;
  workYear: number;
  episodeLabel?: string;
  timestampSec: number;
  stillUrl: string;
  quoteZh: string;
  quoteEn: string;
  note: string;
  tags: string[];
  starred: boolean;
  burnSubtitle: boolean;
  createdAt: string;
}

export interface SubtitleLine {
  id: string;
  sec: number;
  zh: string;
  en: string;
}

export interface LocalMountItem {
  id: string;
  path: string;
  label: string;
  kind: 'movie' | 'series-dir';
  fileCount: number;
  sizeGB: number;
  subtitlesDetected: string[];
  fontsDetected: boolean;
  matchHint: string;
  targetWorkId?: string;
}

export interface ExportTask {
  id: string;
  workTitle: string;
  profile: string;
  sizeGB: number;
  status: 'encoding' | 'ready';
  progressPct: number;
  etaText?: string;
  publicReusable: boolean;
  daysLeft: number;
}

export interface ExternalToken {
  id: string;
  workTitle: string;
  playerHint: string;
  gateway: 'nas LAN' | 'vps:8443' | 'ali';
  expiresIn: string;
  shortCode: string;
}

export interface TrashItem {
  id: string;
  title: string;
  originNote: string;
  sizeGB: number;
  daysLeft: number;
  workId?: string;
}
