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
  opsTab?: 'import' | 'upload' | 'tasks' | 'storage' | 'trash';
  opsTargetWorkId?: string;
  opsReplace?: boolean;
}

export interface AudioTrack {
  id: string;
  label: string;
  lang: string;
  codec: string;
  channels: string;
  default?: boolean;
  streamIndex?: number;
}

export interface SubtitleTrack {
  id: string;
  label: string;
  lang: string;
  format: 'ASS' | 'SSA' | 'SRT' | 'VTT' | 'PGS' | 'VOBSUB';
  external: boolean;
  forced?: boolean;
  default?: boolean;
  offsetSec: number;
  origEncoding?: string;
  downloadUrl?: string;
}

export interface ChapterItem {
  index: number;
  title: string;
  startSec: number;
  endSec: number;
  kind: 'chapter' | 'op' | 'ed';
}

export interface MediaInfo {
  mediaId: string;
  fileSizeGB: number;
  sizeBytes?: number;
  resolution: string;
  videoCodec: string;
  hdrType: 'sdr' | 'hdr10' | 'hlg' | 'dv';
  bitrateMbps: number;
  durationSec: number;
  fps: number;
  container: string;
  origFilename: string;
  sha256: string;
  audioTracks: AudioTrack[];
  subtitles: SubtitleTrack[];
  chapters: ChapterItem[];
  playTier: 'L1' | 'L2' | 'L3';
  hasZhSub: boolean;
  hasSprite: boolean;
  prepStatus: 'pending' | 'running' | 'ready' | 'failed';
  prepError?: string;
  normalized?: boolean;
  reusableExportLabel?: string;
}

export interface Episode {
  id: string;
  seasonId: string;
  seasonNumber: number;
  episodeNumber: number;
  title: string;
  synopsis: string;
  airDate?: string;
  runtimeMin: number;
  stillUrl: string;
  watched: boolean;
  watchCount: number;
  progressSec: number;
  rating: number | null;
  shortNote?: string;
  hasMedia: boolean;
  specLabel: string;
  media?: MediaInfo;
  insertAfter?: { season: number; episode: number; label: string };
}

export interface Season {
  id: string;
  seasonNumber: number;
  title: string;
  synopsis?: string;
  year: number;
  posterUrl?: string;
  status: WatchStatus;
  rating: number | null;
  shortReview?: string;
  watchCount: number;
  defaultAudioLang?: string;
  defaultSubLang?: string;
  episodes: Episode[];
}

export interface WorkCredit {
  personId: string;
  name: string;
  originalName: string;
  role: string;
  character?: string;
}

export interface Work {
  id: string;
  kind: WorkKind;
  title: string;
  originalTitle: string;
  sortTitle: string;
  aliases?: string[];
  year: number;
  region: string;
  genres: string[];
  runtimeMin: number;
  synopsis: string;
  posterUrl?: string;
  backdropUrl: string;
  posterTone: [string, string, string];
  posterAccent: string;
  status: WatchStatus;
  rating: number | null;
  shortReview?: string;
  tags: string[];
  externalIds: { tmdb?: string; imdb?: string; douban?: string; bangumi?: string };
  credits: WorkCredit[];
  hasMedia: boolean;
  media?: MediaInfo;
  totalSizeGB: number;
  hasZhSub: boolean;
  activeProgressSec: number;
  activeEpisodeId?: string;
  isRewatching: boolean;
  hiddenFromContinue: boolean;
  watchCount: number;
  seasons?: Season[];
  defaultAudioPref?: string;
  defaultSubPref?: string;
  createdAt?: string;
  updatedAt?: string;
}

export interface Person {
  id: string;
  name: string;
  originalName: string;
  aliases: string[];
  tmdbId: string;
  initials: string;
  backdropUrl: string;
  totalWorks: number;
  watchedWorks: number;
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
  seasonId?: string;
  episodeId?: string;
  scope?: string;
  workTitle: string;
  workYear: number;
  date: string;
  roundNumber?: number;
  roundLabel: string;
  sourceType?: 'online' | 'external' | 'cinema' | 'manual';
  sourceLabel: string;
  rating: number | null;
  note: string;
  archiveOnly: boolean;
  durationMin: number;
  isEstimatedRuntime: boolean;
}

export interface Highlight {
  id: string;
  workId: string;
  episodeId?: string;
  workTitle: string;
  workYear: number;
  episodeLabel?: string;
  timestampSec: number;
  timestampMs: number;
  stillUrl: string;
  rawStillUrl: string;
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
  endSec: number;
  zh: string;
  en: string;
  text?: string;
}

export interface LocalEntry {
  name: string;
  path: string;
  isDir: boolean;
  sizeBytes: number;
  kind: 'dir' | 'video' | 'subtitle' | 'font' | 'other';
}

