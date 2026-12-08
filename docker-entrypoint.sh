#!/bin/sh
set -eu

DATA_DIR="${JUMAI_DATA_DIR:-/app/data}"
POSTERS_DIR="${JUMAI_POSTERS_DIR:-/app/data/posters}"

mkdir -p "$DATA_DIR" "$POSTERS_DIR"

# Seed built-in preset posters into the persistent posters directory if missing
if [ -d /app/defaults/posters ]; then
  for f in /app/defaults/posters/*; do
    [ -e "$f" ] || continue
    base="$(basename "$f")"
    if [ ! -e "$POSTERS_DIR/$base" ]; then
      cp "$f" "$POSTERS_DIR/$base"
    fi
  done
fi

exec /app/jumai "$@"
