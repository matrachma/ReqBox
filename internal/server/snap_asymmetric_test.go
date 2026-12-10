package server

import (
	"bytes"
	"crypto"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

// Test-only RSA-2048 private key (PKCS#8) and its matching public key.
const testRSAPKCS8PEM = `-----BEGIN PRIVATE KEY-----
MIIEvAIBADANBgkqhkiG9w0BAQEFAASCBKYwggSiAgEAAoIBAQCzagPr4sJANA9v
1FewgTJy4HjRUUoji2OZLs5j7auDkeJj4vhv1UqsncQ48yn0cVqE7zJgDCbJV0j2
oInUBp328BGxVbU5HaKfcRDQ8n3iarRCgw+7d7vMYkOzPa1HmRR+SSfwtYP5mUlG
BcPy1Q5nYUMmIMpdmBJG0GikhuR7M3RCu39sd6jtdrLOginvXnrF0wnJIQxwP9s/
MfdOMzY8AmEYYJA02W1dIbABneCUq5oDyTtXjEVCRWqMIbWT0koTDHsAgoPttWF2
G6yicZHRCkzxpwV7NmXK/iW77SVAKU8yeYCmF/Te8wSC0dmgNNGz3WQGFp3AiJFy
/bn0zNdtAgMBAAECggEAC7Z7nA45PUTIzzWvJdxBZWOHL68dZnWmomz+V2LARD4l
Z/z82Bw2HE/ObCNf1VADJ1OQV9njPFjA8Czp4pgt/t2MYiXkx15KbBtPDD0Qf9QU
gZUZ1VTLQ1wU7GI16ksxnc771wianZRmxrYApV1Ia/JbFmWkoHiZlNrtQfR2fR5x
/U8nBRL8tDPVa/N8iJZsY28V8V93bIgVCfXXjQ0wNX3PYBXqHA/LvK5MCHu+HDv2
hCKenJG3DJFohUr5Nrofg3l/jTGECClv+Ohz02pjdhQV3m/afywZ6XaPgCJMBt8E
8d0RdWBUre5UbcFHF/5woHjwdlg15ysKB+DEuKXZtwKBgQD7WjOVFUN6Bu0VFVoq
zc1yG3O/SN+KaXTME4jfciDaDrolFogN+2018ktXqQxZ42hAODQaATLnSMXPnkxc
TVJaeXaYnkaWINb/zbmbJ8ps/THBJGvtc2qmP5sgQiGtE5Bl4Ny9Ky8g2g5YoFdH
scwo72ksS6eFbzJvZDD3wtvmgwKBgQC2u0myvcJNZ5FEdrdM0jqqMjJz6Jylt7jd
kMmFx/uq2RCJcE/drp0F75tlUCzZiLicS3/nfxOX79Z6m0rsGJ3l/aCX0avGcuFO
KT1+5MF6bA+YuXjoCsB25u8+orQYOGHBYvalHh6V9J4qVsEA94+5QcW+2LMcixRs
YGztq2ZnTwKBgDiX4q1akErVbGQm3ppspClhDPqwycQ8YlPgwhytccAnOLpJDHE5
fyl6WIRwR5ulnD95aCHCy1dQB1nr5n2R200LtCxA1tvOoRoPlA7fMrC/gYhfTv2z
0vuDrsXgnfx+PzDxJEJjisT20+wYjg5Sdglxfli+4AUnOE/kWzIt6Z1JAoGAB86Y
p3pUAtqZ6kLoMfAJcZwTa8BUcQAYdd7pvT1+Ex6TBkw2HVKIguhpyzpRsDmXKZZQ
MKPNQoCMuVBJMy0aEel0IwhiPmhKF/zLE9DSM1jKkcvazo8nCe1z60koSKCgDJMd
1pAi3mVFHKn4NQJesZuNx0ma3W1Twg2cmcro5SECgYAui5O1GFLoTQvSEWi5NI4b
CBTXNkxd0Ujg4dVSkDXWIlP/St3Xj1dfwpsBJRvxfs8At55sPjo9i6j/98Uv1c3e
SHAS6qr655r8bE/tDXasdjwYNdNOq8sF/htqyexDrv4uOCja6PxT5rfnca6DqwCg
AEWCbfqgUfAG9uAW/Xp5fQ==
-----END PRIVATE KEY-----`

const testRSAPubPEM = `-----BEGIN PUBLIC KEY-----
MIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEAs2oD6+LCQDQPb9RXsIEy
cuB40VFKI4tjmS7OY+2rg5HiY+L4b9VKrJ3EOPMp9HFahO8yYAwmyVdI9qCJ1Aad
9vARsVW1OR2in3EQ0PJ94mq0QoMPu3e7zGJDsz2tR5kUfkkn8LWD+ZlJRgXD8tUO
Z2FDJiDKXZgSRtBopIbkezN0Qrt/bHeo7XayzoIp7156xdMJySEMcD/bPzH3TjM2
PAJhGGCQNNltXSGwAZ3glKuaA8k7V4xFQkVqjCG1k9JKEwx7AIKD7bVhdhusonGR
0QpM8acFezZlyv4lu+0lQClPMnmAphf03vMEgtHZoDTRs91kBhadwIiRcv259MzX
bQIDAQAB
-----END PUBLIC KEY-----`

func parseTestRSAPublicKey(t *testing.T) *rsa.PublicKey {
	t.Helper()
	block, _ := pem.Decode([]byte(testRSAPubPEM))
	if block == nil {
		t.Fatal("failed to decode testRSAPubPEM")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		t.Fatalf("ParsePKIXPublicKey: %v", err)
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		t.Fatalf("expected *rsa.PublicKey, got %T", pub)
	}
	return rsaPub
}

func TestExecuteSNAPAsymmetric(t *testing.T) {
	const (
		clientID   = "merchant-client-id-001"
		wantTS     = "2026-05-01T12:30:45+07:00"
		prettyBody = "{\n  \"grantType\": \"client_credentials\",\n  \"additionalInfo\": {}\n}"
	)
	pubKey := parseTestRSAPublicKey(t)

	var (
		gotMethod      string
		gotPath        string
		gotBody        string
		gotContentType string
		gotExternalID  string
		gotTimestamps  []string
		gotClientKeys  []string
		gotSignatures  []string
		verifiedRSA    bool
	)

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		gotMethod = r.Method
		gotPath = r.URL.EscapedPath()
		gotBody = string(raw)
		gotContentType = r.Header.Get("Content-Type")
		gotExternalID = r.Header.Get("X-EXTERNAL-ID")
		gotTimestamps = append([]string(nil), r.Header.Values("X-TIMESTAMP")...)
		gotClientKeys = append([]string(nil), r.Header.Values("X-CLIENT-KEY")...)
		gotSignatures = append([]string(nil), r.Header.Values("X-SIGNATURE")...)

		sigHex := r.Header.Get("X-SIGNATURE")
		sigBytes, err := hex.DecodeString(sigHex)
		if err == nil && sigHex == strings.ToLower(sigHex) {
			sts := r.Header.Get("X-CLIENT-KEY") + "|" + r.Header.Get("X-TIMESTAMP")
			sum := sha256.Sum256([]byte(sts))
			verifiedRSA = rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, sum[:], sigBytes) == nil
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, `{"responseCode":"2007300","accessToken":"tok-abc"}`)
	}))
	defer target.Close()

	// 2026-05-01T05:30:45Z == 2026-05-01T12:30:45+07:00
	fixedNow := time.Date(2026, 5, 1, 5, 30, 45, 987654321, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-asym",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "clientId", "value": clientID, "secret": false},
			{"key": "privateKey", "value": testRSAPKCS8PEM, "secret": true},
			{"key": "snapMode", "value": "asymmetric", "secret": false},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	reqBodyBytes, _ := json.Marshal(map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    "{{base}}/v1.0/access-token/b2b",
			"headers": []map[string]any{
				{"key": "Content-Type", "value": "application/json", "enabled": true},
				{"key": "X-EXTERNAL-ID", "value": "{{$randomDigits:20}}", "enabled": true},
				{"key": "x-timestamp", "value": "stale-manual-ts", "enabled": true},
				{"key": "X-Client-Key", "value": "stale-manual-client-key", "enabled": true},
				{"key": "x-signature", "value": "stale-manual-sig", "enabled": true},
			},
			"auth": map[string]any{
				"type":       model.AuthSNAP,
				"mode":       "{{snapMode}}",
				"clientId":   "{{clientId}}",
				"privateKey": "{{privateKey}}",
			},
			"body": map[string]any{
				"mode": "json",
				"raw":  prettyBody,
			},
		},
	})

	httpReq, _ := http.NewRequest("POST", ts.URL+"/api/execute", bytes.NewReader(reqBodyBytes))
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	rawExecResp, _ := io.ReadAll(resp.Body)
	resp.Body.Close()

	var out executeOutput
	if err := json.Unmarshal(rawExecResp, &out); err != nil {
		t.Fatalf("decode execute response: %v (%s)", err, rawExecResp)
	}
	if resp.StatusCode != 200 || out.Error != "" || out.Response == nil || out.Response.Status != 200 {
		t.Fatalf("execute = %d %+v", resp.StatusCode, out)
	}

	if gotMethod != "POST" || gotPath != "/v1.0/access-token/b2b" {
		t.Fatalf("target got %s %s", gotMethod, gotPath)
	}
	if gotBody != prettyBody {
		t.Fatalf("asymmetric mode altered body:\ngot:  %q\nwant: %q", gotBody, prettyBody)
	}
	if gotContentType != "application/json" || len(gotExternalID) != 20 {
		t.Fatalf("non-SNAP headers broken: Content-Type=%q X-EXTERNAL-ID=%q", gotContentType, gotExternalID)
	}
	if len(gotTimestamps) != 1 || gotTimestamps[0] != wantTS {
		t.Fatalf("target X-TIMESTAMP = %v, want [%q]", gotTimestamps, wantTS)
	}
	if len(gotClientKeys) != 1 || gotClientKeys[0] != clientID {
		t.Fatalf("target X-CLIENT-KEY = %v, want [%q]", gotClientKeys, clientID)
	}
	if len(gotSignatures) != 1 || !verifiedRSA {
		t.Fatalf("target X-SIGNATURE = %v, verifiedRSA = %v", gotSignatures, verifiedRSA)
	}

	if out.Signature == nil {
		t.Fatalf("expected out.Signature, got nil")
	}
	if out.Signature.Mode != model.SNAPModeAsymmetric {
		t.Errorf("trace.Mode = %q, want %q", out.Signature.Mode, model.SNAPModeAsymmetric)
	}
	if out.Signature.Timestamp != wantTS {
		t.Errorf("trace.Timestamp = %q, want %q", out.Signature.Timestamp, wantTS)
	}
	wantSTS := clientID + "|" + wantTS
	if out.Signature.StringToSign != wantSTS {
		t.Errorf("trace.StringToSign = %q, want %q", out.Signature.StringToSign, wantSTS)
	}
	if out.Signature.BodyHash != "" || out.Signature.MinifiedBody != nil {
		t.Errorf("expected empty BodyHash and nil MinifiedBody, got BodyHash=%q MinifiedBody=%v", out.Signature.BodyHash, out.Signature.MinifiedBody)
	}
	if strings.Contains(string(rawExecResp), `"bodyHash"`) || strings.Contains(string(rawExecResp), `"minifiedBody"`) {
		t.Errorf("asymmetric execute response should omit bodyHash and minifiedBody: %s", rawExecResp)
	}
	if len(out.Signature.GeneratedHeaders) != 3 ||
		out.Signature.GeneratedHeaders[0] != (model.SignatureHeader{Name: "X-TIMESTAMP", Value: wantTS}) ||
		out.Signature.GeneratedHeaders[1] != (model.SignatureHeader{Name: "X-CLIENT-KEY", Value: clientID}) ||
		out.Signature.GeneratedHeaders[2] != (model.SignatureHeader{Name: "X-SIGNATURE", Value: gotSignatures[0]}) {
		t.Errorf("trace.GeneratedHeaders = %+v", out.Signature.GeneratedHeaders)
	}

	// Private key must never leak in execute response or history detail, and history must retain unresolved spec.
	const keySnippet = "MIIEvAIBADANBgkqhkiG9w0BAQEFAASCBKYwggSi"
	if strings.Contains(string(rawExecResp), keySnippet) {
		t.Fatalf("execute response leaked privateKey: %s", rawExecResp)
	}

	histResp, err := c.Get(ts.URL + "/api/history/" + itoa(out.HistoryID))
	if err != nil {
		t.Fatal(err)
	}
	rawHistResp, _ := io.ReadAll(histResp.Body)
	histResp.Body.Close()
	if strings.Contains(string(rawHistResp), keySnippet) {
		t.Fatalf("history detail leaked privateKey: %s", rawHistResp)
	}
	var entry store.HistoryEntry
	if err := json.Unmarshal(rawHistResp, &entry); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if entry.Request.Auth.Type != model.AuthSNAP ||
		entry.Request.Auth.Mode != "{{snapMode}}" ||
		entry.Request.Auth.ClientID != "{{clientId}}" ||
		entry.Request.Auth.PrivateKey != "{{privateKey}}" {
		t.Fatalf("history entry did not preserve unresolved asymmetric SNAP fields: %+v", entry.Request.Auth)
	}
}

