# Changelog — US Panel

## Döngü 8 (2026-12-18, Europe/Istanbul)

- **P0 Ask salt-okunur:** task+DOSYA disk yazımı 0 (`askReadOnly`); `render`/`conn-save`/`chat-save` ModeGuard 403; expanded Ask 403 suite.
- **P0 Checkpoint Restore:** atomik `applyProposalBatch` + kısmi hata geri alma testi.
- **P1 Ctrl+K:** `US_INLINE_AFTER` kaldırıldı; `requestInlineEditFromModel` → gerçek gateway; Accept=checkpoint+batch; Reject=değişmez; unbound=`model bağlı değil`.
- **P1 Plan:** `US_PLAN_JSON` / sabit 4 adım yok; `BuildPlanFromModel` JSON adımlar; `plan-apply` kayıtlı planı Agent'a devreder.
- **P1 Agent:** `agent-run` → `RunAgentBoundedLoopWithPropose` + gerçek SEARCH/REPLACE; sabit stub yok.
- **P1 Debug:** `AnalyzeDebugWithModel`; model yoksa `[yedek·model yok]` yedek.
- **P1 @ / Diff / Chat / Credit / Cancel:** `ResolveAtContext` istem ekine yazılır; Diff Studio ayrı buffer; çoklu sohbet JSON; `EstimateCreditFromTokens` üst bar; `cancel-scope` terminal çocuğunu öldürür.
- **P1 MCP:** stdio handshake `initialize`→`notifications/initialized`→`tools/*`; izin anahtarı `server/tool`.
- **P2:** tek doğrulama turu + Windows EXE SHA; modern GUI (`427fd80`) korundu.

## Döngü 7 (2026-12-18, Europe/Istanbul)

- **P0 Ask salt-okunur:** `/api/act` mutators (`proposal-apply`, `undo`, `run`, `save`, `terminal-start`, hunk/checkpoint) ModeGuard 403; Ask terminal allowlist-only.
- **P0 Admin:** plaintext `admin-credentials.txt` yalnız `US_ADMIN_PLAINTEXT_CREDS=1`; `SyncAdminOnline` varsayılan kapalı (`US_ADMIN_ONLINE_SYNC=1`); 409/reddedildi başarı sayılmıyor.
- **P0 Checkpoint:** `Restore` kimlik deseni + path traversal reddi; tests.
- **P1 Wiring:** `gui.html` EventSource(`/api/events`) + poll fallback; Ctrl+K model-zorunlu (sahte `// ctrl-k` yok); checkpoint/diff/Git/MCP/checkers/chat ops via `/api/act`; `@` → `at-complete`/`context-pack`; search box → `/api/search`.
- **P1 Hunks:** `ApplyAcceptedHunks` → atomik `applyProposalBatch`; SEARCH tam 1 eşleşme zorunlu.
- **P1 Plan/Agent/Debug:** yapılandırılmış plan adımları; Agent stub marker kaldırıldı; Debug yedek etiketi `[yedek·model yok]`.
- **P1 MCP:** stdio JSON-RPC (`CallStdioJSONRPC`) + politika/timeout/size.
- **P1 Syntax:** eksik python → açık hata (“sözdizimi denetimi bu araç eksik…”).
- **P2 PE:** `go-winres` `rsrc_windows_*.syso` (ikon, VERSIONINFO, asInvoker, PerMonitorV2).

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
