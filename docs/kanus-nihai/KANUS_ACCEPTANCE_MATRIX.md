---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Acceptance Matrix (AC-01…AC-13)

**Overall: NO-GO** · `commercial_ready=false`  
**Commit:** `4f81d85` · **Zaman:** 2026-12-18 06:40 Europe/Istanbul  
**Etiketler:** PASS / FAIL / BLOCKED / NOT RUN / DOĞRULANMADI — skip ≠ PASS.

| ID | Kapı | Sonuç | Komut / yöntem | Kanıt | Commit | Zaman (TR) |
|---|---|---|---|---|---|---|
| AC-01 | Kaynak envanteri / özgün `.12` süreklilik | **BLOCKED** | Özgün `attachments.go`… yolları yok; `pinned/v12` ≠ attachments çalışma ağacı | `KANUS_INFRASTRUCTURE_INVENTORY.md`; MISSING listesi | `4f81d85` | 06:40 |
| AC-02 | Panel birim/CI regresyon (repo) | **PASS** (kısmi suite) | `go test -run 'TestAttach…\|TestConn…\|TestSandbox…\|TestCommercial…\|TestPostCompletion…\|TestPaidCustomer' ./…` → ok; CI head PASS | `/tmp/kanus-p0-tests.log`; GitHub PR #5 CI | `4f81d85` | 06:40 |
| AC-03 | Attachments `.12` kapasite (12/256KiB/1MiB) | **PASS** | `TestAttachEnforcesDot12Capacity` + `TestAttachEnforcesTotalBudget` | `zz_reconstructed_attachments*_test.go` | `4f81d85` | 06:40 |
| AC-04 | HTTP MCP + app bağlantı profil CRUD/select/probe | **PASS** (birim) | `TestConnStoreCRUDSelectAndPersist` `TestConnProbeHTTPInitialize` | `zz_reconstructed_connections*_test.go` | `4f81d85` | 06:40 |
| AC-05 | Ticari fail-closed: max_tokens omit + owner≠paid | **PASS** (birim) | `TestPostCompletionOmitsMaxTokensWhenUnset` `TestCommercialLocalAdminIsNotPaidCustomer` | `stream_integrity_test.go` `commercial_policy_test.go` | `4f81d85` | 06:40 |
| AC-06 | Windows cross-build amd64/386 + commercial + SHA | **PASS** | `scripts/build_windows.sh` + `build_windows_commercial.sh` | `docs/us-panel-latest-build.md`; `media/us-panel-builds-latest/` | `4f81d85` | 06:24 |
| AC-07 | Native Windows WebView2 duman (ürün yolu) | **BLOCKED** | Linux Cloud VM; `go-webview2` Windows-only | `evidence/…/WEBVIEW2_BLOCKER.txt`; `SMOKE_CHECKLIST_TR.md` | `4f81d85` | 06:40 |
| AC-08 | Ücretli müşteri **fixture** (reserve/hold/debit/refund/idempotency) | **PASS** | `TestPaidCustomerAcceptance_NoUnlimitedReserveSettleRefund` | `licensesrv/zz_reconstructed_paid_customer_accept_test.go` | `4f81d85` | 06:40 |
| AC-09 | Ücretli müşteri **canlı** Shopify/ödeme/teslim | **NOT RUN** | Canlı para/webhook Demir onayı yok; kimlik uydurulmadı | — | — | — |
| AC-10 | Canlı site `.12` indirme SHA (HTTPS readback) | **PASS** | `curl` + `sha256sum` index/js/EXE | `evidence/commercial-accept-20261218/site-readback/`; durum.md | `4f81d85` | önceki tur |
| AC-11 | Yeni ticari sürüm site publish (Hostinger yazma) | **NOT RUN** | Salt okunur list yapıldı; yazma kapalı (onay+AC-07/09) | Hostinger `kanus.org` list | — | — |
| AC-12 | Metin model inference (ücretli yol, owner unlimited değil) | **NOT RUN** | GPU/kapı canlı çağrı Demir onayı yok | `internal/ds-a100-gcloud-block.md` bağlam | — | — |
| AC-13 | Görsel/FLUX GPU + tarife / yasal politika yayını | **NOT RUN** | Ücretli GPU + Shopify legal write ayrı onay | Aryan `COMMERCIAL_RELEASE_AUDIT_TR.md` | — | — |

## Notlar

- AC-02 tam `go test -race ./…` ortamda dongu7 tabanından gelen project-runner FAIL’leri var; hedefli ticari suite PASS. Tam race **DOĞRULANMADI** olarak ayrı tutulur (skip≠PASS).  
- AC-03/04/05 rekonstrüksiyon: ürün niyeti kapatır, özgün kaynak sürekliliği (AC-01) PASS etmez.  
- Overall **NO-GO** çünkü AC-01, AC-07, AC-09, AC-11, AC-12, AC-13 PASS değil.