const testRSAPKCS1PEM = `-----BEGIN RSA PRIVATE KEY-----
MIIEogIBAAKCAQEAs2oD6+LCQDQPb9RXsIEycuB40VFKI4tjmS7OY+2rg5HiY+L4
b9VKrJ3EOPMp9HFahO8yYAwmyVdI9qCJ1Aad9vARsVW1OR2in3EQ0PJ94mq0QoMP
u3e7zGJDsz2tR5kUfkkn8LWD+ZlJRgXD8tUOZ2FDJiDKXZgSRtBopIbkezN0Qrt/
bHeo7XayzoIp7156xdMJySEMcD/bPzH3TjM2PAJhGGCQNNltXSGwAZ3glKuaA8k7
V4xFQkVqjCG1k9JKEwx7AIKD7bVhdhusonGR0QpM8acFezZlyv4lu+0lQClPMnmA
phf03vMEgtHZoDTRs91kBhadwIiRcv259MzXbQIDAQABAoIBAAu2e5wOOT1EyM81
ryXcQWVjhy+vHWZ1pqJs/ldiwEQ+JWf8/NgcNhxPzmwjX9VQAydTkFfZ4zxYwPAs
6eKYLf7djGIl5MdeSmwbTww9EH/UFIGVGdVUy0NcFOxiNepLMZ3O+9cImp2UZsa2
AKVdSGvyWxZlpKB4mZTa7UH0dn0ecf1PJwUS/LQz1WvzfIiWbGNvFfFfd2yIFQn1
140NMDV9z2AV6hwPy7yuTAh7vhw79oQinpyRtwyRaIVK+Ta6H4N5f40xhAgpb/jo
c9NqY3YUFd5v2n8sGel2j4AiTAbfBPHdEXVgVK3uVG3BRxf+cKB48HZYNecrCgfg
xLil2bcCgYEA+1ozlRVDegbtFRVaKs3Nchtzv0jfiml0zBOI33Ig2g66JRaIDftt
NfJLV6kMWeNoQDg0GgEy50jFz55MXE1SWnl2mJ5GliDW/825myfKbP0xwSRr7XNq
pj+bIEIhrROQZeDcvSsvINoOWKBXR7HMKO9pLEunhW8yb2Qw98Lb5oMCgYEAtrtJ
sr3CTWeRRHa3TNI6qjIyc+icpbe43ZDJhcf7qtkQiXBP3a6dBe+bZVAs2Yi4nEt/
538Tl+/WeptK7Bid5f2gl9GrxnLhTik9fuTBemwPmLl46ArAdubvPqK0GDhhwWL2
pR4elfSeKlbBAPePuUHFvtizHIsUbGBs7atmZ08CgYA4l+KtWpBK1WxkJt6abKQp
YQz6sMnEPGJT4MIcrXHAJzi6SQxxOX8peliEcEebpZw/eWghwstXUAdZ6+Z9kdtN
C7QsQNbbzqEaD5QO3zKwv4GIX079s9L7g67F4J38fj8w8SRCY4rE9tPsGI4OUnYJ
cX5YvuAFJzhP5FsyLemdSQKBgAfOmKd6VALamepC6DHwCXGcE2vAVHEAGHXe6b09
fhMekwZMNh1SiILoacs6UbA5lymWUDCjzUKAjLlQSTMtGhHpdCMIYj5oShf8yxPQ
0jNYypHL2s6PJwntc+tJKEigoAyTHdaQIt5lRRyp+DUCXrGbjcdJmt1tU8INnJnK
6OUhAoGALouTtRhS6E0L0hFouTSOGwgU1zZMXdFI4OHVUpA11iJT/0rd149XX8Kb
ASUb8X7PALeebD46PYuo//fFL9XN3khwEuqq+uea/GxP7Q12rHY8GDXTTqvLBf4b
asnsQ67+Ljgo2uj8U+a353Gug6sAoABFgm36oFHwBvbgFv16eX0=
-----END RSA PRIVATE KEY-----`

