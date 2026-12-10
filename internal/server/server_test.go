package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/matrachma/reqbox/internal/config"
	"github.com/matrachma/reqbox/internal/db"
	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

func newTestServer(t *testing.T, pin string, opts ...Option) (*httptest.Server, *http.Client) {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	reg := executor.NewRegistry()
	reg.Register(executor.NewHTTPExecutor(nil))
	assets := fstest.MapFS{
		"index.html":           {Data: []byte("<html>app</html>")},
		"assets/app-1.js":      {Data: []byte("console.log(1)")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}
	s, err := New(config.Config{PIN: pin}, store.New(d, 200), reg, assets, true, opts...)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return ts, &http.Client{Jar: jar}
}

func call(t *testing.T, c *http.Client, method, url string, body any, out any) int {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, url, rdr)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		data, _ := io.ReadAll(resp.Body)
		if err := json.Unmarshal(data, out); err != nil {
			t.Fatalf("%s %s: decode %q: %v", method, url, data, err)
		}
	}
	return resp.StatusCode
}

func TestPINAuth(t *testing.T) {
	ts, c := newTestServer(t, "1234")
	if code := call(t, c, "GET", ts.URL+"/api/collections", nil, nil); code != 401 {
		t.Fatalf("expected 401, got %d", code)
	}
	var st map[string]bool
	call(t, c, "GET", ts.URL+"/api/auth/status", nil, &st)
	if !st["pinRequired"] || st["authenticated"] {
		t.Fatalf("status = %v", st)
	}
	// static UI stays reachable so the lock screen can render
	if code := call(t, c, "GET", ts.URL+"/", nil, nil); code != 200 {
		t.Fatalf("index = %d", code)
	}
	if code := call(t, c, "POST", ts.URL+"/api/auth/login", map[string]string{"pin": "0000"}, nil); code != 401 {
		t.Fatalf("wrong pin = %d", code)
	}
	if code := call(t, c, "POST", ts.URL+"/api/auth/login", map[string]string{"pin": "1234"}, nil); code != 200 {
		t.Fatalf("login = %d", code)
	}
	if code := call(t, c, "GET", ts.URL+"/api/collections", nil, nil); code != 200 {
		t.Fatalf("after login = %d", code)
	}
	call(t, c, "POST", ts.URL+"/api/auth/logout", nil, nil)
	if code := call(t, c, "GET", ts.URL+"/api/collections", nil, nil); code != 401 {
		t.Fatalf("after logout = %d", code)
	}
}

func TestOriginAndContentTypeGuards(t *testing.T) {
	ts, c := newTestServer(t, "")
	req, _ := http.NewRequest("POST", ts.URL+"/api/collections", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	resp, _ := c.Do(req)
	if resp.StatusCode != 403 {
		t.Fatalf("cross-origin = %d", resp.StatusCode)
	}
	req, _ = http.NewRequest("POST", ts.URL+"/api/collections", strings.NewReader(`{"name":"x"}`))
	req.Header.Set("Content-Type", "text/plain")
	resp, _ = c.Do(req)
	if resp.StatusCode != 415 {
		t.Fatalf("text/plain = %d", resp.StatusCode)
	}
}

func TestStaticSPA(t *testing.T) {
	ts, c := newTestServer(t, "")
	resp, _ := c.Get(ts.URL + "/some/client/route")
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(body), "app") {
		t.Fatalf("spa fallback: %d %s", resp.StatusCode, body)
	}
	resp, _ = c.Get(ts.URL + "/assets/app-1.js")
	if !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("asset caching: %v", resp.Header)
	}
	resp, _ = c.Get(ts.URL + "/missing.png")
	if resp.StatusCode != 404 {
		t.Fatalf("missing file = %d", resp.StatusCode)
	}
	resp, _ = c.Get(ts.URL + "/api/nope")
	if resp.StatusCode != 404 {
		t.Fatalf("unknown api = %d", resp.StatusCode)
	}
}

func TestExecuteExtractHistory(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Trace", "tr-1")
		io.WriteString(w, `{"access_token":"tok-`+r.Header.Get("X-User")+`"}`)
	}))
	defer target.Close()
	ts, c := newTestServer(t, "")

	var env store.Environment
	call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "dev", "variables": []map[string]any{{"key": "base", "value": target.URL}, {"key": "user", "value": "ann"}},
	}, &env)
	call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil)

	var out executeOutput
	call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     "{{base}}/login?u={{missing}}",
			"headers": []map[string]any{{"key": "X-User", "value": "{{user}}"}},
			"extractions": []map[string]any{
				{"source": "body", "path": "$.access_token", "variable": "token"},
				{"source": "header", "path": "X-Trace", "variable": "trace"},
			},
		},
	}, &out)
	if out.Error != "" || out.Response == nil || out.Response.Status != 200 {
		t.Fatalf("execute: %+v", out)
	}
	if len(out.Unresolved) != 1 || out.Unresolved[0] != "missing" {
		t.Errorf("unresolved = %v", out.Unresolved)
	}
	if len(out.Extracted) != 2 || out.Extracted[0].Value != "tok-ann" || out.ExtractTarget == nil {
		t.Fatalf("extracted = %+v", out.Extracted)
	}
	call(t, c, "GET", ts.URL+"/api/environments/"+itoa(env.ID), nil, &env)
	if m := env.VarMap(); m["token"] != "tok-ann" || m["trace"] != "tr-1" {
		t.Errorf("env vars = %+v", env.Variables)
	}

	var hist []store.HistorySummary
	call(t, c, "GET", ts.URL+"/api/history", nil, &hist)
	if len(hist) != 1 || hist[0].Status != 200 || hist[0].ID != out.HistoryID {
		t.Fatalf("history = %+v", hist)
	}
	var entry store.HistoryEntry
	call(t, c, "GET", ts.URL+"/api/history/"+itoa(hist[0].ID), nil, &entry)
	if entry.Request.URL != "{{base}}/login?u={{missing}}" || !strings.Contains(string(entry.Response), "tok-ann") {
		t.Errorf("history entry = %+v", entry)
	}

	// Execution errors are reported in-band and still logged.
	call(t, c, "POST", ts.URL+"/api/execute", map[string]any{"request": map[string]any{"url": "http://127.0.0.1:1/x", "options": map[string]any{"timeoutMs": 2000}}}, &out)
	if out.Error == "" || out.Response != nil {
		t.Errorf("expected connection error, got %+v", out)
	}
}

