#!/usr/bin/env bash
# Incremental mirror of /opt/kino/data/media/ to external T7 drive with checksum verification.
# Usage: bash /root/src/Kino/deploy/sync-media-t7.sh /mnt/t7/kino-media
set -euo pipefail
TARGET="${1:?Usage: sync-media-t7.sh <t7_target_dir>}"
SRC="/opt/kino/data/media/"
[[ -d "$SRC" ]] || { echo "Missing $SRC" >&2; exit 1; }
mkdir -p "$TARGET"
rsync -avh --progress --checksum --partial --delete-delay "$SRC" "$TARGET/"
echo "Verified incremental mirror from $SRC -> $TARGET"