const testECSEC1PEM = `-----BEGIN EC PRIVATE KEY-----
MHcCAQEEIJOp88V8C5a6UOX+zecwe9QYooGh9zokMF1vpjGw2mzjoAoGCCqGSM49
AwEHoUQDQgAEzX7a7Ov7+/pSW85vTP5AiHxqpDwOqzeTvkX3LYMvZmfp/NCtNO99
ZqQFlTmPJ8tPTmEkRAK+D7gzR46bEiv1YQ==
-----END EC PRIVATE KEY-----`

const testECPKCS8PEM = `-----BEGIN PRIVATE KEY-----
MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQgk6nzxXwLlrpQ5f7N
5zB71BiigaH3OiQwXW+mMbDabOOhRANCAATNftrs6/v7+lJbzm9M/kCIfGqkPA6r
N5O+Rfctgy9mZ+n80K00731mpAWVOY8ny09OYSREAr4PuDNHjpsSK/Vh
-----END PRIVATE KEY-----`

const testEd25519PKCS8PEM = `-----BEGIN PRIVATE KEY-----
MC4CAQAwBQYDK2VwBCIEIDIahrnuNqpujIN4dxyr7xifIeyuwO4mMLJaMYW0mhRG
-----END PRIVATE KEY-----`

func TestExecuteSNAPAsymmetricKeyFormatsAndErrors(t *testing.T) {
	pubKey := parseTestRSAPublicKey(t)

	stripPEMHeaders := func(pemStr string) string {
		s := strings.ReplaceAll(pemStr, "-----BEGIN PRIVATE KEY-----", "")
		s = strings.ReplaceAll(s, "-----END PRIVATE KEY-----", "")
		s = strings.ReplaceAll(s, "-----BEGIN RSA PRIVATE KEY-----", "")
		s = strings.ReplaceAll(s, "-----END RSA PRIVATE KEY-----", "")
		return s
	}
	barePKCS8 := strings.ReplaceAll(stripPEMHeaders(testRSAPKCS8PEM), "\n", "")
	barePKCS1 := strings.ReplaceAll(stripPEMHeaders(testRSAPKCS1PEM), "\n", "")

	var hits int
	var lastSig, lastClientKey, lastTS string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		lastClientKey = r.Header.Get("X-CLIENT-KEY")
		lastTS = r.Header.Get("X-TIMESTAMP")
		lastSig = r.Header.Get("X-SIGNATURE")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "ok")
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 6, 15, 8, 9, 10, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	validCases := []struct {
		name   string
		key    string
		offset string
		wantTS string
	}{
		{
			name:   "PEM PKCS#8 CRLF",
			key:    strings.ReplaceAll(testRSAPKCS8PEM, "\n", "\r\n"),
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
		{
			name:   "one-line PEM PKCS#8 with spaces",
			key:    "  " + strings.ReplaceAll(testRSAPKCS8PEM, "\n", " ") + "  ",
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
		{
			name:   "one-line PEM PKCS#8 without spaces",
			key:    strings.ReplaceAll(testRSAPKCS8PEM, "\n", ""),
			offset: "+00:00",
			wantTS: "2026-06-15T08:09:10+00:00",
		},
		{
			name:   "bare base64 PKCS#8",
			key:    barePKCS8,
			offset: "-05:00",
			wantTS: "2026-06-15T03:09:10-05:00",
		},
		{
			name:   "bare base64 PKCS#8 with whitespace",
			key:    stripPEMHeaders(testRSAPKCS8PEM),
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
		{
			name:   "PEM PKCS#1",
			key:    testRSAPKCS1PEM,
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
		{
			name:   "one-line PEM PKCS#1 with spaces",
			key:    strings.ReplaceAll(testRSAPKCS1PEM, "\n", " "),
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
		{
			name:   "one-line PEM PKCS#1 without spaces",
			key:    strings.ReplaceAll(testRSAPKCS1PEM, "\n", ""),
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
		{
			name:   "bare base64 PKCS#1",
			key:    barePKCS1,
			offset: "+07:00",
			wantTS: "2026-06-15T15:09:10+07:00",
		},
	}

	for _, tc := range validCases {
		var out executeOutput
		code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
			"request": map[string]any{
				"method": "POST",
				"url":    target.URL + "/v1.0/access-token/b2b",
				"auth": map[string]any{
					"type":            model.AuthSNAP,
					"mode":            model.SNAPModeAsymmetric,
					"clientId":        "client-format-check",
					"privateKey":      tc.key,
					"timestampOffset": tc.offset,
				},
			},
		}, &out)
		if code != 200 || out.Error != "" || out.Response == nil || out.Signature == nil {
			t.Fatalf("%s: execute failed: code=%d out=%+v", tc.name, code, out)
		}
		if lastTS != tc.wantTS {
			t.Fatalf("%s: X-TIMESTAMP = %q, want %q", tc.name, lastTS, tc.wantTS)
		}
		sigBytes, err := hex.DecodeString(lastSig)
		if err != nil {
			t.Fatalf("%s: invalid hex sig %q: %v", tc.name, lastSig, err)
		}
		sum := sha256.Sum256([]byte(lastClientKey + "|" + lastTS))
		if err := rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, sum[:], sigBytes); err != nil {
			t.Fatalf("%s: RSA verify failed: %v", tc.name, err)
		}
	}

	const (
		msgEmpty       = "invalid SNAP private key: it is empty"
		msgNotDecoded  = "invalid SNAP private key: not valid base64 or PEM"
		msgWrongFormat = "invalid SNAP private key: expected an RSA key in PKCS#8 or PKCS#1 (PEM or bare base64)"
		msgPublicKey   = "invalid SNAP private key: this is a public key; paste the RSA private key"
		msgECKey       = "invalid SNAP private key: must be RSA, got an EC key"
		msgEd25519Key  = "invalid SNAP private key: must be RSA, got an Ed25519 key"
		msgX25519Key   = "invalid SNAP private key: must be RSA, got an X25519 key"
		msgEncrypted   = "invalid SNAP private key: encrypted keys are not supported; decrypt it first (openssl pkcs8 -topk8 -nocrypt -in key.pem)"
	)
	errCases := []struct {
		name        string
		key         string
		offset      string
		wantExact   string
		wantContain string
	}{
		{name: "empty key", key: "", wantExact: msgEmpty},
		{name: "whitespace key", key: "  \n\t ", wantExact: msgEmpty},
		{name: "headers only", key: "-----BEGIN PRIVATE KEY----------END PRIVATE KEY-----", wantExact: msgEmpty},
		{name: "garbage key", key: "not-a-valid-key!", wantExact: msgNotDecoded},
		{name: "bad DER bytes", key: "AQIDBAUG", wantExact: msgWrongFormat},
		{name: "base64 text, not a key", key: "bm90LWEta2V5", wantExact: msgWrongFormat},
		{name: "EC SEC1 key", key: testECSEC1PEM, wantExact: msgECKey},
		{name: "EC PKCS#8 key", key: testECPKCS8PEM, wantExact: msgECKey},
		{name: "Ed25519 PKCS#8 key", key: testEd25519PKCS8PEM, wantExact: msgEd25519Key},
		{name: "RSA public key (PKIX)", key: testRSAPubPEM, wantExact: msgPublicKey},
		{name: "RSA public key (PKCS#1)", key: pkcs1PublicPEM(t, testRSAPubPEM), wantExact: msgPublicKey},
		{name: "X25519 PKCS#8 key", key: x25519PKCS8PEM(t), wantExact: msgX25519Key},
		{name: "legacy encrypted PEM", key: testEncryptedLegacyPEM, wantExact: msgEncrypted},
		{name: "legacy encrypted PEM, one line", key: strings.Join(strings.Fields(testEncryptedLegacyPEM), " "), wantExact: msgEncrypted},
		{name: "PKCS#8 encrypted PEM", key: testEncryptedPKCS8PEM, wantExact: msgEncrypted},
		{name: "PKCS#8 encrypted PEM, one line", key: strings.ReplaceAll(testEncryptedPKCS8PEM, "\n", ""), wantExact: msgEncrypted},
		{name: "PKCS#8 encrypted, bare base64", key: pemBody(testEncryptedPKCS8PEM), wantExact: msgEncrypted},
		{name: "legacy encrypted EC PEM", key: testEncryptedLegacyECPEM, wantExact: msgECKey},
		{name: "invalid timestamp offset Z", key: testRSAPKCS8PEM, offset: "Z", wantContain: "offset"},
	}

	hitsBefore := hits
	for _, tc := range errCases {
		var out executeOutput
		code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
			"request": map[string]any{
				"method": "POST",
				"url":    target.URL + "/v1.0/access-token/b2b",
				"auth": map[string]any{
					"type":            model.AuthSNAP,
					"mode":            model.SNAPModeAsymmetric,
					"clientId":        "client-err-check",
					"privateKey":      tc.key,
					"timestampOffset": tc.offset,
				},
			},
		}, &out)
		if code != 200 || out.Error == "" || out.Response != nil || out.Signature != nil || out.HistoryID == 0 {
			t.Fatalf("%s: expected HTTP 200 in-band error with history and nil signature, got code=%d out=%+v", tc.name, code, out)
		}
		if strings.Contains(strings.ToLower(out.Error), "signature mismatch") {
			t.Fatalf("%s: error must not say signature mismatch: %q", tc.name, out.Error)
		}
		if tc.wantExact != "" && out.Error != tc.wantExact {
			t.Fatalf("%s: error = %q, want %q", tc.name, out.Error, tc.wantExact)
		}
		if tc.wantContain != "" && !strings.Contains(strings.ToLower(out.Error), strings.ToLower(tc.wantContain)) {
			t.Fatalf("%s: error %q should mention %q", tc.name, out.Error, tc.wantContain)
		}
		if strings.Contains(out.Error, "asn1") || strings.ContainsAny(out.Error, "{}") {
			t.Fatalf("%s: error leaks parser internals: %q", tc.name, out.Error)
		}
		var entry store.HistoryEntry
		if hCode := call(t, c, "GET", ts.URL+"/api/history/"+itoa(out.HistoryID), nil, &entry); hCode != 200 || entry.Error != out.Error {
			t.Fatalf("%s: history = %d %+v", tc.name, hCode, entry)
		}
	}
	if hits != hitsBefore {
		t.Fatalf("target server hit %d times during asymmetric error cases", hits-hitsBefore)
	}
}

