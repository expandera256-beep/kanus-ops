# Native Windows WebView2 duman listesi (Demir PC)

**Durum (2026-12-18 Europe/Istanbul):** Self-hosted Windows worker = **NONE** → AC-07 **BLOCKED**.  
Demir: Windows’ta `agent login` (gerekirse) + `agent worker start`, sonra bu Project’i yeniden çalıştır.

## Paket

- Tercih: `evidence/dongu7-ticari-20261218/packaging/US_1453.exe`
- Yedek ad: `us-panel-commercial-windows-amd64.exe`
- `SHA256SUMS` / `.sha256` ile eşleştir; boyut kontrol et.

## Adımlar (her biri PASS/FAIL + kısa not)

1. EXE açılış (tray/pencere; crash yok).
2. WebView2 Runtime yoksa TR/EN kurulum uyarısı + tarayıcı fallback.
3. Login: HTTPS kapı `https://api.kanus.org` + hesap; oturumsuz model çağrısı **kapalı**.
4. Lisans / hesap: owner unlimited ≠ paid; commercial fail-closed.
5. Proje klasörü aç (TR path: `C:\Users\…\Masaüstü\…` veya `C:\Users\…\Desktop\…`).
6. Dosya aç / kaydet; Attach: 12 dosya / 256 KiB / 1 MiB sınırları.
7. Ask (salt-okunur), Plan, Agent; Ctrl+K gerçek model (stub yok).
8. Terminal + iptal (`cancel-scope`); cancel sonrası yazma yok.
9. Kredi hataları: 429 / 503 Warming → “düşülmedi” mesajı; dosya değişmedi.
10. MCP handshake (`mcp-list` / `mcp-call`) smoke.

## Kanıt

`evidence/commercial-accept-YYYYMMDD/windows-smoke/native-result.txt` yaz:
PASS/FAIL/SKIP satır satır + Windows sürümü + EXE SHA256 + saat (Europe/Istanbul).

Bu Linux Cloud ajanında adımlar 1–10 **NOT TESTED** (AC-07 BLOCKED).
