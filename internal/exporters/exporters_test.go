package exporters

import (
	"strings"
	"testing"

	"github.com/matrachma/reqbox/internal/importers"
	"github.com/matrachma/reqbox/internal/model"
)

func sampleJSON() model.RequestSpec {
	s := model.NewRequestSpec()
	s.Method = "POST"
	s.URL = "https://api.example.com/users?x=1"
	s.Headers = []model.KV{{Key: "Accept", Value: "application/json", Enabled: true}, {Key: "X-Off", Value: "1", Enabled: false}}
	s.Auth = model.Auth{Type: model.AuthBearer, Token: "{{token}}"}
	s.Body = model.Body{Mode: model.BodyJSON, Raw: `{"name":"O'Brien","n":1,"ok":true,"nil":null,"tags":["a"]}`}
	return s
}

func TestCurlRoundTrip(t *testing.T) {
	specs := []model.RequestSpec{sampleJSON()}

	form := model.NewRequestSpec()
	form.Method = "PUT"
	form.URL = "http://x.io/f"
	form.Auth = model.Auth{Type: model.AuthBasic, Username: "u", Password: "p'w"}
	form.Body = model.Body{Mode: model.BodyForm, Form: []model.KV{{Key: "a", Value: "1 2", Enabled: true}, {Key: "b", Value: "&", Enabled: true}}}
	form.Options.VerifySSL = false
	form.Options.TimeoutMs = 5000
	specs = append(specs, form)

	mp := model.NewRequestSpec()
	mp.Method = "POST"
	mp.URL = "http://x.io/up"
	mp.Auth = model.Auth{Type: model.AuthAPIKey, Key: "key", Value: "v", In: "query"}
	mp.Body = model.Body{Mode: model.BodyMultipart, Multipart: []model.MultipartField{
		{Key: "t", Value: "@not-a-file", Type: "text", Enabled: true},
		{Key: "f", Type: "file", FileName: "a.png", ContentType: "image/png", Enabled: true},
	}}
	specs = append(specs, mp)

	for i, s := range specs {
		code := Curl(s)
		back, err := importers.ParseCurl(code)
		if err != nil {
			t.Fatalf("spec %d: re-import failed: %v\n%s", i, err, code)
		}
		if back.Method != s.Method || back.Body.Mode != s.Body.Mode || back.Options.VerifySSL != s.Options.VerifySSL ||
			back.Options.FollowRedirects != s.Options.FollowRedirects || back.Options.TimeoutMs != s.Options.TimeoutMs {
			t.Errorf("spec %d mismatch:\n%s\n=> %+v", i, code, back)
		}
		if s.Auth.Type != model.AuthAPIKey && (back.Auth.Type != s.Auth.Type || back.Auth.Password != s.Auth.Password || back.Auth.Token != s.Auth.Token) {
			t.Errorf("spec %d auth: %+v vs %+v", i, back.Auth, s.Auth)
		}
	}
	if back, _ := importers.ParseCurl(Curl(specs[0])); back.Body.Raw != specs[0].Body.Raw {
		t.Errorf("json body changed: %q", back.Body.Raw)
	}
	if back, _ := importers.ParseCurl(Curl(form)); back.Body.Form[0].Value != "1 2" || back.Body.Form[1].Value != "&" {
		t.Errorf("form values: %+v", back.Body.Form)
	}
	if back, _ := importers.ParseCurl(Curl(mp)); back.URL != "http://x.io/up?key=v" || back.Body.Multipart[0].Value != "@not-a-file" ||
		back.Body.Multipart[1].FileName != "a.png" {
		t.Errorf("multipart: %s %+v", back.URL, back.Body.Multipart)
	}
}