func TestExecuteSNAPAsymmetricKnownVector(t *testing.T) {
	// Expected PKCS#1 v1.5 RSA-SHA256 hex signatures computed independently with:
	//   printf '%s' 'snap-known-client-001|2026-06-15T15:09:10+07:00' | openssl dgst -sha256 -sign rsa_pkcs8.pem | od -An -tx1 | tr -d ' \n'
	// and for -05:00 offset:
	//   printf '%s' 'snap-known-client-002|2026-06-15T03:09:10-05:00' | openssl dgst -sha256 -sign rsa_pkcs8.pem | od -An -tx1 | tr -d ' \n'
	const (
		wantSig1 = "ab4f8c76b52d965cf5b78b994d9de404331f28c4afc1ad0ead8061a82e25718cc5523c37b8cd153962e2e99158a92e8d5aaf700d4bd12a2d495046fff596d2eef6d633fd6198b046a2976ca74ce9cd2b71aeb96d52a7004d094062cf6cb38d8ef4efb7cd86abe943fe23faf705c7c5223c8156d94fee0757eb80650be3364b04260ea3f3eef55f25dc1912f8a4c7b3b9e1c0b64eb8e1ed14325f8b04512691f7973eb4e481e87b64f088bb6c5736bff01d24b3d2c712fe77772ee223a403e6365abd351eb0fbedc9e99db43730de3178fde97c017eb60fe0e35c12dfb971ab7512e57042c22e3a0b95b087366274903b03e568268c6b5c688541499dd3d92e5d"
		wantSig2 = "74c82f2caf1193dfb1f3cd278be97a8e873d93f377b026095a1a37ae09216c97ae0f2b6710bd79e26a8dbae1e36a29fecd4f33a1e3e69976effaff7c18b56a446a8ee78c328a83b9343c576df981a8cc60476c0efaa84b6c5774ff6550b1cf66aa4b0a78bc232cb268c502c74488c05651bf062c0bbf3169681b6f496a1affc49ca2d1c1e491257334ea6741fd00c253b0dabf89a5a14b76acd7e6416f64bbf5c1076e92e8045955053d7097fd4bf3bc61025d758bebaa982930bff1e220a829487698e5f2c39f95a2cc8adfc33a21334f2ecba4bebd25c5c259ea9f5dd96378de316c78c87d7cb4addb016d8e2ac484f809e3ec9aeed58bfa08aff92196a091"
	)

	var seenTS, seenClientKey, seenSig string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenTS = r.Header.Get("X-TIMESTAMP")
		seenClientKey = r.Header.Get("X-CLIENT-KEY")
		seenSig = r.Header.Get("X-SIGNATURE")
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
			"url":    target.URL + "/v1.0/access-token/b2b",
			"auth": map[string]any{
				"type":       model.AuthSNAP,
				"mode":       model.SNAPModeAsymmetric,
				"clientId":   "snap-known-client-001",
				"privateKey": testRSAPKCS8PEM,
			},
		},
	}, &out); code != 200 || out.Error != "" {
		t.Fatalf("known vector 1 execute = %d %+v", code, out)
	}
	if seenTS != "2026-06-15T15:09:10+07:00" {
		t.Fatalf("X-TIMESTAMP = %q, want 2026-06-15T15:09:10+07:00", seenTS)
	}
	if seenClientKey != "snap-known-client-001" {
		t.Fatalf("X-CLIENT-KEY = %q, want snap-known-client-001", seenClientKey)
	}
	if seenSig != wantSig1 {
		t.Fatalf("X-SIGNATURE = %q, want %q", seenSig, wantSig1)
	}

	// Custom -05:00 offset and PKCS#1 key format must yield the exact same deterministic OpenSSL signature.
	out = executeOutput{}
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    target.URL + "/v1.0/access-token/b2b",
			"auth": map[string]any{
				"type":            model.AuthSNAP,
				"mode":            model.SNAPModeAsymmetric,
				"clientId":        "snap-known-client-002",
				"privateKey":      testRSAPKCS1PEM,
				"timestampOffset": "-05:00",
			},
		},
	}, &out); code != 200 || out.Error != "" {
		t.Fatalf("known vector 2 execute = %d %+v", code, out)
	}
	if seenTS != "2026-06-15T03:09:10-05:00" {
		t.Fatalf("vector 2 X-TIMESTAMP = %q, want 2026-06-15T03:09:10-05:00", seenTS)
	}
	if seenClientKey != "snap-known-client-002" {
		t.Fatalf("vector 2 X-CLIENT-KEY = %q, want snap-known-client-002", seenClientKey)
	}
	if seenSig != wantSig2 {
		t.Fatalf("vector 2 X-SIGNATURE = %q, want %q", seenSig, wantSig2)
	}
}

