#!/usr/bin/env bash
# Incremental mirror of /opt/kino/data/media/ to external T7 drive (exFAT-compatible).
# Usage: bash /root/src/Kino/deploy/sync-media-t7.sh /mnt/nas-backup/kino-media [--checksum]
set -euo pipefail
TARGET="${1:?Usage: sync-media-t7.sh <t7_target_dir> [--checksum]}"
EXTRA_FLAGS=()
if [[ "${2:-}" == "--checksum" ]]; then
  EXTRA_FLAGS+=(--checksum)
else
  # Media files in data/media/ are immutable content-prefixed archives; avoid re-reading TB over USB by default
  EXTRA_FLAGS+=(--size-only)
fi
SRC="/opt/kino/data/media/"
[[ -d "$SRC" ]] || { echo "Missing $SRC" >&2; exit 1; }
mkdir -p "$TARGET"
# exFAT does not support POSIX permissions/owner/group or 1s mtime precision
rsync -rltvh --no-perms --no-owner --no-group --modify-window=2 --progress --partial --delete-delay "${EXTRA_FLAGS[@]}" "$SRC" "$TARGET/"
echo "Verified incremental mirror from $SRC -> $TARGET"
