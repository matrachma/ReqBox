package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/matrachma/reqbox/internal/store"
)

// fakeProxy is a forward HTTP proxy that records what it relays and tags
// responses with X-Via.
type fakeProxy struct {
	*httptest.Server
	tag  string
	mu   sync.Mutex
	seen []string // absolute URLs relayed
	auth []string // Proxy-Authorization headers
}

func newFakeProxy(t *testing.T, tag string) *fakeProxy {
	t.Helper()
	p := &fakeProxy{tag: tag}
	upstream := &http.Transport{}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.seen = append(p.seen, r.URL.String())
		p.auth = append(p.auth, r.Header.Get("Proxy-Authorization"))
		p.mu.Unlock()
		if !r.URL.IsAbs() {
			http.Error(w, "not a proxy request", http.StatusBadRequest)
			return
		}
		out, _ := http.NewRequest(r.Method, r.URL.String(), r.Body)
		out.Header = r.Header.Clone()
		out.Header.Del("Proxy-Authorization")
		resp, err := upstream.RoundTrip(out)
		if err != nil {
			// unknown hosts: answer directly so env-proxy tests need no DNS
			w.Header().Set("X-Via", p.tag)
			io.WriteString(w, "answered by "+p.tag)
			return
		}
		defer resp.Body.Close()
		for k, v := range resp.Header {
			w.Header()[k] = v
		}
		w.Header().Set("X-Via", p.tag)
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *fakeProxy) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.seen)
}

func via(out executeOutput) string {
	if out.Response == nil {
		return ""
	}
	v, _ := out.Response.HeaderValue("X-Via")
	return v
}

func TestProxyCRUD(t *testing.T) {
	ts, c := newTestServer(t, "")
	base := ts.URL + "/api/proxies"

	for name, body := range map[string]map[string]any{
		"bad scheme":   {"name": "x", "url": "ftp://127.0.0.1:21"},
		"no port":      {"name": "x", "url": "http://127.0.0.1"},
		"no scheme":    {"name": "x", "url": "127.0.0.1:8080"},
		"userinfo":     {"name": "x", "url": "http://ann:pw@127.0.0.1:8080"},
		"empty name":   {"name": " ", "url": "http://127.0.0.1:8080"},
		"missing host": {"name": "x", "url": "socks5://:1080"},
	} {
		var e apiError
		if code := call(t, c, "POST", base, body, &e); code != 400 || e.Error == "" {
			t.Errorf("%s: code=%d err=%q", name, code, e.Error)
		}
	}
	var e apiError
	call(t, c, "POST", base, map[string]any{"name": "x", "url": "http://a:b@h:1"}, &e)
	if !strings.Contains(e.Error, "username and password fields") {
		t.Errorf("userinfo message = %q", e.Error)
	}

	var p store.Proxy
	if code := call(t, c, "POST", base, map[string]any{"name": "Burp", "url": "http://127.0.0.1:8080", "username": "ann", "password": "pw"}, &p); code != 201 {
		t.Fatalf("create = %d", code)
	}
	resp, _ := c.Get(base)
	raw, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(raw), "pw") || strings.Contains(string(raw), `"password"`) || !strings.Contains(string(raw), `"hasPassword":true`) {
		t.Fatalf("password leaked or not flagged: %s", raw)
	}

	// PUT without password keeps it.
	var upd store.Proxy
	call(t, c, "PUT", base+"/"+itoa(p.ID), map[string]any{"name": "Burp 2", "url": "http://127.0.0.1:8081", "username": "ann"}, &upd)
	if upd.Name != "Burp 2" || !upd.HasPassword {
		t.Fatalf("update kept password? %+v", upd)
	}
	// Explicit empty string clears it.
	call(t, c, "PUT", base+"/"+itoa(p.ID), map[string]any{"name": "Burp 2", "url": "http://127.0.0.1:8081", "username": "ann", "password": ""}, &upd)
	if upd.HasPassword {
		t.Fatalf("password not cleared: %+v", upd)
	}
	if code := call(t, c, "PUT", base+"/999", map[string]any{"name": "x", "url": "http://h:1"}, nil); code != 404 {
		t.Errorf("update missing = %d", code)
	}

	// Default proxy: set, hidden from settings, cleared on delete.
	var def struct{ ID *int64 }
	call(t, c, "PUT", base+"/default", map[string]any{"id": p.ID}, nil)
	call(t, c, "GET", base+"/default", nil, &def)
	if def.ID == nil || *def.ID != p.ID {
		t.Fatalf("default = %v", def.ID)
	}
	var settings map[string]string
	call(t, c, "GET", ts.URL+"/api/settings", nil, &settings)
	if _, ok := settings[store.DefaultProxyKey]; ok {
		t.Errorf("default proxy exposed in settings: %v", settings)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/settings", map[string]string{store.DefaultProxyKey: "1"}, nil); code != 400 {
		t.Errorf("settings write of default proxy = %d", code)
	}
	if code := call(t, c, "PUT", base+"/default", map[string]any{"id": 999}, nil); code != 404 {
		t.Errorf("default to missing proxy = %d", code)
	}
	if code := call(t, c, "DELETE", base+"/"+itoa(p.ID), nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	call(t, c, "GET", base+"/default", nil, &def)
	if def.ID != nil {
		t.Fatalf("default not cleared after delete: %v", *def.ID)
	}
	var list []store.Proxy
	call(t, c, "GET", base, nil, &list)
	if len(list) != 0 {
		t.Fatalf("list after delete = %+v", list)
	}
}

