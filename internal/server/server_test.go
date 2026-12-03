package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/matrachma/reqbox/internal/config"
	"github.com/matrachma/reqbox/internal/db"
	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/store"
)

func newTestServer(t *testing.T, pin string) (*httptest.Server, *http.Client) {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	reg := executor.NewRegistry()
	hx := executor.NewHTTPExecutor(nil)
	// http.ProxyFromEnvironment reads the environment once per process and
	// never proxies loopback targets, so tests read HTTP_PROXY on every call.
	hx.EnvProxy = func(*http.Request) (*url.URL, error) {
		if v := os.Getenv("HTTP_PROXY"); v != "" {
			return url.Parse(v)
		}
		return nil, nil
	}
	reg.Register(hx)
	assets := fstest.MapFS{
		"index.html":           {Data: []byte("<html>app</html>")},
		"assets/app-1.js":      {Data: []byte("console.log(1)")},
		"manifest.webmanifest": {Data: []byte("{}")},
	}
	s, err := New(config.Config{PIN: pin}, store.New(d, 200), reg, assets, true)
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
	if code := call(t, c, "GET", ts.URL+"/api/proxies", nil, nil); code != 200 {
		t.Fatalf("proxies after login = %d", code)
	}
	call(t, c, "POST", ts.URL+"/api/auth/logout", nil, nil)
	if code := call(t, c, "GET", ts.URL+"/api/proxies", nil, nil); code != 401 {
		t.Fatalf("proxies after logout = %d", code)
	}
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
