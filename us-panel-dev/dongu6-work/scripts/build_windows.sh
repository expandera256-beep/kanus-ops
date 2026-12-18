#!/usr/bin/env bash
# RECONSTRUCTED — NOT ORIGINAL (Döngü 6+, 2026-12-18)
# Cross-build Windows amd64/386 GUI binaries with r13bPatchSHA ldflag.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

PATCH_SHA="${R13B_PATCH_SHA:-}"
if [[ -z "$PATCH_SHA" ]]; then
  if [[ -f HASHES.txt ]]; then
    PATCH_SHA="$(awk 'NR==1{print $1}' HASHES.txt)"
  else
    PATCH_SHA="$(find . -type f \( -name '*.go' -o -name 'gui.html' \) ! -path './evidence/*' | sort | xargs sha256sum | sha256sum | awk '{print $1}')"
  fi
fi
if [[ ${#PATCH_SHA} -ne 64 ]]; then
  echo "r13bPatchSHA must be 64 hex chars, got len=${#PATCH_SHA}" >&2
  exit 1
fi

ICON_SRC="${ICON_SRC:-}"
if [[ -z "$ICON_SRC" ]]; then
  for cand in \
    "$ROOT/../../us-panel/brand/ico/kanus-us.ico" \
    "$ROOT/../us-panel/brand/ico/kanus-us.ico" \
    "/agent/repos/kanus-ops/us-panel/brand/ico/kanus-us.ico"; do
    if [[ -f "$cand" ]]; then ICON_SRC="$cand"; break; fi
  done
fi

OUT_DIR="${OUT_DIR:-$ROOT/evidence/windows-build}"
mkdir -p "$OUT_DIR"
LDFLAGS="-s -w -H=windowsgui -X main.r13bPatchSHA=${PATCH_SHA}"

build_one() {
  local arch="$1"
  local out="$OUT_DIR/us-panel-windows-${arch}.exe"
  echo "Building GOOS=windows GOARCH=${arch} -> ${out}"
  GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o "$out" .
  sha256sum "$out" | tee "$OUT_DIR/us-panel-windows-${arch}.sha256"
  wc -c "$out" | tee "$OUT_DIR/us-panel-windows-${arch}.size"
}

build_one amd64
build_one 386

cat > "$OUT_DIR/BUILD_INFO.txt" <<EOF
r13bPatchSHA=${PATCH_SHA}
ldflags=${LDFLAGS}
icon_src=${ICON_SRC:-NONE}
asInvoker=yes
PerMonitorV2=documented (VERSIONINFO via external resource tooling when available)
WebView2_missing=show TR/EN install guidance + local browser fallback (window_windows.go)
EOF

echo "Windows builds OK under $OUT_DIR"