func TestExecuteSNAPAsymmetricTokenToSymmetricFlow(t *testing.T) {
	const (
		clientID     = "merchant-e2e-client"
		clientSecret = "merchant-e2e-hmac-secret"
		issuedToken  = "b2b-extracted-token-xyz-789"
	)
	pubKey := parseTestRSAPublicKey(t)

	var tokenVerified, txVerified bool
	var txBody string

	mux := http.NewServeMux()
	mux.HandleFunc("/v1.0/access-token/b2b", func(w http.ResponseWriter, r *http.Request) {
		sigBytes, err := hex.DecodeString(r.Header.Get("X-SIGNATURE"))
		if err != nil {
			http.Error(w, "bad hex", http.StatusUnauthorized)
			return
		}
		sts := r.Header.Get("X-CLIENT-KEY") + "|" + r.Header.Get("X-TIMESTAMP")
		sum := sha256.Sum256([]byte(sts))
		if r.Header.Get("X-CLIENT-KEY") != clientID || rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, sum[:], sigBytes) != nil {
			http.Error(w, "bad rsa sig", http.StatusUnauthorized)
			return
		}
		tokenVerified = true
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"responseCode":"2007300","accessToken":"`+issuedToken+`","tokenType":"Bearer"}`)
	})
	mux.HandleFunc("/v1.0/transfer-va/payment", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		txBody = string(raw)
		if r.Header.Get("Authorization") != "Bearer "+issuedToken {
			http.Error(w, "missing bearer", http.StatusUnauthorized)
			return
		}
		bh := sha256.Sum256(raw)
		sts := r.Method + ":" + r.URL.EscapedPath() + ":" + issuedToken + ":" + hex.EncodeToString(bh[:]) + ":" + r.Header.Get("X-TIMESTAMP")
		mac := hmac.New(sha512.New, []byte(clientSecret))
		mac.Write([]byte(sts))
		if r.Header.Get("X-SIGNATURE") != hex.EncodeToString(mac.Sum(nil)) {
			http.Error(w, "bad hmac sig", http.StatusUnauthorized)
			return
		}
		txVerified = true
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"responseCode":"2002500","status":"SUCCESS"}`)
	})

	target := httptest.NewServer(mux)
	defer target.Close()

	fixedNow := time.Date(2026, 8, 10, 4, 0, 0, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var env store.Environment
	if code := call(t, c, "POST", ts.URL+"/api/environments", map[string]any{
		"name": "snap-e2e",
		"variables": []map[string]any{
			{"key": "base", "value": target.URL, "secret": false},
			{"key": "clientId", "value": clientID, "secret": false},
			{"key": "privateKey", "value": testRSAPKCS8PEM, "secret": true},
			{"key": "clientSecret", "value": clientSecret, "secret": true},
		},
	}, &env); code != 201 {
		t.Fatalf("create env = %d", code)
	}
	if code := call(t, c, "PUT", ts.URL+"/api/environments/active", map[string]any{"id": env.ID}, nil); code != 200 {
		t.Fatalf("set active env = %d", code)
	}

	// Step 1: B2B access-token request (asymmetric) extracts accessToken into active environment.
	var tokenOut executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    "{{base}}/v1.0/access-token/b2b",
			"headers": []map[string]any{
				{"key": "Content-Type", "value": "application/json", "enabled": true},
			},
			"auth": map[string]any{
				"type":       model.AuthSNAP,
				"mode":       model.SNAPModeAsymmetric,
				"clientId":   "{{clientId}}",
				"privateKey": "{{privateKey}}",
			},
			"body": map[string]any{
				"mode": "json",
				"raw":  `{"grantType":"client_credentials"}`,
			},
			"extractions": []map[string]any{
				{"source": "body", "path": "$.accessToken", "variable": "accessToken", "enabled": true},
			},
		},
	}, &tokenOut); code != 200 || tokenOut.Error != "" || tokenOut.Response == nil || tokenOut.Response.Status != 200 {
		t.Fatalf("step 1 token execute = %d %+v", code, tokenOut)
	}
	if !tokenVerified {
		t.Fatal("target did not verify asymmetric token request")
	}
	if tokenOut.ExtractError != "" || tokenOut.ExtractTarget == nil || *tokenOut.ExtractTarget != env.ID {
		t.Fatalf("unexpected extraction metadata: err=%q target=%v", tokenOut.ExtractError, tokenOut.ExtractTarget)
	}
	if len(tokenOut.Extracted) != 1 || !tokenOut.Extracted[0].OK || tokenOut.Extracted[0].Value != issuedToken {
		t.Fatalf("extracted = %+v, want accessToken=%q", tokenOut.Extracted, issuedToken)
	}

	var updatedEnv store.Environment
	if code := call(t, c, "GET", ts.URL+"/api/environments/"+itoa(env.ID), nil, &updatedEnv); code != 200 {
		t.Fatalf("get updated env = %d", code)
	}
	if got := updatedEnv.VarMap()["accessToken"]; got != issuedToken {
		t.Fatalf("env accessToken = %q, want %q", got, issuedToken)
	}

	// Step 2: Transaction request (symmetric) signs using extracted {{accessToken}}.
	var txOut executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    "{{base}}/v1.0/transfer-va/payment",
			"headers": []map[string]any{
				{"key": "Content-Type", "value": "application/json", "enabled": true},
			},
			"auth": map[string]any{
				"type":         model.AuthSNAP,
				"mode":         model.SNAPModeSymmetric,
				"clientSecret": "{{clientSecret}}",
				"accessToken":  "{{accessToken}}",
			},
			"body": map[string]any{
				"mode": "json",
				"raw":  "{\n  \"amount\": \"50000.00\"\n}",
			},
		},
	}, &txOut); code != 200 || txOut.Error != "" || txOut.Response == nil || txOut.Response.Status != 200 {
		t.Fatalf("step 2 symmetric execute = %d %+v", code, txOut)
	}
	if !txVerified {
		t.Fatal("target did not verify symmetric transaction request using extracted accessToken")
	}
	if txBody != `{"amount":"50000.00"}` {
		t.Fatalf("txBody = %q, want minified JSON", txBody)
	}
	if txOut.Signature == nil || txOut.Signature.Mode != model.SNAPModeSymmetric {
		t.Fatalf("txOut.Signature = %+v", txOut.Signature)
	}
}

