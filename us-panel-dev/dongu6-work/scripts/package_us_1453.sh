#!/usr/bin/env bash
# RECONSTRUCTED — NOT ORIGINAL (Döngü 7 ticari paket, 2026-12-18)
# Builds commercial Windows EXEs then publishes customer-facing names:
#   US_1453.exe (amd64) + companion 386 + SHA256SUMS + MANIFEST
# No API keys / webhook secrets are embedded beyond public HTTPS URLs.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

OUT_DIR="${OUT_DIR:-$ROOT/evidence/dongu7-ticari-20261218/packaging}"
COMM_DIR="${COMM_DIR:-$ROOT/evidence/windows-build-commercial}"
mkdir -p "$OUT_DIR"

bash "$ROOT/scripts/build_windows_commercial.sh"

AMD64="$COMM_DIR/us-panel-commercial-windows-amd64.exe"
I386="$COMM_DIR/us-panel-commercial-windows-386.exe"
test -f "$AMD64"
test -f "$I386"

cp -f "$AMD64" "$OUT_DIR/US_1453.exe"
cp -f "$I386" "$OUT_DIR/US_1453-windows-386.exe"
cp -f "$COMM_DIR/BUILD_INFO.txt" "$OUT_DIR/BUILD_INFO.txt"

(
  cd "$OUT_DIR"
  sha256sum US_1453.exe US_1453-windows-386.exe BUILD_INFO.txt > SHA256SUMS
)

AMD_SHA="$(awk '/US_1453.exe$/{print $1}' "$OUT_DIR/SHA256SUMS")"
I386_SHA="$(awk '/US_1453-windows-386.exe$/{print $1}' "$OUT_DIR/SHA256SUMS")"
AMD_SIZE="$(wc -c < "$OUT_DIR/US_1453.exe" | tr -d ' ')"
I386_SIZE="$(wc -c < "$OUT_DIR/US_1453-windows-386.exe" | tr -d ' ')"
PATCH_SHA="$(awk -F= '/^r13bPatchSHA=/{print $2}' "$OUT_DIR/BUILD_INFO.txt")"
GIT_SHA="$(git -C "$ROOT/../.." rev-parse HEAD 2>/dev/null || echo unknown)"

cat > "$OUT_DIR/MANIFEST.txt" <<EOF
product=KAN.US US Panel
artifact=US_1453.exe
channel=commercial
commercial_ready=false
claim=RECONSTRUCTED_NOT_ORIGINAL_DOT12
git_sha=${GIT_SHA}
r13bPatchSHA=${PATCH_SHA}
embeddedGatewayURL=https://api.kanus.org
embeddedLicenseURL=https://api.kanus.org
shopifyOrdersPaidHook=https://api.kanus.org/webhooks/shopify/orders-paid
shopFront=https://shop.kanus.org
site=https://kanus.org
files:
  US_1453.exe size=${AMD_SIZE} sha256=${AMD_SHA}
  US_1453-windows-386.exe size=${I386_SIZE} sha256=${I386_SHA}
notes:
  - No Shopify/HMAC/API secrets in EXE (HTTPS public URLs only).
  - Native Windows WebView2 smoke required before commercial_ready.
  - Owner unlimited bridge is never paid-customer proof.
EOF

echo "Packaged under $OUT_DIR"
cat "$OUT_DIR/SHA256SUMS"
cat "$OUT_DIR/MANIFEST.txt"
