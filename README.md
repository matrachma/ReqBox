# ReqBox

ReqBox is a lightweight, self-hosted, mobile-first web API client designed to run anywhere, including inside Termux on Android. Built as a single Go binary with an embedded React PWA frontend and pure-Go SQLite storage, ReqBox executes requests server-side to bypass browser CORS limits while providing collections, environment interpolation, response-to-variable extraction, and cURL/Postman/JetBrains .http import and export.

## Features

- **Request builder**: GET/POST/PUT/PATCH/DELETE/HEAD/OPTIONS; query params kept in sync with the URL both ways; headers with autocomplete; auth (Bearer, Basic, API key in a header or query string); bodies (JSON, form-urlencoded, multipart with file upload, raw); per-request timeout, redirect following and SSL-verification toggle.
- **Server-side execution** with an `httptrace` breakdown: DNS, TCP connect, TLS, TTFB and download time, plus status, headers, body size, protocol, TLS version and remote address.
- **Response inspector**: collapsible JSON tree, pretty view (CodeMirror), raw view, and HTML/image preview. Filter large payloads by text or JSONPath (`$.data[?(@.active)].id`). Tap a key in the tree to copy its path or turn it into an extraction rule.
- **Response-to-variable extraction**: `$.access_token → {{token}}`, response header → variable, status → variable. Values are written into the active environment after every send.
- **Collections** with nested folders; **environments** with `{{var}}` interpolation in the URL, params, headers, auth and body (also `{{$uuid}}`, `{{$timestamp}}`, `{{$isoTimestamp}}`, `{{$randomInt}}`); variables marked secret are masked in the UI.
- **History**: every request is logged automatically (last 200 kept). Tap an entry to reload it with its response, or save it to a collection.
- **Import**: cURL, Postman Collection v2.0/v2.1 (folders, auth inheritance, collection variables), Postman environments, JetBrains `.http`/`.rest` files, and ReqBox backups.
- **Code export**: cURL, JetBrains `.http`, Python `requests` and JavaScript `fetch`, plus a full ReqBox JSON backup.
- **Optional LAN PIN lock** (`REQBOX_PIN`) and an **installable PWA** with an offline app shell.

## Quick start (Termux on Android)

### Option A: build on the phone

```sh
pkg update
pkg install git golang nodejs-lts
git clone https://github.com/matrachma/ReqBox && cd ReqBox
./build.sh
./reqbox
```

### Option B: cross-compile on a PC, copy one file over

```sh
./build.sh android-arm64          # → dist/reqbox-android-arm64  (or: make android)
# copy it to the phone, then in Termux:
cp /sdcard/Download/reqbox-android-arm64 ~/reqbox && chmod +x ~/reqbox
~/reqbox
```

`./build.sh linux-arm64` produces a fully static binary that also runs in Termux. `./build.sh all` builds every release target into `dist/`.

Then open **http://localhost:3000** in Chrome on the phone and use **⋮ → Add to Home screen** to install it as an app. Other devices on the same Wi-Fi can use the `Network:` URL printed at startup.

> **Note:** Service workers (offline app shell, install prompt) only work in a secure context, and `http://localhost` counts as one while `http://192.168.x.x` does not. Over the LAN, ReqBox works normally but won't install as an offline PWA.

## Configuration

| Env var | Flag | Default | Description |
|---|---|---|---|
| `REQBOX_HOST` | `-host` | `0.0.0.0` | Listen address. Use `127.0.0.1` to keep it local only. |
| `REQBOX_PORT` | `-port` | `3000` | Listen port. |
| `REQBOX_DB` | `-db` | `./data/reqbox.db` | SQLite database file (created automatically). |
| `REQBOX_PIN` | | *(unset)* | If set, the UI and `/api/*` require this PIN (HttpOnly session cookie, 30 days). |
| `REQBOX_DNS` | `-dns` | *(auto)* | DNS server(s) for outbound requests, e.g. `1.1.1.1` or `8.8.8.8:53,1.1.1.1`. |
| `REQBOX_HISTORY_LIMIT` | | `200` | Number of history entries kept. |

On Android there is no `/etc/resolv.conf`, so ReqBox reads Termux's `$PREFIX/etc/resolv.conf` and falls back to `1.1.1.1` / `8.8.8.8`. Outbound requests honour `HTTP(S)_PROXY` / `NO_PROXY` unless you pick a saved proxy: add HTTP, HTTPS or SOCKS5 proxies under **More → Proxies**, choose a default from the chip next to the environment selector, or pin a single request to a proxy (or to Direct) in its Settings tab.

### Security

ReqBox is an HTTP proxy: anyone who can reach it can make requests **from your device** (including to your local network). When you bind to `0.0.0.0` on a shared network, **set `REQBOX_PIN`**, or bind to `127.0.0.1`. PIN attempts are rate-limited per IP. State-changing API calls must be same-origin JSON requests, which stops other websites from driving your instance. Secret variables are stored in plain text in the SQLite file and left out of backups unless you choose to include them. Saved proxy passwords are also stored in plain text; the API never returns them, but full backups always include them so a restore brings back your proxies.

```sh
REQBOX_PIN=482913 ./reqbox
```

## Development

```sh
make dev                    # Go API on :3000
cd web && npm install && npm run dev   # Vite UI on :5173 (proxies /api to :3000)
make test                   # go vet + go test + tsc + vitest
```

Requires Go 1.23+ and Node 20.19+. The Go build needs no CGO: SQLite is `modernc.org/sqlite`.

### Layout

```
cmd/reqbox/            entrypoint (config, DB, server, graceful shutdown)
internal/config        env/flag configuration
internal/db            SQLite open + embedded migrations (db/migrations/*.sql)
internal/model         RequestSpec, collections, environments, backup format
internal/store         persistence: collections, folders, requests, environments, history, settings
internal/executor      Executor interface + HTTP implementation (httptrace), Android DNS resolver
internal/interpolate   {{variable}} resolution
internal/jsonpath      JSONPath subset used for extraction
internal/extract       response → variable rules
internal/importers     cURL, Postman v2.x, JetBrains .http parsers (+ tests)
internal/exporters     cURL, .http, Python requests, JS fetch generators (+ tests)
internal/server        REST API, PIN auth, SPA/static serving
internal/webui         embed.FS of the built frontend (web/ builds into internal/webui/dist)
web/                   React + Vite + TypeScript + Tailwind + CodeMirror PWA
```

The executor sits behind an `Executor` interface keyed by URL scheme, so WebSocket, SSE or raw TCP/UDP executors can be registered later without changing the API.

### Schema

`collections`, `folders` (self-nested through `parent_id`), `requests` (the full spec is stored as a JSON document; name/method/url are kept in columns for listing), `environments` (variables as JSON), `history` (request plus a response snapshot capped at 256 KB, pruned to the newest 200), and `settings` (key/value). Foreign keys cascade on delete.

### API overview

`POST /api/execute` · `GET|POST /api/collections` · `GET|PUT|DELETE /api/collections/{id}` · `GET /api/collections/{id}/export` · `POST /api/folders` · `PUT|DELETE /api/folders/{id}` · `POST /api/requests` · `GET|PUT|DELETE /api/requests/{id}` · `POST /api/requests/{id}/duplicate` · `GET|POST /api/environments` · `PUT /api/environments/active` · `GET|PUT|DELETE /api/environments/{id}` · `GET|DELETE /api/history` · `GET|DELETE /api/history/{id}` · `POST /api/import` · `POST /api/import/curl` · `POST /api/export/code` · `GET /api/export/backup` · `GET /api/auth/status` · `POST /api/auth/login|logout` · `GET /api/health`