func TestExecuteSNAPAsymmetricMixedCaseMode(t *testing.T) {
	pubKey := parseTestRSAPublicKey(t)
	var verified bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sigBytes, err := hex.DecodeString(r.Header.Get("X-SIGNATURE"))
		if err == nil {
			sts := r.Header.Get("X-CLIENT-KEY") + "|" + r.Header.Get("X-TIMESTAMP")
			sum := sha256.Sum256([]byte(sts))
			verified = rsa.VerifyPKCS1v15(pubKey, crypto.SHA256, sum[:], sigBytes) == nil
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer target.Close()

	fixedNow := time.Date(2026, 8, 10, 4, 0, 0, 0, time.UTC)
	ts, c := newTestServer(t, "", WithClock(func() time.Time { return fixedNow }))

	var out executeOutput
	if code := call(t, c, "POST", ts.URL+"/api/execute", map[string]any{
		"request": map[string]any{
			"method": "POST",
			"url":    target.URL + "/token",
			"auth": map[string]any{
				"type":       model.AuthSNAP,
				"mode":       "  Asymmetric ",
				"clientId":   "merchant-mixed-case",
				"privateKey": testRSAPKCS8PEM,
			},
		},
	}, &out); code != 200 || out.Error != "" || !verified {
		t.Fatalf("mixed-case Asymmetric execute = %d verified=%v out=%+v", code, verified, out)
	}
	if out.Signature == nil || out.Signature.Mode != model.SNAPModeAsymmetric {
		t.Fatalf("out.Signature = %+v, want asymmetric", out.Signature)
	}
}

// pkcs1PublicPEM re-encodes a PKIX RSA public key PEM as "RSA PUBLIC KEY" (PKCS#1).
func pkcs1PublicPEM(t *testing.T, pkixPEM string) string {
	t.Helper()
	blk, _ := pem.Decode([]byte(pkixPEM))
	pub, err := x509.ParsePKIXPublicKey(blk.Bytes)
	if err != nil {
		t.Fatalf("parse PKIX public key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(pub.(*rsa.PublicKey))}))
}

// x25519PKCS8PEM returns a freshly generated X25519 private key as PKCS#8 PEM.
func x25519PKCS8PEM(t *testing.T) string {
	t.Helper()
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate X25519 key: %v", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatalf("marshal X25519 key: %v", err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// Encrypted RSA test keys (passphrase "test"), generated with:
//
//	openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:1024 -out k.pem
//	openssl rsa -in k.pem -traditional -aes128 -passout pass:test   # legacy
//	openssl pkcs8 -topk8 -in k.pem -v2 aes-256-cbc -passout pass:test # PKCS#8
const testEncryptedLegacyPEM = `-----BEGIN RSA PRIVATE KEY-----
Proc-Type: 4,ENCRYPTED
DEK-Info: AES-128-CBC,05A03DF8FD2EC2DAE31491D6123406F8

Oao0zxnLRbpV7cwoE94hBXgg5aODNs19rWC2ZvZw5MBPQIZORUKN0UUkO5JUZmpU
l9hPqcxE6/UtakRPfJecekePjRson4ZFuBusdCawxBoGlaSdP4ZsXYM07wCBgdk8
i9I87kSrQmtuRK29r4+a1SW0CopARlImvcmrz53SXflRydDKf22OOoU5DQlQmUL0
115C3DjR/SMkm6vsyUgxkAfq0KXQnNfv7SWK3LUL1QkCDHX74AsXMigqKE9Zkiaf
Bpo/Kr96PQ3psTaoaDV+glCam0P0zo0uWRh8rSqCiLW6MxB0GToMpBSGa9WVocpv
Cj696X5jQ/TuJ83mXajXo/hlInETytCPhvWDCjKerN7XEc9q4n3ACKyfMqDllmRY
OCbFB4Pl9AcJgMdlEtUDB+t4w1P4Dp5n8YjmEEivpfI26Sk/f/SlXlMbV4f/dV4r
yyRLOhWlh3JJqGZ02uz/pxAwuvtgNjGorw8eEqprwBsclfedxwwlWtSVal9tt29G
iFBz/wijyeR3F13uwRPig2AxuDodAJzy5iYH3XkKTpXkoTdV12QBERNKu0ZHd7sv
mfYv4tpC1WzKMMTLxMAZO74ru61B5ZPq5+LFeqMb2tr5R+kopD9l4aTO7pQfmbMv
YAfNpLmcH/IHJsCrPfLp2aeNDzop+zq5apErxrL1/13qv2/NAMwbaE/Nd+/WtaEZ
5sYPeeO3EYwo04Lfhxc3DDudjKJytZ+Vdlyx0hYqAhhLbEasiXKrfyco2zSN4yDC
UHnQ0ELEnvMPhT2Vxezry1Tl1uclfzmfkS9e1A5ag+cHrK+GyR4gY2DPOxwsrWxg
-----END RSA PRIVATE KEY-----`

// openssl ecparam -name prime256v1 -genkey -noout | openssl ec -aes128 -passout pass:test
const testEncryptedLegacyECPEM = `-----BEGIN EC PRIVATE KEY-----
Proc-Type: 4,ENCRYPTED
DEK-Info: AES-128-CBC,624D366A57C154C0A1BFD85938B12A60

mVieMf4q4tzS8jogTwX0nj/K5BYCUmAOOZyx0tzTDQy/Cg3A8/ValQYnj8lHsl0l
U7B1yGqtPgrlbmTxTP9Au0QGfLfgTVvMCe+vNOq6Pc3tSuVvaMr874WBDr02IWtu
8oDgVbjizClRa4TNtTGHQQqgRCQt/YN20cyfNGRquj8=
-----END EC PRIVATE KEY-----`

// pemBody returns a PEM key's base64 body on one line, without its BEGIN/END
// lines: the "bare base64" form users copy out of vaults and env files.
func pemBody(pemText string) string {
	lines := strings.Split(strings.TrimSpace(pemText), "\n")
	return strings.Join(lines[1:len(lines)-1], "")
}

const testEncryptedPKCS8PEM = `-----BEGIN ENCRYPTED PRIVATE KEY-----
MIIC3TBXBgkqhkiG9w0BBQ0wSjApBgkqhkiG9w0BBQwwHAQIeutcWn19wRYCAggA
MAwGCCqGSIb3DQIJBQAwHQYJYIZIAWUDBAEqBBDsbcaVQfdzedH5DlLahVpFBIIC
gNEiudXNhTT1RnYcSCl7173MpVlTZLXUtC42ayYC7m6w6wDfiZ46UVcm4vrmxDjQ
kc0dhEUYUFO3W7bz+GBigcXVauOcoPki4rdmOn1p5s0buOijt1XWTMtbpvAQeXEc
WzixGmM0FJEwg2LsGcLtK7DBxmtmnMMGfn+fZDr4KQjb4zszz8m0hBhivYPUcWf2
P2eEbpF1C7D1XcEyBN7e4skOePN3VIgWoHzhKyzN1yX3ZStz2VlCUggq343/q5NW
b+sCyX3wNkTbrzmGzwvhfx9DEo7yWKuFTVJbqwtFcDjZUpWvKUSlT1/p4sr2W5xd
RRPm9j2UKML569WOxdaw6AWUWotLodjwEC4V2ezrq2fy2K/bPscx3BVAmI10HWxS
O6xHkUf/QetBVyMY7+I2yjHA43djzUMeMldbwSOY7m7JEN7TjTTWkUr5659MK+Qc
mrYSufyd3515+NYAuCdgMlKWMpOUyg9vg72wmSjy2H2uKsozkk2fCtVpt1dTXQ53
kr40ahCPhcW0VTlzQBLEKAjFGJfgv4XEOr2j5nxwAGdHizrYEqlEzT/jP4vIjnAA
pLU99CzKQVQcBXpoF2Mnbiwye4Jtlt+75qvpyP5ZVB2oGVMT4hMBRzIsDhlgxSiz
ue0GvgvnKPFhrWCc7gVU19kLMycTy3yL5W6KIywypAlNrFKjqIgyVY47YiaGxTGK
55dSmgu5qlpARERxBzrAN9brxWedeoAsMK/eq5mG8af+xfwPsbadn3nUVHFNjfsJ
18p238L1eUasBrG3UhkChVZ7tfyTmy7cBCZaPvAKY8rqnqMqUJ+uf1mSUTS7BNmh
INkHtlz6eA1L5v0xWavvyBE=
-----END ENCRYPTED PRIVATE KEY-----`