func TestHTTPFileRoundTrip(t *testing.T) {
	s := sampleJSON()
	s.Options.FollowRedirects = false
	code := HTTPFile("Create user", s)
	doc, _, err := importers.ParseHTTPFile("x.http", code)
	if err != nil {
		t.Fatalf("%v\n%s", err, code)
	}
	r := doc.Requests[0]
	if r.Name != "Create user" || r.Spec.Method != "POST" || r.Spec.URL != s.URL || r.Spec.Body.Raw != s.Body.Raw ||
		r.Spec.Auth.Token != "{{token}}" || r.Spec.Options.FollowRedirects {
		t.Errorf("round trip:\n%s\n=> %+v", code, r)
	}

	form := model.NewRequestSpec()
	form.Method = "POST"
	form.URL = "{{host}}/login"
	form.Auth = model.Auth{Type: model.AuthBasic, Username: "{{u}}", Password: "pw"}
	form.Body = model.Body{Mode: model.BodyForm, Form: []model.KV{{Key: "user", Value: "{{u}}", Enabled: true}, {Key: "q", Value: "a b", Enabled: true}}}
	code = HTTPFile("", form)
	doc, _, err = importers.ParseHTTPFile("x.http", code)
	if err != nil {
		t.Fatalf("%v\n%s", err, code)
	}
	r = doc.Requests[0]
	if r.Spec.Body.Mode != model.BodyForm || r.Spec.Body.Form[0].Value != "{{u}}" || r.Spec.Body.Form[1].Value != "a b" ||
		r.Spec.Auth.Username != "{{u}}" {
		t.Errorf("form round trip:\n%s\n=> %+v", code, r.Spec)
	}
}

func TestPythonAndFetch(t *testing.T) {
	s := sampleJSON()
	py := Python(s)
	for _, want := range []string{
		`url = "https://api.example.com/users?x=1"`,
		`"Authorization": "Bearer {{token}}"`,
		`"name": "O'Brien"`,
		`"ok": True`,
		`"nil": None`,
		"json=payload",
		"timeout=30",
	} {
		if !strings.Contains(py, want) {
			t.Errorf("python missing %q:\n%s", want, py)
		}
	}
	if strings.Contains(py, "X-Off") {
		t.Error("disabled header exported")
	}

	js := Fetch(s)
	for _, want := range []string{`method: "POST"`, `"Content-Type": "application/json"`, "body: JSON.stringify({", `"ok": true`, "AbortSignal.timeout(30000)"} {
		if !strings.Contains(js, want) {
			t.Errorf("fetch missing %q:\n%s", want, js)
		}
	}

	b := model.NewRequestSpec()
	b.URL = "http://x"
	b.Auth = model.Auth{Type: model.AuthBasic, Username: "u", Password: "p"}
	b.Options.VerifySSL = false
	b.Options.FollowRedirects = false
	if py := Python(b); !strings.Contains(py, `auth=("u", "p")`) || !strings.Contains(py, "verify=False") || !strings.Contains(py, "allow_redirects=False") {
		t.Errorf("python options:\n%s", py)
	}
	if js := Fetch(b); !strings.Contains(js, `btoa("u:p")`) || !strings.Contains(js, `redirect: "manual"`) {
		t.Errorf("fetch options:\n%s", js)
	}
	if _, err := Export("cobol", "", b); err == nil {
		t.Error("expected unknown format error")
	}
}

