# Native Windows WebView2 duman listesi (Demir PC)

1. `us-panel-commercial-windows-amd64.exe` SHA256 eşleştir.
2. WebView2 Runtime kurulu değilse TR/EN kurulum uyarısı + tarayıcı fallback.
3. HTTPS kapı + hesap girişi olmadan model çağrısı kapalı (commercial).
4. Attach: 12 dosya / 256 KiB / 1 MiB sınırları.
5. Bağlantılar: conn-save / conn-select / conn-probe (HTTP MCP).
6. Ask/Plan/Agent; iptal (cancel-scope); kredi 429/503 “düşülmedi” mesajı.
7. Kanıtı `evidence/commercial-accept-YYYYMMDD/windows-smoke/native-result.txt` olarak ekle: PASS/FAIL/SKIP.

Bu Linux ajanında adımlar 2–6 **NOT TESTED**.
