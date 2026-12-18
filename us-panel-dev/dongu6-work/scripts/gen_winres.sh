#!/usr/bin/env bash
# RECONSTRUCTED — NOT ORIGINAL (Döngü 7)
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"
ICON_SRC="${ICON_SRC:-}"
for cand in \
  "$ROOT/../../us-panel/brand/ico/kanus-us.ico" \
  "/agent/repos/kanus-ops/us-panel/brand/ico/kanus-us.ico"; do
  [[ -f "$cand" ]] && ICON_SRC="$cand" && break
done
if [[ -z "${ICON_SRC}" ]]; then
  echo "icon missing — SKIP PE resources" >&2
  exit 0
fi
mkdir -p winres
cp -f "$ICON_SRC" winres/app.ico
if ! command -v go-winres >/dev/null; then
  echo "go-winres not installed — SKIP (NOT TESTED)" >&2
  exit 0
fi
go-winres simply --arch amd64,386 --out rsrc --manifest gui \
  --product-name "US Panel" \
  --file-description "KAN.US US Panel AI Engineering Studio" \
  --copyright "Copyright KAN.US" \
  --original-filename "us-panel.exe" \
  --product-version "0.7.0" \
  --file-version "0.7.0" \
  --icon winres/app.ico
echo "wrote rsrc_windows_*.syso"
