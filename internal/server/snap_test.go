package server

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

func TestExecuteSNAPSymmetric(t *testing.T) {
	const (
		clientSecret = "my-super-secret-client-key"
		accessToken  = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.tok"
		wantTS       = "2026-05-01T12:30:45+07:00"
		prettyBody   = "{\n  \"b\": 1,\n  \"a\": \"hello  world\"\n}"
		wantMinified = `{"b":1,"a":"hello  world"}`
	)

	var (
		gotMethod      string
		gotPath        string
		gotRawQuery    string
		gotBody        string
		gotAuths       []string
		gotTimestamps  []string
		gotSignatures  []string
		gotContentType string
		verifiedHMAC   bool
	)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotMethod = r.Method
		gotPath = r.URL.EscapedPath()
		gotRawQuery = r.URL.RawQuery
		gotBody = string(raw)
		gotAuths = append([]string(nil), r.Header.Values("Authorization")...)
		gotTimestamps = append([]string(nil), r.Header.Values("X-TIMESTAMP")...)
		gotSignatures = append([]string(nil), r.Header.Values("X-SIGNATURE")...)
		gotContentType = r.Header.Get("Content-Type")

		// Independently recompute SHA-256 body hash and HMAC-SHA512 signature.
		bh := sha256.Sum256(raw)
		sts := r.Method + ":" + r.URL.EscapedPath() + ":" + accessToken + ":" + hex.EncodeToString(bh[:]) + ":" + r.Header.Get("X-TIMESTAMP")
		mac := hmac.New(sha512.New, []byte(clientSecret))
		mac.Write([]byte(sts))
		expectedSig := hex.EncodeToString(mac.Sum(nil))
		verifiedHMAC = r.Header.Get("X-SIGNATURE") == expectedSig

		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"responseCode":"2000000"}`)
	}))
	defer target.Close()

	// 2026-05-01T05:30:45Z == 2026-05-01T12:30:45+07:00
	fixedNow := time.Date(2026, 5, 1, 5, 30, 45, 123456789, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-dev",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "clientSecret", "value": clientSecret, "secret": true},
			{"key": "accessToken", "value": accessToken, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	var out executeOutput
	code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    "{{base}}/v1.0/debit/payment%20test?foo=bar",
			"headers": []map[string]any{
				{"key": "Content-Type", "value": "application/json", "enabled": true},
				{"key": "x-timestamp", "value": "stale-manual-ts", "enabled": true},
				{"key": "Authorization", "value": "Bearer stale-manual-token", "enabled": true},
				{"key": "X-Signature", "value": "stale-manual-sig", "enabled": true},
			},
			"auth": map[string]any{
				"type":         model.AuthSNAP,
				"clientSecret": "{{clientSecret}}",
				"accessToken":  "{{accessToken}}",
			},
			"body": map[string]any{
				"mode": "json",
				"raw":  prettyBody,
			},
		},
	}, &out)
	if code != 200 || out.Error != "" || out.Response == nil || out.Response.Status != 200 {
		t.Fatalf("execute = %d %+v", code, out)
	}

	if gotMethod != "POST" || gotPath != "/v1.0/debit/payment%20test" || gotRawQuery != "foo=bar" {
		t.Fatalf("target got %s %s?%s", gotMethod, gotPath, gotRawQuery)
	}
	if gotBody != wantMinified {
		t.Fatalf("target body = %q, want minified %q", gotBody, wantMinified)
	}
	if gotContentType != "application/json" {
		t.Fatalf("target Content-Type = %q", gotContentType)
	}
	if len(gotTimestamps) != 1 || gotTimestamps[0] != wantTS {
		t.Fatalf("target X-TIMESTAMP = %v, want [%q]", gotTimestamps, wantTS)
	}
	if len(gotAuths) != 1 || gotAuths[0] != "Bearer "+accessToken {
		t.Fatalf("target Authorization = %v, want [Bearer %s]", gotAuths, accessToken)
	}
	if len(gotSignatures) != 1 || !verifiedHMAC {
		t.Fatalf("target X-SIGNATURE = %v, verifiedHMAC = %v", gotSignatures, verifiedHMAC)
	}

	if out.Signature == nil {
		t.Fatalf("expected out.Signature, got nil")
	}
	if out.Signature.Mode != model.SNAPModeSymmetric {
		t.Errorf("trace.Mode = %q, want %q", out.Signature.Mode, model.SNAPModeSymmetric)
	}
	if out.Signature.Timestamp != wantTS {
		t.Errorf("trace.Timestamp = %q, want %q", out.Signature.Timestamp, wantTS)
	}
	if out.Signature.MinifiedBody == nil || *out.Signature.MinifiedBody != wantMinified {
		t.Errorf("trace.MinifiedBody = %v, want %q", out.Signature.MinifiedBody, wantMinified)
	}
	wantBodyHashBytes := sha256.Sum256([]byte(wantMinified))
	wantBodyHash := hex.EncodeToString(wantBodyHashBytes[:])
	if out.Signature.BodyHash != wantBodyHash {
		t.Errorf("trace.BodyHash = %q, want %q", out.Signature.BodyHash, wantBodyHash)
	}
	wantSTS := "POST:/v1.0/debit/payment%20test:" + accessToken + ":" + wantBodyHash + ":" + wantTS
	if out.Signature.StringToSign != wantSTS {
		t.Errorf("trace.StringToSign = %q, want %q", out.Signature.StringToSign, wantSTS)
	}
	if len(out.Signature.GeneratedHeaders) != 3 {
		t.Fatalf("trace.GeneratedHeaders = %+v, want 3 headers", out.Signature.GeneratedHeaders)
	}
	if out.Signature.GeneratedHeaders[0] != (model.SignatureHeader{Name: "X-TIMESTAMP", Value: wantTS}) ||
		out.Signature.GeneratedHeaders[1] != (model.SignatureHeader{Name: "Authorization", Value: "Bearer " + accessToken}) ||
		out.Signature.GeneratedHeaders[2] != (model.SignatureHeader{Name: "X-SIGNATURE", Value: gotSignatures[0]}) {
		t.Errorf("trace.GeneratedHeaders = %+v", out.Signature.GeneratedHeaders)
	}
}

func TestExecuteSNAPSymmetricKnownVector(t *testing.T) {
	// Expected hashes computed independently with:
	//   BODY='{"partnerServiceId":"0888","amount":{"value":"10000.00","currency":"IDR"}}'
	//   BODY_HASH=$(printf '%s' "$BODY" | openssl dgst -sha256 -hex | awk '{print $NF}')
	//   STS="POST:/api/v1.0/transfer-va/payment:snap-known-access-token-001:${BODY_HASH}:2026-06-15T15:09:10+07:00"
	//   printf '%s' "$STS" | openssl dgst -sha512 -hmac 'snap-known-client-secret-xyz' -hex | awk '{print $NF}'
	// and for the empty-body -05:00 case:
	//   EMPTY_HASH=$(printf '%s' '' | openssl dgst -sha256 -hex | awk '{print $NF}')
	//   STS_EMPTY="GET:/v1/status:snap-known-access-token-001:${EMPTY_HASH}:2026-06-15T03:09:10-05:00"
	//   printf '%s' "$STS_EMPTY" | openssl dgst -sha512 -hmac 'snap-known-client-secret-xyz' -hex | awk '{print $NF}'
	const (
		wantBodyHash = "9bac2b1243dd9d1bc408a09f208b45c50707286737e234b0fced6b72a1db5682"
		wantSig      = "308cb28fe76c055be0df9a3cae3e14fb0dc412d5aab4ef05f7128af6117a5b789dab1e7836abe3b48024f3179c9541723dfcc8e388a4d940f377d9941da37b2d"

		wantEmptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
		wantEmptySig  = "f3196570b83fa3f37e339346ea1a3e64a55cd9d0c626d5ee0443a6df81bbd193aab74f5b911d7f59e306678ff01593f1845186d0efbe2375b255e23f04b16e08"
	)

	var seenSig string
	var seenTS string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenSig = r.Header.Get("X-SIGNATURE")
		seenTS = r.Header.Get("X-TIMESTAMP")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 6, 15, 8, 9, 10, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var out executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    target.URL + "/api/v1.0/transfer-va/payment?ref=99",
			"auth": map[string]any{
				"type":         model.AuthSNAP,
				"mode":         model.SNAPModeSymmetric,
				"clientSecret": "snap-known-client-secret-xyz",
				"accessToken":  "snap-known-access-token-001",
			},
			"body": map[string]any{
				"mode": "json",
				"raw": "{\n  \"partnerServiceId\": \"0888\",\n  \"amount\": {\n    \"value\": \"10000.00\",\n    \"currency\": \"IDR\"\n  }\n}",
			},
		},
	}, &out); code != 200 || out.Error != "" {
		t.Fatalf("known vector 1 execute = %d %+v", code, out)
	}
	if seenTS != "2026-06-15T15:09:10+07:00" {
		t.Fatalf("X-TIMESTAMP = %q, want 2026-06-15T15:09:10+07:00", seenTS)
	}
	if seenSig != wantSig {
		t.Fatalf("X-SIGNATURE = %q, want %q", seenSig, wantSig)
	}
	if out.Signature == nil || out.Signature.BodyHash != wantBodyHash {
		t.Fatalf("BodyHash = %v, want %q", out.Signature, wantBodyHash)
	}

	// Empty body + custom -05:00 offset known vector.
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "GET",
			"url":    target.URL + "/v1/status",
			"auth": map[string]any{
				"type":            model.AuthSNAP,
				"mode":            model.SNAPModeSymmetric,
				"clientSecret":    "snap-known-client-secret-xyz",
				"accessToken":     "snap-known-access-token-001",
				"timestampOffset": "-05:00",
			},
			"body": map[string]any{"mode": "none"},
		},
	}, &out); code != 200 || out.Error != "" {
		t.Fatalf("known vector 2 execute = %d %+v", code, out)
	}
	if seenTS != "2026-06-15T03:09:10-05:00" {
		t.Fatalf("empty vector X-TIMESTAMP = %q, want 2026-06-15T03:09:10-05:00", seenTS)
	}
	if seenSig != wantEmptySig {
		t.Fatalf("empty vector X-SIGNATURE = %q, want %q", seenSig, wantEmptySig)
	}
	if out.Signature == nil || out.Signature.BodyHash != wantEmptyHash {
		t.Fatalf("empty vector BodyHash = %v, want %q", out.Signature, wantEmptyHash)
	}
}

func TestExecuteSNAPSymmetricEmptyBodyAndErrors(t *testing.T) {
	const emptyHash = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

	var hits int
	var lastBody string
	var lastCT string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		b, _ := io.ReadAll(r.Body)
		lastBody = string(b)
		lastCT = r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 6, 15, 8, 9, 10, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	postRaw := func(req map[string]any) (int, string, executeOutput) {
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
		var out executeOutput
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %q: %v", raw, err)
		}
		return resp.StatusCode, string(raw), out
	}

	// 1. Non-SNAP request omits "signature" from JSON response.
	code, rawResp, out := postRaw(map[string]any{"method": "GET", "url": target.URL + "/plain"})
	if code != 200 || out.Error != "" || out.Signature != nil || strings.Contains(rawResp, `"signature"`) {
		t.Fatalf("non-SNAP leaked signature: code=%d raw=%s", code, rawResp)
	}

	// 2. Empty BodyNone with root URL (no trailing slash -> "/") + "+00:00" never formats as Z.
	code, rawResp, out = postRaw(map[string]any{
		"method": "POST",
		"url":    target.URL,
		"auth": map[string]any{
			"type":            model.AuthSNAP,
			"clientSecret":    "sec",
			"accessToken":     "tok",
			"timestampOffset": "+00:00",
		},
		"body": map[string]any{"mode": "none"},
	})
	if code != 200 || out.Error != "" || out.Signature == nil {
		t.Fatalf("root empty body = %d %+v", code, out)
	}
	if out.Signature.Timestamp != "2026-06-15T08:09:10+00:00" {
		t.Fatalf("+00:00 timestamp = %q", out.Signature.Timestamp)
	}
	if !strings.HasPrefix(out.Signature.StringToSign, "POST:/:tok:"+emptyHash+":2026-06-15T08:09:10+00:00") {
		t.Fatalf("root stringToSign = %q", out.Signature.StringToSign)
	}
	if out.Signature.MinifiedBody == nil || *out.Signature.MinifiedBody != "" {
		t.Fatalf("MinifiedBody = %v, want empty string pointer", out.Signature.MinifiedBody)
	}
	if !strings.Contains(rawResp, `"minifiedBody":""`) {
		t.Fatalf("expected explicit \"minifiedBody\":\"\" in JSON: %s", rawResp)
	}

	// 3. Whitespace-only BodyJSON sends 0 bytes and hashes empty string.
	code, _, out = postRaw(map[string]any{
		"method": "POST",
		"url":    target.URL + "/ws",
		"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
		"body":   map[string]any{"mode": "json", "raw": " \n\t  "},
	})
	if code != 200 || out.Error != "" || lastBody != "" || out.Signature.BodyHash != emptyHash {
		t.Fatalf("whitespace body: code=%d err=%q lastBody=%q sig=%+v", code, out.Error, lastBody, out.Signature)
	}

	// 4. BodyRaw valid JSON minifies cleanly.
	code, _, out = postRaw(map[string]any{
		"method": "POST",
		"url":    target.URL + "/raw-json",
		"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
		"body":   map[string]any{"mode": "raw", "contentType": "application/json", "raw": "{ \"x\" : 1 }"},
	})
	if code != 200 || out.Error != "" || lastBody != `{"x":1}` || out.Signature == nil || *out.Signature.MinifiedBody != `{"x":1}` {
		t.Fatalf("raw json body: code=%d err=%q lastBody=%q sig=%+v", code, out.Error, lastBody, out.Signature)
	}

	// 5. HEAD request ignores body and signs empty string.
	code, _, out = postRaw(map[string]any{
		"method": "HEAD",
		"url":    target.URL + "/head",
		"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
		"body":   map[string]any{"mode": "json", "raw": `{"ignored":true}`},
	})
	if code != 200 || out.Error != "" || lastBody != "" || out.Signature.BodyHash != emptyHash {
		t.Fatalf("HEAD body: code=%d err=%q lastBody=%q sig=%+v", code, out.Error, lastBody, out.Signature)
	}

	// 6. Disabled-only and empty-key enabled form & multipart bodies count as empty body.
	for _, tc := range []struct {
		name string
		mode string
		item map[string]any
	}{
		{name: "form disabled", mode: "form", item: map[string]any{"key": "a", "value": "1", "enabled": false}},
		{name: "multipart disabled", mode: "multipart", item: map[string]any{"key": "a", "value": "1", "type": "text", "enabled": false}},
		{name: "form empty key enabled", mode: "form", item: map[string]any{"key": "", "value": "1", "enabled": true}},
		{name: "multipart empty key enabled", mode: "multipart", item: map[string]any{"key": "", "value": "1", "type": "text", "enabled": true}},
	} {
		bodyDoc := map[string]any{"mode": tc.mode}
		if tc.mode == "form" {
			bodyDoc["form"] = []map[string]any{tc.item}
		} else {
			bodyDoc["multipart"] = []map[string]any{tc.item}
		}
		lastBody = "not-empty"
		lastCT = "not-checked"
		code, _, out = postRaw(map[string]any{
			"method": "POST",
			"url":    target.URL + "/" + strings.ReplaceAll(tc.name, " ", "-"),
			"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
			"body":   bodyDoc,
		})
		if code != 200 || out.Error != "" || lastBody != "" || strings.Contains(lastCT, "multipart") ||
			out.Signature == nil || out.Signature.BodyHash != emptyHash ||
			out.Signature.MinifiedBody == nil || *out.Signature.MinifiedBody != "" {
			t.Fatalf("%s: code=%d err=%q body=%q ct=%q sig=%+v", tc.name, code, out.Error, lastBody, lastCT, out.Signature)
		}
	}

	// 7. Signing errors fail in-band (HTTP 200 + error), never hit target, omit signature, and log history.
	errCases := []struct {
		name string
		req  map[string]any
	}{
		{
			name: "invalid JSON body",
			req: map[string]any{
				"method": "POST",
				"url":    target.URL + "/bad-json",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
				"body":   map[string]any{"mode": "json", "raw": `{"bad":`},
			},
		},
		{
			name: "non-JSON raw body",
			req: map[string]any{
				"method": "POST",
				"url":    target.URL + "/bad-raw",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
				"body":   map[string]any{"mode": "raw", "raw": "hello world"},
			},
		},
		{
			name: "enabled form body",
			req: map[string]any{
				"method": "POST",
				"url":    target.URL + "/bad-form",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
				"body":   map[string]any{"mode": "form", "form": []map[string]any{{"key": "a", "value": "1", "enabled": true}}},
			},
		},
		{
			name: "enabled multipart body",
			req: map[string]any{
				"method": "POST",
				"url":    target.URL + "/bad-mp",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
				"body":   map[string]any{"mode": "multipart", "multipart": []map[string]any{{"key": "a", "value": "1", "type": "text", "enabled": true}}},
			},
		},
		{
			name: "invalid timestamp offset Z",
			req: map[string]any{
				"method": "GET",
				"url":    target.URL + "/bad-tz-z",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok", "timestampOffset": "Z"},
			},
		},
		{
			name: "invalid timestamp offset 24:00",
			req: map[string]any{
				"method": "GET",
				"url":    target.URL + "/bad-tz-24",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok", "timestampOffset": "+24:00"},
			},
		},
		{
			name: "asymmetric with invalid private key",
			req: map[string]any{
				"method": "POST",
				"url":    target.URL + "/asym",
				"auth":   map[string]any{"type": model.AuthSNAP, "mode": model.SNAPModeAsymmetric, "clientId": "cid", "privateKey": "pk"},
			},
		},
		{
			name: "missing URL host",
			req: map[string]any{
				"method": "GET",
				"url":    "",
				"auth":   map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
			},
		},
	}

	hitsBefore := hits
	for _, tc := range errCases {
		code, _, out := postRaw(tc.req)
		if code != 200 || out.Error == "" || out.Response != nil || out.Signature != nil || out.HistoryID == 0 {
			t.Fatalf("%s: expected HTTP 200 in-band error with history and nil signature, got code=%d out=%+v", tc.name, code, out)
		}
		var entry store.HistoryEntry
		if hCode := call(t, c, "GET", ts.URL+"/api/history/"+itoa(out.HistoryID), nil, &entry); hCode != 200 || entry.Error != out.Error {
			t.Fatalf("%s: history = %d %+v", tc.name, hCode, entry)
		}
	}
	if hits != hitsBefore {
		t.Fatalf("target server hit %d times during signing error cases", hits-hitsBefore)
	}

	// 8. When signing succeeds but transport fails, trace is still returned alongside in-band error.
	code, _, out = postRaw(map[string]any{
		"method":  "GET",
		"url":     "http://127.0.0.1:1/unreachable",
		"auth":    map[string]any{"type": model.AuthSNAP, "clientSecret": "sec", "accessToken": "tok"},
		"options": map[string]any{"timeoutMs": 1000},
	})
	if code != 200 || out.Error == "" || out.Response != nil || out.Signature == nil {
		t.Fatalf("transport fail after signing: code=%d out=%+v", code, out)
	}
}

func TestExecuteSNAPHistorySecretsAndBackupRestore(t *testing.T) {
	const (
		secretVal = "top-secret-hmac-key-never-leak"
		tokenVal  = "access-token-value-123"
	)

	var gotExtID string
	var gotSig string
	var gotTS string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotExtID = r.Header.Get("X-EXTERNAL-ID")
		gotSig = r.Header.Get("X-SIGNATURE")
		gotTS = r.Header.Get("X-TIMESTAMP")

		bh := sha256.Sum256(raw)
		sts := r.Method + ":" + r.URL.EscapedPath() + ":" + tokenVal + ":" + hex.EncodeToString(bh[:]) + ":" + gotTS
		mac := hmac.New(sha512.New, []byte(secretVal))
		mac.Write([]byte(sts))
		if gotSig != hex.EncodeToString(mac.Sum(nil)) {
			http.Error(w, "bad sig", http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "verified")
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 7, 1, 10, 0, 0, 0, time.UTC)
	ts1, c1 := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c1, "POST", ts1.URL+"/api/environments", map[string]any{
		"name": "prod",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "snapMode", "value": "symmetric", "secret": false},
			{"key": "clientSecret", "value": secretVal, "secret": true},
			{"key": "accessToken", "value": tokenVal, "secret": true},
			{"key": "snapOffset", "value": "+08:00", "secret": false},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c1, "PUT", ts1.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	// Execute with {{vars}} across SNAP fields + dynamic variable header.
	specPayload := map[string]any{
		"method": "POST",
		"url":    "{{base}}/v1/snap/pay",
		"headers": []map[string]any{
			{"key": "Content-Type", "value": "application/json", "enabled": true},
			{"key": "X-EXTERNAL-ID", "value": "{{$randomDigits:20}}", "enabled": true},
		},
		"auth": map[string]any{
			"type":            model.AuthSNAP,
			"mode":            "{{snapMode}}",
			"clientSecret":    "{{clientSecret}}",
			"accessToken":     "{{accessToken}}",
			"timestampOffset": "{{snapOffset}}",
		},
		"body": map[string]any{
			"mode": "json",
			"raw":  `{"ext":"{{$randomDigits:20}}"}`,
		},
	}

	reqBodyBytes, _ := json.Marshal(map[string]any{"request": specPayload})
	httpReq, _ := http.NewRequest("POST", ts1.URL+"/api/execute", bytes.NewReader(reqBodyBytes))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c1.Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	rawExecResp, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	var out executeOutput
	if err := json.Unmarshal(rawExecResp, &out); err != nil {
		t.Fatalf("decode execute response: %v (%s)", err, rawExecResp)
	}
	if resp.StatusCode != 200 || out.Error != "" || out.Response == nil || out.Response.Status != 200 || out.Response.Body != "verified" {
		t.Fatalf("execute = %d %+v", resp.StatusCode, out)
	}
	if gotTS != "2026-07-01T18:00:00+08:00" {
		t.Fatalf("interpolated offset timestamp = %q, want 2026-07-01T18:00:00+08:00", gotTS)
	}
	if len(gotExtID) != 20 || out.Signature == nil || out.Signature.MinifiedBody == nil || *out.Signature.MinifiedBody != `{"ext":"`+gotExtID+`"}` {
		t.Fatalf("dynamic var memoization with SNAP failed: ext=%q trace=%+v", gotExtID, out.Signature)
	}
	if strings.Contains(string(rawExecResp), secretVal) {
		t.Fatalf("execute response leaked clientSecret: %s", rawExecResp)
	}

	// History detail keeps unresolved {{placeholders}} and never leaks clientSecret.
	histResp, err := c1.Get(ts1.URL + "/api/history/" + itoa(out.HistoryID))
	if err != nil {
		t.Fatal(err)
	}
	rawHistResp, _ := io.ReadAll(histResp.Body)
	histResp.Body.Close()
	if strings.Contains(string(rawHistResp), secretVal) {
		t.Fatalf("history detail leaked clientSecret: %s", rawHistResp)
	}
	var entry store.HistoryEntry
	if err := json.Unmarshal(rawHistResp, &entry); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if entry.Request.Auth.Type != model.AuthSNAP ||
		entry.Request.Auth.Mode != "{{snapMode}}" ||
		entry.Request.Auth.ClientSecret != "{{clientSecret}}" ||
		entry.Request.Auth.AccessToken != "{{accessToken}}" ||
		entry.Request.Auth.TimestampOffset != "{{snapOffset}}" {
		t.Fatalf("history entry did not keep unresolved SNAP fields: %+v", entry.Request.Auth)
	}

	// Save & reload requests (SNAP with defaults + SNAP with all fields + legacy non-SNAP).
	var col store.Collection
	if code := call(t, c1, "POST", ts1.URL+"/api/collections", map[string]any{"name": "SNAP Col"}, &col); code != 201 {
		t.Fatalf("create collection = %d", code)
	}

	var savedDefault store.Request
	if code := call(t, c1, "POST", ts1.URL+"/api/requests", map[string]any{
		"collectionId": col.ID,
		"name":         "SNAP Defaults",
		"spec": map[string]any{
			"method": "POST",
			"url":    "{{base}}/v1/snap/default",
			"auth": map[string]any{
				"type":         model.AuthSNAP,
				"clientSecret": "{{clientSecret}}",
				"accessToken":  "{{accessToken}}",
			},
		},
	}, &savedDefault); code != 201 {
		t.Fatalf("create SNAP default request = %d", code)
	}
	if savedDefault.Spec.Auth.Mode != model.SNAPModeSymmetric || savedDefault.Spec.Auth.TimestampOffset != model.DefaultSNAPTimestampOffset {
		t.Fatalf("saved SNAP defaults = %+v", savedDefault.Spec.Auth)
	}

	var savedLegacy store.Request
	if code := call(t, c1, "POST", ts1.URL+"/api/requests", map[string]any{
		"collectionId": col.ID,
		"name":         "Legacy Bearer",
		"spec": map[string]any{
			"method": "GET",
			"url":    target.URL + "/legacy",
			"auth":   map[string]any{"type": model.AuthBearer, "token": "t"},
		},
	}, &savedLegacy); code != 201 {
		t.Fatalf("create legacy request = %d", code)
	}
	if savedLegacy.Spec.Auth.Mode != "" || savedLegacy.Spec.Auth.TimestampOffset != "" {
		t.Fatalf("non-SNAP auth polluted with SNAP defaults: %+v", savedLegacy.Spec.Auth)
	}

	var savedCustom store.Request
	if code := call(t, c1, "POST", ts1.URL+"/api/requests", map[string]any{
		"collectionId": col.ID,
		"name":         "SNAP Custom",
		"spec": map[string]any{
			"method": "POST",
			"url":    "{{base}}/v1/snap/pay",
			"auth": map[string]any{
				"type":            model.AuthSNAP,
				"mode":            model.SNAPModeSymmetric,
				"clientId":        "{{clientId}}",
				"privateKey":      "{{privateKey}}",
				"clientSecret":    "{{clientSecret}}",
				"accessToken":     "{{accessToken}}",
				"timestampOffset": "+08:00",
			},
			"body": map[string]any{"mode": "json", "raw": `{"ok": true}`},
		},
	}, &savedCustom); code != 201 {
		t.Fatalf("create SNAP custom request = %d", code)
	}

	var reloaded store.Request
	if code := call(t, c1, "GET", ts1.URL+"/api/requests/"+itoa(savedCustom.ID), nil, &reloaded); code != 200 {
		t.Fatalf("reload request = %d", code)
	}
	if reloaded.Spec.Auth != savedCustom.Spec.Auth {
		t.Fatalf("reloaded Auth = %+v, want %+v", reloaded.Spec.Auth, savedCustom.Spec.Auth)
	}

	// Backup export & restore onto a second server.
	bResp, err := c1.Get(ts1.URL + "/api/export/backup")
	if err != nil {
		t.Fatal(err)
	}
	backupBytes, _ := io.ReadAll(bResp.Body)
	bResp.Body.Close()
	if strings.Contains(string(backupBytes), secretVal) {
		t.Fatalf("default backup leaked secret env var value: %s", backupBytes)
	}

	ts2, c2 := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))
	var imp importOutput
	if code := call(t, c2, "POST", ts2.URL+"/api/import", map[string]any{"content": string(backupBytes)}, &imp); code != 200 || len(imp.Collections) != 1 || len(imp.Environments) != 1 {
		t.Fatalf("restore backup = %d %+v", code, imp)
	}

	var tree2 []store.CollectionNode
	call(t, c2, "GET", ts2.URL+"/api/collections", nil, &tree2)
	if len(tree2) != 1 || len(tree2[0].Requests) != 3 {
		t.Fatalf("restored tree = %+v", tree2)
	}
	var restoredCustom store.Request
	for _, rs := range tree2[0].Requests {
		if rs.Name == "SNAP Custom" {
			call(t, c2, "GET", ts2.URL+"/api/requests/"+itoa(rs.ID), nil, &restoredCustom)
		}
	}
	if restoredCustom.Spec.Auth != savedCustom.Spec.Auth {
		t.Fatalf("restored Auth = %+v, want %+v", restoredCustom.Spec.Auth, savedCustom.Spec.Auth)
	}

	// Re-populate secret variables on server 2 and execute the restored request end-to-end.
	if code := call(t, c2, "PUT", ts2.URL+"/api/environments/"+itoa(imp.Environments[0].ID), map[string]any{
		"name": "prod",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false, "enabled": true},
			{"key": "clientSecret", "value": secretVal, "secret": true, "enabled": true},
			{"key": "accessToken", "value": tokenVal, "secret": true, "enabled": true},
		},
	}, nil); code != 200 {
		t.Fatalf("update restored env = %d", code)
	}
	if code := call(t, c2, "PUT", ts2.URL+"/api/environments/active", map[string]any{"id": imp.Environments[0].ID}, nil); code != 200 {
		t.Fatalf("activate restored env = %d", code)
	}

	var out2 executeOutput
	if code := call(t, c2, "POST", ts2.URL+"/api/execute", map[string]any{"request": restoredCustom.Spec}, &out2); code != 200 || out2.Error != "" || out2.Response == nil || out2.Response.Body != "verified" {
		t.Fatalf("execute restored SNAP request = %d %+v", code, out2)
	}
}

func TestExportCodeSNAP(t *testing.T) {
	const (
		clientIDVal     = "secret-merchant-client-id"
		privateKeyVal   = "secret-pkcs8-private-key-material"
		clientSecretVal = "secret-hmac-client-secret"
		accessTokenVal  = "secret-bearer-access-token"
	)

	ts, c := newTestServer(t, "")

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-export",
		"variables": []map[string]any{
			{"key": "base", "value": "https://bank.example.com", "secret": false},
			{"key": "partnerId", "value": "partner-99", "secret": false},
			{"key": "snapOffset", "value": "-05:00", "secret": false},
			{"key": "clientId", "value": clientIDVal, "secret": true},
			{"key": "privateKey", "value": privateKeyVal, "secret": true},
			{"key": "clientSecret", "value": clientSecretVal, "secret": true},
			{"key": "accessToken", "value": accessTokenVal, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	cases := []struct {
		name         string
		request      map[string]any
		wantSubstrs  []string
		unwantedStrs []string
	}{
		{
			name: "asymmetric",
			request: map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/access-token/b2b",
				"headers": []map[string]any{
					{"key": "X-PARTNER-ID", "value": "{{partnerId}}", "enabled": true},
					{"key": "x-timestamp", "value": "stale-ts", "enabled": true},
					{"key": "X-Client-Key", "value": "stale-ck", "enabled": true},
					{"key": "X-Signature", "value": "stale-sig", "enabled": true},
				},
				"auth": map[string]any{
					"type":       model.AuthSNAP,
					"mode":       model.SNAPModeAsymmetric,
					"clientId":   "{{clientId}}",
					"privateKey": "{{privateKey}}",
				},
				"body": map[string]any{"mode": "json", "raw": `{"grantType":"client_credentials"}`},
			},
			wantSubstrs: []string{
				"https://bank.example.com/v1.0/access-token/b2b",
				"partner-99",
				"X-TIMESTAMP",
				"<YYYY-MM-DDTHH:mm:ss+07:00>",
				"X-CLIENT-KEY",
				"<client-id>",
				"X-SIGNATURE",
				"<snap-signature>",
			},
			unwantedStrs: []string{
				clientIDVal,
				privateKeyVal,
				clientSecretVal,
				accessTokenVal,
				"stale-ts",
				"stale-ck",
				"stale-sig",
				"Authorization",
			},
		},
		{
			name: "symmetric",
			request: map[string]any{
				"method": "POST",
				"url":    "{{base}}/v1.0/transfer-va/payment",
				"headers": []map[string]any{
					{"key": "X-PARTNER-ID", "value": "{{partnerId}}", "enabled": true},
					{"key": "X-Timestamp", "value": "stale-ts", "enabled": true},
					{"key": "Authorization", "value": "Bearer stale-token", "enabled": true},
					{"key": "X-Signature", "value": "stale-sig", "enabled": true},
				},
				"auth": map[string]any{
					"type":            model.AuthSNAP,
					"mode":            model.SNAPModeSymmetric,
					"clientSecret":    "{{clientSecret}}",
					"accessToken":     "{{accessToken}}",
					"timestampOffset": "{{snapOffset}}",
				},
				"body": map[string]any{"mode": "json", "raw": `{"amount":"10000.00"}`},
			},
			wantSubstrs: []string{
				"https://bank.example.com/v1.0/transfer-va/payment",
				"partner-99",
				"X-TIMESTAMP",
				"<YYYY-MM-DDTHH:mm:ss-05:00>",
				"Authorization",
				"Bearer <access-token>",
				"X-SIGNATURE",
				"<snap-signature>",
			},
			unwantedStrs: []string{
				clientIDVal,
				privateKeyVal,
				clientSecretVal,
				accessTokenVal,
				"stale-ts",
				"stale-token",
				"stale-sig",
				"X-CLIENT-KEY",
			},
		},
	}

	formats := []struct {
		id          string
		wantComment string
	}{
		{id: "curl", wantComment: "# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s."},
		{id: "http", wantComment: "# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s."},
		{id: "python", wantComment: "# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s."},
		{id: "fetch", wantComment: "// SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s."},
	}

	for _, tc := range cases {
		for _, f := range formats {
			t.Run(tc.name+"/"+f.id, func(t *testing.T) {
				var out map[string]string
				if code := call(t, c, "POST", ts.URL+"/api/export/code", map[string]any{
					"format":  f.id,
					"name":    "SNAP Export",
					"resolve": true,
					"request": tc.request,
				}, &out); code != 200 {
					t.Fatalf("POST /api/export/code = %d %+v", code, out)
				}
				if out["format"] != f.id {
					t.Errorf("format = %q, want %q", out["format"], f.id)
				}
				code := out["code"]
				if !strings.Contains(code, f.wantComment) {
					t.Errorf("missing SNAP expiry comment %q:\n%s", f.wantComment, code)
				}
				for _, want := range tc.wantSubstrs {
					if !strings.Contains(code, want) {
						t.Errorf("missing %q:\n%s", want, code)
					}
				}
				for _, unwanted := range tc.unwantedStrs {
					if strings.Contains(code, unwanted) {
						t.Errorf("leaked or retained unwanted %q:\n%s", unwanted, code)
					}
				}
			})
		}
	}
}
