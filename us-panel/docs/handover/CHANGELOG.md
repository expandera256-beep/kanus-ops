# Changelog — US Panel

## Döngü 6+ (2026-12-18, Europe/Istanbul)

- Added Studio modes: Agent, Plan, Ask, Debug (`zz_reconstructed_dongu6_modes.go`).
- Added `@` context autocomplete, slash commands, Ctrl+K inline edit, command palette UI.
- Added BM25 `/api/search`, panel rules loader, credit hard cap helpers.
- Added SSE `/api/events` hub with loopback/Origin guards; cancel scope helpers.
- Added checkpoints + SEARCH/REPLACE hunk apply; diff view formatters.
- Added MCP client policy layer, checker warnings, test-runner detection, safe git helpers.
- Fixed `LookupEntitlement` hybrid `sub`/`use` + `100000` availability cap.
- Added `scripts/build_windows.sh` with `-H=windowsgui` and `-X main.r13bPatchSHA`.
- UI: mode bar, theme toggle, palette, plan card, credit meter (offline `textContent` only).
- Hardened flaky `TestAccountLoginSlowServerWithinBudgetSucceeds` for `-race`.
- **REA (tersten mühendis):** `op:rea`, Turkish prompt detection, `US_REA`/`npx` path + `US_REA_OFFLINE` static analyzers (`zz_reconstructed_dongu6_rea.go`), SSE `rea` events, REA panel in `gui.html`.
- **Deneme site scaffold:** `op:trial-build` → `trials/<dir>/` HTML/CSS + local FileServer; Ask mode blocks writes (403).
- **turkdini.com offline trial:** panel button + materialized `trials/turkdini-com/` (no live DNS/hosting).
- **Yerel admin hesabı:** `.uspanel/local-accounts.json` (bcrypt); ilk kayıt admin; `account-register`/`login`/`logout` + UI parola alanı; hook profili hâlâ 409.
- **Kalıcı/online admin:** `UserConfigDir/us` (sürümler arası); açılışta `EnsurePersistentAdmin`; HTTPS `US_GATEWAY_URL` ile `SyncAdminOnline`.
- **GUI v2:** teal/lime canlı tema, ambient gradient, motion (pulse/shimmer/rise-in); marka vurgusu güçlendirildi.
- **UX + ticari istemci:** onboarding, commercial strip, fail-closed HTTPS oturum, `build_windows_commercial.sh` (`releaseChannel=commercial`). Canlı SMTP/Shopify/DNS hâlâ Demir kapısında.

## Cycle 5 (zip baseline)

- Reconstructed core GUI/model/store/imagegate layers present in uploaded zip (see `RECONSTRUCTED` markers).
