# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

ReqBox is a self-hosted, mobile-first API client (Postman alternative) shipped as a single Go binary that embeds a React PWA. Primary target is Termux on Android; the UI is designed for 360–430px portrait screens first.

## Commands & Setup

See `Makefile` (`make check`, `make test`, `make preview`, `make dev`) and `internal/config/config.go` for runtime env vars and CLI flags. Non-obvious commands:

```sh
SKIP_WEB=1 ./build.sh         # rebuild Go only, reuse existing frontend build
./build.sh android-arm64      # cross-compile for Termux (also: linux-arm64, linux-amd64, all → ./dist)
go test ./internal/importers/ -run 'TestParseCurlFlags/multipart'   # single Go subtest
cd web && npx vitest run -t 'jsonpath'                              # single frontend test group
```

- **Worktrees:** `web/node_modules` is gitignored; symlink it from the main checkout (`ln -s /path/to/main/web/node_modules web/node_modules`) or run `cd web && npm ci` before `make test`.
- **Frontend tests:** Vitest runs in Node (no `jsdom` installed); pass document stubs for DOM unit tests in `web/src/lib/lib.test.ts`.

## Build constraints

- **No CGO, Go 1.23 floor.** SQLite is `modernc.org/sqlite`, deliberately pinned to v1.38.2 because newer releases require Go 1.26. Don't bump it without checking the `go` directive it pulls in. Builds always use `CGO_ENABLED=0`.
- **Frontend builds into the Go tree.** Vite's `outDir` is `internal/webui/dist`, which is `//go:embed all:dist`'d. That directory is gitignored except `.gitkeep`, which must exist so `go build` works on a clean checkout. A post-build plugin in `web/vite.config.ts` recreates `.gitkeep` and stamps `sw.js`, replacing the `__BUILD_ID__` and `'__PRECACHE__'` placeholders from `web/public/sw.js`. If the UI isn't built, the server serves a "not built" page and the API still works.
- **Tailwind v4:** shared classes (`btn`, `btn-primary`, `field`, `chip`, `mono`, …) are defined with `@utility` in `web/src/index.css`. `@layer components` + `@apply` of a custom class fails to build. Always use semantic `@theme` tokens rather than raw palette classes (`make test-theme`).

## Architecture

**Server layout (`internal/server/`):** handlers live in `handlers_crud.go` (CRUD + `/api/settings`, which explicitly strips/blocks internal keys like `active_environment_id` and `default_proxy_id`), `handlers_execute.go`, and `handlers_io.go`.

**Request flow (`POST /api/execute`, `internal/server/handlers_execute.go`):**
1. Pick the environment: the explicit `environmentId`, otherwise the active one (stored in `settings` under `active_environment_id`).
2. `interpolate.Resolver.Spec` returns a resolved copy of the spec.
3. Resolve the effective proxy (see [ADR 0001](docs/adr/0001-layered-proxy-selection.md)): explicit `options.proxy` (`"direct"` or saved proxy ID) > global default (`settings.default_proxy_id`) > `http.ProxyFromEnvironment`. `options.proxy == ""` means *Inherit*; dangling explicit IDs fail in-band without falling back.
4. `executor.Registry.Execute` dispatches by URL scheme.
5. `extract.Apply` runs the extraction rules, and `store.SetVariables` writes the results into that environment.
6. `store.AddHistory` logs the run and prunes to the cap in the same transaction.

Execution failures (DNS, TLS, timeout) come back as HTTP 200 with an `error` field, not 5xx. History stores the **unresolved** spec, so `{{vars}}` survive a reload.

**`model.RequestSpec` is the shared document.** The DB, executor, importers, exporters and UI all use it. It is stored as a JSON blob in `requests.spec` and `history.request`; `name`, `method` and `url` are copied into columns only for listing. Its custom `UnmarshalJSON` methods default `Enabled: true` and fill options defaults (30s timeout, follow redirects, verify SSL) when fields are missing. Keep that in mind when adding fields, and mirror any change in `web/src/types.ts` and `normalizeSpec` in `web/src/lib/spec.ts`.

**The URL is the source of truth for the query string.** `params` mirrors it for the UI and also keeps disabled params. The executor ignores `params` and uses the URL. In the UI, `syncParamsFromUrl` / `setQuery` (`web/src/lib/url.ts`) keep the two in sync, working on raw text, not decoded. Importers don't need to fill `params`; `normalizeSpec` derives them. `executor.BuildURL` percent-encodes only characters that are invalid in a query and leaves the user's encoding alone.

**Executors** implement `executor.Executor` (`Schemes()` + `Execute`). Register new protocols (WebSocket/SSE/TCP) in `cmd/reqbox/main.go`. The HTTP executor disables keep-alives on purpose, so every request gets a fresh connection and honest DNS/connect/TLS timings. `executor.NewResolver` exists because static Go binaries on Android have no `/etc/resolv.conf`: it reads Termux's `$PREFIX/etc/resolv.conf`, then falls back to 1.1.1.1/8.8.8.8.

**JSONPath is implemented twice, on purpose:** `internal/jsonpath` (server-side extraction) and `web/src/lib/jsonpath.ts` (response filter, tree path building). Both support the same subset and have parallel test cases. Change them together.

**Import/export** live in Go (`internal/importers`, `internal/exporters`) and are reached through `/api/import`, `/api/export/code` and `/api/export/backup`. cURL import returns a spec for the builder and doesn't persist anything. Postman, `.http` and backup imports create collections, plus an environment when the source has collection or file variables. `importers.Detect` picks the format automatically. Exporter tests round-trip through the importers.

**Security middleware** (`Server.ServeHTTP` in `internal/server/server.go`) applies to `/api/*`:
- **Origin check:** non-GET requests with a foreign `Origin` are rejected.
- **JSON-only bodies:** requests with a body must be `application/json`. This forces a CORS preflight, which is never approved.
- **PIN auth:** when enabled, requests need a valid session cookie. Sessions are stateless HMAC cookies keyed by a random secret (`settings._session_secret`) plus the PIN, so changing the PIN logs everyone out. Settings keys starting with `_` are internal and hidden from `/api/settings`.
- **Static assets stay public,** so the lock screen can render.

**Store** (`internal/store`) uses one SQLite connection (`SetMaxOpenConns(1)`). Inside `withTx`, use only the `tx` (the `querier` helpers). Calling `s.db` there deadlocks. Folder moves are cycle-checked, and folders and requests must stay in the same collection. Migrations are `internal/db/migrations/NNNN_name.sql`, applied in order and tracked in `schema_migrations`.

**Frontend state:** shared app/server UI state (draft, tree, envs, proxies, history, dialogs) lives in the single zustand store (`web/src/store.ts`); pre-paint per-device preferences that must execute before React mounts (such as theme in `web/src/lib/theme.ts`) live in `web/src/lib/`. `App.tsx` switches between three layouts by media query (`<768px`, `768–1023px`, `>=1024px`). CodeMirror is lazy-loaded through `components/LazyCode.tsx` to keep the first bundle small.

**PWA:** the service worker caches the app shell only and must never intercept `/api/*`. It only registers in a secure context: `http://localhost` qualifies, a LAN IP does not.

## Agent skills

### Issue tracker

Issues & PRs (`matrachma/ReqBox`): use `gh api` (REST only; `gh issue`/`gh pr` GraphQL is blocked in cloud sessions). Read `docs/agents/issue-tracker.md` before the first GitHub call.

### Triage labels

The five default labels are used as-is: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain & review docs

- Single-context domain docs: `CONTEXT.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
- Review standards (for `/code-review`): see `CODING_STANDARDS.md`.
