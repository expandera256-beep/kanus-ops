---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Acceptance Matrix (AC-01…AC-13)

**Overall: NO-GO** · `commercial_ready=false`  
**Base tip:** `cursor/us-panel-dongu7-ecd3` @ `979dcab`  
**Branch:** `cursor/kanus-nihai-ac-8475` · **Zaman:** 2026-12-18 06:52 Europe/Istanbul  
**Etiketler:** PASS / FAIL / BLOCKED / NOT RUN / DOĞRULANMADI — skip ≠ PASS.

| ID | Kapı | Sonuç | Komut / yöntem | Kanıt | Zaman (TR) |
|---|---|---|---|---|---|
| AC-01 | Özgün `.12` süreklilik | **BLOCKED** | Özgün kaynak yolları yok | inventory | 06:40 |
| AC-02 | Panel birim/CI | **PASS** (kısmi) | Hedefli Go + CI | PR #7 CI | 06:46 |
| AC-03 | Attachments `.12` | **PASS** | unit | unit | 06:40 |
| AC-04 | HTTP MCP bağlantı | **PASS** (birim) | unit | unit | 06:40 |
| AC-05 | max_tokens + owner≠paid | **PASS** (birim) | unit | unit | 06:40 |
| AC-06 | Windows cross-build + SHA | **PASS** | build scripts | media | 06:24 |
| AC-07 | Native Windows WebView2 | **BLOCKED** | Linux VM; VPS Ubuntu only | windows/AC07_BLOCKED.txt | 06:45 |
| AC-08 | Paid fixture | **PASS** | unit | unit | 06:40 |
| AC-09 | Canlı Shopify/ödeme/teslim | **FAIL** (kısmi) | `#1004` PAID + onay maili; `api.kanus.org` hook canlı (POST 401 HMAC); Shopify MCP webhookSubscriptionCreate BLOCKED; store webhooks hâlâ `[]` | shopify/* | 06:52 |
| AC-10 | Canlı `.12` SHA HTTPS | **PASS** | curl + Hostinger read | SHA256SUMS_live | 06:45 |
| AC-11 | Hostinger ticari publish | **PASS** (staging) | Free subdomain deploy (kök kanus.org dokunulmadı); EXE+SHA HTTPS 200 | hostinger/AC11_STAGING_DEPLOY.txt | 06:50 |
| AC-12 | Metin GPU inference | **BLOCKED** | list-available-secrets=[]; gcloud auth yok; credential uydurulmadı | gcp/AC12_SECRETS_CHECK.txt | 06:52 |
| AC-13 | FLUX + yasal politika | **FAIL** (kısmi) | Legal HTTP 200; FLUX/GPU BLOCKED | site/LEGAL_PAGES_HTTP.txt | 06:45 |

## Notlar

- AC-11 staging: `https://aerial-limegreen-tapir-48.hostingersite.com/` — müşteriye açılmış ticari sürüm değil.
- AC-09 Admin webhook hedefi: `https://api.kanus.org/webhooks/shopify/orders-paid` → https://admin.shopify.com/store/kanus-test/settings/notifications
- Overall **NO-GO**. `commercial_ready=false`.
