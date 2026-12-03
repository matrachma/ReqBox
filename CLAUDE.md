# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

ReqBox is a self-hosted, mobile-first API client (Postman alternative) shipped as a single Go binary that embeds a React PWA. Primary target is Termux on Android; the UI is designed for 360–430px portrait screens first.

## Commands

```sh
./build.sh                    # build frontend (web/) + native ./reqbox binary
SKIP_WEB=1 ./build.sh         # rebuild Go only, reuse existing frontend build
./build.sh android-arm64      # cross-compile for Termux (also: linux-arm64, linux-amd64, all → ./dist)
make test                     # go vet + go test + tsc + vitest
make dev                      # Go API on :3000; pair with `cd web && npm run dev` (Vite on :5173, proxies /api)

go test ./internal/importers/ -run TestParseCurlFlags     # single Go test
go test ./internal/importers/ -run 'TestParseCurlFlags/multipart'   # single subtest
cd web && npx vitest run -t 'jsonpath'                   # single frontend test group
cd web && npx tsc -b                                     # typecheck only
```

Runtime config: `REQBOX_HOST` (0.0.0.0), `REQBOX_PORT` (3000), `REQBOX_DB` (./data/reqbox.db), `REQBOX_PIN` (enables lock), `REQBOX_DNS`, `REQBOX_HISTORY_LIMIT` (200). Flags `-host/-port/-db/-dns/-version` override env.

## Build constraints

- **No CGO, Go 1.23 floor.** SQLite is `modernc.org/sqlite`, deliberately pinned to v1.38.2 because newer releases require Go 1.26. Don't bump it without checking the `go` directive it pulls in. Builds always use `CGO_ENABLED=0`.
- **Frontend builds into the Go tree.** Vite's `outDir` is `internal/webui/dist`, which is `//go:embed all:dist`'d. That directory is gitignored except `.gitkeep`, which must exist so `go build` works on a clean checkout. A post-build plugin in `web/vite.config.ts` recreates `.gitkeep` and stamps `sw.js`, replacing the `__BUILD_ID__` and `'__PRECACHE__'` placeholders from `web/public/sw.js`. If the UI isn't built, the server serves a "not built" page and the API still works.
- Tailwind is v4: shared classes (`btn`, `btn-primary`, `field`, `chip`, `mono`, …) are defined with `@utility` in `web/src/index.css`. `@layer components` + `@apply` of a custom class fails to build.

## Architecture

**Request flow (`POST /api/execute`, `internal/server/handlers_execute.go`):**
1. Pick the environment: the explicit `environmentId`, otherwise the active one (stored in `settings` under `active_environment_id`).
2. `interpolate.Resolver.Spec` returns a resolved copy of the spec.
3. `executor.Registry.Execute` dispatches by URL scheme.
4. `extract.Apply` runs the extraction rules, and `store.SetVariables` writes the results into that environment.
5. `store.AddHistory` logs the run and prunes to the cap in the same transaction.

Execution failures (DNS, TLS, timeout) come back as HTTP 200 with an `error` field, not 5xx. History stores the **unresolved** spec, so `{{vars}}` survive a reload.

**`model.RequestSpec` is the shared document.** The DB, executor, importers, exporters and UI all use it. It is stored as a JSON blob in `requests.spec` and `history.request`; `name`, `method` and `url` are copied into columns only for listing. Its custom `UnmarshalJSON` methods default `Enabled: true` and fill options defaults (30s timeout, follow redirects, verify SSL) when fields are missing. Keep that in mind when adding fields, and mirror any change in `web/src/types.ts` and `normalizeSpec` in `web/src/lib/spec.ts`.

**The URL is the source of truth for the query string.** `params` mirrors it for the UI and also keeps disabled params. The executor ignores `params` and uses the URL. In the UI, `syncParamsFromUrl` / `setQuery` (`web/src/lib/url.ts`) keep the two in sync, working on raw text, not decoded. Importers don't need to fill `params`; `normalizeSpec` derives them. `executor.BuildURL` percent-encodes only characters that are invalid in a query and leaves the user's encoding alone.

