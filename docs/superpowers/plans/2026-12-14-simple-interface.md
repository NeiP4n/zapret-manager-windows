# Простой и расширенный интерфейсы Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Добавить простой режим с интерактивной картой трафика, сохранить расширенный интерфейс и настройки обновляемых установок, убрать лишние клики после успешных операций и снизить измеренные задержки.

**Architecture:** Существующая HTML/CSS/JavaScript SPA остаётся без frontend-фреймворка. Простой режим добавляет свои onboarding и главную страницу, используя существующие API и редакторы функций; режим сохраняется сервером в `settings.json`. Оптимизация polling и системного статуса делается отдельными точечными изменениями после базовых замеров Windows.

**Tech Stack:** Go, стандартная библиотека, HTML/CSS/vanilla JavaScript, существующие Go-тесты и Node syntax check.

**Spec:** `docs/superpowers/specs/2026-12-14-simple-interface-design.md`

## Global Constraints

- Вся работа идёт в `dev`; `main` не обновлять до пользовательской проверки.
- При обновлении не удалять настройки и данные; старые установки без `ui_mode` открывать в расширенном режиме.
- Переключение интерфейса не меняет `Expert`, routing mode, DirectAll и настройки компонентов.
- Не добавлять тяжёлую UI-библиотеку; карта — HTML/CSS/SVG.
- Сохранять текущие цвета, шрифты, размеры и визуальные компоненты из `internal/web/ui/style.css`; новые элементы используют существующие CSS-переменные.
- В Simple применять `--serif` для заголовков и `--font` для основного текста; не добавлять внешние шрифты.
- Новые иконки — inline SVG с единым размером/stroke и смысловой доступной подписью; не использовать эмодзи или Unicode как замену иконкам. Сетка и выравнивание следуют существующим компонентам.
- Для изменения bucket-списков передавать полный снимок всех списков с выключенными элементами.
- Изменения системного состояния должны сохранять предыдущее состояние и поддерживать откат.
- Долгие операции выполнять через `app.StartJob` и объяснять ошибки пользователю по-русски.
- После UI изменений встроить их через `//go:embed ui` обычной пересборкой.

## Review Focus

- **Первая установка против legacy без ui_mode:** классификация до создания новых данных; тест проверяет, что только чистая база получает onboarding, а старая остаётся Advanced.
- **Резервная копия без ui_mode:** тест проверяет безопасный fallback на Advanced и отсутствие потери других настроек.
- **Отключённые/некорректные routing entries:** тесты сохранения проверяют полный снимок, `off` списки и отображение предупреждений без молчаливого удаления.
- **Дубли доменов из набора:** тесты каталога проверяют отсутствие дубликатов, предупреждение о записи в другом маршруте и сохранение ручных записей.
- **Ошибка/конфликт/недоступный VPN при применении или Undo:** API/UI тесты проверяют, что карта перечитывает фактическое состояние, сохраняет ошибку и не показывает ложный успех.
- **PowerShell или тяжёлый опрос при скрытой вкладке/активном job:** тесты/status checks проверяют кэш/интервал и продолжение отслеживания незавершённых операций.

---

### Task 1: Persist UI mode and safely classify first launch

**Files:**
- Modify: `internal/app/state.go`
- Modify: `cmd/zapret-manager/main.go`
- Test: `internal/app/state_test.go` or the existing state test file
- Test: `cmd/zapret-manager/main_test.go` or extracted pure classifier test

**Interfaces:**
- Add `Settings.UIMode string` (`json:"ui_mode"`) with supported values `simple` and `advanced`.
- Add a pure first-run classifier that takes a state root snapshot and returns `fresh`, `legacy`, or `selected`; invoke it before `EnsureDirs` creates new state.
- Persist onboarding completion atomically with the selected `UIMode`; legacy state with no mode resolves to `advanced`.

- [ ] **Step 1: Write tests** for clean empty root, legacy `settings.json` without `ui_mode`, legacy installed-version/state files, saved `simple`/`advanced`, and restore of a partial old settings JSON.
- [ ] **Step 2: Run focused tests** and confirm the new cases fail before implementation.
- [ ] **Step 3: Implement classifier and settings persistence** without treating a missing `ui_mode` alone as fresh install.
- [ ] **Step 4: Run focused tests** and confirm new + existing state migration tests pass.