func TestImportExport(t *testing.T) {
	ts, c := newTestServer(t, "")
	var imp importOutput
	code := call(t, c, "POST", ts.URL+"/api/import", map[string]any{
		"content":  "@host = http://x\n### One\nGET {{host}}/a\n\n### Two\nPOST {{host}}/b\nContent-Type: application/json\n\n{\"a\":1}\n",
		"fileName": "demo.http",
	}, &imp)
	if code != 200 || imp.Kind != "http" || len(imp.Collections) != 1 || imp.Collections[0].Requests != 2 || len(imp.Environments) != 1 {
		t.Fatalf("import http: %d %+v", code, imp)
	}
	call(t, c, "POST", ts.URL+"/api/import", map[string]any{"content": "curl -X DELETE https://x.io/a"}, &imp)
	if imp.Kind != "curl" || imp.Request == nil || imp.Request.Method != "DELETE" {
		t.Fatalf("import curl: %+v", imp)
	}

	var code2 map[string]string
	call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{"format": "python", "request": map[string]any{"url": "http://x"}}, &code2)
	if !strings.Contains(code2["code"], "import requests") {
		t.Fatalf("export code: %+v", code2)
	}

	resp, _ := c.Get(ts.URL + "/api/export/backup")
	backup, _ := io.ReadAll(resp.Body)
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") || !bytes.Contains(backup, []byte("reqbox-backup")) {
		t.Fatalf("backup: %s", backup)
	}
	call(t, c, "POST", ts.URL+"/api/import", map[string]any{"content": string(backup)}, &imp)
	if imp.Kind != "reqbox" || len(imp.Collections) != 1 || len(imp.Environments) != 1 {
		t.Fatalf("restore: %+v", imp)
	}
	var tree []store.CollectionNode
	call(t, c, "GET", ts.URL+"/api/collections", nil, &tree)
	if len(tree) != 2 {
		t.Fatalf("tree = %d collections", len(tree))
	}
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func TestProxiesCRUD(t *testing.T) {
	ts, c := newTestServer(t, "")

	var list []store.Proxy
	if code := call(t, c, "GET", ts.URL+"/api/proxies", nil, &list); code != 200 || len(list) != 0 {
		t.Fatalf("initial GET /api/proxies = %d %+v", code, list)
	}

	var created store.Proxy
	code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name":     "Burp",
		"url":      "http://127.0.0.1:8080",
		"username": "alice",
		"password": "secret",
	}, &created)
	if code != 201 || created.ID == 0 || created.Name != "Burp" || created.URL != "http://127.0.0.1:8080" || created.Username != "alice" || !created.HasPassword {
		t.Fatalf("POST /api/proxies = %d %+v", code, created)
	}

	resp, err := c.Get(ts.URL + "/api/proxies")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET /api/proxies status = %d", resp.StatusCode)
	}
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), `"password"`) {
		t.Fatalf("GET /api/proxies leaked password in %s", raw)
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list) != 1 || !list[0].HasPassword || list[0].ID != created.ID {
		t.Fatalf("GET /api/proxies = %s (%v)", raw, err)
	}

	// PUT omitting password keeps stored password.
	var updated store.Proxy
	code = call(t, c, "PUT", ts.URL+"/api/proxies/"+itoa(created.ID), map[string]any{
		"name":     "Burp Suite",
		"url":      "socks5h://127.0.0.1:9050",
		"username": "bob",
	}, &updated)
	if code != 200 || updated.Name != "Burp Suite" || updated.URL != "socks5h://127.0.0.1:9050" || updated.Username != "bob" || !updated.HasPassword {
		t.Fatalf("PUT omit password = %d %+v", code, updated)
	}

	// PUT with explicit empty password clears stored password.
	code = call(t, c, "PUT", ts.URL+"/api/proxies/"+itoa(created.ID), map[string]any{
		"name":     "Burp Suite",
		"url":      "socks5h://127.0.0.1:9050",
		"username": "bob",
		"password": "",
	}, &updated)
	if code != 200 || updated.HasPassword {
		t.Fatalf("PUT clear password = %d %+v", code, updated)
	}

	// PUT missing id returns 404.
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/99999", map[string]any{
		"name": "Missing", "url": "http://127.0.0.1:8080",
	}, nil); code != 404 {
		t.Fatalf("PUT missing id = %d", code)
	}

	// DELETE removes proxy and returns 404 thereafter.
	if code := call(t, c, "DELETE", ts.URL+"/api/proxies/"+itoa(created.ID), nil, nil); code != 204 {
		t.Fatalf("DELETE /api/proxies = %d", code)
	}
	if code := call(t, c, "DELETE", ts.URL+"/api/proxies/"+itoa(created.ID), nil, nil); code != 404 {
		t.Fatalf("DELETE missing = %d", code)
	}
	call(t, c, "GET", ts.URL+"/api/proxies", nil, &list)
	if len(list) != 0 {
		t.Fatalf("expected empty list after delete, got %+v", list)
	}
}

