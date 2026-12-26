import { API_PREFIX } from '../api/client';

// Incremental streaming SHA-256 (FIPS 180-4) so multi-GB cinema remux files compute exact hashes
// without buffering the entire file in memory or requiring HTTPS-only crypto.subtle.
class StreamingSHA256 {
  private h = new Uint32Array([
    0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a,
    0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19,
  ]);
  private static readonly K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
  ]);
  private buf = new Uint8Array(64);
  private bufLen = 0;
  private totalBytes = 0;
  private w = new Uint32Array(64);

  update(chunk: Uint8Array) {
    this.totalBytes += chunk.length;
    let off = 0;
    if (this.bufLen > 0) {
      const take = Math.min(64 - this.bufLen, chunk.length);
      this.buf.set(chunk.subarray(0, take), this.bufLen);
      this.bufLen += take;
      off += take;
      if (this.bufLen === 64) {
        this.compress(this.buf, 0);
        this.bufLen = 0;
      }
    }
    while (off + 64 <= chunk.length) {
      this.compress(chunk, off);
      off += 64;
    }
    if (off < chunk.length) {
      this.buf.set(chunk.subarray(off), 0);
      this.bufLen = chunk.length - off;
    }
  }

  private compress(block: Uint8Array, off: number) {
    const w = this.w;
    for (let i = 0; i < 16; i++) {
      const p = off + i * 4;
      w[i] = ((block[p] << 24) | (block[p + 1] << 16) | (block[p + 2] << 8) | block[p + 3]) >>> 0;
    }
    for (let i = 16; i < 64; i++) {
      const s0 = ((w[i - 15] >>> 7) | (w[i - 15] << 25)) ^ ((w[i - 15] >>> 18) | (w[i - 15] << 14)) ^ (w[i - 15] >>> 3);
      const s1 = ((w[i - 2] >>> 17) | (w[i - 2] << 15)) ^ ((w[i - 2] >>> 19) | (w[i - 2] << 13)) ^ (w[i - 2] >>> 10);
      w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0;
    }
    let a = this.h[0], b = this.h[1], c = this.h[2], d = this.h[3];
    let e = this.h[4], f = this.h[5], g = this.h[6], h = this.h[7];
    const K = StreamingSHA256.K;
    for (let i = 0; i < 64; i++) {
      const S1 = ((e >>> 6) | (e << 26)) ^ ((e >>> 11) | (e << 21)) ^ ((e >>> 25) | (e << 7));
      const ch = (e & f) ^ (~e & g);
      const t1 = (h + S1 + ch + K[i] + w[i]) >>> 0;
      const S0 = ((a >>> 2) | (a << 30)) ^ ((a >>> 13) | (a << 19)) ^ ((a >>> 22) | (a << 10));
      const maj = (a & b) ^ (a & c) ^ (b & c);
      const t2 = (S0 + maj) >>> 0;
      h = g; g = f; f = e; e = (d + t1) >>> 0;
      d = c; c = b; b = a; a = (t1 + t2) >>> 0;
    }
    this.h[0] = (this.h[0] + a) >>> 0; this.h[1] = (this.h[1] + b) >>> 0;
    this.h[2] = (this.h[2] + c) >>> 0; this.h[3] = (this.h[3] + d) >>> 0;
    this.h[4] = (this.h[4] + e) >>> 0; this.h[5] = (this.h[5] + f) >>> 0;
    this.h[6] = (this.h[6] + g) >>> 0; this.h[7] = (this.h[7] + h) >>> 0;
  }

  digestHex(): string {
    const bitLenHi = Math.floor(this.totalBytes / 0x20000000);
    const bitLenLo = (this.totalBytes * 8) >>> 0;
    const padLen = this.bufLen < 56 ? 56 - this.bufLen : 120 - this.bufLen;
    const pad = new Uint8Array(padLen + 8);
    pad[0] = 0x80;
    const dv = new DataView(pad.buffer);
    dv.setUint32(padLen, bitLenHi, false);
    dv.setUint32(padLen + 4, bitLenLo, false);
    this.update(pad);
    return Array.from(this.h).map((v) => v.toString(16).padStart(8, '0')).join('');
  }
}

