# 0001: Layered proxy selection

## Status

Accepted

## Context

Users testing APIs often route traffic through intercepting proxies (Burp, mitmproxy, Charles), corporate proxies, or SSH SOCKS tunnels. Previously ReqBox only honoured server-process `HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY` environment variables, which apply to every request and require a process restart to change. Users need to save named proxies, toggle a global default quickly, and pin individual requests either to a specific proxy or to a direct connection.

## Decision

1. **Resolution order.** On execution (`POST /api/execute`), `internal/server/handlers_execute.go` resolves the effective proxy in strict order:
   1. **Explicit request choice** (`options.proxy`): `"direct"` bypasses all proxies (including env vars); any other non-empty value is treated as a saved proxy ID.
   2. **Global default proxy**: stored in `settings` under `default_proxy_id` and managed via `GET`/`PUT /api/proxies/default`.
   3. **Environment variables**: `http.ProxyFromEnvironment` (`HTTP_PROXY` / `HTTPS_PROXY` / `NO_PROXY`).

2. **`""` means Inherit.** `options.proxy == ""` (including when omitted in legacy specs, history, backups, or importers) means *Inherit*: use the global default proxy if set, otherwise fall back to environment variables. Importers, exporters, and UI defaults must leave `options.proxy` empty unless the user explicitly chooses a proxy or `"direct"`, so existing requests follow the global default and never silently bypass it.

3. **Dangling references:**
   - **Dangling explicit request reference fails loudly.** If `options.proxy` names a saved proxy ID that no longer exists, execution fails in-band (HTTP 200 with an `error` message naming the missing proxy, logged to history) without dialing or falling back to direct/env. Traffic must never silently go direct when the user pinned a proxy.
   - **Dangling global default is cleared on delete and treated as unset.** Deleting the default proxy clears `default_proxy_id` in the same SQLite transaction (`store.DeleteProxy`). If `default_proxy_id` is ever dangling, it is treated as unset so *Inherit* falls back cleanly instead of breaking all non-pinned requests.

## Consequences

- Existing saved requests and history entries automatically behave as *Inherit* with no data migration.
- History continues to store the unresolved `RequestSpec` (`options.proxy` as authored) alongside the resolved display `proxy` label (proxy name, `"direct"`, or `"env"`).
- Pinning a request to a deleted proxy surfaces an immediate, explicit error rather than leaking traffic outside the expected proxy.