func TestProxyResolution(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "target")
	}))
	defer target.Close()
	burp := newFakeProxy(t, "burp")
	other := newFakeProxy(t, "other")
	ts, c := newTestServer(t, "")

	var pBurp, pOther store.Proxy
	call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{"name": "Burp", "url": burp.URL, "username": "ann", "password": "pw"}, &pBurp)
	call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{"name": "Other", "url": other.URL}, &pOther)

	exec := func(options map[string]any) executeOutput {
		t.Helper()
		req := map[string]any{"url": target.URL + "/x"}
		if options != nil {
			req["options"] = options
		}
		var out executeOutput
		call(t, c, "POST", ts.URL+"/api/execute", map[string]any{"request": req}, &out)
		return out
	}
	lastHistory := func() store.HistoryEntry {
		t.Helper()
		var hist []store.HistorySummary
		call(t, c, "GET", ts.URL+"/api/history", nil, &hist)
		var e store.HistoryEntry
		call(t, c, "GET", ts.URL+"/api/history/"+itoa(hist[0].ID), nil, &e)
		if hist[0].Proxy != e.Proxy {
			t.Errorf("summary proxy %q != entry proxy %q", hist[0].Proxy, e.Proxy)
		}
		return e
	}
	id := func(p store.Proxy) string { return strconv.FormatInt(p.ID, 10) }

	// Explicit proxy, with credentials sent to the proxy.
	out := exec(map[string]any{"proxy": id(pBurp)})
	if out.Error != "" || via(out) != "burp" || out.Proxy != "Burp" {
		t.Fatalf("explicit: %+v", out)
	}
	if burp.auth[0] == "" {
		t.Errorf("proxy credentials not sent")
	}
	if h := lastHistory(); h.Proxy != "Burp" || h.Request.Options.Proxy != id(pBurp) {
		t.Errorf("history: proxy=%q spec=%q", h.Proxy, h.Request.Options.Proxy)
	}

	// No default, no env: inherit goes direct.
	out = exec(nil)
	if via(out) != "" || out.Proxy != "direct" {
		t.Fatalf("inherit without default: %+v", out)
	}

	// With a default: legacy spec without options.proxy inherits it ...
	call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": pBurp.ID}, nil)
	out = exec(map[string]any{"timeoutMs": 5000})
	if via(out) != "burp" || out.Proxy != "Burp" {
		t.Fatalf("inherit default: %+v", out)
	}
	// ... an explicit proxy beats it ...
	out = exec(map[string]any{"proxy": id(pOther)})
	if via(out) != "other" || out.Proxy != "Other" {
		t.Fatalf("explicit over default: %+v", out)
	}
	// ... and direct bypasses both default and environment.
	t.Setenv("HTTP_PROXY", other.URL)
	n := burp.count() + other.count()
	out = exec(map[string]any{"proxy": "direct"})
	if via(out) != "" || out.Proxy != "direct" || burp.count()+other.count() != n {
		t.Fatalf("direct: %+v", out)
	}

	// No default: inherit falls back to the environment.
	call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": nil}, nil)
	out = exec(nil)
	if via(out) != "other" || out.Proxy != "env" {
		t.Fatalf("env fallback: %+v", out)
	}
	if h := lastHistory(); h.Proxy != "env" {
		t.Errorf("history proxy = %q", h.Proxy)
	}

	// A pinned proxy that was deleted fails loudly (never goes direct), in-band, and is logged.
	call(t, c, "DELETE", ts.URL+"/api/proxies/"+id(pOther), nil, nil)
	n = other.count()
	out = exec(map[string]any{"proxy": id(pOther)})
	if out.Response != nil || !strings.Contains(out.Error, "#"+id(pOther)) || out.Proxy != "missing" || other.count() != n {
		t.Fatalf("dangling: %+v", out)
	}
	if h := lastHistory(); h.Error == "" || h.ID != out.HistoryID {
		t.Errorf("dangling not logged: %+v", h.HistorySummary)
	}

	// Proxy failures are in-band execution errors.
	var dead store.Proxy
	call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{"name": "Dead", "url": "http://127.0.0.1:1"}, &dead)
	out = exec(map[string]any{"proxy": id(dead), "timeoutMs": 2000})
	if out.Response != nil || !strings.Contains(out.Error, "proxy") || out.Proxy != "Dead" {
		t.Fatalf("unreachable proxy: %+v", out)
	}
}