### Task 2: Expose onboarding and instant mode switching

**Files:**
- Modify: `internal/web/api.go`
- Modify: `internal/web/api_test.go` or new `internal/web/ui_mode_test.go`
- Modify: `internal/web/ui/index.html`
- Modify: `internal/web/ui/core.js`
- Create: `internal/web/ui/onboarding.js`
- Modify: `internal/web/ui/p_sys.js`

**Interfaces:**
- `status` includes normalized `ui_mode` and `onboarding_pending` fields.
- Add `ui_mode_set` API accepting only `simple` or `advanced`; return the saved mode.
- `ZM` exposes `setUIMode(mode)` and rerenders the current page/nav immediately after success.

- [ ] **Step 1: Add API tests** for allowed modes, invalid value rejection, persistence, legacy fallback and onboarding state.
- [ ] **Step 2: Implement the mode API** using existing API auth/CSRF protections and Go settings persistence.
- [ ] **Step 3: Add first-run choice UI** with two clear choices and no close path that leaves an unselected new installation stuck.
- [ ] **Step 4: Add System settings switch** and verify it changes page/nav without reload while preserving unrelated settings.
- [ ] **Step 5: Run focused Go and JS checks.**

### Task 3: Add the simple-mode traffic map and real undo

**Files:**
- Create: `internal/web/ui/p_simple.js`
- Modify: `internal/web/ui/index.html`
- Modify: `internal/web/ui/core.js`
- Modify: `internal/web/ui/p_vpn.js` to share bucket parsing/payload helpers without duplicating serialization rules
- Create: `internal/web/ui/route_presets.js` for the versioned static domain catalog and selection helpers
- Modify: `internal/web/ui/style.css`
- Modify: routing/API files only if an explicit bucket snapshot is needed to verify/restore an operation
- Test: focused routing/API test for any backend contract change

**Interfaces:**
- Map cards represent configured entries from VPN, Direct, and Zapret buckets; preserve each entry's enabled state.
- Existing `vpn_apps` picker and domain/app entry functions remain available from the simple route editor.
- `route_presets.js` exports categories and service bundles with domain-suffix roots; user can select multiple bundles, inspect/remove individual domains, choose one target bucket, and keep a custom-entry tab.
- Reapplying an exact domain already in the target bucket is a no-op; an exact match in a different bucket is surfaced and requires confirmation before moving it.
- Every save sends the complete `buckets` + `off` snapshot. The map waits for the returned job's terminal success before showing success or enabling Undo.
- Keep one pre-change snapshot for Undo. Undo applies that complete snapshot through the same validated API and reports failure instead of reverting only the DOM.
- Serialize map mutations in the browser; refresh current routing state after a failed job or uncertain outcome.

- [ ] **Step 1: Add tests** for bucket payload serialization including disabled entries, duplicate submit guard, terminal failure state, undo snapshot selection, service-bundle union, per-domain removal, duplicate handling and cross-bucket conflict confirmation.
- [ ] **Step 2: Implement shared bucket helpers** and a focused map renderer using semantic buttons, drag/drop plus click/touch target selection.
- [ ] **Step 3: Implement preset catalog UI** with VK, YouTube, AI services, Discord, Telegram, Steam and «Своё правило»; show domain counts, expandable domains and one target-route selector. Populate only current service roots; exclude broad shared domains that could reroute unrelated products.
- [ ] **Step 4: Implement apply/undo lifecycle**; disable editing while applying, retain the previous snapshot, and display actual VPN/Zapret availability and backend warnings.
- [ ] **Step 5: Add lightweight route highlight and reduced-motion behavior**; do not use continuous animation.
- [ ] **Step 6: Run routing/API tests and `node --check`** for changed scripts.

### Task 4: Make existing features understandable in simple mode

**Files:**
- Modify: `internal/web/ui/core.js`
- Modify: `internal/web/ui/p_dash.js`, `p_zapret.js`, `p_net.js`, `p_route.js`, `p_vpn.js`, `p_sys.js`
- Modify: `internal/web/ui/style.css`

