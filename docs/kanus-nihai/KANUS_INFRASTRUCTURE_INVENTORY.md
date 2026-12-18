---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Infrastructure Inventory

**Zaman:** 2026-12-18 06:40 Europe/Istanbul

## Repos

| Repo | Rol | İzin | Tip SHA |
|---|---|---|---|
| `expandera256-beep/kanus-ops` | Yazma | pull+push+admin | `main` `37f5b125…`; PR#5 `4f81d85` |
| `AryanWarrior1915/kanus-ops` | Referans | pull only | `b4068ae26803…` |

Yerel: `/agent/repos/kanus-ops`, `/agent/repos/kanus-ops-aryan`

## Branches / PRs (açık — kapatılmadı)

| PR | Dal | SHA (tip) |
|---|---|---|
| #5 | `cursor/kanus-devral-commercial-8475` | `4f81d85` |
| #3 | `cursor/us-panel-dongu7-ecd3` | `0371c4a` |
| #2 | `cursor/us-panel-dongu6-86b2` | `adb4a178` |
| #1 | `cursor/chatgpt-satis-hazir-kit-a10e` | `1597cff` |

## Panel trees

| Yol | Not |
|---|---|
| `us-panel-dev/dongu6-work/` | Aktif RECONSTRUCTED çalışma ağacı |
| `us-panel-dev/pinned/v12/` | Aggregate `f4e1477c…8163ee8f` — dokunulmadı |
| `us-panel-dev/r13h/term` | NOT FOUND |
| Özgün `attachments.go` vb. | MISSING |
| Aryan `panel/` | Deneysel; ürün değil; #5’e kopyalanmadı |

## Hostinger (salt okunur)

- Domain `kanus.org`: enabled, user `u346856246`, order `1010284397`, root `…/public_html`, type `other`.  
- Yazma/deploy bu turda yok.

## GPU (politika — başlatılmadı)

- Project `project-27082a40-6083-4952-9db`, zone `europe-west4-b`, VM `ds-a100`, model `deepseek-v4.1-flash`.  
- Ücretli start → Demir onayı.

## Media / artifacts

- `/cursor/stores/bc-4ff3a44d-8747-4ef4-bcd7-d0133f42f6ca/media/us-panel-builds-latest/`
- `/opt/cursor/artifacts/` (aynı build aynası)
- Repo evidence: `us-panel-dev/dongu6-work/evidence/`

## Canlı ürün kimlikleri (korunur)

- Windows EXE SHA `7a826392097b…`  
- Site HTML `78aac6c962…` · JS `265beadacd8d…`

## 2026-12-18 06:45 TR refresh

- Hostinger VPS: `srv1662550` Ubuntu 24.04, `srv2133566` Ubuntu 26.04 — **no Windows**.
- Shopify connected: `kanus-test` (webhookSubscriptions empty).
- GCP: gcloud CLI present; **no accounts**.

## 2026-12-18 06:52 TR

- Staging site: `aerial-limegreen-tapir-48.hostingersite.com` (u346856246, order 1010284397).
- License API: `https://api.kanus.org/healthz` → ok.
- App secrets (cursor-cloud): empty — no GCP SA.
