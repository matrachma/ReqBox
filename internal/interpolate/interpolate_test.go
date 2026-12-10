package interpolate

import (
	"regexp"
	"testing"
	"time"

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

func TestDynamicVariableMemoization(t *testing.T) {
	uuidRe := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

	r1 := New(nil)
	first := r1.String("{{$uuid}}")
	if !uuidRe.MatchString(first) {
		t.Fatalf("first uuid = %q, want valid v4 UUID", first)
	}
	if second := r1.String("{{$uuid}}"); second != first {
		t.Fatalf("second String call gave %q, want same %q", second, first)
	}

	spec := model.NewRequestSpec()
	spec.Headers = []model.KV{{Key: "X-Req-Id", Value: "{{$uuid}}", Enabled: true}}
	spec.Body = model.Body{Mode: model.BodyJSON, Raw: `{"id":"{{$uuid}}","rand":"{{$randomInt}}"}`}
	resolved := r1.Spec(spec)
	if resolved.Headers[0].Value != first {
		t.Fatalf("header uuid = %q, want %q", resolved.Headers[0].Value, first)
	}
	wantBody := `{"id":"` + first + `","rand":"` + r1.String("{{$randomInt}}") + `"}`
	if resolved.Body.Raw != wantBody {
		t.Fatalf("body = %q, want %q", resolved.Body.Raw, wantBody)
	}

	// Distinct dynamic names have distinct memo entries; a fresh resolver generates a new UUID.
	if guid := r1.String("{{$guid}}"); !uuidRe.MatchString(guid) || guid == first {
		t.Fatalf("guid = %q, want distinct v4 UUID from %q", guid, first)
	}
	r2 := New(nil)
	if third := r2.String("{{$uuid}}"); !uuidRe.MatchString(third) || third == first {
		t.Fatalf("new resolver uuid = %q, want distinct v4 UUID from %q", third, first)
	}

	// Explicit user variable takes precedence over dynamic variable.
	rOverride := New(map[string]string{"$uuid": "fixed-override"})
	if got := rOverride.String("{{$uuid}}-{{$uuid}}"); got != "fixed-override-fixed-override" {
		t.Fatalf("override = %q, want fixed-override-fixed-override", got)
	}
}

func TestRandomDigits(t *testing.T) {
	isDigits := func(s string, wantLen int) bool {
		if len(s) != wantLen {
			return false
		}
		for i := 0; i < len(s); i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return true
	}

	r1 := New(nil)
	d20 := r1.String("{{$randomDigits:20}}")
	if !isDigits(d20, 20) {
		t.Fatalf("$randomDigits:20 = %q, want 20 ASCII digits", d20)
	}
	if d20Again := r1.String("{{$randomDigits:20}}"); d20Again != d20 {
		t.Fatalf("second $randomDigits:20 = %q, want memoised %q", d20Again, d20)
	}

	// Distinct argument is memoised separately.
	d10 := r1.String("{{$randomDigits:10}}")
	if !isDigits(d10, 10) {
		t.Fatalf("$randomDigits:10 = %q, want 10 ASCII digits", d10)
	}
	if d10Again := r1.String("{{$randomDigits:10}}"); d10Again != d10 {
		t.Fatalf("second $randomDigits:10 = %q, want memoised %q", d10Again, d10)
	}
	if d10 == d20 {
		t.Fatalf("$randomDigits:10 and $randomDigits:20 unexpectedly equal: %q", d10)
	}

	// Fresh resolver yields a new value.
	r2 := New(nil)
	if d20Fresh := r2.String("{{$randomDigits:20}}"); !isDigits(d20Fresh, 20) || d20Fresh == d20 {
		t.Fatalf("fresh $randomDigits:20 = %q, want new 20-digit string != %q", d20Fresh, d20)
	}

	// Clamping to 64 (including boundary, above-max, and integer-overflow digit strings).
	for _, expr := range []string{
		"{{$randomDigits:64}}",
		"{{$randomDigits:65}}",
		"{{$randomDigits:100}}",
		"{{$randomDigits:99999999999999999999999999999999}}",
	} {
		got := r1.String(expr)
		if !isDigits(got, 64) {
			t.Fatalf("%s = %q (len %d), want 64 ASCII digits", expr, got, len(got))
		}
	}

	// Leading zeros are preserved (length stays exact and '0' appears naturally).
	sawZero := false
	for i := 0; i < 200; i++ {
		got := New(nil).String("{{$randomDigits:1}}")
		if !isDigits(got, 1) {
			t.Fatalf("sample %d: $randomDigits:1 = %q, want 1 digit", i, got)
		}
		if got == "0" {
			sawZero = true
		}
	}
	if !sawZero {
		t.Fatal("never observed '0' across 200 samples of $randomDigits:1")
	}

	// Invalid or missing N remains unresolved.
	invalid := []string{
		"$randomDigits",
		"$randomDigits:",
		"$randomDigits:0",
		"$randomDigits:00",
		"$randomDigits:-5",
		"$randomDigits:+5",
		"$randomDigits:abc",
		"$randomDigits: 5",
	}
	for _, name := range invalid {
		in := "{{" + name + "}}"
		if got := r1.String(in); got != in {
			t.Errorf("String(%q) = %q, want unresolved %q", in, got, in)
		}
		if u := r1.Unresolved(in); len(u) != 1 || u[0] != name {
			t.Errorf("Unresolved(%q) = %v, want [%q]", in, u, name)
		}
	}

	// Explicit override wins.
	rOverride := New(map[string]string{"$randomDigits:4": "0042"})
	if got := rOverride.String("{{$randomDigits:4}}"); got != "0042" {
		t.Fatalf("override = %q, want 0042", got)
	}
}

func TestNewWithClock(t *testing.T) {
	// 2026-05-01T12:30:45+07:00 == 2026-05-01T05:30:45Z == 1777613445
	cur := time.Date(2026, 5, 1, 12, 30, 45, 0, time.FixedZone("WIB", 7*3600))
	r := NewWithClock(nil, func() time.Time { return cur })

	if got := r.String("{{$timestamp}}"); got != "1777613445" {
		t.Fatalf("$timestamp = %q, want 1777613445", got)
	}
	if got := r.String("{{$isoTimestamp}}"); got != "2026-05-01T05:30:45Z" {
		t.Fatalf("$isoTimestamp = %q, want 2026-05-01T05:30:45Z", got)
	}

	// Advancing clock does not change memoised values on the same resolver.
	cur = cur.Add(10 * time.Second)
	if got := r.String("{{$timestamp}} {{$isoTimestamp}}"); got != "1777613445 2026-05-01T05:30:45Z" {
		t.Fatalf("after advance same resolver = %q, want pinned values", got)
	}

	// A new resolver picks up the advanced clock.
	r2 := NewWithClock(nil, func() time.Time { return cur })
	if got := r2.String("{{$timestamp}} {{$isoTimestamp}}"); got != "1777613455 2026-05-01T05:30:55Z" {
		t.Fatalf("new resolver = %q, want 1777613455 2026-05-01T05:30:55Z", got)
	}

	// Nil clock falls back to time.Now safely.
	rNil := NewWithClock(nil, nil)
	if got := rNil.String("{{$isoTimestamp}}"); got == "" || got == "{{$isoTimestamp}}" {
		t.Fatalf("nil clock $isoTimestamp = %q", got)
	}
}
