---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Changelog (ticari/devral hattı)

## 2026-12-18 (Europe/Istanbul)

### Post-merge nihai AC (`cursor/kanus-nihai-ac-8475`)

- PR #5 merged → dongu7 tip `33c89994` (includes `39f1c35`).  
- Shopify canlı: order `#1004` PAID + onay e-postası; lisans webhook yok → AC-09 FAIL (kısmi).  
- AC-07/11/12 BLOCKED (Windows yok; Hostinger tek-dosya put yok; gcloud credential yok).  
- AC-13 legal HTTP 200; FLUX BLOCKED.  
- `commercial_ready=false` · Overall NO-GO.

### `4f81d85` — PR #5 (merged)

- `.12` attach kapasite kapıları (12 / 256 KiB / 1 MiB).  
- HTTP MCP bağlantı profili CRUD/select/probe (`conn-*`).  
- Sandbox politika katmanı (RECONSTRUCTED).  
- Paid-customer fixture acceptance testi.  
- Site HTTPS hash + WebView2 blocker kanıtı.  
- CI PASS.

### `8e1d2bd`

- Pipeline CI: `panel/` / pipeline yoksa skip (FAIL yerine).

### `75a1a4b`

- max_tokens omit; owner≠paid; AryanWarrior release/website/web-policies extract (`panel/` yok).

### Döngü 7 / 6 (PR #3 / #2)

- Ask/admin/checkpoint harden; UI/API wiring; PE; REA/trial — ayrı PR’lar, kapatılmadı.

### PR #7 follow-up (06:52 TR)

- AC-11 staging Hostinger deploy: `aerial-limegreen-tapir-48.hostingersite.com` (kanus.org root untouched).
- AC-09: live `api.kanus.org` license hook verified; Shopify MCP blocks webhook create.
- AC-12: `list-available-secrets=[]` — no GCP SA; remains BLOCKED.
- `commercial_ready=false` · Overall NO-GO.

### Geliştirme devam (06:55 TR) — PASS uydurma yok

- Commercial default gateway/license → `https://api.kanus.org`
- Snap: `licenseURL` + `shopFront`
- Ask mode: ek mutating deny (`git add`, `sed -i`, pip/npm uninstall)
- Docs: `SHOPIFY_WEBHOOK_WIRING.md`
- Commercial Windows rebuild SHA amd64 `26fa78b7…` / 386 `f29038f9…`
