#!/usr/bin/env python3
"""
Local PGS (.sup / MKV pgssub) and VOBSUB (MKV/MKS dvd_subtitle) OCR to BOM-less UTF-8 SRT.
Usage: sub_ocr.py <input_path> <stream_index_or_-1> <format:PGS|VOBSUB> <out_srt_path>
"""
import json
import os
import struct
import sys
import time
import cv2
import numpy as np


def fmt_srt_time(ms: int) -> str:
    if ms < 0:
        ms = 0
    h = ms // 3600000
    m = (ms % 3600000) // 60000
    s = (ms % 60000) // 1000
    rem = ms % 1000
    return f"{h:02d}:{m:02d}:{s:02d},{rem:03d}"


def group_ocr_lines(results) -> str:
    """Group RapidOCR detections into natural horizontal lines sorted top-to-bottom, left-to-right."""
    if not results:
        return ""
    boxes = []
    for item in results:
        pts, text = item[0], (item[1] or "").strip()
        if not text:
            continue
        ys = [p[1] for p in pts]
        xs = [p[0] for p in pts]
        y_min, y_max = min(ys), max(ys)
        x_min = min(xs)
        h = max(1.0, y_max - y_min)
        boxes.append((y_min, y_max, (y_min + y_max) / 2.0, h, x_min, text))
    if not boxes:
        return ""
    boxes.sort(key=lambda b: b[2])
    rows = []
    for b in boxes:
        placed = False
        for row in rows:
            ref = row[0]
            overlap = min(b[1], ref[1]) - max(b[0], ref[0])
            if overlap > 0.4 * min(b[3], ref[3]) or abs(b[2] - ref[2]) < 0.45 * min(b[3], ref[3]):
                row.append(b)
                placed = True
                break
        if not placed:
            rows.append([b])
    out_lines = []
    for row in rows:
        row.sort(key=lambda b: b[4])
        # Join adjacent tokens on the same horizontal row: CJK without forced spaces if punctuated, space otherwise
        parts = [b[5] for b in row]
        joined = parts[0]
        for p in parts[1:]:
            prev_c = joined[-1]
            next_c = p[0]
            if ("\u4e00" <= prev_c <= "\u9fff" or prev_c in "，。！？、：；”’）》") and (
                "\u4e00" <= next_c <= "\u9fff" or next_c in "“‘（《"
            ):
                joined += " " + p if prev_c not in "，。！？、：；" else p
            else:
                joined += " " + p
        out_lines.append(joined.strip())
    return "\n".join(l for l in out_lines if l)


def ocr_bgr_crop(ocr, bgr: np.ndarray) -> str:
    h, w = bgr.shape[:2]
    if h < 4 or w < 4:
        return ""
    # Skip nearly empty frames
    if int(bgr.max()) < 25:
        return ""
    if h < 48:
        scale = 2.0
        bgr = cv2.resize(bgr, None, fx=scale, fy=scale, interpolation=cv2.INTER_CUBIC)
        h, w = bgr.shape[:2]
    pad_px = 28
    canvas = np.zeros((h + pad_px * 2, w + pad_px * 2, 3), dtype=np.uint8)
    canvas[pad_px : pad_px + h, pad_px : pad_px + w] = bgr
    res, _ = ocr(canvas)
    return group_ocr_lines(res)