func TestProxyBackupAndCurl(t *testing.T) {
	ts, c := newTestServer(t, "")
	var p store.Proxy
	call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{"name": "Burp", "url": "http://127.0.0.1:8080", "username": "ann", "password": "pw"}, &p)
	pid := strconv.FormatInt(p.ID, 10)

	// cURL export: explicit proxy, inherited default, direct.
	export := func(proxy string) string {
		var out map[string]string
		call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{"format": "curl",
			"request": map[string]any{"url": "http://x.io", "options": map[string]any{"proxy": proxy}}}, &out)
		return out["code"]
	}
	if code := export(pid); !strings.Contains(code, "-x 'http://127.0.0.1:8080'") || !strings.Contains(code, "-U 'ann:pw'") {
		t.Errorf("explicit export: %s", code)
	}
	if code := export(""); strings.Contains(code, "-x") {
		t.Errorf("no default should mean no -x: %s", code)
	}
	call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": p.ID}, nil)
	if code := export(""); !strings.Contains(code, "-x 'http://127.0.0.1:8080'") {
		t.Errorf("inherited default export: %s", code)
	}
	if code := export("direct"); strings.Contains(code, "-x") {
		t.Errorf("direct export: %s", code)
	}
	var py map[string]string
	call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{"format": "python",
		"request": map[string]any{"url": "http://x.io", "options": map[string]any{"proxy": pid}}}, &py)
	if strings.Contains(py["code"], "8080") {
		t.Errorf("python export should omit proxies: %s", py["code"])
	}

	// cURL import maps -x to a saved proxy with the same URL, ignores unknown ones.
	var imp importOutput
	call(t, c, "POST", ts.URL+"/api/import/curl", map[string]any{"content": "curl -x http://127.0.0.1:8080/ https://api.io/a"}, &imp)
	if imp.Request == nil || imp.Request.Options.Proxy != pid {
		t.Errorf("known -x: %+v", imp.Request)
	}
	call(t, c, "POST", ts.URL+"/api/import", map[string]any{"content": "curl --proxy 127.0.0.1:8080 https://api.io/a"}, &imp)
	if imp.Request == nil || imp.Request.Options.Proxy != pid {
		t.Errorf("known --proxy without scheme: %+v", imp.Request)
	}
	call(t, c, "POST", ts.URL+"/api/import/curl", map[string]any{"content": "curl -x socks5h://10.0.0.1:1080 -U a:b https://api.io/a"}, &imp)
	if imp.Request == nil || imp.Request.Options.Proxy != "" || imp.Request.URL != "https://api.io/a" {
		t.Errorf("unknown -x: %+v", imp.Request)
	}
	var list []store.Proxy
	call(t, c, "GET", ts.URL+"/api/proxies", nil, &list)
	if len(list) != 1 {
		t.Errorf("import created proxies: %+v", list)
	}

	// Backup round-trip keeps proxies (with credentials) and remaps references.
	var col struct{ ID int64 }
	call(t, c, "POST", ts.URL+"/api/collections", map[string]any{"name": "API"}, &col)
	call(t, c, "POST", ts.URL+"/api/requests", map[string]any{"collectionId": col.ID, "name": "pinned",
		"spec": map[string]any{"url": "http://x.io", "options": map[string]any{"proxy": pid}}}, nil)
	call(t, c, "POST", ts.URL+"/api/requests", map[string]any{"collectionId": col.ID, "name": "direct",
		"spec": map[string]any{"url": "http://y.io", "options": map[string]any{"proxy": "direct"}}}, nil)
	resp, _ := c.Get(ts.URL + "/api/export/backup")
	backup, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(backup), `"proxies"`) || !strings.Contains(string(backup), `"password":"pw"`) {
		t.Fatalf("backup lacks proxies: %s", backup)
	}
	// Restoring into a fresh instance gives new ids.
	ts2, c2 := newTestServer(t, "")
	call(t, c2, "POST", ts2.URL+"/api/proxies", map[string]any{"name": "Pre-existing", "url": "http://10.0.0.9:3128"}, nil)
	call(t, c2, "POST", ts2.URL+"/api/import", map[string]any{"content": string(backup)}, &imp)
	if len(imp.Proxies) != 1 {
		t.Fatalf("restore: %+v", imp)
	}
	newID := strconv.FormatInt(imp.Proxies[0].ID, 10)
	if newID == pid {
		t.Fatalf("expected a remapped id, got the same %s", newID)
	}
	var tree []store.CollectionNode
	call(t, c2, "GET", ts2.URL+"/api/collections", nil, &tree)
	got := map[string]string{}
	for _, r := range tree[0].Requests {
		var full store.Request
		call(t, c2, "GET", ts2.URL+"/api/requests/"+itoa(r.ID), nil, &full)
		got[full.Name] = full.Spec.Options.Proxy
	}
	if got["pinned"] != newID || got["direct"] != "direct" {
		t.Fatalf("remapped refs = %v (want pinned=%s)", got, newID)
	}
	call(t, c2, "GET", ts2.URL+"/api/proxies", nil, &list)
	if len(list) != 2 || !list[1].HasPassword || list[1].Username != "ann" {
		t.Fatalf("restored proxies = %+v", list)
	}
}
