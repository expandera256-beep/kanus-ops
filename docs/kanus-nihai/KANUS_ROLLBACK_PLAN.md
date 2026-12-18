---
cursor:
  subagentId: "bc-a0c0af5d-171c-5102-9808-4213712f8475"
---

# KAN.US — Rollback Plan

**Zaman:** 2026-12-18 06:40 Europe/Istanbul  
**Kapsam:** Henüz yeni ticari indirme yayımlanmadı; canlı `.12` korunuyor.

## Canlı site / indirme

1. Yeni dosya yüklenmediyse: işlem yok.  
2. Yanlışlıkla yeni EXE yazıldıysa: önceki `.12` baytlarına dön  
   - Windows EXE SHA `7a826392097bb2de86819c081a8b2610467780efb1e61540592afb5816bc9917`  
   - Site index SHA `78aac6c9620370af4fd481d4b8f09786e6395d4b1f0fe84cc8c103ad6ea66d14`  
   - JS `265beadacd8da52b45efad1f22537087db63a85904d909f3b969e2ea648b07a4`  
3. DNS/NS değiştirildiyse: Hostinger DNS snapshot geri yükleme (ayrı onay).

## Git / PR

- PR #5 merge edilmediyse: dalı bırak / merge etme.  
- Merge sonrası sorun: `main`’i önceki `37f5b125…` noktasına revert PR (force push yok).  
- PR #2/#3 kapatma yok.

## Lisans / Shopify

- Webhook yanlışlıkla açıldıysa: uygulamayı disable + store yedekten (Demir).  
- Sahte “unlimited” müşteri açıldıysa: revoke (canlı araç + onay).

## GPU

- ds-a100 yanlışlıkla açıldıysa: idle politikasına bırak / stop (Demir onayıyla).
