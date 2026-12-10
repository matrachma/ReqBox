package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/matrachma/reqbox/internal/config"
	"github.com/matrachma/reqbox/internal/db"
	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/importers"
	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

func TestExecuteSNAPSignatureWarnings(t *testing.T) {
	const (
		clientSecret = "warn-secret-key"
		accessToken  = "warn-access-token"
	)

	var (
		gotBody      string
		verifiedHMAC bool
	)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)

		bh := sha256.Sum256(raw)
		sts := r.Method + ":" + r.URL.EscapedPath() + ":" + accessToken + ":" + hex.EncodeToString(bh[:]) + ":" + r.Header.Get("X-TIMESTAMP")
		mac := hmac.New(sha512.New, []byte(clientSecret))
		mac.Write([]byte(sts))
		verifiedHMAC = r.Header.Get("X-SIGNATURE") == hex.EncodeToString(mac.Sum(nil))

		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 8, 1, 5, 0, 0, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	rawInput := `{
  "zNull": null,
  "aEmptyStr": "",
  "mZero": 0,
  "bFalse": false,
  "spaceStr": " ",
  "emptyObj": {   },
  "emptyArr": [  ],
  "nested": {
    "ok": "value",
    "empty": "",
    "deep": {
      "arr": [],
      "obj": {}
    }
  },
  "items": [
    {
      "note": null,
      "valid": 1
    },
    {
      "tags": []
    },
    null,
    "",
    {},
    []
  ],
  "weird key": null,
  "quote'key": ""
}`
	var compactBuf bytes.Buffer
	if err := json.Compact(&compactBuf, []byte(rawInput)); err != nil {
		t.Fatalf("compact test payload: %v", err)
	}
	wantBody := compactBuf.String()

	var out executeOutput
	code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    target.URL + "/v1/transfer",
			"auth": map[string]any{
				"type":         model.AuthSNAP,
				"mode":         model.SNAPModeSymmetric,
				"clientSecret": clientSecret,
				"accessToken":  accessToken,
			},
			"body": map[string]any{
				"mode": "json",
				"raw":  rawInput,
			},
		},
	}, &out)
	if code != 200 || out.Error != "" || out.Response == nil || out.Response.Status != 200 {
		t.Fatalf("execute = %d %+v", code, out)
	}
	if !verifiedHMAC {
		t.Fatalf("target server HMAC verification failed")
	}
	if gotBody != wantBody {
		t.Fatalf("target received modified body:\n got: %s\nwant: %s", gotBody, wantBody)
	}
	if out.Signature == nil || out.Signature.MinifiedBody == nil || *out.Signature.MinifiedBody != wantBody {
		t.Fatalf("trace.MinifiedBody mismatch: %+v", out.Signature)
	}

	wantPaths := []string{
		"$.zNull",
		"$.aEmptyStr",
		"$.emptyObj",
		"$.emptyArr",
		"$.nested.empty",
		"$.nested.deep.arr",
		"$.nested.deep.obj",
		"$.items[0].note",
		"$.items[1].tags",
		"$['weird key']",
		`$['quote\'key']`,
	}
	var gotPaths []string
	for _, w := range out.Signature.Warnings {
		if strings.TrimSpace(w.Message) == "" {
			t.Errorf("warning for %q has empty message", w.Path)
		}
		gotPaths = append(gotPaths, w.Path)
	}
	if !reflect.DeepEqual(gotPaths, wantPaths) {
		t.Fatalf("warning paths =\n got: %#v\nwant: %#v", gotPaths, wantPaths)
	}

	// Clean body and empty body omit warnings in JSON.
	for _, body := range []map[string]any{
		{"mode": "none"},
		{"mode": "json", "raw": `{"ok":"1","zero":0,"flag":false}`},
	} {
		payload, _ := json.Marshal(map[string]any{
			"request": map[string]any{
				"method": "POST",
				"url":    target.URL + "/v1/clean",
				"auth": map[string]any{
					"type":         model.AuthSNAP,
					"mode":         model.SNAPModeSymmetric,
					"clientSecret": clientSecret,
					"accessToken":  accessToken,
				},
				"body": body,
			},
		})
		req, _ := http.NewRequest("POST", ts.URL+"/api/execute", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		rawResp, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(rawResp), `"warnings"`) {
			t.Fatalf("clean/empty body unexpectedly included warnings: %s", rawResp)
		}
	}
}