func TestCurlProxy(t *testing.T) {
	s := model.NewRequestSpec()
	s.URL = "https://api.example.com/items"

	noAuth := CurlWithProxy(s, &Proxy{URL: "http://127.0.0.1:8080"})
	if !strings.Contains(noAuth, "-x 'http://127.0.0.1:8080'") {
		t.Errorf("expected -x flag, got:\n%s", noAuth)
	}
	if strings.Contains(noAuth, " -U ") {
		t.Errorf("unexpected -U flag without credentials:\n%s", noAuth)
	}

	withAuth := CurlWithProxy(s, &Proxy{URL: "socks5h://127.0.0.1:1080", Username: "al'ice", Password: "s3'cret"})
	if !strings.Contains(withAuth, "-x 'socks5h://127.0.0.1:1080'") {
		t.Errorf("expected -x flag, got:\n%s", withAuth)
	}
	if !strings.Contains(withAuth, `-U 'al'\''ice:s3'\''cret'`) {
		t.Errorf("expected quoted -U flag, got:\n%s", withAuth)
	}

	userOnly := CurlWithProxy(s, &Proxy{URL: "http://127.0.0.1:8080", Username: "bob"})
	if !strings.Contains(userOnly, "-U 'bob:'") {
		t.Errorf("expected -U 'bob:', got:\n%s", userOnly)
	}

	none := CurlWithProxy(s, nil)
	if strings.Contains(none, " -x ") || strings.Contains(none, " -U ") {
		t.Errorf("unexpected proxy flags for nil proxy:\n%s", none)
	}

	// Non-cURL formats must leave proxies out even when ExportWithOptions is given a proxy.
	opts := ExportOptions{Proxy: &Proxy{URL: "http://127.0.0.1:8080", Username: "u", Password: "p"}}
	for _, format := range []string{"python", "fetch", "http"} {
		out, err := ExportWithOptions(format, "Req", s, opts)
		if err != nil {
			t.Fatalf("ExportWithOptions(%s): %v", format, err)
		}
		if strings.Contains(out, "127.0.0.1:8080") {
			t.Errorf("%s unexpectedly included proxy:\n%s", format, out)
		}
	}
}

func sampleSNAPAsymmetric() model.RequestSpec {
	s := model.NewRequestSpec()
	s.Method = "POST"
	s.URL = "https://api.example.com/v1.0/access-token/b2b"
	s.Headers = []model.KV{
		{Key: "X-PARTNER-ID", Value: "partner-01", Enabled: true},
		{Key: "x-timestamp", Value: "stale-ts", Enabled: true},
		{Key: "X-Client-Key", Value: "stale-client-key", Enabled: true},
		{Key: "X-SIGNATURE", Value: "stale-sig", Enabled: true},
	}
	s.Auth = model.Auth{
		Type:       model.AuthSNAP,
		Mode:       model.SNAPModeAsymmetric,
		ClientID:   "secret-client-id",
		PrivateKey: "super-secret-private-key",
	}
	s.Body = model.Body{Mode: model.BodyJSON, Raw: `{"grantType":"client_credentials"}`}
	return s
}

func sampleSNAPSymmetric() model.RequestSpec {
	s := model.NewRequestSpec()
	s.Method = "POST"
	s.URL = "https://api.example.com/v1.0/transfer-va/payment"
	s.Headers = []model.KV{
		{Key: "X-EXTERNAL-ID", Value: "ext-999", Enabled: true},
		{Key: "X-Timestamp", Value: "stale-ts", Enabled: true},
		{Key: "authorization", Value: "Bearer stale-token", Enabled: true},
		{Key: "X-Signature", Value: "stale-sig", Enabled: true},
	}
	s.Auth = model.Auth{
		Type:            model.AuthSNAP,
		Mode:            model.SNAPModeSymmetric,
		ClientSecret:    "super-secret-client-secret",
		AccessToken:     "super-secret-access-token",
		TimestampOffset: "-05:00",
	}
	s.Body = model.Body{Mode: model.BodyJSON, Raw: `{"amount":"10000.00"}`}
	return s
}