export interface ChunkUploadOptions {
  file: File;
  targetWorkId?: string;
  targetEpisodeId?: string;
  mode?: 'create' | 'bind' | 'replace';
  chunkSizeBytes?: number; // Default 64 MiB (64-128 MiB contract)
  signal?: AbortSignal;
  onProgress?: (info: { uploadedBytes: number; totalBytes: number; pct: number; speedMBps: number; stage: string }) => void;
}

async function updateHasherCooperative(
  hasher: StreamingSHA256,
  data: Uint8Array,
  signal?: AbortSignal,
): Promise<void> {
  const step = 2 * 1024 * 1024;
  let chunkCount = 0;
  for (let off = 0; off < data.length; off += step) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');
    hasher.update(data.subarray(off, Math.min(data.length, off + step)));
    chunkCount += 1;
    if (chunkCount % 4 === 0 && off + step < data.length) {
      await new Promise<void>((resolve) => setTimeout(resolve, 0));
    }
  }
}

export async function uploadFileResumable(opts: ChunkUploadOptions): Promise<{
  workId: string;
  mediaFileId: string;
  sha256: string;
}> {
  const { file, targetWorkId, targetEpisodeId, mode = targetWorkId ? 'bind' : 'create', signal, onProgress } = opts;
  const chunkSize = Math.min(128 * 1024 * 1024, Math.max(8 * 1024 * 1024, opts.chunkSizeBytes ?? 64 * 1024 * 1024));
  const storageKey = `kino_upload_${file.name}_${file.size}_${file.lastModified}_${targetWorkId || 'new'}_${targetEpisodeId || ''}_${mode}`;

  for (let attempt = 0; attempt < 2; attempt++) {
    if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');

    let uploadId = '';
    let offset = 0;

    // Attempt resume from authoritative server offset if an unfinished session exists
    const savedId = attempt === 0 ? localStorage.getItem(storageKey) : null;
    if (savedId) {
      try {
        const head = await fetch(`${API_PREFIX}/api/uploads/${encodeURIComponent(savedId)}`, {
          method: 'HEAD',
          credentials: 'same-origin',
          signal,
        });
        if (head.ok) {
          const srvOff = Number(head.headers.get('Upload-Offset') ?? '0');
          if (Number.isFinite(srvOff) && srvOff >= 0 && srvOff <= file.size) {
            uploadId = savedId;
            offset = srvOff;
          } else {
            localStorage.removeItem(storageKey);
          }
        } else {
          localStorage.removeItem(storageKey);
        }
      } catch (e) {
        if (signal?.aborted || (e instanceof DOMException && e.name === 'AbortError')) {
          throw new DOMException('Aborted', 'AbortError');
        }
        localStorage.removeItem(storageKey);
      }
    }

    if (!uploadId) {
      const createResp = await fetch(`${API_PREFIX}/api/uploads`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'same-origin',
        signal,
        body: JSON.stringify({
          filename: file.name,
          expectedSize: file.size,
          chunkSize,
          purpose: mode === 'replace' ? 'media_replace' : 'media_import',
          targetWorkId,
          targetEpisodeId,
        }),
      });
      if (!createResp.ok) {
        const err = await createResp.json().catch(() => null);
        throw new Error(err?.error?.message ?? `创建上传会话失败 (${createResp.status})`);
      }
      const created = await createResp.json();
      uploadId = created.uploadId;
      offset = created.offset ?? 0;
      localStorage.setItem(storageKey, uploadId);
    }

    // Hash any already-uploaded prefix incrementally so final SHA-256 verification always matches complete file
    const hasher = new StreamingSHA256();
    if (offset > 0) {
      onProgress?.({ uploadedBytes: offset, totalBytes: file.size, pct: Math.round((offset / Math.max(1, file.size)) * 100), speedMBps: 0, stage: '从权威偏移恢复续传…' });
      const hashSliceSize = 8 * 1024 * 1024;
      let slices = 0;
      for (let pos = 0; pos < offset; pos += hashSliceSize) {
        if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');
        const end = Math.min(offset, pos + hashSliceSize);
        const buf = new Uint8Array(await file.slice(pos, end).arrayBuffer());
        await updateHasherCooperative(hasher, buf, signal);
        slices += 1;
        if (slices % 2 === 0) {
          await new Promise<void>((resolve) => setTimeout(resolve, 0));
        }
      }
    }

    const startedAt = performance.now();
    const bytesAtStart = offset;
    let shouldRestartFresh = false;

    while (offset < file.size) {
      if (signal?.aborted) throw new DOMException('Aborted', 'AbortError');
      const end = Math.min(file.size, offset + chunkSize);
      const slice = file.slice(offset, end);
      const arr = new Uint8Array(await slice.arrayBuffer());
      await updateHasherCooperative(hasher, arr, signal);

      const patchResp = await fetch(`${API_PREFIX}/api/uploads/${encodeURIComponent(uploadId)}`, {
        method: 'PATCH',
        headers: {
          'Content-Type': 'application/octet-stream',
          'Upload-Offset': String(offset),
        },
        credentials: 'same-origin',
        signal,
        body: arr,
      });
      if (!patchResp.ok) {
        const err = await patchResp.json().catch(() => null);
        const code = err?.error?.code;
        if (
          attempt === 0 &&
          (patchResp.status === 404 ||
            patchResp.status === 410 ||
            (patchResp.status === 409 && code === 'UPLOAD_CLOSED'))
        ) {
          localStorage.removeItem(storageKey);
          shouldRestartFresh = true;
          break;
        }
        throw new Error(err?.error?.message ?? `分片上传失败 (${patchResp.status})`);
      }
      const nextOffset = Number(patchResp.headers.get('Upload-Offset') ?? end);
      offset = Number.isFinite(nextOffset) ? nextOffset : end;

      const elapsedSec = Math.max(0.1, (performance.now() - startedAt) / 1000);
      const speedMBps = ((offset - bytesAtStart) / (1024 * 1024)) / elapsedSec;
      onProgress?.({
        uploadedBytes: offset,
        totalBytes: file.size,
        pct: Math.min(99, Math.round((offset / Math.max(1, file.size)) * 100)),
        speedMBps,
        stage: `分片传输中 (${(chunkSize / (1024 * 1024)).toFixed(0)} MiB/片)`,
      });
    }

    if (shouldRestartFresh) {
      continue;
    }

    onProgress?.({ uploadedBytes: file.size, totalBytes: file.size, pct: 99, speedMBps: 0, stage: '服务端正在校验完整 SHA-256 并归档…' });
    const sha256 = hasher.digestHex();
    const completeResp = await fetch(`${API_PREFIX}/api/uploads/${encodeURIComponent(uploadId)}/complete`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'same-origin',
      signal,
      body: JSON.stringify({
        sha256,
        mode,
        workId: targetWorkId,
        episodeId: targetEpisodeId,
      }),
    });
    if (!completeResp.ok) {
      const err = await completeResp.json().catch(() => null);
      if (attempt === 0 && (completeResp.status === 404 || completeResp.status === 410 || (completeResp.status === 409 && err?.error?.code === 'UPLOAD_CLOSED'))) {
        localStorage.removeItem(storageKey);
        continue;
      }
      throw new Error(err?.error?.message ?? `完成发布校验失败 (${completeResp.status})`);
    }
    localStorage.removeItem(storageKey);
    onProgress?.({ uploadedBytes: file.size, totalBytes: file.size, pct: 100, speedMBps: 0, stage: '完成' });
    return await completeResp.json();
  }

  throw new Error('分片上传重试后仍未能完成');
}
