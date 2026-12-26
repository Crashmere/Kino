import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const publicDir = path.resolve(__dirname, '../public');

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c ^= buf[i];
    for (let k = 0; k < 8; k++) c = (c >>> 1) ^ (0xedb88320 & -(c & 1));
  }
  return (c ^ 0xffffffff) >>> 0;
}

function pngChunk(type, data) {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length, 0);
  const t = Buffer.from(type, 'ascii');
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(Buffer.concat([t, data])), 0);
  return Buffer.concat([len, t, data, crc]);
}

function encodePNG(size, rgba) {
  const raw = Buffer.alloc(size * (1 + size * 4));
  for (let y = 0; y < size; y++) {
    raw[y * (1 + size * 4)] = 0;
    rgba.copy(raw, y * (1 + size * 4) + 1, y * size * 4, (y + 1) * size * 4);
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(size, 0);
  ihdr.writeUInt32BE(size, 4);
  ihdr[8] = 8;
  ihdr[9] = 6;
  const idat = zlib.deflateSync(raw);
  return Buffer.concat([
    Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]),
    pngChunk('IHDR', ihdr),
    pngChunk('IDAT', idat),
    pngChunk('IEND', Buffer.alloc(0)),
  ]);
}

function distSegment(px, py, ax, ay, bx, by) {
  const vx = bx - ax, vy = by - ay;
  const wx = px - ax, wy = py - ay;
  const t = Math.max(0, Math.min(1, (wx * vx + wy * vy) / (vx * vx + vy * vy || 1)));
  return Math.hypot(px - (ax + t * vx), py - (ay + t * vy));
}

function renderIconRGBA(size) {
  const buf = Buffer.alloc(size * size * 4);
  const bgTop = [14, 16, 22];
  const bgBot = [8, 9, 12];
  const ivory = [243, 239, 230];
  const accent = [217, 104, 70];
  const rim = [243, 239, 230];

  const blend = (base, fg, a) => [
    Math.round(base[0] * (1 - a) + fg[0] * a),
    Math.round(base[1] * (1 - a) + fg[1] * a),
    Math.round(base[2] * (1 - a) + fg[2] * a),
  ];

  // Super-sampled 2x2 rendering in normalized [0..1] space for clean anti-aliased edges
  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      let r = 0, g = 0, b = 0;
      for (let sy = 0; sy < 2; sy++) {
        for (let sx = 0; sx < 2; sx++) {
          const u = (x + (sx + 0.5) / 2) / size;
          const v = (y + (sy + 0.5) / 2) / size;

          // Opaque cinema dark backdrop with subtle warm radial lift
          const radial = Math.max(0, 1 - Math.hypot(u - 0.5, v - 0.42) * 1.4);
          let col = [
            Math.round(bgBot[0] + (bgTop[0] - bgBot[0]) * (1 - v) + radial * 10),
            Math.round(bgBot[1] + (bgTop[1] - bgBot[1]) * (1 - v) + radial * 8),
            Math.round(bgBot[2] + (bgTop[2] - bgBot[2]) * (1 - v) + radial * 7),
          ];

          // Subtle inner hairline frame
          const pad = 0.085;
          const onFrame =
            (Math.abs(u - pad) < 0.008 || Math.abs(u - (1 - pad)) < 0.008) && v >= pad && v <= 1 - pad ||
            (Math.abs(v - pad) < 0.008 || Math.abs(v - (1 - pad)) < 0.008) && u >= pad && u <= 1 - pad;
          if (onFrame) col = blend(col, rim, 0.14);

          // Crisp architectural serif-inspired "K" strokes
          const stroke = 0.044;
          const stem = distSegment(u, v, 0.30, 0.25, 0.30, 0.75);
          const upper = distSegment(u, v, 0.31, 0.52, 0.60, 0.25);
          const lower = distSegment(u, v, 0.41, 0.43, 0.62, 0.75);
          const serifTop = distSegment(u, v, 0.24, 0.25, 0.36, 0.25);
          const serifBot = distSegment(u, v, 0.24, 0.75, 0.36, 0.75);
          const kDist = Math.min(stem, upper, lower, serifTop + 0.014, serifBot + 0.014);
          if (kDist < stroke) col = ivory;

          // Terracotta brand dot (KINO •)
          const dotDist = Math.hypot(u - 0.74, v - 0.71);
          if (dotDist < 0.072) col = accent;

          r += col[0]; g += col[1]; b += col[2];
        }
      }
      const idx = (y * size + x) * 4;
      buf[idx] = Math.round(r / 4);
      buf[idx + 1] = Math.round(g / 4);
      buf[idx + 2] = Math.round(b / 4);
      buf[idx + 3] = 255; // Strictly opaque for iOS apple-touch-icon
    }
  }
  return buf;
}

const png180 = encodePNG(180, renderIconRGBA(180));
fs.writeFileSync(path.join(publicDir, 'apple-touch-icon.png'), png180);

const png32 = encodePNG(32, renderIconRGBA(32));
const icoHeader = Buffer.alloc(6);
icoHeader.writeUInt16LE(0, 0);
icoHeader.writeUInt16LE(1, 2);
icoHeader.writeUInt16LE(1, 4);
const icoEntry = Buffer.alloc(16);
icoEntry[0] = 32;
icoEntry[1] = 32;
icoEntry.writeUInt16LE(1, 4);
icoEntry.writeUInt16LE(32, 6);
icoEntry.writeUInt32LE(png32.length, 8);
icoEntry.writeUInt32LE(22, 12);
fs.writeFileSync(path.join(publicDir, 'favicon.ico'), Buffer.concat([icoHeader, icoEntry, png32]));

console.log('Generated opaque 180x180 apple-touch-icon.png and 32x32 favicon.ico');
