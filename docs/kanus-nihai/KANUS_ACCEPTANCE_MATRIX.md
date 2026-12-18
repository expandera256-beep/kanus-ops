---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Acceptance Matrix (AC-01…AC-13)

**Overall: NO-GO** · `commercial_ready=false`  
**Base tip:** `cursor/us-panel-dongu7-ecd3` @ `979dcab (rewritten post-#5; was 33c89994)` (PR #5 merge; includes `39f1c35`)  
**Branch:** `cursor/kanus-nihai-ac-8475` · **Zaman:** 2026-12-18 06:45 Europe/Istanbul  
**Etiketler:** PASS / FAIL / BLOCKED / NOT RUN / DOĞRULANMADI — skip ≠ PASS.

| ID | Kapı | Sonuç | Komut / yöntem | Kanıt | Zaman (TR) |
|---|---|---|---|---|---|
| AC-01 | Kaynak envanteri / özgün `.12` süreklilik | **BLOCKED** | Özgün yollar yok; rekonstrüksiyon ≠ süreklilik | inventory | 06:40 |
| AC-02 | Panel birim/CI regresyon | **PASS** (kısmi) | Hedefli Go + CI | p0-tests | 06:40 |
| AC-03 | Attachments `.12` kapasite | **PASS** | unit | unit | 06:40 |
| AC-04 | HTTP MCP + bağlantı | **PASS** (birim) | unit | unit | 06:40 |
| AC-05 | max_tokens + owner≠paid | **PASS** (birim) | unit | unit | 06:40 |
| AC-06 | Windows cross-build + SHA | **PASS** | build scripts | media | 06:24 |
| AC-07 | Native Windows WebView2 | **BLOCKED** | Linux VM; VPS Ubuntu | `evidence/nihai-ac-20261218/windows/` | 06:45 |
| AC-08 | Paid fixture | **PASS** | unit | unit | 06:40 |
| AC-09 | Canlı Shopify/ödeme/teslim | **FAIL** (kısmi) | `#1004` PAID + Shopify onay maili; lisans webhook yok | shopify/AC09_ORDER.json | 06:45 |
| AC-10 | Canlı `.12` SHA HTTPS | **PASS** | curl + Hostinger read | SHA256SUMS_live | 06:45 |
| AC-11 | Hostinger yeni sürüm publish | **BLOCKED** | tek-dosya put yok; kök deploy reddedildi | Hostinger MCP | 06:45 |
| AC-12 | Metin GPU inference | **BLOCKED** | gcloud kurulu, credential yok | gpu/AC12_BLOCKED.txt | 06:45 |
| AC-13 | FLUX + yasal politika | **FAIL** (kısmi) | legal HTTP 200; FLUX BLOCKED | site/LEGAL_PAGES_HTTP.txt | 06:45 |

## Notlar

- Overall **NO-GO**. `commercial_ready=false`.  
- Detay: repo `docs/kanus-nihai/` + `us-panel-dev/dongu6-work/evidence/nihai-ac-20261218/`.
