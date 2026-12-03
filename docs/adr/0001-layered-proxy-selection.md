# Layered proxy selection: explicit > default > environment

Requests can be routed through saved proxies (`http`, `https`, `socks5`, `socks5h`). Each request stores its choice in `options.proxy`, and the execute handler resolves the effective proxy in this order:

1. **The request's explicit choice.** A saved proxy id uses that proxy; `"direct"` connects directly and also bypasses `HTTP_PROXY` / `HTTPS_PROXY`.
2. **Otherwise the global default proxy** (`settings.default_proxy_id`), switched from the chip next to the environment selector.
3. **Otherwise the environment** (`http.ProxyFromEnvironment`), which was the only behaviour before saved proxies existed.

`""` means *inherit* (steps 2–3). We chose the empty string so that every existing request, history entry and backup, none of which have the field, decodes to inherit without a data migration. A consequence: code that builds specs (importers, exporters, UI) must leave `options.proxy` empty unless the user picked something. Defaulting it to `"direct"` would silently bypass the user's default proxy.

**Dangling references fail loudly.** Deleting a proxy does not rewrite the requests that point at it. Sending such a request returns an in-band execution error naming the missing proxy, and it is logged to history. It never falls back to direct, because a user who pinned a request to an intercepting proxy would otherwise send traffic unobserved without noticing. A dangling *default* is different: deleting the default proxy clears `default_proxy_id` in the same transaction, so inheriting requests fall back cleanly to the environment.

Every execute result and history entry records a `proxy` label (the proxy's name, `direct`, or `env` when an environment proxy actually matched), so users can trust where traffic went. With a proxy, the DNS/connect/TLS timings measure the hop to the proxy.

SOCKS goes through a small built-in SOCKS5 client rather than `Transport.Proxy`, because Go's transport treats `socks5` like `socks5h` (remote DNS). The built-in client resolves locally for `socks5` and sends the hostname for `socks5h`.