func TestProxiesValidationAndSecurity(t *testing.T) {
	ts, c := newTestServer(t, "")

	badCases := []struct {
		name    string
		payload map[string]any
		wantSub string
	}{
		{"empty name", map[string]any{"name": "   ", "url": "http://127.0.0.1:8080"}, "name"},
		{"empty url", map[string]any{"name": "p", "url": ""}, "URL"},
		{"bad scheme", map[string]any{"name": "p", "url": "ftp://127.0.0.1:21"}, "scheme"},
		{"missing scheme", map[string]any{"name": "p", "url": "127.0.0.1:8080"}, "scheme"},
		{"missing host", map[string]any{"name": "p", "url": "http://:8080"}, "host"},
		{"missing port", map[string]any{"name": "p", "url": "https://proxy.local"}, "port"},
		{"userinfo in url", map[string]any{"name": "p", "url": "http://u:p@127.0.0.1:8080"}, "username"},
	}

	for _, tc := range badCases {
		var errBody struct {
			Error string `json:"error"`
		}
		code := call(t, c, "POST", ts.URL+"/api/proxies", tc.payload, &errBody)
		if code != 400 {
			t.Fatalf("%s: expected 400, got %d (%+v)", tc.name, code, errBody)
		}
		if !strings.Contains(strings.ToLower(errBody.Error), strings.ToLower(tc.wantSub)) {
			t.Fatalf("%s: error %q missing %q", tc.name, errBody.Error, tc.wantSub)
		}
	}

	// All four schemes succeed.
	var firstID int64
	for _, u := range []string{"http://127.0.0.1:8080", "https://proxy.local:8443", "socks5://127.0.0.1:1080", "socks5h://[::1]:1080"} {
		var p store.Proxy
		if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{"name": u, "url": u}, &p); code != 201 {
			t.Fatalf("create %s = %d", u, code)
		}
		if firstID == 0 {
			firstID = p.ID
		}
	}

	// Validation also runs on PUT.
	var errBody struct {
		Error string `json:"error"`
	}
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/"+itoa(firstID), map[string]any{
		"name": "p", "url": "http://u@127.0.0.1:8080",
	}, &errBody); code != 400 || !strings.Contains(errBody.Error, "username") {
		t.Fatalf("PUT invalid = %d %+v", code, errBody)
	}

	// Origin and Content-Type guards apply to /api/proxies.
	req, _ := http.NewRequest("POST", ts.URL+"/api/proxies", strings.NewReader(`{"name":"x","url":"http://127.0.0.1:8080"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	resp, _ := c.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatalf("cross-origin = %d", resp.StatusCode)
	}
	req, _ = http.NewRequest("POST", ts.URL+"/api/proxies", strings.NewReader(`{"name":"x","url":"http://127.0.0.1:8080"}`))
	req.Header.Set("Content-Type", "text/plain")
	resp, _ = c.Do(req)
	resp.Body.Close()
	if resp.StatusCode != 415 {
		t.Fatalf("text/plain = %d", resp.StatusCode)
	}

	// PIN auth protects all /api/proxies endpoints.
	tsPin, cPin := newTestServer(t, "1234")
	if code := call(t, cPin, "GET", tsPin.URL+"/api/proxies", nil, nil); code != 401 {
		t.Fatalf("unauthed GET = %d", code)
	}
	if code := call(t, cPin, "POST", tsPin.URL+"/api/proxies", map[string]any{"name": "p", "url": "http://127.0.0.1:8080"}, nil); code != 401 {
		t.Fatalf("unauthed POST = %d", code)
	}
	if code := call(t, cPin, "PUT", tsPin.URL+"/api/proxies/1", map[string]any{"name": "p", "url": "http://127.0.0.1:8080"}, nil); code != 401 {
		t.Fatalf("unauthed PUT = %d", code)
	}
	if code := call(t, cPin, "DELETE", tsPin.URL+"/api/proxies/1", nil, nil); code != 401 {
		t.Fatalf("unauthed DELETE = %d", code)
	}
	if code := call(t, cPin, "POST", tsPin.URL+"/api/auth/login", map[string]string{"pin": "1234"}, nil); code != 200 {
		t.Fatalf("login = %d", code)
	}
	if code := call(t, cPin, "GET", tsPin.URL+"/api/proxies", nil, nil); code != 200 {
		t.Fatalf("authed GET = %d", code)
	}
}

func TestExecutePerRequestProxy(t *testing.T) {
	var targetHits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits++
		io.WriteString(w, "ok:"+r.URL.Path)
	}))
	defer target.Close()

	type proxyRecord struct {
		uri  string
		auth string
	}
	var recorded []proxyRecord
	rejectAuth := false
	fakeProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recorded = append(recorded, proxyRecord{
			uri:  r.RequestURI,
			auth: r.Header.Get("Proxy-Authorization"),
		})
		if rejectAuth {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		dest := r.RequestURI
		if r.URL.Host == "remote.example.test" {
			dest = target.URL + r.URL.RequestURI()
		}
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, dest, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	defer fakeProxy.Close()

	ts, c := newTestServer(t, "")

	// Create saved proxy with credentials.
	var burp store.Proxy
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name":     "Burp",
		"url":      fakeProxy.URL,
		"username": "u1",
		"password": "p1",
	}, &burp); code != 201 {
		t.Fatalf("create proxy = %d", code)
	}

	// 1. Explicit saved proxy relays request with credentials and records proxy label.
	var out executeOutput
	code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     target.URL + "/explicit",
			"options": map[string]any{"proxy": itoa(burp.ID)},
		},
	}, &out)
	if code != 200 || out.Error != "" || out.Response == nil || out.Response.Body != "ok:/explicit" {
		t.Fatalf("explicit execute = %d %+v", code, out)
	}
	if out.Proxy != "Burp" {
		t.Fatalf("explicit out.Proxy = %q, want Burp", out.Proxy)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("u1:p1"))
	if len(recorded) != 1 || recorded[0].auth != wantAuth {
		t.Fatalf("recorded proxy calls = %+v, want auth %q", recorded, wantAuth)
	}

	// 2. 407 from proxy yields in-band error (HTTP 200) and is logged to history.
	rejectAuth = true
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     target.URL + "/auth-fail",
			"options": map[string]any{"proxy": itoa(burp.ID)},
		},
	}, &out); code != 200 || out.Error == "" || out.Response != nil || out.Proxy != "Burp" {
		t.Fatalf("407 execute = %d %+v", code, out)
	}
	rejectAuth = false

	// 3. Inherit ("") falls back to env proxy when HTTP_PROXY matches target URL.
	t.Setenv("HTTP_PROXY", fakeProxy.URL)
	t.Setenv("NO_PROXY", "")
	beforeRecorded := len(recorded)
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     "http://remote.example.test/inherit-env",
			"options": map[string]any{"proxy": ""},
		},
	}, &out); code != 200 || out.Error != "" || out.Response == nil || out.Response.Body != "ok:/inherit-env" {
		t.Fatalf("inherit env execute = %d %+v", code, out)
	}
	if out.Proxy != "env" || len(recorded) != beforeRecorded+1 {
		t.Fatalf("inherit env out.Proxy=%q recorded=%d->%d", out.Proxy, beforeRecorded, len(recorded))
	}

	// 4. Legacy spec with NO options.proxy behaves as Inherit.
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "GET",
			"url":    "http://remote.example.test/legacy",
		},
	}, &out); code != 200 || out.Error != "" || out.Response == nil || out.Response.Body != "ok:/legacy" {
		t.Fatalf("legacy execute = %d %+v", code, out)
	}
	if out.Proxy != "env" || len(recorded) != beforeRecorded+2 {
		t.Fatalf("legacy out.Proxy=%q recorded=%d->%d", out.Proxy, beforeRecorded+1, len(recorded))
	}

	// 5. Direct bypasses env proxy and sets label to "direct".
	beforeTarget := targetHits
	beforeRecorded = len(recorded)
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     target.URL + "/direct",
			"options": map[string]any{"proxy": "direct"},
		},
	}, &out); code != 200 || out.Error != "" || out.Response == nil || out.Response.Body != "ok:/direct" {
		t.Fatalf("direct execute = %d %+v", code, out)
	}
	if out.Proxy != "direct" || targetHits != beforeTarget+1 || len(recorded) != beforeRecorded {
		t.Fatalf("direct out.Proxy=%q targetHits=%d recorded=%d->%d", out.Proxy, targetHits, beforeRecorded, len(recorded))
	}

	// Also when Inherit does not match an env proxy (e.g. loopback), label is "direct".
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "GET",
			"url":    target.URL + "/inherit-direct",
		},
	}, &out); code != 200 || out.Error != "" || out.Proxy != "direct" {
		t.Fatalf("inherit direct = %d %+v", code, out)
	}

	// 6. Deleted pinned proxy gives in-band error naming it and logs to history.
	if code := call(t, c, "DELETE", ts.URL+"/api/proxies/"+itoa(burp.ID), nil, nil); code != 204 {
		t.Fatalf("delete proxy = %d", code)
	}
	beforeTarget = targetHits
	beforeRecorded = len(recorded)
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     target.URL + "/dangling",
			"options": map[string]any{"proxy": itoa(burp.ID)},
		},
	}, &out); code != 200 || out.Response != nil || !strings.Contains(out.Error, itoa(burp.ID)) {
		t.Fatalf("dangling proxy execute = %d %+v", code, out)
	}
	if targetHits != beforeTarget || len(recorded) != beforeRecorded || out.HistoryID == 0 {
		t.Fatalf("dangling proxy must not dial or fallback and must log history: targetHits=%d recorded=%d historyId=%d",
			targetHits, len(recorded), out.HistoryID)
	}

	// 7. History list and detail carry proxy labels and unresolved options.proxy.
	var hist []store.HistorySummary
	call(t, c, "GET", ts.URL+"/api/history", nil, &hist)
	if len(hist) != 7 {
		t.Fatalf("history len = %d, want 7 (%+v)", len(hist), hist)
	}
	// Newest first: dangling (""), inherit-direct ("direct"), direct ("direct"), legacy ("env"), inherit-env ("env"), auth-fail ("Burp"), explicit ("Burp").
	wantLabels := []string{"", "direct", "direct", "env", "env", "Burp", "Burp"}
	for i, w := range wantLabels {
		if hist[i].Proxy != w {
			t.Errorf("hist[%d].Proxy = %q, want %q (url=%s)", i, hist[i].Proxy, w, hist[i].URL)
		}
	}
	var entry store.HistoryEntry
	call(t, c, "GET", ts.URL+"/api/history/"+itoa(hist[6].ID), nil, &entry)
	if entry.Proxy != "Burp" || entry.Request.Options.Proxy != itoa(burp.ID) {
		t.Fatalf("history entry = proxy:%q options.proxy:%q", entry.Proxy, entry.Request.Options.Proxy)
	}
}

func TestDefaultProxyAPI(t *testing.T) {
	ts, c := newTestServer(t, "")

	type defResp struct {
		ID *int64 `json:"id"`
	}

	// Initially unset.
	var got defResp
	if code := call(t, c, "GET", ts.URL+"/api/proxies/default", nil, &got); code != 200 || got.ID != nil {
		t.Fatalf("initial GET /api/proxies/default = %d %+v", code, got)
	}

	// Setting non-existent proxy id returns 404.
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": 99999}, nil); code != 404 {
		t.Fatalf("PUT missing default proxy = %d, want 404", code)
	}

	// Create a proxy and set it as default.
	var burp store.Proxy
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name": "Burp", "url": "http://127.0.0.1:8080",
	}, &burp); code != 201 {
		t.Fatalf("create proxy = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": burp.ID}, &got); code != 200 || got.ID == nil || *got.ID != burp.ID {
		t.Fatalf("PUT default proxy = %d %+v", code, got)
	}
	got = defResp{}
	if code := call(t, c, "GET", ts.URL+"/api/proxies/default", nil, &got); code != 200 || got.ID == nil || *got.ID != burp.ID {
		t.Fatalf("GET default proxy = %d %+v", code, got)
	}

	// /api/settings hides and rejects default_proxy_id.
	var settings map[string]string
	if code := call(t, c, "GET", ts.URL+"/api/settings", nil, &settings); code != 200 {
		t.Fatalf("GET /api/settings = %d", code)
	}
	if _, ok := settings["default_proxy_id"]; ok {
		t.Fatalf("/api/settings leaked default_proxy_id: %+v", settings)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/settings", map[string]string{"default_proxy_id": "1"}, nil); code != 400 {
		t.Fatalf("PUT /api/settings default_proxy_id = %d, want 400", code)
	}

	// Clearing default via {id: null} works.
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": nil}, &got); code != 200 || got.ID != nil {
		t.Fatalf("PUT clear default proxy = %d %+v", code, got)
	}
	if code := call(t, c, "GET", ts.URL+"/api/proxies/default", nil, &got); code != 200 || got.ID != nil {
		t.Fatalf("GET cleared default proxy = %d %+v", code, got)
	}

	// PIN auth protects /api/proxies/default.
	tsPin, cPin := newTestServer(t, "1234")
	if code := call(t, cPin, "GET", tsPin.URL+"/api/proxies/default", nil, nil); code != 401 {
		t.Fatalf("unauthed GET default = %d", code)
	}
	if code := call(t, cPin, "PUT", tsPin.URL+"/api/proxies/default", map[string]any{"id": nil}, nil); code != 401 {
		t.Fatalf("unauthed PUT default = %d", code)
	}
}

func TestExecuteDefaultProxyOrder(t *testing.T) {
	var directHits int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits++
		io.WriteString(w, "target:"+r.URL.Path)
	}))
	defer target.Close()

	makeProxy := func(tag string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			dest := target.URL + r.URL.RequestURI()
			outReq, err := http.NewRequestWithContext(r.Context(), r.Method, dest, r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			resp, err := http.DefaultTransport.RoundTrip(outReq)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			defer resp.Body.Close()
			body, _ := io.ReadAll(resp.Body)
			w.WriteHeader(resp.StatusCode)
			io.WriteString(w, tag+":"+string(body))
		}))
	}

	defFake := makeProxy("def")
	defer defFake.Close()
	expFake := makeProxy("exp")
	defer expFake.Close()
	envFake := makeProxy("env")
	defer envFake.Close()

	ts, c := newTestServer(t, "")
	t.Setenv("HTTP_PROXY", envFake.URL)
	t.Setenv("NO_PROXY", "")

	var defProxy, expProxy store.Proxy
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name": "DefProxy", "url": defFake.URL,
	}, &defProxy); code != 201 {
		t.Fatalf("create def proxy = %d", code)
	}
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name": "ExpProxy", "url": expFake.URL,
	}, &expProxy); code != 201 {
		t.Fatalf("create exp proxy = %d", code)
	}

	// Set global default proxy.
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": defProxy.ID}, nil); code != 200 {
		t.Fatalf("set default proxy = %d", code)
	}

	// 1. Inherit ("") uses global default even when HTTP_PROXY is set.
	var out executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     "http://remote.example.test/inherit",
			"options": map[string]any{"proxy": ""},
		},
	}, &out); code != 200 || out.Error != "" || out.Proxy != "DefProxy" || out.Response == nil || out.Response.Body != "def:target:/inherit" {
		t.Fatalf("inherit with default = %d %+v", code, out)
	}

	// 2. Legacy spec (omitted options.proxy) also uses global default.
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{"method": "GET", "url": "http://remote.example.test/legacy"},
	}, &out); code != 200 || out.Error != "" || out.Proxy != "DefProxy" || out.Response == nil || out.Response.Body != "def:target:/legacy" {
		t.Fatalf("legacy with default = %d %+v", code, out)
	}

	// 3. Explicit proxy overrides global default.
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     "http://remote.example.test/explicit",
			"options": map[string]any{"proxy": itoa(expProxy.ID)},
		},
	}, &out); code != 200 || out.Error != "" || out.Proxy != "ExpProxy" || out.Response == nil || out.Response.Body != "exp:target:/explicit" {
		t.Fatalf("explicit overriding default = %d %+v", code, out)
	}

	// 4. Direct overrides both global default and HTTP_PROXY.
	beforeDirect := directHits
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     target.URL + "/direct",
			"options": map[string]any{"proxy": "direct"},
		},
	}, &out); code != 200 || out.Error != "" || out.Proxy != "direct" || out.Response == nil || out.Response.Body != "target:/direct" || directHits != beforeDirect+1 {
		t.Fatalf("direct overriding default = %d %+v", code, out)
	}

	// 5. Deleting a non-default proxy preserves the default.
	if code := call(t, c, "DELETE", ts.URL+"/api/proxies/"+itoa(expProxy.ID), nil, nil); code != 204 {
		t.Fatalf("delete non-default = %d", code)
	}
	var defState struct {
		ID *int64 `json:"id"`
	}
	call(t, c, "GET", ts.URL+"/api/proxies/default", nil, &defState)
	if defState.ID == nil || *defState.ID != defProxy.ID {
		t.Fatalf("deleting non-default changed default = %+v", defState)
	}

	// 6. Deleting the default proxy clears default_proxy_id and Inherit falls back cleanly to env.
	if code := call(t, c, "DELETE", ts.URL+"/api/proxies/"+itoa(defProxy.ID), nil, nil); code != 204 {
		t.Fatalf("delete default = %d", code)
	}
	defState.ID = nil
	call(t, c, "GET", ts.URL+"/api/proxies/default", nil, &defState)
	if defState.ID != nil {
		t.Fatalf("expected default cleared after delete, got %+v", defState)
	}
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{"method": "GET", "url": "http://remote.example.test/after-delete"},
	}, &out); code != 200 || out.Error != "" || out.Proxy != "env" || out.Response == nil || out.Response.Body != "env:target:/after-delete" {
		t.Fatalf("inherit after deleting default = %d %+v", code, out)
	}

	// 7. History records actual proxy label while preserving unresolved options.proxy.
	var hist []store.HistorySummary
	call(t, c, "GET", ts.URL+"/api/history", nil, &hist)
	if len(hist) != 5 {
		t.Fatalf("history len = %d, want 5", len(hist))
	}
	want := []string{"env", "direct", "ExpProxy", "DefProxy", "DefProxy"}
	for i, w := range want {
		if hist[i].Proxy != w {
			t.Errorf("hist[%d].Proxy = %q, want %q", i, hist[i].Proxy, w)
		}
	}
	var entry store.HistoryEntry
	call(t, c, "GET", ts.URL+"/api/history/"+itoa(hist[4].ID), nil, &entry)
	if entry.Proxy != "DefProxy" || entry.Request.Options.Proxy != "" {
		t.Fatalf("history entry = proxy:%q options.proxy:%q", entry.Proxy, entry.Request.Options.Proxy)
	}
}

func TestExecuteSOCKS5InBandError(t *testing.T) {
	// TCP listener that immediately responds with an invalid SOCKS version.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = c.Write([]byte{0x04, 0x00})
			c.Close()
		}
	}()

	ts, c := newTestServer(t, "")
	var p store.Proxy
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name":     "SSH Tunnel",
		"url":      "socks5h://" + ln.Addr().String(),
		"username": "u",
		"password": "p",
	}, &p); code != 201 {
		t.Fatalf("create proxy = %d", code)
	}

	var out executeOutput
	code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method":  "GET",
			"url":     "http://internal.example.onion/status",
			"options": map[string]any{"proxy": itoa(p.ID)},
		},
	}, &out)
	if code != 200 || out.Response != nil || !strings.Contains(out.Error, "SOCKS5") {
		t.Fatalf("expected HTTP 200 in-band SOCKS5 error, got code=%d out=%+v", code, out)
	}
	if out.Proxy != "SSH Tunnel" || out.HistoryID == 0 {
		t.Fatalf("expected proxy label and historyId, got out=%+v", out)
	}
}

func TestBackupRestoreProxies(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok:" + r.URL.Path))
	}))
	defer target.Close()

	var recordedAuth []string
	fakeProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		recordedAuth = append(recordedAuth, r.Header.Get("Proxy-Authorization"))
		req, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}))
	defer fakeProxy.Close()

	// Source server: create authenticated proxy + collection with nested folder and requests.
	ts1, c1 := newTestServer(t, "")
	var corp store.Proxy
	if code := call(t, c1, "POST", ts1.URL+"/api/proxies", map[string]any{
		"name":     "Corp",
		"url":      fakeProxy.URL,
		"username": "alice",
		"password": "s3cr3t",
	}, &corp); code != 201 {
		t.Fatalf("create proxy = %d", code)
	}

	var col store.Collection
	if code := call(t, c1, "POST", ts1.URL+"/api/collections", map[string]any{"name": "API"}, &col); code != 201 {
		t.Fatalf("create collection = %d", code)
	}
	var folder store.Folder
	if code := call(t, c1, "POST", ts1.URL+"/api/folders", map[string]any{
		"collectionId": col.ID,
		"name":         "Admin",
	}, &folder); code != 201 {
		t.Fatalf("create folder = %d", code)
	}

	createReq := func(folderID *int64, name, proxyOpt string) {
		body := map[string]any{
			"collectionId": col.ID,
			"name":         name,
			"spec": map[string]any{
				"method":  "GET",
				"url":     target.URL + "/" + name,
				"options": map[string]any{"proxy": proxyOpt},
			},
		}
		if folderID != nil {
			body["folderId"] = *folderID
		}
		if code := call(t, c1, "POST", ts1.URL+"/api/requests", body, nil); code != 201 {
			t.Fatalf("create request %s = %d", name, code)
		}
	}
	createReq(nil, "DirectCall", "direct")
	createReq(nil, "InheritCall", "")
	createReq(&folder.ID, "PinnedCall", itoa(corp.ID))
	createReq(&folder.ID, "StaleCall", "999")

	// Export backup and verify proxies + credentials are present.
	resp, err := c1.Get(ts1.URL + "/api/export/backup")
	if err != nil {
		t.Fatalf("export backup: %v", err)
	}
	backupBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	var exported struct {
		Format  string `json:"format"`
		Proxies []struct {
			ID       int64  `json:"id"`
			Name     string `json:"name"`
			URL      string `json:"url"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"proxies"`
	}
	if err := json.Unmarshal(backupBytes, &exported); err != nil {
		t.Fatalf("unmarshal backup: %v", err)
	}
	if len(exported.Proxies) != 1 || exported.Proxies[0].ID != corp.ID ||
		exported.Proxies[0].Name != "Corp" || exported.Proxies[0].URL != fakeProxy.URL ||
		exported.Proxies[0].Username != "alice" || exported.Proxies[0].Password != "s3cr3t" {
		t.Fatalf("exported proxies = %+v, want Corp with credentials", exported.Proxies)
	}

	// Destination server: pre-create a proxy so restored Corp gets a different ID.
	ts2, c2 := newTestServer(t, "")
	var existing store.Proxy
	if code := call(t, c2, "POST", ts2.URL+"/api/proxies", map[string]any{
		"name": "Existing",
		"url":  "http://127.0.0.1:8888",
	}, &existing); code != 201 {
		t.Fatalf("create existing proxy = %d", code)
	}

	var imp importOutput
	if code := call(t, c2, "POST", ts2.URL+"/api/import", map[string]any{
		"content": string(backupBytes),
	}, &imp); code != 200 || imp.Kind != "reqbox" || len(imp.Collections) != 1 {
		t.Fatalf("import backup = %d %+v", code, imp)
	}

	var proxies2 []store.Proxy
	call(t, c2, "GET", ts2.URL+"/api/proxies", nil, &proxies2)
	if len(proxies2) != 2 {
		t.Fatalf("restored proxies = %+v, want 2", proxies2)
	}
	restoredCorp := proxies2[1]
	if restoredCorp.ID == corp.ID || restoredCorp.Name != "Corp" || restoredCorp.URL != fakeProxy.URL ||
		restoredCorp.Username != "alice" || !restoredCorp.HasPassword {
		t.Fatalf("restored proxy = %+v (old id=%d)", restoredCorp, corp.ID)
	}

	// Verify restored requests kept direct/inherit/unknown and remapped pinned proxy ID.
	var tree []store.CollectionNode
	call(t, c2, "GET", ts2.URL+"/api/collections", nil, &tree)
	if len(tree) != 1 || len(tree[0].Requests) != 2 || len(tree[0].Folders) != 1 || len(tree[0].Folders[0].Requests) != 2 {
		t.Fatalf("restored tree = %+v", tree)
	}
	gotProxyOpt := map[string]string{}
	var pinnedSpec model.RequestSpec
	checkReq := func(id int64) {
		var r store.Request
		call(t, c2, "GET", ts2.URL+"/api/requests/"+itoa(id), nil, &r)
		gotProxyOpt[r.Name] = r.Spec.Options.Proxy
		if r.Name == "PinnedCall" {
			pinnedSpec = r.Spec
		}
	}
	for _, rs := range tree[0].Requests {
		checkReq(rs.ID)
	}
	for _, rs := range tree[0].Folders[0].Requests {
		checkReq(rs.ID)
	}
	if gotProxyOpt["DirectCall"] != "direct" ||
		gotProxyOpt["InheritCall"] != "" ||
		gotProxyOpt["PinnedCall"] != itoa(restoredCorp.ID) ||
		gotProxyOpt["StaleCall"] != "999" {
		t.Fatalf("restored request proxy options = %+v (want PinnedCall=%q)", gotProxyOpt, itoa(restoredCorp.ID))
	}

	// Executing the restored pinned request uses the remapped proxy AND restored credentials.
	var out executeOutput
	if code := call(t, c2, "POST", ts2.URL+"/api/execute", map[string]any{
		"request": pinnedSpec,
	}, &out); code != 200 || out.Error != "" || out.Response == nil || out.Response.Body != "ok:/PinnedCall" {
		t.Fatalf("execute restored pinned request = %d %+v", code, out)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cr3t"))
	if out.Proxy != "Corp" || len(recordedAuth) != 1 || recordedAuth[0] != wantAuth {
		t.Fatalf("executed proxy=%q recordedAuth=%v want %q", out.Proxy, recordedAuth, wantAuth)
	}

	// Legacy backup without proxies field still imports cleanly.
	legacyJSON := `{"format":"reqbox-backup","version":1,"exportedAt":"2026-01-01T00:00:00Z","collections":[{"name":"Legacy","requests":[{"name":"Old","spec":{"method":"GET","url":"http://example.com"}}]}],"environments":[]}`
	var legacyImp importOutput
	if code := call(t, c2, "POST", ts2.URL+"/api/import", map[string]any{
		"content": legacyJSON,
	}, &legacyImp); code != 200 || legacyImp.Kind != "reqbox" || len(legacyImp.Collections) != 1 {
		t.Fatalf("legacy import = %d %+v", code, legacyImp)
	}
}

func TestCurlProxyExportImport(t *testing.T) {
	ts, c := newTestServer(t, "")

	var defProxy, expProxy store.Proxy
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name":     "Burp",
		"url":      "http://127.0.0.1:8080",
		"username": "defuser",
		"password": "defpass",
	}, &defProxy); code != 201 {
		t.Fatalf("create defProxy = %d", code)
	}
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name": "SSH",
		"url":  "socks5h://127.0.0.1:1080",
	}, &expProxy); code != 201 {
		t.Fatalf("create expProxy = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": defProxy.ID}, nil); code != 200 {
		t.Fatalf("set default proxy = %d", code)
	}

	export := func(format string, proxyOpt string) string {
		t.Helper()
		var res map[string]string
		req := map[string]any{"method": "GET", "url": "https://api.example.com/items"}
		if proxyOpt != "__omit__" {
			req["options"] = map[string]any{"proxy": proxyOpt}
		}
		if code := call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{
			"format":  format,
			"name":    "Items",
			"request": req,
		}, &res); code != 200 {
			t.Fatalf("export %s (%q) = %d", format, proxyOpt, code)
		}
		return res["code"]
	}

	// Explicit proxy without credentials emits -x only.
	expCurl := export("curl", itoa(expProxy.ID))
	if !strings.Contains(expCurl, "-x 'socks5h://127.0.0.1:1080'") || strings.Contains(expCurl, " -U ") {
		t.Fatalf("explicit curl = %s", expCurl)
	}

	// Inherit ("") and omitted options.proxy use the global default proxy + credentials.
	defCurl := export("curl", "")
	if !strings.Contains(defCurl, "-x 'http://127.0.0.1:8080'") || !strings.Contains(defCurl, "-U 'defuser:defpass'") {
		t.Fatalf("inherit curl = %s", defCurl)
	}
	if omitCurl := export("curl", "__omit__"); omitCurl != defCurl {
		t.Fatalf("omitted proxy curl mismatch:\n%s\nvs\n%s", omitCurl, defCurl)
	}

	// Direct bypasses the global default proxy.
	directCurl := export("curl", "direct")
	if strings.Contains(directCurl, " -x ") || strings.Contains(directCurl, " -U ") {
		t.Fatalf("direct curl unexpectedly emitted proxy flags:\n%s", directCurl)
	}

	// Missing explicit proxy ID omits proxy flags cleanly.
	missingCurl := export("curl", "99999")
	if strings.Contains(missingCurl, " -x ") || strings.Contains(missingCurl, " -U ") {
		t.Fatalf("missing proxy curl unexpectedly emitted proxy flags:\n%s", missingCurl)
	}

	// Other export languages omit proxies even when explicit/default proxy applies.
	for _, format := range []string{"python", "fetch", "http"} {
		for _, opt := range []string{"", itoa(expProxy.ID)} {
			out := export(format, opt)
			if strings.Contains(out, "127.0.0.1:8080") || strings.Contains(out, "127.0.0.1:1080") || strings.Contains(out, "defpass") {
				t.Fatalf("%s (%q) unexpectedly included proxy:\n%s", format, opt, out)
			}
		}
	}

	// Clearing default proxy + env proxy emits nothing for inherit.
	if code := call(t, c, "PUT", ts.URL+"/api/proxies/default", map[string]any{"id": nil}, nil); code != 200 {
		t.Fatalf("clear default = %d", code)
	}
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9999")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:9999")
	envCurl := export("curl", "")
	if strings.Contains(envCurl, " -x ") || strings.Contains(envCurl, " -U ") || strings.Contains(envCurl, "9999") {
		t.Fatalf("env-only curl unexpectedly emitted proxy:\n%s", envCurl)
	}

	// Round-trip: importing exported cURL maps -x back to the matching saved proxy.
	var imp importOutput
	if code := call(t, c, "POST", ts.URL+"/api/import", map[string]any{"content": defCurl}, &imp); code != 200 {
		t.Fatalf("import defCurl = %d", code)
	}
	if imp.Kind != "curl" || imp.Request == nil || imp.Request.Options.Proxy != itoa(defProxy.ID) {
		t.Fatalf("import defCurl result = %+v, want options.proxy=%q", imp, itoa(defProxy.ID))
	}

	// /api/import/curl with --proxy also maps to matching saved proxy.
	var impDirect importOutput
	if code := call(t, c, "POST", ts.URL+"/api/import/curl", map[string]any{
		"content": "curl --proxy socks5h://127.0.0.1:1080 https://api.example.com/items",
	}, &impDirect); code != 200 {
		t.Fatalf("import/curl = %d", code)
	}
	if impDirect.Request == nil || impDirect.Request.Options.Proxy != itoa(expProxy.ID) {
		t.Fatalf("import/curl result = %+v, want options.proxy=%q", impDirect, itoa(expProxy.ID))
	}

	// Unknown -x URL is ignored and never creates a proxy.
	var impUnknown importOutput
	if code := call(t, c, "POST", ts.URL+"/api/import", map[string]any{
		"content": "curl -x http://unknown.local:3128 https://api.example.com/items",
	}, &impUnknown); code != 200 {
		t.Fatalf("import unknown proxy = %d", code)
	}
	if impUnknown.Request == nil || impUnknown.Request.Options.Proxy != "" {
		t.Fatalf("import unknown proxy options.proxy = %+v, want empty", impUnknown.Request)
	}
	var proxies []store.Proxy
	call(t, c, "GET", ts.URL+"/api/proxies", nil, &proxies)
	if len(proxies) != 2 {
		t.Fatalf("proxies count = %d, want 2 (import must not create proxies)", len(proxies))
	}
}

func TestExecuteDynamicVariablesAndClock(t *testing.T) {
	type capturedReq struct {
		uuid     string
		digits10 string
		digits20 string
		ts       string
		iso      string
		body     map[string]string
	}
	var seen []capturedReq
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]string
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("target invalid json %q: %v", raw, err)
		}
		seen = append(seen, capturedReq{
			uuid:     r.Header.Get("X-Request-Id"),
			digits10: r.Header.Get("X-Digits-10"),
			digits20: r.Header.Get("X-Digits-20"),
			ts:       r.Header.Get("X-Ts"),
			iso:      r.Header.Get("X-Iso"),
			body:     body,
		})
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	}))
	defer target.Close()

	baseTime := time.Date(2026, 5, 1, 12, 30, 45, 0, time.FixedZone("WIB", 7*3600))
	tick := 0
	ts, c := newTestServer(t, "", WithClock(func() time.Time {
		now := baseTime.Add(time.Duration(tick) * 10 * time.Second)
		tick++
		return now
	}))

	reqSpec := map[string]any{
		"method": "POST",
		"url":    target.URL + "/items?bad={{$randomDigits:0}}",
		"headers": []map[string]any{
			{"key": "X-Request-Id", "value": "{{$uuid}}"},
			{"key": "X-Digits-10", "value": "{{$randomDigits:10}}"},
			{"key": "X-Digits-20", "value": "{{$randomDigits:20}}"},
			{"key": "X-Ts", "value": "{{$timestamp}}"},
			{"key": "X-Iso", "value": "{{$isoTimestamp}}"},
		},
		"body": map[string]any{
			"mode": "json",
			"raw":  `{"id":"{{$uuid}}","digits20":"{{$randomDigits:20}}","ts":"{{$timestamp}}","iso":"{{$isoTimestamp}}","invalid":"{{$randomDigits:0}}"}`,
		},
	}

	var out1 executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{"request": reqSpec}, &out1); code != 200 || out1.Error != "" {
		t.Fatalf("exec 1 = %d %+v", code, out1)
	}
	if len(out1.Unresolved) != 1 || out1.Unresolved[0] != "$randomDigits:0" {
		t.Fatalf("exec 1 unresolved = %v, want [$randomDigits:0]", out1.Unresolved)
	}

	var out2 executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{"request": reqSpec}, &out2); code != 200 || out2.Error != "" {
		t.Fatalf("exec 2 = %d %+v", code, out2)
	}

	if len(seen) != 2 {
		t.Fatalf("target hits = %d, want 2", len(seen))
	}

	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	digits10Re := regexp.MustCompile(`^[0-9]{10}$`)
	digits20Re := regexp.MustCompile(`^[0-9]{20}$`)

	// Execution 1: header and body values agree and match fixed clock.
	r1 := seen[0]
	if !uuidRe.MatchString(r1.uuid) || r1.body["id"] != r1.uuid {
		t.Fatalf("exec 1 uuid mismatch: header=%q body=%q", r1.uuid, r1.body["id"])
	}
	if !digits10Re.MatchString(r1.digits10) || !digits20Re.MatchString(r1.digits20) || r1.body["digits20"] != r1.digits20 {
		t.Fatalf("exec 1 digits mismatch: d10=%q d20=%q body=%q", r1.digits10, r1.digits20, r1.body["digits20"])
	}
	if r1.ts != "1777613445" || r1.body["ts"] != "1777613445" {
		t.Fatalf("exec 1 timestamp: header=%q body=%q, want 1777613445", r1.ts, r1.body["ts"])
	}
	if r1.iso != "2026-05-01T05:30:45Z" || r1.body["iso"] != "2026-05-01T05:30:45Z" {
		t.Fatalf("exec 1 isoTimestamp: header=%q body=%q, want 2026-05-01T05:30:45Z", r1.iso, r1.body["iso"])
	}
	if r1.body["invalid"] != "{{$randomDigits:0}}" {
		t.Fatalf("exec 1 invalid digits = %q, want unresolved placeholder", r1.body["invalid"])
	}

	// Execution 2: fresh dynamic values and advanced pinned clock.
	r2 := seen[1]
	if !uuidRe.MatchString(r2.uuid) || r2.body["id"] != r2.uuid || r2.uuid == r1.uuid {
		t.Fatalf("exec 2 uuid: r1=%q r2=%q body=%q", r1.uuid, r2.uuid, r2.body["id"])
	}
	if !digits20Re.MatchString(r2.digits20) || r2.body["digits20"] != r2.digits20 || r2.digits20 == r1.digits20 {
		t.Fatalf("exec 2 digits20: r1=%q r2=%q body=%q", r1.digits20, r2.digits20, r2.body["digits20"])
	}
	if r2.ts != "1777613455" || r2.body["ts"] != "1777613455" {
		t.Fatalf("exec 2 timestamp: header=%q body=%q, want 1777613455", r2.ts, r2.body["ts"])
	}
	if r2.iso != "2026-05-01T05:30:55Z" || r2.body["iso"] != "2026-05-01T05:30:55Z" {
		t.Fatalf("exec 2 isoTimestamp: header=%q body=%q, want 2026-05-01T05:30:55Z", r2.iso, r2.body["iso"])
	}

	// History keeps unresolved spec placeholders intact.
	var entry store.HistoryEntry
	if code := call(t, c, "GET", ts.URL+"/api/history/"+itoa(out1.HistoryID), nil, &entry); code != 200 {
		t.Fatalf("GET history = %d", code)
	}
	if !strings.Contains(entry.Request.Body.Raw, "{{$uuid}}") || !strings.Contains(entry.Request.Body.Raw, "{{$randomDigits:20}}") {
		t.Fatalf("history stored resolved body: %q", entry.Request.Body.Raw)
	}
}

func TestExportCodeDynamicVariablesAndClock(t *testing.T) {
	baseTime := time.Date(2026, 5, 1, 12, 30, 45, 0, time.FixedZone("WIB", 7*3600))
	tick := 0
	ts, c := newTestServer(t, "", WithClock(func() time.Time {
		now := baseTime.Add(time.Duration(tick) * 10 * time.Second)
		tick++
		return now
	}))

	reqSpec := map[string]any{
		"method": "POST",
		"url":    "https://api.example.com/items?id={{$uuid}}",
		"headers": []map[string]any{
			{"key": "X-Id", "value": "{{$uuid}}"},
			{"key": "X-Ts", "value": "{{$timestamp}}"},
			{"key": "X-Iso", "value": "{{$isoTimestamp}}"},
		},
		"body": map[string]any{
			"mode": "json",
			"raw":  `{"digits":"{{$randomDigits:12}}"}`,
		},
	}

	var out1 map[string]string
	if code := call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{
		"format":  "curl",
		"resolve": true,
		"request": reqSpec,
	}, &out1); code != 200 {
		t.Fatalf("export 1 = %d %+v", code, out1)
	}
	if !strings.Contains(out1["code"], "X-Ts: 1777613445") || !strings.Contains(out1["code"], "X-Iso: 2026-05-01T05:30:45Z") {
		t.Fatalf("export 1 missing pinned clock values:\n%s", out1["code"])
	}
	uuidMatches := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`).FindAllString(out1["code"], -1)
	if len(uuidMatches) != 2 || uuidMatches[0] != uuidMatches[1] {
		t.Fatalf("export 1 UUIDs = %v, want 2 identical UUIDs in:\n%s", uuidMatches, out1["code"])
	}
	if !regexp.MustCompile(`"digits":"[0-9]{12}"`).MatchString(out1["code"]) {
		t.Fatalf("export 1 missing 12 randomDigits:\n%s", out1["code"])
	}

	var out2 map[string]string
	if code := call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{
		"format":  "curl",
		"resolve": true,
		"request": reqSpec,
	}, &out2); code != 200 {
		t.Fatalf("export 2 = %d %+v", code, out2)
	}
	if !strings.Contains(out2["code"], "X-Ts: 1777613455") || !strings.Contains(out2["code"], "X-Iso: 2026-05-01T05:30:55Z") {
		t.Fatalf("export 2 missing advanced clock values:\n%s", out2["code"])
	}
}
