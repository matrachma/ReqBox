package interpolate

import (
	"regexp"
	"testing"

	"github.com/matrachma/reqbox/internal/model"
)

func TestString(t *testing.T) {
	r := New(map[string]string{"host": "api.example.com", "base": "https://{{host}}/v1", "id": "42"})
	cases := map[string]string{
		"{{base}}/users/{{ id }}": "https://api.example.com/v1/users/42",
		"{{missing}}":             "{{missing}}",
		"no vars":                 "no vars",
		"{{host}}{{host}}":        "api.example.comapi.example.com",
	}
	for in, want := range cases {
		if got := r.String(in); got != want {
			t.Errorf("String(%q) = %q, want %q", in, got, want)
		}
	}
	if got := r.String("{{$uuid}}"); !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(got) {
		t.Errorf("uuid = %q", got)
	}
	if u := r.Unresolved("{{a}} {{host}} {{b}} {{a}}"); len(u) != 2 || u[0] != "a" || u[1] != "b" {
		t.Errorf("unresolved = %v", u)
	}
}

func TestSelfReferenceTerminates(t *testing.T) {
	r := New(map[string]string{"a": "{{a}}x"})
	_ = r.String("{{a}}") // must not loop forever
}

func TestSpec(t *testing.T) {
	r := New(map[string]string{"tok": "secret", "h": "X-Id"})
	spec := model.NewRequestSpec()
	spec.URL = "http://x/{{tok}}"
	spec.Headers = []model.KV{{Key: "{{h}}", Value: "{{tok}}", Enabled: true}}
	spec.Auth = model.Auth{Type: model.AuthBearer, Token: "{{tok}}"}
	spec.Body = model.Body{Mode: model.BodyJSON, Raw: `{"t":"{{tok}}"}`}
	out := r.Spec(spec)
	if out.URL != "http://x/secret" || out.Headers[0].Key != "X-Id" || out.Auth.Token != "secret" || out.Body.Raw != `{"t":"secret"}` {
		t.Fatalf("bad resolve: %+v", out)
	}
	if spec.Headers[0].Key != "{{h}}" {
		t.Fatal("original spec mutated")
	}
}