func TestSNAPCurlExport(t *testing.T) {
	asymOut, err := Export("curl", "Token", sampleSNAPAsymmetric())
	if err != nil {
		t.Fatalf("Export(curl, asymmetric): %v", err)
	}
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		"-H 'X-PARTNER-ID: partner-01'",
		"-H 'X-TIMESTAMP: <YYYY-MM-DDTHH:mm:ss+07:00>'",
		"-H 'X-CLIENT-KEY: <client-id>'",
		"-H 'X-SIGNATURE: <snap-signature>'",
	} {
		if !strings.Contains(asymOut, want) {
			t.Errorf("curl asymmetric missing %q:\n%s", want, asymOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-client-key", "stale-sig", "Authorization", "super-secret-private-key", "secret-client-id"} {
		if strings.Contains(asymOut, unwanted) {
			t.Errorf("curl asymmetric unexpectedly contained %q:\n%s", unwanted, asymOut)
		}
	}
	if kind := importers.Detect(asymOut); kind != importers.KindCurl {
		t.Errorf("Detect(asymOut) = %q, want %q", kind, importers.KindCurl)
	}
	asymBack, err := importers.ParseCurl(asymOut)
	if err != nil {
		t.Fatalf("re-import curl asymmetric failed: %v\n%s", err, asymOut)
	}
	if asymBack.Method != "POST" || asymBack.URL != "https://api.example.com/v1.0/access-token/b2b" ||
		asymBack.Body.Mode != model.BodyJSON || asymBack.Body.Raw != `{"grantType":"client_credentials"}` {
		t.Errorf("re-import curl asymmetric mismatch: %+v", asymBack)
	}
	if asymBack.Auth.Type == model.AuthSNAP {
		t.Errorf("curl asymmetric importer unexpectedly produced snap auth: %+v", asymBack.Auth)
	}
	for k, wantV := range map[string]string{
		"X-PARTNER-ID": "partner-01",
		"X-TIMESTAMP":  "<YYYY-MM-DDTHH:mm:ss+07:00>",
		"X-CLIENT-KEY": "<client-id>",
		"X-SIGNATURE":  "<snap-signature>",
	} {
		if gotV, ok := asymBack.HeaderValue(k); !ok || gotV != wantV {
			t.Errorf("curl asymmetric re-import header %s = (%q, %v), want (%q, true)", k, gotV, ok, wantV)
		}
	}

	symOut, err := Export("curl", "Payment", sampleSNAPSymmetric())
	if err != nil {
		t.Fatalf("Export(curl, symmetric): %v", err)
	}
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		"-H 'X-EXTERNAL-ID: ext-999'",
		"-H 'X-TIMESTAMP: <YYYY-MM-DDTHH:mm:ss-05:00>'",
		"-H 'Authorization: Bearer <access-token>'",
		"-H 'X-SIGNATURE: <snap-signature>'",
	} {
		if !strings.Contains(symOut, want) {
			t.Errorf("curl symmetric missing %q:\n%s", want, symOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-token", "stale-sig", "X-CLIENT-KEY", "super-secret-client-secret", "super-secret-access-token"} {
		if strings.Contains(symOut, unwanted) {
			t.Errorf("curl symmetric unexpectedly contained %q:\n%s", unwanted, symOut)
		}
	}
	if kind := importers.Detect(symOut); kind != importers.KindCurl {
		t.Errorf("Detect(symOut) = %q, want %q", kind, importers.KindCurl)
	}
	symBack, err := importers.ParseCurl(symOut)
	if err != nil {
		t.Fatalf("re-import curl symmetric failed: %v\n%s", err, symOut)
	}
	if symBack.Method != "POST" || symBack.URL != "https://api.example.com/v1.0/transfer-va/payment" ||
		symBack.Body.Mode != model.BodyJSON || symBack.Body.Raw != `{"amount":"10000.00"}` {
		t.Errorf("re-import curl symmetric mismatch: %+v", symBack)
	}
	if symBack.Auth.Type == model.AuthSNAP {
		t.Errorf("curl symmetric importer unexpectedly produced snap auth: %+v", symBack.Auth)
	}
	if symBack.Auth.Type != model.AuthBearer || symBack.Auth.Token != "<access-token>" {
		t.Errorf("curl symmetric re-import auth = %+v, want bearer <access-token>", symBack.Auth)
	}
	for k, wantV := range map[string]string{
		"X-EXTERNAL-ID": "ext-999",
		"X-TIMESTAMP":   "<YYYY-MM-DDTHH:mm:ss-05:00>",
		"X-SIGNATURE":   "<snap-signature>",
	} {
		if gotV, ok := symBack.HeaderValue(k); !ok || gotV != wantV {
			t.Errorf("curl symmetric re-import header %s = (%q, %v), want (%q, true)", k, gotV, ok, wantV)
		}
	}
}

func TestSNAPHTTPFileExport(t *testing.T) {
	asymOut, err := Export("http", "Token", sampleSNAPAsymmetric())
	if err != nil {
		t.Fatalf("Export(http, asymmetric): %v", err)
	}
	for _, want := range []string{
		"### Token",
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		"X-PARTNER-ID: partner-01",
		"X-TIMESTAMP: <YYYY-MM-DDTHH:mm:ss+07:00>",
		"X-CLIENT-KEY: <client-id>",
		"X-SIGNATURE: <snap-signature>",
	} {
		if !strings.Contains(asymOut, want) {
			t.Errorf("http asymmetric missing %q:\n%s", want, asymOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-client-key", "stale-sig", "Authorization", "super-secret-private-key", "secret-client-id"} {
		if strings.Contains(asymOut, unwanted) {
			t.Errorf("http asymmetric unexpectedly contained %q:\n%s", unwanted, asymOut)
		}
	}
	if doc, _, err := importers.ParseHTTPFile("token.http", asymOut); err != nil {
		t.Fatalf("re-import http asymmetric failed: %v\n%s", err, asymOut)
	} else if doc.Requests[0].Spec.Auth.Type == model.AuthSNAP {
		t.Errorf("importer unexpectedly produced snap auth: %+v", doc.Requests[0].Spec.Auth)
	}

	symOut, err := Export("http", "Payment", sampleSNAPSymmetric())
	if err != nil {
		t.Fatalf("Export(http, symmetric): %v", err)
	}
	for _, want := range []string{
		"### Payment",
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		"X-EXTERNAL-ID: ext-999",
		"X-TIMESTAMP: <YYYY-MM-DDTHH:mm:ss-05:00>",
		"Authorization: Bearer <access-token>",
		"X-SIGNATURE: <snap-signature>",
	} {
		if !strings.Contains(symOut, want) {
			t.Errorf("http symmetric missing %q:\n%s", want, symOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-token", "stale-sig", "X-CLIENT-KEY", "super-secret-client-secret", "super-secret-access-token"} {
		if strings.Contains(symOut, unwanted) {
			t.Errorf("http symmetric unexpectedly contained %q:\n%s", unwanted, symOut)
		}
	}
	if doc, _, err := importers.ParseHTTPFile("payment.http", symOut); err != nil {
		t.Fatalf("re-import http symmetric failed: %v\n%s", err, symOut)
	} else if doc.Requests[0].Spec.Auth.Type == model.AuthSNAP {
		t.Errorf("importer unexpectedly produced snap auth: %+v", doc.Requests[0].Spec.Auth)
	}
}

func TestSNAPPythonExport(t *testing.T) {
	asymOut, err := Export("python", "Token", sampleSNAPAsymmetric())
	if err != nil {
		t.Fatalf("Export(python, asymmetric): %v", err)
	}
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		`"X-PARTNER-ID": "partner-01"`,
		`"X-TIMESTAMP": "<YYYY-MM-DDTHH:mm:ss+07:00>"`,
		`"X-CLIENT-KEY": "<client-id>"`,
		`"X-SIGNATURE": "<snap-signature>"`,
	} {
		if !strings.Contains(asymOut, want) {
			t.Errorf("python asymmetric missing %q:\n%s", want, asymOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-client-key", "stale-sig", "Authorization", "super-secret-private-key", "secret-client-id"} {
		if strings.Contains(asymOut, unwanted) {
			t.Errorf("python asymmetric unexpectedly contained %q:\n%s", unwanted, asymOut)
		}
	}

	symOut, err := Export("python", "Payment", sampleSNAPSymmetric())
	if err != nil {
		t.Fatalf("Export(python, symmetric): %v", err)
	}
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		`"X-EXTERNAL-ID": "ext-999"`,
		`"X-TIMESTAMP": "<YYYY-MM-DDTHH:mm:ss-05:00>"`,
		`"Authorization": "Bearer <access-token>"`,
		`"X-SIGNATURE": "<snap-signature>"`,
	} {
		if !strings.Contains(symOut, want) {
			t.Errorf("python symmetric missing %q:\n%s", want, symOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-token", "stale-sig", "X-CLIENT-KEY", "super-secret-client-secret", "super-secret-access-token"} {
		if strings.Contains(symOut, unwanted) {
			t.Errorf("python symmetric unexpectedly contained %q:\n%s", unwanted, symOut)
		}
	}
}

func TestSNAPFetchExport(t *testing.T) {
	asymOut, err := Export("fetch", "Token", sampleSNAPAsymmetric())
	if err != nil {
		t.Fatalf("Export(fetch, asymmetric): %v", err)
	}
	for _, want := range []string{
		"// SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		`"X-PARTNER-ID": "partner-01"`,
		`"X-TIMESTAMP": "<YYYY-MM-DDTHH:mm:ss+07:00>"`,
		`"X-CLIENT-KEY": "<client-id>"`,
		`"X-SIGNATURE": "<snap-signature>"`,
	} {
		if !strings.Contains(asymOut, want) {
			t.Errorf("fetch asymmetric missing %q:\n%s", want, asymOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-client-key", "stale-sig", "Authorization", "super-secret-private-key", "secret-client-id"} {
		if strings.Contains(asymOut, unwanted) {
			t.Errorf("fetch asymmetric unexpectedly contained %q:\n%s", unwanted, asymOut)
		}
	}

	symOut, err := Export("fetch", "Payment", sampleSNAPSymmetric())
	if err != nil {
		t.Fatalf("Export(fetch, symmetric): %v", err)
	}
	for _, want := range []string{
		"// SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		`"X-EXTERNAL-ID": "ext-999"`,
		`"X-TIMESTAMP": "<YYYY-MM-DDTHH:mm:ss-05:00>"`,
		`"Authorization": "Bearer <access-token>"`,
		`"X-SIGNATURE": "<snap-signature>"`,
	} {
		if !strings.Contains(symOut, want) {
			t.Errorf("fetch symmetric missing %q:\n%s", want, symOut)
		}
	}
	for _, unwanted := range []string{"stale-ts", "stale-token", "stale-sig", "X-CLIENT-KEY", "super-secret-client-secret", "super-secret-access-token"} {
		if strings.Contains(symOut, unwanted) {
			t.Errorf("fetch symmetric unexpectedly contained %q:\n%s", unwanted, symOut)
		}
	}
}

func TestSNAPExportDefaultsAndOverrides(t *testing.T) {
	// Direct calls without Normalize(): empty Mode/TimestampOffset default to symmetric +07:00,
	// templated TimestampOffset falls back safely to +07:00, and GET with no body still emits SNAP headers.
	s := model.NewRequestSpec()
	s.Method = "GET"
	s.URL = "https://api.example.com/v1.0/balance-inquiry"
	s.Auth = model.Auth{
		Type:            model.AuthSNAP,
		TimestampOffset: "{{offset}}",
	}
	s.Headers = []model.KV{
		{Key: "X-CLIENT-KEY", Value: "custom-kept-in-symmetric", Enabled: true},
		{Key: "X-Timestamp", Value: "disabled-stale", Enabled: false},
	}

	curlOut := CurlWithProxy(s, &Proxy{URL: "http://127.0.0.1:8080"})
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		"-H 'X-CLIENT-KEY: custom-kept-in-symmetric'",
		"-H 'X-TIMESTAMP: <YYYY-MM-DDTHH:mm:ss+07:00>'",
		"-H 'Authorization: Bearer <access-token>'",
		"-H 'X-SIGNATURE: <snap-signature>'",
		"-x 'http://127.0.0.1:8080'",
	} {
		if !strings.Contains(curlOut, want) {
			t.Errorf("curl defaults missing %q:\n%s", want, curlOut)
		}
	}
	if strings.Contains(curlOut, "disabled-stale") {
		t.Errorf("curl leaked disabled header:\n%s", curlOut)
	}

	httpOut := HTTPFile("Balance", s)
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		"X-CLIENT-KEY: custom-kept-in-symmetric",
		"X-TIMESTAMP: <YYYY-MM-DDTHH:mm:ss+07:00>",
		"Authorization: Bearer <access-token>",
		"X-SIGNATURE: <snap-signature>",
	} {
		if !strings.Contains(httpOut, want) {
			t.Errorf("http defaults missing %q:\n%s", want, httpOut)
		}
	}

	pyOut := Python(s)
	for _, want := range []string{
		"# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		`"X-CLIENT-KEY": "custom-kept-in-symmetric"`,
		`"X-TIMESTAMP": "<YYYY-MM-DDTHH:mm:ss+07:00>"`,
		`"Authorization": "Bearer <access-token>"`,
		`"X-SIGNATURE": "<snap-signature>"`,
	} {
		if !strings.Contains(pyOut, want) {
			t.Errorf("python defaults missing %q:\n%s", want, pyOut)
		}
	}

	jsOut := Fetch(s)
	for _, want := range []string{
		"// SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.",
		`"X-CLIENT-KEY": "custom-kept-in-symmetric"`,
		`"X-TIMESTAMP": "<YYYY-MM-DDTHH:mm:ss+07:00>"`,
		`"Authorization": "Bearer <access-token>"`,
		`"X-SIGNATURE": "<snap-signature>"`,
	} {
		if !strings.Contains(jsOut, want) {
			t.Errorf("fetch defaults missing %q:\n%s", want, jsOut)
		}
	}

	// Asymmetric preserves non-SNAP Authorization header while replacing X-CLIENT-KEY/X-TIMESTAMP/X-SIGNATURE.
	asym := sampleSNAPAsymmetric()
	asym.Headers = append(asym.Headers, model.KV{Key: "Authorization", Value: "Custom auth-value", Enabled: true})
	for _, format := range Formats {
		out, err := Export(format, "Asym", asym)
		if err != nil {
			t.Fatalf("Export(%s): %v", format, err)
		}
		if !strings.Contains(out, "Custom auth-value") {
			t.Errorf("%s asymmetric dropped non-SNAP Authorization header:\n%s", format, out)
		}
		lower := strings.ToLower(out)
		for _, cryptoTerm := range []string{"hmac", "sha256", "sha512", "hashlib", "crypto.subtle", "pkcs"} {
			if strings.Contains(lower, cryptoTerm) {
				t.Errorf("%s unexpectedly contained signing code term %q:\n%s", format, cryptoTerm, out)
			}
		}
	}
}

func TestSNAPExportModeNormalizationAndUnknown(t *testing.T) {
	asym := model.NewRequestSpec()
	asym.Method = "POST"
	asym.URL = "https://api.example.com/token"
	asym.Auth = model.Auth{
		Type: model.AuthSNAP,
		Mode: "  Asymmetric ",
	}
	for _, format := range Formats {
		out, err := Export(format, "Asym", asym)
		if err != nil {
			t.Fatalf("Export(%s, Asymmetric): %v", format, err)
		}
		if !strings.Contains(out, "X-CLIENT-KEY") || !strings.Contains(out, "<client-id>") || strings.Contains(out, "Bearer <access-token>") {
			t.Errorf("Export(%s, mixed-case Asymmetric) wrong headers:\n%s", format, out)
		}
		if !strings.Contains(out, "ReqBox SNAP auth") {
			t.Errorf("Export(%s, mixed-case Asymmetric) missing comment:\n%s", format, out)
		}
	}

	bogus := model.NewRequestSpec()
	bogus.Method = "POST"
	bogus.URL = "https://api.example.com/pay"
	bogus.Auth = model.Auth{
		Type: model.AuthSNAP,
		Mode: "bogus",
	}
	for _, format := range Formats {
		out, err := Export(format, "Bogus", bogus)
		if err != nil {
			t.Fatalf("Export(%s, bogus): %v", format, err)
		}
		for _, unwanted := range []string{"X-TIMESTAMP", "X-SIGNATURE", "X-CLIENT-KEY", "<access-token>", "ReqBox SNAP auth"} {
			if strings.Contains(out, unwanted) {
				t.Errorf("Export(%s, bogus) unexpectedly emitted %q:\n%s", format, unwanted, out)
			}
		}
	}
}
