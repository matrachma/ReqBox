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
