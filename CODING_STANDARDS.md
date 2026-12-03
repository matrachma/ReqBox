# Coding Standards

Review-time standards for judgement calls (consulted by `/code-review`). Mechanical checks — `go vet`, Go tests, `tsc -b`, Vitest, hardcoded dark-only Tailwind palette tokens (`scripts/check-theme-tokens.sh`), and the Vite/Tailwind v4 + `CGO_ENABLED=0` build — are enforced by `make check` and CI (`.github/workflows/ci.yml`).

## Backend (Go)

- **Share domain resolution logic across handlers:** when multiple endpoints resolve the same entity or layering rule (for example, execute vs. export resolving `options.proxy` against `DefaultProxyID` and `GetProxy`), extract one helper on `*Server` and parameterize only how callers handle missing references.
- **Name helpers honestly:** function names must match both what they take and what they actually produce or write (avoid names suggesting an HTTP response when a helper only parses input and writes validation errors).
- **Test through the highest practical seam:** prefer `newTestServer` / `call` in `internal/server/server_test.go` with local `httptest` servers/proxies; drop down to unit tests (such as `internal/executor/http_test.go` for SOCKS5 sockets or `internal/store/store_test.go` for DB invariants) only where the server seam cannot observe or fake the transport.

## Frontend (TypeScript / React)

- **State placement:** keep app and server-backed UI state (draft, collections, environments, proxies, history, dialogs) in the Zustand store (`web/src/store.ts`). Pre-paint, device-local preferences that must run synchronously before React mounts (such as theme resolution in `web/src/lib/theme.ts`) belong in `web/src/lib/`.
- **Mobile-first ergonomics (360–430px):** header controls sitting side-by-side (`ProxySelector`, `EnvSelector`) must share horizontal budget without clipping default labels (`No environment`) at 360px, and compact `<select>` controls need explicit vertical padding (e.g. `py-2`) so WebKit centers labels vertically.
- **Theme parity:** derive all component colors, hover states, banners, and syntax tokens from `@theme` CSS custom properties in `web/src/index.css` so both dark and light themes stay legible.
