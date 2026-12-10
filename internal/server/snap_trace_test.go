package server

import (
	"bytes"
	"crypto"
	"crypto/hmac"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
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

	// 2. Non-SNAP execution omits signature, sentHeaders and sentBody from execute and history detail.
	rawPlainExec, plainOut := postExec(map[string]any{
		"method": "GET",
		"url":    target.URL + "/plain",
	})
	if strings.Contains(rawPlainExec, `"sentHeaders"`) || strings.Contains(rawPlainExec, `"sentBody"`) {
		t.Fatalf("non-SNAP execute unexpectedly included sentHeaders/sentBody: %s", rawPlainExec)
	}
	plainResp, err := c.Get(ts.URL + "/api/history/" + itoa(plainOut.HistoryID))
	if err != nil {
		t.Fatal(err)
	}
	rawPlainHist, _ := io.ReadAll(plainResp.Body)
	plainResp.Body.Close()
	if plainResp.StatusCode != 200 || strings.Contains(string(rawPlainHist), `"signature"`) {
		t.Fatalf("non-SNAP history unexpected: code=%d body=%s", plainResp.StatusCode, rawPlainHist)
	}

	// 3. Signing error stores NULL signature and omits sentHeaders; transport failure after signing preserves trace and returns sentHeaders without persisting them.
	rawSignErrExec, signErrOut := postExec(map[string]any{
		"method": "POST",
		"url":    target.URL + "/bad-json",
		"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "{{clientSecret}}", "accessToken": "{{accessToken}}"},
		"body":   map[string]any{"mode": "json", "raw": "{bad"},
	})
	if signErrOut.Error == "" || signErrOut.Signature != nil || signErrOut.HistoryID == 0 {
		t.Fatalf("signing error out = %+v", signErrOut)
	}
	if strings.Contains(rawSignErrExec, `"sentHeaders"`) || strings.Contains(rawSignErrExec, `"sentBody"`) {
		t.Fatalf("signing error execute unexpectedly included sentHeaders/sentBody: %s", rawSignErrExec)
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
	if len(netErrOut.SentHeaders) == 0 {
		t.Fatalf("transport error after signing expected non-empty sentHeaders")
	}
	netErrHistResp, err := c.Get(ts.URL + "/api/history/" + itoa(netErrOut.HistoryID))
	if err != nil {
		t.Fatal(err)
	}
	rawNetErrHist, _ := io.ReadAll(netErrHistResp.Body)
	netErrHistResp.Body.Close()
	if netErrHistResp.StatusCode != 200 || strings.Contains(string(rawNetErrHist), `"sentHeaders"`) || strings.Contains(string(rawNetErrHist), `"sentBody"`) {
		t.Fatalf("transport error history unexpected sentHeaders/sentBody: code=%d body=%s", netErrHistResp.StatusCode, rawNetErrHist)
	}
	var netErrEntry store.HistoryEntry
	if err := json.Unmarshal(rawNetErrHist, &netErrEntry); err != nil {
		t.Fatalf("decode transport error history: %v", err)
	}
	if netErrEntry.Signature == nil || !reflect.DeepEqual(netErrEntry.Signature, netErrOut.Signature) {
		t.Fatalf("transport error history trace mismatch: %+v vs %+v", netErrEntry.Signature, netErrOut.Signature)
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

func TestExecuteSNAPHistoryExcludesManualHeaderSecrets(t *testing.T) {
	const (
		manualSecret  = "top-secret-header-val-999"
		clientSecret  = "trace-client-secret-999"
		privateKey    = "-----BEGIN PRIVATE KEY-----\ntrace-private-key-999\n-----END PRIVATE KEY-----"
		accessToken   = "trace-access-token-999"
	)

	var gotManualHeaders []string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotManualHeaders = append(gotManualHeaders, r.Header.Get("X-Manual-Secret"))
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 9, 10, 4, 5, 6, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-manual-secrets",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "manualSecret", "value": manualSecret, "secret": true},
			{"key": "clientSecret", "value": clientSecret, "secret": true},
			{"key": "privateKey", "value": privateKey, "secret": true},
			{"key": "accessToken", "value": accessToken, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	cases := []struct {
		name string
		req  map[string]any
	}{
		{
			name: "symmetric with secret manual header",
			req: map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/transfer",
				"headers": []map[string]any{
					{"key": "X-Manual-Secret", "value": "{{manualSecret}}", "enabled": true},
				},
				"auth": map[string]any{
					"type":         model.AuthSNAP,
					"mode":         model.SNAPModeSymmetric,
					"clientSecret": "{{clientSecret}}",
					"accessToken":  "{{accessToken}}",
				},
				"body": map[string]any{
					"mode": "json",
					"raw":  `{"amount": 100}`,
				},
			},
		},
		{
			name: "asymmetric failure/sign check with secret manual header",
			req: map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/token",
				"headers": []map[string]any{
					{"key": "X-Manual-Secret", "value": "{{manualSecret}}", "enabled": true},
				},
				"auth": map[string]any{
					"type":       model.AuthSNAP,
					"mode":       model.SNAPModeAsymmetric,
					"clientId":   "client-01",
					"privateKey": testRSAPKCS8PEM,
				},
				"body": map[string]any{
					"mode": "json",
					"raw":  `{"grantType": "client_credentials"}`,
				},
			},
		},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, _ := json.Marshal(map[string]any{"request": tc.req})
			httpReq, _ := http.NewRequest("POST", ts.URL+"/api/execute", bytes.NewReader(b))
			httpReq.Header.Set("Content-Type", "application/json")
			resp, err := c.Do(httpReq)
			if err != nil {
				t.Fatal(err)
			}
			rawExec, _ := io.ReadAll(resp.Body)
			resp.Body.Close()

			if strings.Contains(string(rawExec), `"signedCurl"`) {
				t.Fatalf("execute output unexpectedly included signedCurl: %s", rawExec)
			}
			var out executeOutput
			if err := json.Unmarshal(rawExec, &out); err != nil {
				t.Fatalf("decode execute: %v (%s)", err, rawExec)
			}
			if resp.StatusCode != 200 || out.Error != "" || out.Signature == nil || out.HistoryID == 0 {
				t.Fatalf("execute = %d %+v", resp.StatusCode, out)
			}
			if gotManualHeaders[i] != manualSecret {
				t.Fatalf("target got X-Manual-Secret = %q, want %q", gotManualHeaders[i], manualSecret)
			}
			var foundManual bool
			for _, h := range out.SentHeaders {
				if h == (executor.Header{Name: "X-Manual-Secret", Value: manualSecret}) {
					foundManual = true
				}
			}
			if !foundManual {
				t.Fatalf("execute sentHeaders missing resolved X-Manual-Secret: %+v", out.SentHeaders)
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
			rawHistStr := string(rawHist)
			for _, forbiddenKey := range []string{`"signedCurl"`, `"sentHeaders"`, `"sentBody"`} {
				if strings.Contains(rawHistStr, forbiddenKey) {
					t.Fatalf("history detail unexpectedly included %s: %s", forbiddenKey, rawHistStr)
				}
			}
			for _, secret := range []string{manualSecret, clientSecret, privateKey} {
				if strings.Contains(rawHistStr, secret) {
					t.Fatalf("history detail leaked secret %q: %s", secret, rawHistStr)
				}
			}
			var entry store.HistoryEntry
			if err := json.Unmarshal(rawHist, &entry); err != nil {
				t.Fatalf("decode history detail: %v", err)
			}
			if len(entry.Request.Headers) != 1 || entry.Request.Headers[0].Value != "{{manualSecret}}" {
				t.Fatalf("history headers = %+v, want unresolved {{manualSecret}}", entry.Request.Headers)
			}
		})
	}
}

func TestExecuteSNAPUnresolvedAuthWarnings(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 9, 10, 4, 5, 6, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var symOut executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    target.URL + "/v1/pay",
			"auth": map[string]any{
				"type":         model.AuthSNAP,
				"mode":         model.SNAPModeSymmetric,
				"accessToken":  "{{missingToken}}",
				"clientSecret": "{{missingSecret}}",
			},
			"body": map[string]any{"mode": "json", "raw": `{"ok":1}`},
		},
	}, &symOut); code != 200 || symOut.Error != "" || symOut.Signature == nil {
		t.Fatalf("sym execute = %d %+v", code, symOut)
	}
	wantSym := []model.SignatureWarning{
		{Path: "auth.accessToken", Message: "unresolved variable {{missingToken}} was signed literally"},
		{Path: "auth.clientSecret", Message: "unresolved variable {{missingSecret}} was signed literally"},
	}
	if !reflect.DeepEqual(symOut.Signature.Warnings, wantSym) {
		t.Fatalf("sym warnings = %+v, want %+v", symOut.Signature.Warnings, wantSym)
	}
	var symHist store.HistoryEntry
	if code := call(t, c, "GET", ts.URL+"/api/history/"+itoa(symOut.HistoryID), nil, &symHist); code != 200 ||
		symHist.Signature == nil || !reflect.DeepEqual(symHist.Signature.Warnings, wantSym) {
		t.Fatalf("sym history warnings = %d %+v, want %+v", code, symHist.Signature, wantSym)
	}

	var asymOut executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    target.URL + "/v1/token",
			"auth": map[string]any{
				"type":       model.AuthSNAP,
				"mode":       model.SNAPModeAsymmetric,
				"clientId":   "{{missingClientId}}",
				"privateKey": testRSAPKCS8PEM,
			},
		},
	}, &asymOut); code != 200 || asymOut.Error != "" || asymOut.Signature == nil {
		t.Fatalf("asym execute = %d %+v", code, asymOut)
	}
	wantAsym := []model.SignatureWarning{
		{Path: "auth.clientId", Message: "unresolved variable {{missingClientId}} was signed literally"},
	}
	if !reflect.DeepEqual(asymOut.Signature.Warnings, wantAsym) {
		t.Fatalf("asym warnings = %+v, want %+v", asymOut.Signature.Warnings, wantAsym)
	}
}

