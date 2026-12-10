package jsonpath

import (
	"encoding/json"
	"strings"
	"testing"
)

const store = `{
  "access_token": "abc.def",
  "expires_in": 3600,
  "store": {
    "book": [
      {"category": "reference", "author": "Nigel Rees", "title": "Sayings", "price": 8.95},
      {"category": "fiction", "author": "Evelyn Waugh", "title": "Sword", "price": 12.99},
      {"category": "fiction", "author": "Herman Melville", "title": "Moby Dick", "isbn": "0-553", "price": 8.99},
      {"category": "fiction", "author": "J. R. R. Tolkien", "title": "LOTR", "isbn": "0-395", "price": 22.99}
    ],
    "bicycle": {"color": "red", "price": 19.95},
    "weird key": {"x-y": true}
  }
}`

func doc(t *testing.T) any {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(store))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func formatAll(vs []any) string {
	parts := make([]string, len(vs))
	for i, v := range vs {
		parts[i] = Format(v)
	}
	return strings.Join(parts, "|")
}

func TestQuery(t *testing.T) {
	d := doc(t)
	cases := []struct{ path, want string }{
		{"$.access_token", "abc.def"},
		{"access_token", "abc.def"},
		{"$.expires_in", "3600"},
		{"$.store.book[0].author", "Nigel Rees"},
		{"$['store']['book'][-1].title", "LOTR"},
		{"$.store.book[*].price", "8.95|12.99|8.99|22.99"},
		{"$.store.book[1:3].title", "Sword|Moby Dick"},
		{"$.store.book[::-2].title", "LOTR|Sword"},
		{"$.store.book[0,2].title", "Sayings|Moby Dick"},
		{"$..author", "Nigel Rees|Evelyn Waugh|Herman Melville|J. R. R. Tolkien"},
		{"$.store.book[?(@.price < 10)].title", "Sayings|Moby Dick"},
		{"$.store.book[?(@.isbn)].title", "Moby Dick|LOTR"},
		{"$.store.book[?(!@.isbn)].title", "Sayings|Sword"},
		{"$.store.book[?(@.category == 'fiction' && @.price > 20)].author", "J. R. R. Tolkien"},
		{"$.store.book[?(@.price > 20 || @.category == \"reference\")].title", "Sayings|LOTR"},
		{"$.store['weird key']['x-y']", "true"},
		{"$.store.bicycle", `{"color":"red","price":19.95}`},
		{"$.nope", ""},
		{"$.store.book[10]", ""},
	}
	for _, c := range cases {
		got, err := Query(d, c.path)
		if err != nil {
			t.Errorf("%s: %v", c.path, err)
			continue
		}
		if g := formatAll(got); g != c.want {
			t.Errorf("%s = %q, want %q", c.path, g, c.want)
		}
	}
}

func TestCompileErrors(t *testing.T) {
	for _, bad := range []string{"", "$[", "$.a[?(@.x ==)]", "$['unterminated]", "$.a[x]"} {
		if _, err := Compile(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestFormatMember(t *testing.T) {
	cases := []struct {
		parent, key, want string
	}{
		{"$", "access_token", "$.access_token"},
		{"$.nested", "$id-1", "$.nested.$id-1"},
		{"$.store", "weird key", "$.store['weird key']"},
		{"$", "quote'key", `$['quote\'key']`},
		{"$", `back\slash`, `$['back\\slash']`},
		{"$", "line\nbreak\tcol\r", `$['line\nbreak\tcol\r']`},
	}
	for _, tc := range cases {
		if got := FormatMember(tc.parent, tc.key); got != tc.want {
			t.Errorf("FormatMember(%q, %q) = %q, want %q", tc.parent, tc.key, got, tc.want)
		}
	}

	d := doc(t)
	path := FormatMember(FormatMember(FormatMember("$", "store"), "weird key"), "x-y")
	if path != "$.store['weird key'].x-y" {
		t.Fatalf("built path = %q", path)
	}
	got, err := Query(d, path)
	if err != nil {
		t.Fatalf("Query(%q): %v", path, err)
	}
	if formatAll(got) != "true" {
		t.Fatalf("Query(%q) = %v, want true", path, got)
	}
}
