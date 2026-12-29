import type { SubtitleTrack } from '../types';

export function fmtTime(sec: number, forceHours = true): string {
  const s = Math.max(0, Math.floor(sec));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const r = s % 60;
  if (h > 0 || forceHours) {
    return `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`;
  }
  return `${String(m).padStart(2, '0')}:${String(r).padStart(2, '0')}`;
}

export function isZhSubtitle(s: SubtitleTrack): boolean {
  const lang = (s.lang || '').toLowerCase();
  const label = (s.label || '').toLowerCase();
  if (/^(zh|chi|zho|chs|cht|cmn|yue|sc|tc)/.test(lang)) return true;
  return /中|简|繁|双语|双字|国语|粵|粤|chs|cht/.test(label);
}

export function isEnSubtitle(s: SubtitleTrack): boolean {
  const lang = (s.lang || '').toLowerCase();
  const label = (s.label || '').toLowerCase();
  if (/^(en|eng)/.test(lang)) return true;
  return /\b(eng|english|sdh)\b/.test(label) || /英/.test(label);
}

export function isGraphicSubtitle(s?: SubtitleTrack | null): boolean {
  return Boolean(s && (s.format === 'PGS' || s.format === 'VOBSUB'));
}

export function sortSubtitlesSmart(subs: SubtitleTrack[]): SubtitleTrack[] {
  const rank = (s: SubtitleTrack): number => {
    const graphicPenalty = isGraphicSubtitle(s) ? 10 : 0;
    if (isZhSubtitle(s) && !s.forced) return 0 + graphicPenalty;
    if (isZhSubtitle(s)) return 2 + graphicPenalty;
    if (isEnSubtitle(s) && !s.forced) return 4 + graphicPenalty;
    if (isEnSubtitle(s)) return 6 + graphicPenalty;
    const lang = (s.lang || '').toLowerCase();
    if (/^(ja|jpn)/.test(lang)) return 8 + graphicPenalty;
    return 20 + graphicPenalty;
  };
  return [...subs].sort((a, b) => {
    const ra = rank(a);
    const rb = rank(b);
    if (ra !== rb) return ra - rb;
    return a.label.localeCompare(b.label, 'zh-CN');
  });
}

export interface PlayerPrefs {
  volume: number;
  muted: boolean;
  subScale: number; // 85 | 100 | 115 | 130
  followCues: boolean;
}

const PREFS_KEY = 'kino_player_prefs_v2';

export function loadPlayerPrefs(): PlayerPrefs {
  const def: PlayerPrefs = { volume: 1, muted: false, subScale: 100, followCues: true };
  if (typeof window === 'undefined') return def;
  try {
    const raw = window.localStorage.getItem(PREFS_KEY);
    if (!raw) return def;
    const parsed = JSON.parse(raw) as Partial<PlayerPrefs>;
    return {
      volume: typeof parsed.volume === 'number' && parsed.volume >= 0 && parsed.volume <= 1 ? parsed.volume : 1,
      muted: Boolean(parsed.muted),
      subScale: [85, 100, 115, 130].includes(Number(parsed.subScale)) ? Number(parsed.subScale) : 100,
      followCues: parsed.followCues !== false,
    };
  } catch {
    return def;
  }
}

export function savePlayerPrefs(next: Partial<PlayerPrefs>) {
  if (typeof window === 'undefined') return;
  try {
    const merged = { ...loadPlayerPrefs(), ...next };
    window.localStorage.setItem(PREFS_KEY, JSON.stringify(merged));
  } catch {
    // ignore storage quota errors
  }
}
