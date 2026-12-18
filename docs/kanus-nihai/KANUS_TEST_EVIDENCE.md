---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Test Evidence

**Commit:** `4f81d85d2b745d6d25d56af53df8dc06d36fb29a`  
**Zaman:** 2026-12-18 06:40 Europe/Istanbul

## P0 hedefli Go (PASS)

```text
cd /agent/repos/kanus-ops/us-panel-dev/dongu6-work
go test -count=1 -run 'TestAttachEnforces|TestConn|TestSandbox|TestCommercialLocalAdmin|TestPostCompletionOmits|TestPaidCustomer' ./...
# → ok kiyas; ok kiyas/licensesrv
```

Log: agent shell `/tmp/kanus-p0-tests.log` (oturum).

## Windows cross-build (PASS) — 06:24 TR

```text
bash scripts/build_windows.sh
bash scripts/build_windows_commercial.sh
```

Kanıt yolları: `/cursor/stores/bc-4ff3a44d-8747-4ef4-bcd7-d0133f42f6ca/docs/us-panel-latest-build.md`  
Media: `/cursor/stores/bc-4ff3a44d-8747-4ef4-bcd7-d0133f42f6ca/media/us-panel-builds-latest/`

| Artifact | SHA-256 |
|---|---|
| source zip | `d314511491c6ab07a2e16813c303c887e7226515ee17c8b23cf7ee9ece173e08` |
| windows amd64 | `633e2d07c0fb36e5a8c3cfb81cbf71887857417b7769ceb6bd88f1935d1ce84e` |
| windows 386 | `343d2ac8ea9a90ca3d57670aed9447827627d239c3b6cf2087508c18f944a988` |
| commercial amd64 | `a4e270bcd15ae2918d629d979c87b4871ae78113fbc757dff86da197463dd374` |
| commercial 386 | `b6a975d2b01213fd0f1878f5f708d8686acda81b79c9d0466004f2c5a73fef0c` |

## Site HTTPS readback (PASS)

Index `78aac6c962…`; JS `265beadacd8d…`; `.12` EXE `7a826392097b…` — `evidence/commercial-accept-20261218/site-readback/`.

## Native Windows (BLOCKED)

```text
# Linux VM — WebView2 koşmaz
cat evidence/commercial-accept-20261218/windows-smoke/WEBVIEW2_BLOCKER.txt
```

## CI PR #5

| SHA | Sonuç |
|---|---|
| `4f81d85` | PASS (6 check) |
| `8e1d2bd` | PASS |
| `75a1a4b` | FAIL (panel tree yok; sonradan gate) |

## Canlı Shopify AC-09 (2026-12-18 06:44 TR)

- Store: `kanus-test.myshopify.com`  
- Order [#1004](https://admin.shopify.com/store/kanus-test/orders/19145462710525) · PAID · US-CREDIT-1 · $2.98  
- Shopify sipariş onay e-postası: SENT  
- `webhookSubscriptions`: **[]** → KAN.US lisans anahtarı e-postası **NOT_VERIFIED**  
- Kanıt: `us-panel-dev/dongu6-work/evidence/nihai-ac-20261218/shopify/AC09_ORDER.json`

## GPU AC-12 (BLOCKED)

- gcloud 596.0.1 kurulu; credentialed accounts: none  
- Kanıt: `evidence/nihai-ac-20261218/gpu/AC12_BLOCKED.txt`

## Hostinger AC-11 (BLOCKED — no root wipe)

- Live SHA256SUMS readback refreshed  
- Full `hosting_deploy` to site root **not** executed  
- Kanıt: `evidence/nihai-ac-20261218/hostinger/`

Mock HTTP 200 ≠ inference. Cross-compile ≠ native GUI. Shopify confirmation ≠ license-key delivery.

## AC-11 staging Hostinger (PASS staging) — 06:50 TR

- Domain: https://aerial-limegreen-tapir-48.hostingersite.com/
- Deploy: `hosting_deploy` static path → status deployed
- HTTPS: index/BUILD_INFO/SHA/EXE all 200; amd64 SHA `a4e270bcd15ae291…`
- `kanus.org` root: **not** deployed

## AC-09 webhook path (06:52 TR)

- `api.kanus.org/healthz` → 200 ok
- POST orders-paid without HMAC → 401 unauthorized
- Shopify MCP `webhookSubscriptionCreate` → blocked (safety)