def decode_pgs_sup(path: str):
    """Pure-Python exact PGS .sup parser returning [(pts_ms, [(oy, bgra_img), ...])]."""
    with open(path, "rb") as f:
        data = f.read()
    pos, n = 0, len(data)
    palettes = {}
    objects = {}
    obj_bufs = {}
    pending_objs = []
    pcs_pts = 0
    events = []
    while pos + 13 <= n:
        if data[pos : pos + 2] != b"PG":
            pos += 1
            continue
        pts = struct.unpack(">I", data[pos + 2 : pos + 6])[0]
        pts_ms = int(round(pts / 90.0))
        seg_type = data[pos + 10]
        seg_len = struct.unpack(">H", data[pos + 11 : pos + 13])[0]
        seg = data[pos + 13 : pos + 13 + seg_len]
        pos += 13 + seg_len
        if seg_type == 0x16:  # PCS
            pcs_pts = pts_ms
            if len(seg) >= 11:
                comp_state = seg[7]
                if comp_state in (0x80, 0x40):
                    palettes.clear()
                    objects.clear()
                    obj_bufs.clear()
                pal_id = seg[9]
                num_obj = seg[10]
                pending_objs = []
                off = 11
                for _ in range(num_obj):
                    if off + 8 > len(seg):
                        break
                    oid, _wid, crop_flag, ox, oy = struct.unpack(">HBBHH", seg[off : off + 8])
                    off += 8
                    if crop_flag & 0x40:
                        off += 8
                    pending_objs.append((oid, pal_id, ox, oy))
        elif seg_type == 0x14:  # PDS
            if len(seg) >= 2:
                pid = seg[0]
                pal = np.zeros((256, 4), dtype=np.uint8)
                for off in range(2, len(seg) - 4, 5):
                    eid, y, cr, cb, a = seg[off : off + 5]
                    yf = y - 16.0
                    cbf = cb - 128.0
                    crf = cr - 128.0
                    r = np.clip(1.164 * yf + 1.793 * crf, 0, 255)
                    g = np.clip(1.164 * yf - 0.213 * cbf - 0.533 * crf, 0, 255)
                    b = np.clip(1.164 * yf + 2.112 * cbf, 0, 255)
                    pal[eid] = [b, g, r, a]
                palettes[pid] = pal
        elif seg_type == 0x15:  # ODS
            if len(seg) >= 4:
                oid = struct.unpack(">H", seg[0:2])[0]
                seq_flag = seg[3]
                if seq_flag & 0x80:
                    if len(seg) >= 11:
                        w, h = struct.unpack(">HH", seg[7:11])
                        obj_bufs[oid] = [w, h, bytearray(seg[11:])]
                else:
                    if oid in obj_bufs:
                        obj_bufs[oid][2].extend(seg[4:])
                if (seq_flag & 0x40) and oid in obj_bufs:
                    w, h, raw = obj_bufs.pop(oid)
                    objects[oid] = (w, h, bytes(raw))
        elif seg_type == 0x80:  # END
            if not pending_objs:
                events.append((pcs_pts, []))
            else:
                imgs = []
                for oid, pid, _ox, oy in sorted(pending_objs, key=lambda x: x[3]):
                    if oid not in objects or pid not in palettes:
                        continue
                    w, h, rle = objects[oid]
                    if w <= 0 or h <= 0:
                        continue
                    out = bytearray(w * h)
                    rpos, rlen = 0, len(rle)
                    y, x = 0, 0
                    while rpos < rlen and y < h:
                        b = rle[rpos]
                        rpos += 1
                        if b != 0:
                            if x < w:
                                out[y * w + x] = b
                            x += 1
                        else:
                            if rpos >= rlen:
                                break
                            f = rle[rpos]
                            rpos += 1
                            if f == 0:
                                y += 1
                                x = 0
                            else:
                                fl = f >> 6
                                cnt = f & 0x3F
                                if fl & 1:
                                    if rpos >= rlen:
                                        break
                                    cnt = (cnt << 8) | rle[rpos]
                                    rpos += 1
                                color = 0
                                if fl & 2:
                                    if rpos >= rlen:
                                        break
                                    color = rle[rpos]
                                    rpos += 1
                                end_x = min(w, x + cnt)
                                if end_x > x and color != 0:
                                    out[y * w + x : y * w + end_x] = bytes([color]) * (end_x - x)
                                x += cnt
                    idx = np.frombuffer(out, dtype=np.uint8).reshape(h, w)
                    bgra = palettes[pid][idx]
                    imgs.append((oy, bgra))
                events.append((pcs_pts, imgs))
    return events


def ocr_pgs_sup(ocr, sup_path: str):
    events = decode_pgs_sup(sup_path)
    raw_cues = []
    for i, (pts_ms, imgs) in enumerate(events):
        if not imgs:
            continue
        next_pts = events[i + 1][0] if i + 1 < len(events) else pts_ms + 3000
        end_ms = next_pts if next_pts > pts_ms else pts_ms + 2500
        if end_ms - pts_ms > 10000:
            end_ms = pts_ms + 8000
        if end_ms - pts_ms < 250:
            end_ms = pts_ms + 300
        parts = []
        for _oy, bgra in imgs:
            alpha = bgra[:, :, 3:4].astype(np.float32) / 255.0
            bgr = (bgra[:, :, :3].astype(np.float32) * alpha).astype(np.uint8)
            txt = ocr_bgr_crop(ocr, bgr)
            if txt:
                parts.append(txt)
        full = "\n".join(parts).strip()
        if full:
            raw_cues.append([pts_ms, end_ms, full])
    return raw_cues