func TestExecuteSNAPSentHeadersMatchTarget(t *testing.T) {
	const (
		clientID     = "client-live-01"
		partnerID    = "PARTNER-01"
		clientSecret = "sent-headers-secret-xyz"
		accessToken  = "sent-headers-token-xyz"
	)
	pubKey := parseTestRSAPublicKey(t)

	var (
		gotExternalID  string
		gotPartnerID   string
		gotContentType string
		gotDisabled    string
		gotTimestamp   string
		gotClientKey   string
		gotAuth        string
		gotSignature   string
		gotBody        string
		verifiedSig    bool
	)
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		gotExternalID = r.Header.Get("X-EXTERNAL-ID")
		gotPartnerID = r.Header.Get("X-PARTNER-ID")
		gotContentType = r.Header.Get("Content-Type")
		gotDisabled = r.Header.Get("X-Disabled")
		gotTimestamp = r.Header.Get("X-TIMESTAMP")
		gotClientKey = r.Header.Get("X-CLIENT-KEY")
		gotAuth = r.Header.Get("Authorization")
		gotSignature = r.Header.Get("X-SIGNATURE")

		if r.URL.EscapedPath() == "/v1.0/transfer" {
			bh := sha256.Sum256(raw)
			sts := r.Method + ":" + r.URL.EscapedPath() + ":" + accessToken + ":" + hex.EncodeToString(bh[:]) + ":" + gotTimestamp
			mac := hmac.New(sha512.New, []byte(clientSecret))
			mac.Write([]byte(sts))
			verifiedSig = gotSignature == hex.EncodeToString(mac.Sum(nil))
		} else {
			sts := clientID + "|" + gotTimestamp
			h := sha256.Sum256([]byte(sts))
			sigBytes, err := hex.DecodeString(gotSignature)
			verifiedSig = err == nil && rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, h[:], sigBytes) == nil
		}

		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"ok":true}`)
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 9, 10, 4, 5, 6, 0, time.UTC)
	const wantTS = "2026-09-10T11:05:06+07:00"
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-sent-headers",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "partnerId", "value": partnerID, "secret": false},
			{"key": "clientId", "value": clientID, "secret": false},
			{"key": "clientSecret", "value": clientSecret, "secret": true},
			{"key": "privateKey", "value": testRSAPKCS8PEM, "secret": true},
			{"key": "accessToken", "value": accessToken, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	assertAllDigits := func(t *testing.T, s string, wantLen int) {
		t.Helper()
		if len(s) != wantLen {
			t.Fatalf("got %q (len %d), want len %d", s, len(s), wantLen)
		}
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				t.Fatalf("got non-digit %q in %q", s[i], s)
			}
		}
	}

	t.Run("symmetric", func(t *testing.T) {
		b, _ := json.Marshal(map[string]any{
			"request": map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/transfer",
				"headers": []map[string]any{
					{"key": "Content-Type", "value": "application/json", "enabled": true},
					{"key": "X-PARTNER-ID", "value": "{{partnerId}}", "enabled": true},
					{"key": "X-EXTERNAL-ID", "value": "{{$randomDigits:20}}", "enabled": true},
					{"key": "X-Disabled", "value": "{{$randomDigits:20}}", "enabled": false},
					{"key": "X-TIMESTAMP", "value": "stale", "enabled": true},
				},
				"auth": map[string]any{
					"type":         model.AuthSNAP,
					"mode":         model.SNAPModeSymmetric,
					"clientSecret": "{{clientSecret}}",
					"accessToken":  "{{accessToken}}",
				},
				"body": map[string]any{
					"mode": "json",
					"raw":  "{\n  \"externalId\": \"{{$randomDigits:20}}\",\n  \"amount\": 100\n}",
				},
			},
		})
		httpReq, _ := http.NewRequest("POST", ts.URL+"/api/execute", bytes.NewReader(b))
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(httpReq)
		if err != nil {
			t.Fatal(err)
		}
		rawExec, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var out executeOutput
		if err := json.Unmarshal(rawExec, &out); err != nil {
			t.Fatalf("decode execute: %v (%s)", err, rawExec)
		}
		if resp.StatusCode != 200 || out.Error != "" || out.Signature == nil || out.HistoryID == 0 {
			t.Fatalf("execute = %d %+v", resp.StatusCode, out)
		}
		if !verifiedSig {
			t.Fatalf("target HMAC verification failed")
		}
		assertAllDigits(t, gotExternalID, 20)
		if gotPartnerID != partnerID || gotContentType != "application/json" || gotDisabled != "" || gotTimestamp != wantTS || gotAuth != "Bearer "+accessToken {
			t.Fatalf("target headers mismatch: partner=%q ct=%q disabled=%q ts=%q auth=%q", gotPartnerID, gotContentType, gotDisabled, gotTimestamp, gotAuth)
		}
		wantBody := `{"externalId":"` + gotExternalID + `","amount":100}`
		if gotBody != wantBody {
			t.Fatalf("target body = %q, want %q", gotBody, wantBody)
		}
		if out.Signature.MinifiedBody == nil || *out.Signature.MinifiedBody != gotBody {
			t.Fatalf("trace.MinifiedBody = %v, want %q", out.Signature.MinifiedBody, gotBody)
		}
		if out.SentBody != nil || strings.Contains(string(rawExec), `"sentBody"`) {
			t.Fatalf("symmetric execute unexpectedly included sentBody: %s", rawExec)
		}

		wantSentHeaders := []executor.Header{
			{Name: "Content-Type", Value: "application/json"},
			{Name: "X-PARTNER-ID", Value: partnerID},
			{Name: "X-EXTERNAL-ID", Value: gotExternalID},
			{Name: "X-TIMESTAMP", Value: wantTS},
			{Name: "Authorization", Value: "Bearer " + accessToken},
			{Name: "X-SIGNATURE", Value: gotSignature},
		}
		if !reflect.DeepEqual(out.SentHeaders, wantSentHeaders) {
			t.Fatalf("out.SentHeaders =\n got: %+v\nwant: %+v", out.SentHeaders, wantSentHeaders)
		}

		histResp, err := c.Get(ts.URL + "/api/history/" + itoa(out.HistoryID))
		if err != nil {
			t.Fatal(err)
		}
		rawHist, _ := io.ReadAll(histResp.Body)
		histResp.Body.Close()
		rawHistStr := string(rawHist)
		if histResp.StatusCode != 200 || strings.Contains(rawHistStr, `"sentHeaders"`) || strings.Contains(rawHistStr, `"sentBody"`) {
			t.Fatalf("history detail unexpected: %d %s", histResp.StatusCode, rawHistStr)
		}
		if strings.Contains(rawHistStr, clientSecret) {
			t.Fatalf("history detail leaked secret: %s", rawHistStr)
		}
		var entry store.HistoryEntry
		if err := json.Unmarshal(rawHist, &entry); err != nil {
			t.Fatalf("decode history: %v", err)
		}
		if len(entry.Request.Headers) < 3 ||
			entry.Request.Headers[1].Value != "{{partnerId}}" ||
			entry.Request.Headers[2].Value != "{{$randomDigits:20}}" {
			t.Fatalf("history request headers were not preserved unresolved: %+v", entry.Request.Headers)
		}
	})

	t.Run("asymmetric", func(t *testing.T) {
		b, _ := json.Marshal(map[string]any{
			"request": map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/access-token/b2b",
				"headers": []map[string]any{
					{"key": "Content-Type", "value": "application/json", "enabled": true},
					{"key": "X-PARTNER-ID", "value": "{{partnerId}}", "enabled": true},
					{"key": "X-EXTERNAL-ID", "value": "{{$randomDigits:20}}", "enabled": true},
					{"key": "X-CLIENT-KEY", "value": "stale", "enabled": true},
					{"key": "X-Disabled", "value": "nope", "enabled": false},
				},
				"auth": map[string]any{
					"type":       model.AuthSNAP,
					"mode":       model.SNAPModeAsymmetric,
					"clientId":   "{{clientId}}",
					"privateKey": "{{privateKey}}",
				},
				"body": map[string]any{
					"mode": "json",
					"raw":  "{\n  \"grantType\": \"client_credentials\",\n  \"ref\": \"{{$randomDigits:20}}\"\n}",
				},
			},
		})
		httpReq, _ := http.NewRequest("POST", ts.URL+"/api/execute", bytes.NewReader(b))
		httpReq.Header.Set("Content-Type", "application/json")
		resp, err := c.Do(httpReq)
		if err != nil {
			t.Fatal(err)
		}
		rawExec, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		var out executeOutput
		if err := json.Unmarshal(rawExec, &out); err != nil {
			t.Fatalf("decode execute: %v (%s)", err, rawExec)
		}
		if resp.StatusCode != 200 || out.Error != "" || out.Signature == nil || out.HistoryID == 0 {
			t.Fatalf("execute = %d %+v", resp.StatusCode, out)
		}
		if !verifiedSig {
			t.Fatalf("target RSA verification failed")
		}
		assertAllDigits(t, gotExternalID, 20)
		if gotPartnerID != partnerID || gotClientKey != clientID || gotDisabled != "" || gotTimestamp != wantTS {
			t.Fatalf("target headers mismatch: partner=%q clientKey=%q disabled=%q ts=%q", gotPartnerID, gotClientKey, gotDisabled, gotTimestamp)
		}
		wantBody := "{\n  \"grantType\": \"client_credentials\",\n  \"ref\": \"" + gotExternalID + "\"\n}"
		if gotBody != wantBody {
			t.Fatalf("target body = %q, want %q", gotBody, wantBody)
		}
		if out.SentBody == nil || out.SentBody.Mode != model.BodyJSON || out.SentBody.Raw != gotBody {
			t.Fatalf("out.SentBody = %+v, want Raw=%q", out.SentBody, gotBody)
		}

		wantSentHeaders := []executor.Header{
			{Name: "Content-Type", Value: "application/json"},
			{Name: "X-PARTNER-ID", Value: partnerID},
			{Name: "X-EXTERNAL-ID", Value: gotExternalID},
			{Name: "X-TIMESTAMP", Value: wantTS},
			{Name: "X-CLIENT-KEY", Value: clientID},
			{Name: "X-SIGNATURE", Value: gotSignature},
		}
		if !reflect.DeepEqual(out.SentHeaders, wantSentHeaders) {
			t.Fatalf("out.SentHeaders =\n got: %+v\nwant: %+v", out.SentHeaders, wantSentHeaders)
		}

		histResp, err := c.Get(ts.URL + "/api/history/" + itoa(out.HistoryID))
		if err != nil {
			t.Fatal(err)
		}
		rawHist, _ := io.ReadAll(histResp.Body)
		histResp.Body.Close()
		rawHistStr := string(rawHist)
		if histResp.StatusCode != 200 || strings.Contains(rawHistStr, `"sentHeaders"`) || strings.Contains(rawHistStr, `"sentBody"`) {
			t.Fatalf("history detail unexpected: %d %s", histResp.StatusCode, rawHistStr)
		}
		const keySnippet = "MIIEvAIBADANBgkqhkiG9w0BAQEFAASCBKYwggSi"
		if strings.Contains(rawHistStr, keySnippet) {
			t.Fatalf("history detail leaked privateKey: %s", rawHistStr)
		}
		var entry store.HistoryEntry
		if err := json.Unmarshal(rawHist, &entry); err != nil {
			t.Fatalf("decode history: %v", err)
		}
		if len(entry.Request.Headers) < 3 ||
			entry.Request.Headers[1].Value != "{{partnerId}}" ||
			entry.Request.Headers[2].Value != "{{$randomDigits:20}}" {
			t.Fatalf("history request headers were not preserved unresolved: %+v", entry.Request.Headers)
		}
		if !strings.Contains(entry.Request.Body.Raw, "{{$randomDigits:20}}") {
			t.Fatalf("history request body was not preserved unresolved: %q", entry.Request.Body.Raw)
		}
	})
}