func TestExecuteSNAPHistorySignatureTrace(t *testing.T) {
	const (
		secretVal     = "history-secret-never-leak-123"
		privateKeyVal = "-----BEGIN PRIVATE KEY-----\nhistory-private-key-never-leak\n-----END PRIVATE KEY-----"
		accessToken   = "history-access-token-abc"
	)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 8, 2, 10, 15, 30, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-hist",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "clientSecret", "value": secretVal, "secret": true},
			{"key": "privateKey", "value": privateKeyVal, "secret": true},
			{"key": "accessToken", "value": accessToken, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	postExec := func(req map[string]any) (string, executeOutput) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"request": req})
		httpReq, _ := http.NewRequest("POST", ts.URL+"/api/execute", bytes.NewReader(b))
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(httpReq)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			t.Fatalf("execute HTTP %d: %s", resp.StatusCode, raw)
		}
		var out executeOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode execute %q: %v", raw, err)
		}
		return string(raw), out
	}

	// 1. SNAP execution persists full trace in history and never leaks secrets.
	rawExec, out := postExec(map[string]any{
		"method": "POST",
		"url":    "{{base}}/v1/history-test",
		"auth": map[string]any{
			"type":         model.AuthSNAP,
			"mode":         model.SNAPModeSymmetric,
			"clientSecret": "{{clientSecret}}",
			"privateKey":   "{{privateKey}}",
			"accessToken":  "{{accessToken}}",
		},
		"body": map[string]any{
			"mode": "json",
			"raw":  `{"note": "", "amount": 100}`,
		},
	})
	if out.Error != "" || out.Signature == nil || out.HistoryID == 0 {
		t.Fatalf("SNAP execute = %+v", out)
	}
	if strings.Contains(rawExec, secretVal) || strings.Contains(rawExec, privateKeyVal) {
		t.Fatalf("execute response leaked secret: %s", rawExec)
	}

	histResp, err := c.Get(ts.URL + "/api/history/" + itoa(out.HistoryID))
	if err != nil {
		t.Fatal(err)
	}
	rawHist, _ := io.ReadAll(histResp.Body)
	histResp.Body.Close()
	if histResp.StatusCode != 200 {
		t.Fatalf("GET /api/history/%d = %d: %s", out.HistoryID, histResp.StatusCode, rawHist)
	}
	if strings.Contains(string(rawHist), secretVal) || strings.Contains(string(rawHist), privateKeyVal) {
		t.Fatalf("history detail leaked secret: %s", rawHist)
	}
	var entry store.HistoryEntry
	if err := json.Unmarshal(rawHist, &entry); err != nil {
		t.Fatalf("decode history detail: %v", err)
	}
	if entry.Signature == nil || !reflect.DeepEqual(entry.Signature, out.Signature) {
		t.Fatalf("history trace mismatch:\n got: %+v\nwant: %+v", entry.Signature, out.Signature)
	}
	if entry.Request.Auth.ClientSecret != "{{clientSecret}}" || entry.Request.Auth.PrivateKey != "{{privateKey}}" {
		t.Fatalf("history did not preserve unresolved placeholders: %+v", entry.Request.Auth)
	}

	// 2. Non-SNAP execution omits signature from history detail.
	_, plainOut := postExec(map[string]any{
		"method": "GET",
		"url":    target.URL + "/plain",
	})
	plainResp, err := c.Get(ts.URL + "/api/history/" + itoa(plainOut.HistoryID))
	if err != nil {
		t.Fatal(err)
	}
	rawPlainHist, _ := io.ReadAll(plainResp.Body)
	plainResp.Body.Close()
	if plainResp.StatusCode != 200 || strings.Contains(string(rawPlainHist), `"signature"`) {
		t.Fatalf("non-SNAP history unexpected: code=%d body=%s", plainResp.StatusCode, rawPlainHist)
	}

	// 3. Signing error stores NULL signature; transport failure after signing preserves trace in history.
	_, signErrOut := postExec(map[string]any{
		"method": "POST",
		"url":    target.URL + "/bad-json",
		"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "{{clientSecret}}", "accessToken": "{{accessToken}}"},
		"body":   map[string]any{"mode": "json", "raw": "{bad"},
	})
	if signErrOut.Error == "" || signErrOut.Signature != nil || signErrOut.HistoryID == 0 {
		t.Fatalf("signing error out = %+v", signErrOut)
	}
	var signErrEntry store.HistoryEntry
	if code := call(t, c, "GET", ts.URL+"/api/history/"+itoa(signErrOut.HistoryID), nil, &signErrEntry); code != 200 || signErrEntry.Signature != nil {
		t.Fatalf("signing error history = %d %+v", code, signErrEntry)
	}

	_, netErrOut := postExec(map[string]any{
		"method":  "GET",
		"url":     "http://127.0.0.1:1/unreachable",
		"auth":    map[string]any{"type": model.AuthSNAP, "clientSecret": "{{clientSecret}}", "accessToken": "{{accessToken}}"},
		"options": map[string]any{"timeoutMs": 1000},
	})
	if netErrOut.Error == "" || netErrOut.Signature == nil || netErrOut.HistoryID == 0 {
		t.Fatalf("transport error out = %+v", netErrOut)
	}
	var netErrEntry store.HistoryEntry
	if code := call(t, c, "GET", ts.URL+"/api/history/"+itoa(netErrOut.HistoryID), nil, &netErrEntry); code != 200 ||
		netErrEntry.Signature == nil || !reflect.DeepEqual(netErrEntry.Signature, netErrOut.Signature) {
		t.Fatalf("transport error history trace mismatch: %d %+v vs %+v", code, netErrEntry.Signature, netErrOut.Signature)
	}

	// 4. Older history entries created before migration 0004 (NULL signature) migrate and load cleanly.
	dbPath := filepath.Join(t.TempDir(), "legacy.db")
	rawDB, err := sql.Open("sqlite", "file:"+dbPath+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ', 'now'))
	)`); err != nil {
		t.Fatal(err)
	}
	for _, m := range []struct {
		ver  int
		name string
	}{
		{1, "0001_init.sql"},
		{2, "0002_proxies.sql"},
		{3, "0003_history_proxy.sql"},
	} {
		sqlBytes, err := os.ReadFile(filepath.Join("..", "db", "migrations", m.name))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rawDB.Exec(string(sqlBytes)); err != nil {
			t.Fatalf("exec %s: %v", m.name, err)
		}
		if _, err := rawDB.Exec(`INSERT INTO schema_migrations(version, name) VALUES(?, ?)`, m.ver, m.name); err != nil {
			t.Fatal(err)
		}
	}
	res, err := rawDB.Exec(`INSERT INTO history(method, url, status, duration_ms, size, error, proxy, request, response)
		VALUES('GET', 'https://legacy.example/ping', 200, 12.5, 4, '', 'direct', '{"method":"GET","url":"https://legacy.example/ping"}', '{"status":200}')`)
	if err != nil {
		t.Fatal(err)
	}
	legacyID, _ := res.LastInsertId()
	rawDB.Close()

	migratedDB, err := db.Open(dbPath)
	if err != nil {
		t.Fatalf("migrate legacy db: %v", err)
	}
	defer migratedDB.Close()

	reg := executor.NewRegistry()
	reg.Register(executor.NewHTTPExecutor(nil))
	srv, err := New(config.Config{}, store.New(migratedDB, 200), reg, fstest.MapFS{"index.html": {Data: []byte("ok")}}, true)
	if err != nil {
		t.Fatal(err)
	}
	legacyTS := httptest.NewServer(srv)
	defer legacyTS.Close()

	legacyResp, err := legacyTS.Client().Get(legacyTS.URL + "/api/history/" + itoa(legacyID))
	if err != nil {
		t.Fatal(err)
	}
	legacyBytes, _ := io.ReadAll(legacyResp.Body)
	legacyResp.Body.Close()
	if legacyResp.StatusCode != 200 {
		t.Fatalf("legacy GET /api/history/%d = %d: %s", legacyID, legacyResp.StatusCode, legacyBytes)
	}
	if strings.Contains(string(legacyBytes), `"signature"`) {
		t.Fatalf("legacy history entry unexpectedly contained signature: %s", legacyBytes)
	}
	var legacyEntry store.HistoryEntry
	if err := json.Unmarshal(legacyBytes, &legacyEntry); err != nil {
		t.Fatalf("decode legacy history entry: %v", err)
	}
	if legacyEntry.Signature != nil || legacyEntry.URL != "https://legacy.example/ping" {
		t.Fatalf("legacy history entry = %+v", legacyEntry)
	}
}

func TestExecuteSNAPSignedCurlReplay(t *testing.T) {
	const (
		secretVal     = "curl-replay-secret-xyz"
		privateKeyVal = "-----BEGIN PRIVATE KEY-----\ncurl-private-key-xyz\n-----END PRIVATE KEY-----"
		accessToken   = "curl-access-token-789"
	)

	type capturedRequest struct {
		method      string
		escapedPath string
		rawQuery    string
		body        string
		headers     http.Header
		verified    bool
	}
	var captured []capturedRequest

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		bh := sha256.Sum256(raw)
		sts := r.Method + ":" + r.URL.EscapedPath() + ":" + accessToken + ":" + hex.EncodeToString(bh[:]) + ":" + r.Header.Get("X-TIMESTAMP")
		mac := hmac.New(sha512.New, []byte(secretVal))
		mac.Write([]byte(sts))
		ok := r.Header.Get("X-SIGNATURE") == hex.EncodeToString(mac.Sum(nil))

		captured = append(captured, capturedRequest{
			method:      r.Method,
			escapedPath: r.URL.EscapedPath(),
			rawQuery:    r.URL.RawQuery,
			body:        string(raw),
			headers:     r.Header.Clone(),
			verified:    ok,
		})
		if !ok {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"verified":true}`)
	}))
	defer target.Close()

	// Fake proxy used during original execution; SignedCurl must NOT include -x flags.
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.RequestURI, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		outReq.Header = r.Header.Clone()
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		for k, vs := range resp.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	defer proxyServer.Close()

	fixedNow := time.Date(2026, 9, 10, 4, 5, 6, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "curl-env",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "partnerId", "value": "PARTNER-01", "secret": false},
			{"key": "clientSecret", "value": secretVal, "secret": true},
			{"key": "privateKey", "value": privateKeyVal, "secret": true},
			{"key": "accessToken", "value": accessToken, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	var savedProxy store.Proxy
	if code := call(t, c, "POST", ts.URL+"/api/proxies", map[string]any{
		"name": "LocalProxy",
		"url":  proxyServer.URL,
	}, &savedProxy); code != 201 {
		t.Fatalf("create proxy = %d", code)
	}

	assertSameRequest := func(t *testing.T, orig, replayed capturedRequest) {
		t.Helper()
		if !replayed.verified {
			t.Fatalf("replayed request failed HMAC verification: %+v", replayed)
		}
		if replayed.method != orig.method ||
			replayed.escapedPath != orig.escapedPath ||
			replayed.rawQuery != orig.rawQuery ||
			replayed.body != orig.body {
			t.Fatalf("replayed request mismatch:\n got: %s %s?%s body=%q\nwant: %s %s?%s body=%q",
				replayed.method, replayed.escapedPath, replayed.rawQuery, replayed.body,
				orig.method, orig.escapedPath, orig.rawQuery, orig.body)
		}
		for _, hdr := range []string{"X-TIMESTAMP", "Authorization", "X-SIGNATURE", "X-PARTNER-ID", "X-EXTERNAL-ID"} {
			if got, want := replayed.headers.Get(hdr), orig.headers.Get(hdr); got != want {
				t.Errorf("replayed header %s = %q, want %q", hdr, got, want)
			}
		}
		if origCT := orig.headers.Get("Content-Type"); origCT != "" {
			if gotCT := replayed.headers.Get("Content-Type"); gotCT != origCT {
				t.Errorf("replayed Content-Type = %q, want %q", gotCT, origCT)
			}
		}
	}

	cases := []struct {
		name string
		req  map[string]any
	}{
		{
			name: "POST json with single quote and proxy",
			req: map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/debit/transfer?foo=bar&q=hello world",
				"headers": []map[string]any{
					{"key": "Content-Type", "value": "application/json", "enabled": true},
					{"key": "X-PARTNER-ID", "value": "{{partnerId}}", "enabled": true},
					{"key": "X-EXTERNAL-ID", "value": "{{$randomDigits:12}}", "enabled": true},
					{"key": "X-TIMESTAMP", "value": "stale", "enabled": true},
					{"key": "X-SIGNATURE", "value": "stale", "enabled": true},
				},
				"auth": map[string]any{
					"type":         model.AuthSNAP,
					"mode":         model.SNAPModeSymmetric,
					"clientSecret": "{{clientSecret}}",
					"privateKey":   "{{privateKey}}",
					"accessToken":  "{{accessToken}}",
				},
				"body": map[string]any{
					"mode": "json",
					"raw":  "{\n  \"note\": \"it's ok\",\n  \"amount\": 100\n}",
				},
				"options": map[string]any{
					"proxy": itoa(savedProxy.ID),
				},
			},
		},
		{
			name: "PUT empty body",
			req: map[string]any{
				"method": "PUT",
				"url":    "{{base}}/v1.0/status",
				"auth": map[string]any{
					"type":         model.AuthSNAP,
					"mode":         model.SNAPModeSymmetric,
					"clientSecret": "{{clientSecret}}",
					"accessToken":  "{{accessToken}}",
				},
				"body": map[string]any{"mode": "none"},
			},
		},
		{
			name: "HEAD with ignored json body",
			req: map[string]any{
				"method": "HEAD",
				"url":    "{{base}}/v1.0/ping",
				"auth": map[string]any{
					"type":         model.AuthSNAP,
					"mode":         model.SNAPModeSymmetric,
					"clientSecret": "{{clientSecret}}",
					"accessToken":  "{{accessToken}}",
				},
				"body": map[string]any{
					"mode": "json",
					"raw":  `{"ignored":true}`,
				},
			},
		},
	}

	curlBin, curlErr := exec.LookPath("curl")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			captured = nil
			var out executeOutput
			if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{"request": tc.req}, &out); code != 200 || out.Error != "" || out.Response == nil || out.Response.Status != 200 {
				t.Fatalf("execute = %d %+v", code, out)
			}
			if out.Signature == nil || out.Signature.SignedCurl == "" {
				t.Fatalf("expected non-empty SignedCurl, got %+v", out.Signature)
			}
			sc := out.Signature.SignedCurl
			if strings.Contains(sc, secretVal) || strings.Contains(sc, privateKeyVal) {
				t.Fatalf("SignedCurl leaked secrets: %s", sc)
			}
			if strings.Contains(sc, " -x ") || strings.Contains(sc, "--proxy") {
				t.Fatalf("SignedCurl must not include proxy flags: %s", sc)
			}

			var hist store.HistoryEntry
			if code := call(t, c, "GET", ts.URL+"/api/history/"+itoa(out.HistoryID), nil, &hist); code != 200 || hist.Signature == nil || hist.Signature.SignedCurl != sc {
				t.Fatalf("history SignedCurl mismatch: code=%d hist=%+v", code, hist.Signature)
			}

			orig := captured[0]

			// Replay 1: parse via importers.ParseCurlWithProxy and re-execute as a plain (non-SNAP) request.
			parsedSpec, proxyFlag, err := importers.ParseCurlWithProxy(sc)
			if err != nil {
				t.Fatalf("ParseCurlWithProxy(%s): %v", sc, err)
			}
			if proxyFlag != "" {
				t.Fatalf("ParseCurlWithProxy found unexpected proxy flag %q in %s", proxyFlag, sc)
			}
			var replayOut executeOutput
			if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{"request": parsedSpec}, &replayOut); code != 200 || replayOut.Error != "" || replayOut.Response == nil || replayOut.Response.Status != 200 {
				t.Fatalf("replay via ParseCurl = %d %+v (curl=%s)", code, replayOut, sc)
			}
			assertSameRequest(t, orig, captured[1])

			// Replay 2: run real curl binary against target server.
			if curlErr == nil && curlBin != "" {
				cmd := exec.Command("sh", "-c", sc)
				cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
				output, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("exec curl failed (%v): %s\ncurl cmd:\n%s", err, output, sc)
				}
				assertSameRequest(t, orig, captured[2])
			}
		})
	}
}
