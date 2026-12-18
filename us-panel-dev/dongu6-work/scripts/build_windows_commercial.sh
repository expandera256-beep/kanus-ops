#!/usr/bin/env bash
# RECONSTRUCTED — NOT ORIGINAL (Döngü 6+ ticari Windows derlemesi, 2026-12-18)
# Commercial desktop EXE: releaseChannel=commercial, no local tunnel bypass.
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
# Default to live api.kanus.org unless overridden (public URL, not a secret).
GATEWAY_URL="${US_EMBEDDED_GATEWAY_URL:-https://api.kanus.org}"
LICENSE_URL="${US_EMBEDDED_LICENSE_URL:-${GATEWAY_URL}}"
OUT_DIR="${OUT_DIR:-$ROOT/evidence/windows-build-commercial}"
mkdir -p "$OUT_DIR"

LDFLAGS="-s -w -H=windowsgui -X main.r13bPatchSHA=${PATCH_SHA} -X main.releaseChannel=commercial"
LDFLAGS="${LDFLAGS} -X main.embeddedGatewayURL=${GATEWAY_URL}"
LDFLAGS="${LDFLAGS} -X main.embeddedLicenseURL=${LICENSE_URL}"

build_one() {
  local arch="$1"
  local out="$OUT_DIR/us-panel-commercial-windows-${arch}.exe"
  echo "Building commercial GOOS=windows GOARCH=${arch} -> ${out}"
  GOOS=windows GOARCH="$arch" CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o "$out" .
  sha256sum "$out" | tee "$OUT_DIR/us-panel-commercial-windows-${arch}.sha256"
  wc -c "$out" | tee "$OUT_DIR/us-panel-commercial-windows-${arch}.size"
}

build_one amd64
build_one 386

cat > "$OUT_DIR/BUILD_INFO.txt" <<EOF
channel=commercial
r13bPatchSHA=${PATCH_SHA}
ldflags=${LDFLAGS}
embeddedGatewayURL=${GATEWAY_URL}
embeddedLicenseURL=${LICENSE_URL}
shopifyOrdersPaidHook=https://api.kanus.org/webhooks/shopify/orders-paid
note=Client fail-closes without HTTPS account session. Live SMTP/Shopify/DNS are server-side (Demir-gated). Overall commercial_ready stays false until AC matrix GO.
EOF

echo "Commercial Windows builds OK under $OUT_DIR"