**Executors** implement `executor.Executor` (`Schemes()` + `Execute`). Register new protocols (WebSocket/SSE/TCP) in `cmd/reqbox/main.go`. The HTTP executor disables keep-alives on purpose, so every request gets a fresh connection and honest DNS/connect/TLS timings. `executor.NewResolver` exists because static Go binaries on Android have no `/etc/resolv.conf`: it reads Termux's `$PREFIX/etc/resolv.conf`, then falls back to 1.1.1.1/8.8.8.8.

**JSONPath is implemented twice, on purpose:** `internal/jsonpath` (server-side extraction) and `web/src/lib/jsonpath.ts` (response filter, tree path building). Both support the same subset and have parallel test cases. Change them together.

**Proxies** (`internal/store/proxies.go`, `internal/server/handlers_proxies.go`) are resolved in the execute handler: the request's `options.proxy` (a saved proxy id, or `"direct"`), else the default proxy (`settings.default_proxy_id`), else `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY`. `""` means inherit, so never default it to `"direct"` when building specs. A request pinned to a deleted proxy fails in-band; it never goes direct. The executor gets an `executor.Proxy` (mode plus URL with credentials as userinfo); SOCKS uses the small client in `internal/executor/socks.go` because Go's transport treats `socks5` like `socks5h`. The `proxy` label (name, `direct`, `env`) goes into the execute output and history. Passwords are never returned by `GET /api/proxies`; backups include them. See `docs/adr/0001-layered-proxy-selection.md`.

**Theme:** `web/src/lib/theme.ts` owns the per-device Dark/Light/System preference (localStorage `reqbox-theme`). An inline script in `web/index.html` mirrors it to set `data-theme` before first paint; keep the two in sync. Colours are `--color-*` tokens in `web/src/index.css` with a light override on `:root[data-theme='light']`. Use the tokens (`bg-tint/5`, `text-danger`, `text-success`, `text-faint`, …), not raw palette classes like `text-red-400` or `bg-white/5`.

**Import/export** live in Go (`internal/importers`, `internal/exporters`) and are reached through `/api/import`, `/api/export/code` and `/api/export/backup`. cURL import returns a spec for the builder and doesn't persist anything. Postman, `.http` and backup imports create collections, plus an environment when the source has collection or file variables. `importers.Detect` picks the format automatically. Exporter tests round-trip through the importers.

**Security middleware** (`Server.ServeHTTP` in `internal/server/server.go`) applies to `/api/*`:
- **Origin check:** non-GET requests with a foreign `Origin` are rejected.
- **JSON-only bodies:** requests with a body must be `application/json`. This forces a CORS preflight, which is never approved.
- **PIN auth:** when enabled, requests need a valid session cookie. Sessions are stateless HMAC cookies keyed by a random secret (`settings._session_secret`) plus the PIN, so changing the PIN logs everyone out. Settings keys starting with `_` are internal and hidden from `/api/settings`.
- **Static assets stay public,** so the lock screen can render.

**Store** (`internal/store`) uses one SQLite connection (`SetMaxOpenConns(1)`). Inside `withTx`, use only the `tx` (the `querier` helpers). Calling `s.db` there deadlocks. Folder moves are cycle-checked, and folders and requests must stay in the same collection. Migrations are `internal/db/migrations/NNNN_name.sql`, applied in order and tracked in `schema_migrations`.

**Frontend state** is a single zustand store (`web/src/store.ts`):
- **Draft:** the request being edited, persisted to localStorage so an Android tab kill doesn't lose work. Dirty detection compares against a snapshot taken at the last save.
- **Shared UI state:** result, sending flag, tree, envs, history, view and dialog flags.
- **Dialogs:** prompt, confirm and action sheet are promise-based helpers (`promptText`, `confirmAction`, `showActions`) backed by `useDialogs`.

`App.tsx` switches between three layouts by media query:
- below 768px: bottom nav, a Request/Response toggle, and the URL bar docked at the bottom
- 768–1023px: the same, with request and response side by side
- 1024px and up: three panes

CodeMirror is lazy-loaded through `components/LazyCode.tsx` to keep the first bundle small.

**PWA:** the service worker caches the app shell only and must never intercept `/api/*`. It only registers in a secure context: `http://localhost` qualifies, a LAN IP does not.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues for `matrachma/ReqBox`, managed with the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

The five default labels are used as-is: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