export interface LocalMountItem {
  id: string;
  path: string;
  label: string;
  kind: 'movie' | 'series-dir';
  fileCount: number;
  sizeBytes: number;
  sizeGB: number;
  sameFs: boolean;
  subtitlesDetected: string[];
  fontsDetected: boolean;
  matchHint: string;
  targetWorkId?: string;
  detectedTitle?: string;
  detectedYear?: number;
}

export interface FontItem {
  id: string;
  scope: 'global' | 'work' | 'embedded';
  workId?: string;
  familyName: string;
  filename: string;
  sizeBytes: number;
  downloadUrl: string;
  createdAt: string;
}

export interface BackgroundJob {
  id: string;
  kind: 'local_import' | 'preprocess' | 'export_mp4' | 'sha256_audit';
  targetType: string;
  targetId: string;
  status: 'queued' | 'running' | 'paused' | 'succeeded' | 'failed' | 'cancelled';
  progressPct: number;
  stageText: string;
  errorMsg?: string;
  resultJson?: string;
  createdAt: string;
  updatedAt: string;
}

export interface ExportTask {
  id: string;
  mediaFileId: string;
  workId: string;
  workTitle: string;
  profile: string;
  sizeGB: number;
  sizeBytes: number;
  status: 'encoding' | 'ready' | 'failed';
  progressPct: number;
  etaText?: string;
  publicReusable: boolean;
  daysLeft: number;
  downloadUrl?: string;
  streamUrl?: string;
}

export interface ExternalToken {
  id: string;
  mediaFileId: string;
  workTitle: string;
  playerHint: string;
  gateway: string;
  expiresIn: string;
  expiresAt: string;
  shortCode: string;
}

export interface ExternalTokenIssueResponse {
  token: ExternalToken;
  mediaUrl: string;
  subtitleUrl: string;
  m3uUrl: string;
  gateway: string;
  isPublic: boolean;
  bitrateMbps: number;
  protocols: {
    iina: string;
    infuse: string;
    potplayer: string;
  };
}

export interface TrashItem {
  id: string;
  entityType: string;
  entityId: string;
  title: string;
  originNote: string;
  sizeGB: number;
  sizeBytes: number;
  daysLeft: number;
  workId?: string;
  deletedAt: string;
}

export interface SystemTelemetry {
  gateway: string;
  mediaWorkCount: number;
  archiveWorkCount: number;
  normalizedMediaCount?: number;
  totalMediaCount?: number;
  trashCount: number;
  liveGpuSlotsUsed: number;
  liveGpuSlotsMax: number;
  bgGpuSlotsUsed: number;
  bgGpuSlotsMax: number;
  curioEnabled: boolean;
  yuyanEnabled: boolean;
  fontCount: number;
  lastAuditAt?: string;
  lastAuditSummary?: string;
  dirs: {
    mediaBytes: number;
    catalogBytes: number;
    cacheBytes: number;
    trashBytes: number;
    uploadsBytes: number;
    diskTotalBytes: number;
    diskFreeBytes: number;
  };
}

export interface AnnualReport {
  year: number;
  availableYears: number[];
  moviesWatched: number;
  rewatchCount: number;
  seasonsCompleted: number;
  episodesWatched: number;
  measuredMin: number;
  estimatedMin: number;
  totalHours: number;
  highlightsCount: number;
  avgRating: number;
  ratingHistogram: number[];
  topDirectors: { personId: string; name: string; count: number; avgRating: number }[];
  genres: { name: string; count: number; pct: number }[];
  starredHighlights: Highlight[];
}

export interface PlaybackPlan {
  sessionId: string;
  mediaId: string;
  episodeId?: string;
  tier: 'L1' | 'L1_EXPORT' | 'L2' | 'L3';
  streamType: 'direct' | 'hls';
  streamUrl: string;
  startSec: number;
  durationSec: number;
  reusableExportId?: string;
  selectedAudioId?: string;
  selectedSubId?: string;
  audioTracks: AudioTrack[];
  subtitles: SubtitleTrack[];
  chapters: ChapterItem[];
  spriteVttUrl?: string;
  nerdStats: {
    tier: string;
    pathLabel: string;
    engine: string;
    bitrate: string;
    gateway: string;
    cpuFallback: boolean;
  };
  qualities: { id: string; label: string; maxHeight: number; bitrateKbps: number }[];
  activeQuality: string;
  isTranscoding?: boolean;
  transcodeReason?: string;
  autoDownscaled?: boolean;
}

export interface SearchResult {
  works: Work[];
  persons: Person[];
  highlights: Highlight[];
}

export interface FrameStripItem {
  delta: number;
  tsMs: number;
  url: string;
}