**Interfaces:**
- Advanced navigation labels, page IDs, page contents, and control order remain unchanged.
- Simple navigation uses plain Russian labels for every existing page. Existing actions remain reachable; rare/technical controls use native `<details>` sections titled «Дополнительно».
- Each technical acronym exposed in Simple has a short plain-language explanation next to it.

- [ ] **Step 1: Create an inventory checklist** of every current page and action reachable from the Advanced nav.
- [ ] **Step 2: Add tests or static checks** that every page ID remains reachable in both modes and that Advanced nav labels are unchanged.
- [ ] **Step 3: Add mode-specific nav labels and explanatory labels** without changing API handlers or defaults.
- [ ] **Step 4: Group rare controls under «Дополнительно»** while retaining access to all current actions.
- [ ] **Step 5: Review each page in both modes** for overflow, accessible names and retained functionality; run `node --check`.

### Task 5: Auto-close successful operation dialogs in both modes

**Files:**
- Modify: `internal/web/ui/core.js`
- Modify: JS behavior test if an existing browser harness is available; otherwise add deterministic static/unit coverage for mode resolution

**Interfaces:**
- Successful long jobs use `auto`; fast state-only operations may use `quiet`.
- Failures, interruption, conflicts, confirmations and follow-up actions remain visible.
- Only one operation owns the shared modal at a time; a new job must not orphan the earlier job's completion promise.

- [ ] **Step 1: Enumerate `ZM.call` job call sites** and classify each as auto, quiet, or confirmation-required.
- [ ] **Step 2: Add coverage** that success resolves automatically and failed/action/interrupted jobs remain visible.
- [ ] **Step 3: Make automatic-success behavior the default** for non-dangerous jobs in both modes, retaining explicit quiet behavior only where the control already shows its state.
- [ ] **Step 4: Guard shared modal ownership** so concurrent jobs cannot replace an unresolved operation dialog.
- [ ] **Step 5: Run JS checks and relevant API/job tests.**

### Task 6: Measure and reduce weak-PC polling/status work

**Files:**
- Modify: `internal/web/api.go`
- Modify: `internal/web/ui/core.js`
- Modify: `internal/web/ui/p_dash.js`
- Modify: `internal/osx/osx_windows.go` or `internal/osx/proc.go` only if measurements confirm a cache belongs there
- Test: focused `internal/web` status test and platform-safe cache tests

**Interfaces:**
- Record baseline `/api/status` duration/response size, page render duration, poll overlap count and idle CPU/RAM on Windows before changing behavior.
- Introduce a compact status path only if current payload work is materially responsible; no PowerShell firewall check runs on every 5-second poll.
- Do not poll hidden tabs, except continue polling active jobs; refresh status immediately when the page becomes visible again.
- Dashboard updates only changed values; nav/indicator DOM is not rebuilt when values have not changed.

- [ ] **Step 1: Record baseline measurements** on the user's Windows environment or an equivalent Windows run; document machine and method.
- [ ] **Step 2: Add tests** for poll overlap prevention, hidden-tab pause/resume and preservation of active job polling.
- [ ] **Step 3: Implement only measured hot-path changes**; add/clear cache on the corresponding firewall state mutations if applicable.
- [ ] **Step 4: Compare post-change measurements** using the same method and confirm no status regressions.
- [ ] **Step 5: Run Go and JS status checks.**

### Task 7: Full regression, build and user handoff

**Files:**
- Review all files changed by Tasks 1–6
- Build artifact: root project path requested by user; do not commit generated `.exe`

- [ ] **Step 1: Run** `go vet ./...`, `GOOS=linux go vet ./...`, `go test ./...`, `node --check` on changed UI JS files, and `./build.sh` from the `dev` worktree.
- [ ] **Step 2: Copy the built executable** to `C:\Users\Pan\Desktop\Projects\zapret-manager-windows\ZapretManager.exe` and verify the file exists and its build time/hash matches the artifact.
- [ ] **Step 3: Review `git diff` and confirm** no user settings, existing installation data, generated binaries, or unrelated checkout changes were modified.
- [ ] **Step 4: Report the build location and the visual map behavior here** for the user's check. Do not push or merge to `main` until the user verifies the build.
