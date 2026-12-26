export interface SpriteCue {
  startSec: number;
  endSec: number;
  url: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

function parseVTTTime(raw: string): number {
  const parts = raw.trim().split(':');
  if (parts.length === 3) {
    return Number(parts[0]) * 3600 + Number(parts[1]) * 60 + Number(parts[2]);
  }
  if (parts.length === 2) {
    return Number(parts[0]) * 60 + Number(parts[1]);
  }
  return 0;
}

export async function loadSpriteCues(vttUrl: string, signal?: AbortSignal): Promise<SpriteCue[]> {
  const resp = await fetch(vttUrl, { credentials: 'same-origin', signal });
  if (!resp.ok) return [];
  const text = await resp.text();
  const baseDir = vttUrl.slice(0, vttUrl.lastIndexOf('/') + 1);
  const blocks = text.replace(/\r\n/g, '\n').split('\n\n');
  const cues: SpriteCue[] = [];
  for (const blk of blocks) {
    const lines = blk.trim().split('\n');
    const timeIdx = lines.findIndex((l) => l.includes('-->'));
    if (timeIdx < 0 || timeIdx + 1 >= lines.length) continue;
    const [a, b] = lines[timeIdx].split('-->');
    const ref = lines[timeIdx + 1].trim();
    const [file, hash] = ref.split('#xywh=');
    if (!file || !hash) continue;
    const [x, y, w, h] = hash.split(',').map(Number);
    cues.push({
      startSec: parseVTTTime(a),
      endSec: parseVTTTime(b),
      url: baseDir + file,
      x: x || 0,
      y: y || 0,
      w: w || 160,
      h: h || 90,
    });
  }
  return cues;
}

export function findSpriteAt(cues: SpriteCue[], sec: number): SpriteCue | null {
  if (!cues.length) return null;
  for (const c of cues) {
    if (sec >= c.startSec && sec <= c.endSec) return c;
  }
  return cues[cues.length - 1];
}
