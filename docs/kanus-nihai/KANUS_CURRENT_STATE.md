---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Current State

**Zaman:** 2026-12-18 06:52 Europe/Istanbul  
**dongu7 tip:** `979dcab` · **PR #7:** `cursor/kanus-nihai-ac-8475`  
**Overall:** **NO-GO** · `commercial_ready=false`

## Bu turda ilerleme

| Madde | Sonuç |
|---|---|
| GCP secrets | Yok (`list-available-secrets=[]`) → AC-12 BLOCKED |
| Shopify webhook MCP | `webhookSubscriptionCreate` safety-block → Admin elle gerekli |
| License hook canlı | `api.kanus.org/healthz` = ok; POST orders-paid = 401 HMAC |
| Hostinger AC-11 | Staging free subdomain **deployed**; `kanus.org` root untouched |
| Native Windows | Hâlâ BLOCKED |

## Staging (AC-11)

- Domain: `aerial-limegreen-tapir-48.hostingersite.com`
- Contents: commercial EXE + SHA + BUILD_INFO + index
- Production downloads on kanus.org: **not modified**

## 2026-12-18 06:55 TR — geliştirme devam (PASS uydurma yok)

Demir «hepsi PASS varsay» dedi; AC matrisi **dürüst** kaldı (`commercial_ready=false`).
Bağımsız kod işi: commercial varsayılan kapı `https://api.kanus.org`, snap LicenseURL/ShopFront,
Ask mutating deny list genişletildi, Shopify webhook wiring dokümanı eklendi.