def ocr_vobsub_container(ocr, path: str, stream_idx: int):
    import av

    c = av.open(path)
    try:
        if stream_idx >= 0 and stream_idx < len(c.streams):
            st = c.streams[stream_idx]
        else:
            subs = [s for s in c.streams if s.type == "subtitle"]
            if not subs:
                return []
            st = subs[0]

        raw_cues = []
        kernel = np.ones((3, 3), np.uint8)
        for pkt in c.demux(st):
            if pkt.pts is None:
                continue
            sset = st.codec_context.decode2(pkt)
            if not sset or len(sset) == 0:
                continue
            base_ms = int(round(float(pkt.pts * st.time_base) * 1000.0))
            start_ms = base_ms + int(sset.start_display_time or 0)
            end_dt = int(sset.end_display_time or 0)
            if 100 < end_dt < 30000:
                end_ms = base_ms + end_dt
            elif pkt.duration and pkt.duration > 0:
                end_ms = start_ms + int(round(float(pkt.duration * st.time_base) * 1000.0))
            else:
                end_ms = start_ms + 3000
            if end_ms - start_ms > 10000:
                end_ms = start_ms + 8000
            if end_ms <= start_ms:
                end_ms = start_ms + 1500

            parts = []
            for rect in sorted(sset, key=lambda r: r.y):
                w, h = rect.width, rect.height
                if w <= 2 or h <= 2 or len(rect.planes) < 1:
                    continue
                buf = np.frombuffer(rect.planes[0], dtype=np.uint8)
                ls = len(buf) // h
                idx = buf[: ls * h].reshape(h, ls)[:, :w]
                vals, counts = np.unique(idx, return_counts=True)
                if len(vals) < 2:
                    continue
                bg = int(vals[int(np.argmax(counts))])
                non_bg = [(int(cnt), int(v)) for v, cnt in zip(vals.tolist(), counts.tolist()) if int(v) != bg]
                img = np.zeros((h, w), dtype=np.uint8)
                if len(non_bg) >= 2:
                    dil_bg = cv2.dilate((idx == bg).astype(np.uint8), kernel)
                    touch_ratio = {}
                    for cnt, v in non_bg:
                        mask = idx == v
                        touch_ratio[v] = float(np.sum(mask & (dil_bg > 0))) / max(1, cnt)
                    outline_v = max(touch_ratio, key=touch_ratio.get)
                    for _cnt, v in non_bg:
                        img[idx == v] = 45 if v == outline_v else 255
                else:
                    img[idx != bg] = 255
                bgr = cv2.cvtColor(img, cv2.COLOR_GRAY2BGR)
                txt = ocr_bgr_crop(ocr, bgr)
                if txt:
                    parts.append(txt)
            full = "\n".join(parts).strip()
            if full:
                raw_cues.append([start_ms, end_ms, full])
        return raw_cues
    finally:
        c.close()


def merge_and_clean_cues(raw_cues):
    if not raw_cues:
        return []
    raw_cues.sort(key=lambda x: x[0])
    merged = []
    for st, et, txt in raw_cues:
        if merged and merged[-1][2] == txt and st - merged[-1][1] <= 350:
            merged[-1][1] = max(merged[-1][1], et)
            continue
        if merged and st < merged[-1][1]:
            merged[-1][1] = max(merged[-1][0] + 200, st - 10)
        if et <= st:
            et = st + 1200
        merged.append([st, et, txt])
    return merged


def write_srt(cues, out_path: str):
    os.makedirs(os.path.dirname(os.path.abspath(out_path)), exist_ok=True)
    tmp = out_path + ".tmp"
    with open(tmp, "w", encoding="utf-8", newline="\n") as f:
        for i, (st, et, txt) in enumerate(cues, 1):
            f.write(f"{i}\n{fmt_srt_time(st)} --> {fmt_srt_time(et)}\n{txt}\n\n")
    os.replace(tmp, out_path)


def main():
    if len(sys.argv) < 5:
        print("usage: sub_ocr.py <input> <stream_index> <PGS|VOBSUB> <out_srt>", file=sys.stderr)
        sys.exit(2)
    in_path = sys.argv[1]
    stream_idx = int(sys.argv[2])
    fmt = sys.argv[3].upper()
    out_srt = sys.argv[4]

    t0 = time.monotonic()
    from rapidocr_onnxruntime import RapidOCR

    ocr = RapidOCR(intra_op_num_threads=4)
    if fmt == "PGS" and in_path.lower().endswith(".sup"):
        raw = ocr_pgs_sup(ocr, in_path)
    else:
        raw = ocr_vobsub_container(ocr, in_path, stream_idx)
    cues = merge_and_clean_cues(raw)
    write_srt(cues, out_srt)
    print(json.dumps({"cues": len(cues), "elapsedSec": round(time.monotonic() - t0, 2)}))


if __name__ == "__main__":
    main()
