package importers

import (
	"testing"

	"github.com/matrachma/reqbox/internal/model"
)

func TestParseCurlChromeStyle(t *testing.T) {
	cmd := `curl 'https://api.example.com/v1/users?page=2' \
  -H 'accept: application/json' \
  -H 'authorization: Bearer abc123' \
  -H 'content-type: application/json' \
  --data-raw '{"name":"Ann","tags":["a","b"]}' \
  --compressed`
	s, err := ParseCurl(cmd)
	if err != nil {
		t.Fatal(err)
	}
	if s.Method != "POST" || s.URL != "https://api.example.com/v1/users?page=2" {
		t.Errorf("method/url = %s %s", s.Method, s.URL)
	}
	if s.Body.Mode != model.BodyJSON || s.Body.Raw != `{"name":"Ann","tags":["a","b"]}` {
		t.Errorf("body = %+v", s.Body)
	}
	if s.Auth.Type != model.AuthBearer || s.Auth.Token != "abc123" {
		t.Errorf("auth = %+v", s.Auth)
	}
	if len(s.Headers) != 1 || s.Headers[0].Key != "accept" {
		t.Errorf("headers = %+v", s.Headers)
	}
}

func TestParseCurlFlags(t *testing.T) {
	cases := []struct {
		name  string
		cmd   string
		check func(t *testing.T, s model.RequestSpec)
	}{
		{"get with -G", `curl -G https://x.io/search -d q=hello -d "lang=en"`, func(t *testing.T, s model.RequestSpec) {
			if s.Method != "GET" || s.URL != "https://x.io/search?q=hello&lang=en" || s.Body.Mode != model.BodyNone {
				t.Errorf("got %s %s %+v", s.Method, s.URL, s.Body)
			}
		}},
		{"form data", `curl -X PUT -d 'a=1&b=two%20words' http://x.io`, func(t *testing.T, s model.RequestSpec) {
			if s.Method != "PUT" || s.Body.Mode != model.BodyForm || len(s.Body.Form) != 2 || s.Body.Form[1].Value != "two words" {
				t.Errorf("got %s %+v", s.Method, s.Body)
			}
		}},
		{"multipart", `curl -F name=box -F 'file=@/tmp/photo.png;type=image/png' https://x.io/up`, func(t *testing.T, s model.RequestSpec) {
			mp := s.Body.Multipart
			if s.Method != "POST" || s.Body.Mode != model.BodyMultipart || len(mp) != 2 ||
				mp[1].Type != "file" || mp[1].FileName != "photo.png" || mp[1].ContentType != "image/png" {
				t.Errorf("got %+v", s.Body)
			}
		}},
		{"basic auth insecure combined flags", `curl -sSLk -u admin:s3cret -XDELETE "https://x.io/items/1"`, func(t *testing.T, s model.RequestSpec) {
			if s.Method != "DELETE" || s.Auth.Type != model.AuthBasic || s.Auth.Username != "admin" || s.Auth.Password != "s3cret" ||
				s.Options.VerifySSL || !s.Options.FollowRedirects {
				t.Errorf("got %+v %+v %+v", s.Method, s.Auth, s.Options)
			}
		}},
		{"head", `curl -I example.com`, func(t *testing.T, s model.RequestSpec) {
			if s.Method != "HEAD" || s.URL != "example.com" {
				t.Errorf("got %s %s", s.Method, s.URL)
			}
		}},
		{"raw text body", `curl https://x.io -H "Content-Type: text/xml" --data-binary "<a>1</a>"`, func(t *testing.T, s model.RequestSpec) {
			if s.Body.Mode != model.BodyRaw || s.Body.ContentType != "text/xml" || s.Body.Raw != "<a>1</a>" || len(s.Headers) != 0 {
				t.Errorf("got %+v headers=%+v", s.Body, s.Headers)
			}
		}},
		{"ansi-c quoting and escapes", `curl $'https://x.io/a' -H "X-Q: say \"hi\"" -d $'{"n":"line\\nbreak"}'`, func(t *testing.T, s model.RequestSpec) {
			if s.URL != "https://x.io/a" || s.Headers[0].Value != `say "hi"` || s.Body.Raw != `{"n":"line\nbreak"}` {
				t.Errorf("got url=%s headers=%+v body=%q", s.URL, s.Headers, s.Body.Raw)
			}
		}},
		{"long flags with =", `curl --request=PATCH --url=https://x.io/p --header='X-A: 1' --json '{"a":1}'`, func(t *testing.T, s model.RequestSpec) {
			if s.Method != "PATCH" || s.URL != "https://x.io/p" || s.Body.Mode != model.BodyJSON {
				t.Errorf("got %s %s %+v", s.Method, s.URL, s.Body)
			}
		}},
		{"max-time", `curl -m 2.5 https://x.io`, func(t *testing.T, s model.RequestSpec) {
			if s.Options.TimeoutMs != 2500 {
				t.Errorf("timeout = %d", s.Options.TimeoutMs)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := ParseCurl(c.cmd)
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, s)
		})
	}
}

func TestParseCurlErrors(t *testing.T) {
	for _, bad := range []string{"", "curl", "curl -H 'unterminated", "wget http://x"} {
		if _, err := ParseCurl(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestParseCurlWithProxy(t *testing.T) {
	cases := []struct {
		name      string
		cmd       string
		wantURL   string
		wantProxy string
	}{
		{
			name:      "short -x flag",
			cmd:       `curl 'https://api.example.com/v1' -x 'http://127.0.0.1:8080'`,
			wantURL:   "https://api.example.com/v1",
			wantProxy: "http://127.0.0.1:8080",
		},
		{
			name:      "attached -x flag",
			cmd:       `curl -xhttp://127.0.0.1:8080 https://api.example.com/v1`,
			wantURL:   "https://api.example.com/v1",
			wantProxy: "http://127.0.0.1:8080",
		},
		{
			name:      "long --proxy flag",
			cmd:       `curl --proxy https://proxy.local:8443 https://api.example.com/v1`,
			wantURL:   "https://api.example.com/v1",
			wantProxy: "https://proxy.local:8443",
		},
		{
			name:      "long --proxy= with -U before URL",
			cmd:       `curl --proxy=socks5h://127.0.0.1:1080 -U 'alice:secret' https://api.example.com/v1`,
			wantURL:   "https://api.example.com/v1",
			wantProxy: "socks5h://127.0.0.1:1080",
		},
		{
			name:      "--proxy-user before URL",
			cmd:       `curl -x http://127.0.0.1:8080 --proxy-user bob:pw https://api.example.com/v1`,
			wantURL:   "https://api.example.com/v1",
			wantProxy: "http://127.0.0.1:8080",
		},
		{
			name:      "no proxy flag",
			cmd:       `curl https://api.example.com/v1`,
			wantURL:   "https://api.example.com/v1",
			wantProxy: "",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, proxyURL, err := ParseCurlWithProxy(c.cmd)
			if err != nil {
				t.Fatalf("ParseCurlWithProxy: %v", err)
			}
			if s.URL != c.wantURL {
				t.Errorf("URL = %q, want %q", s.URL, c.wantURL)
			}
			if proxyURL != c.wantProxy {
				t.Errorf("proxyURL = %q, want %q", proxyURL, c.wantProxy)
			}
			if s.Options.Proxy != "" {
				t.Errorf("Options.Proxy = %q, want empty", s.Options.Proxy)
			}
		})
	}
}

func TestParseCurlLeadingCommentsAndPreservedHashes(t *testing.T) {
	cmd := "\n  # leading comment\r\n# second comment\r\n" +
		"curl -X POST 'https://api.example.com/items#section' \\\n" +
		"  -H 'Content-Type: text/plain' \\\n" +
		"  --data-raw 'line1\n# body comment must stay'"
	s, err := ParseCurl(cmd)
	if err != nil {
		t.Fatalf("ParseCurl with leading comments: %v", err)
	}
	if s.Method != "POST" || s.URL != "https://api.example.com/items#section" {
		t.Errorf("method/url = %s %s", s.Method, s.URL)
	}
	if s.Body.Mode != model.BodyRaw || s.Body.Raw != "line1\n# body comment must stay" {
		t.Errorf("body = %+v", s.Body)
	}

	if _, err := ParseCurl("# comment only\n   \n# another"); err == nil {
		t.Error("expected error for comment-only input")
	}
}

func TestDetectLeadingComments(t *testing.T) {
	cases := []struct {
		name    string
		content string
		want    string
	}{
		{
			name:    "snap curl with leading comment",
			content: "# SNAP headers are computed by ReqBox SNAP auth and expire after about 120 s.\ncurl 'https://api.example.com/v1' -H 'X-SIGNATURE: <snap-signature>'",
			want:    KindCurl,
		},
		{
			name:    "multiple leading comments and /usr/bin/curl",
			content: "\n  # comment 1\r\n# comment 2\r\n/usr/bin/curl -X POST https://api.example.com",
			want:    KindCurl,
		},
		{
			name:    "leading comment and curl.exe",
			content: "# windows\ncurl.exe https://api.example.com",
			want:    KindCurl,
		},
		{
			name:    "http file with ### separator and GET",
			content: "### List users\nGET https://api.example.com/users\nAccept: application/json",
			want:    KindHTTPFile,
		},
		{
			name:    "http file with directive comment before request",
			content: "# @no-redirect\nPOST https://api.example.com/users",
			want:    KindHTTPFile,
		},
		{
			name:    "http file with file variable before ###",
			content: "@host = https://api.example.com\n### Get\nGET {{host}}/ping",
			want:    KindHTTPFile,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Detect(tc.content); got != tc.want {
				t.Errorf("Detect(%q) = %q, want %q", tc.content, got, tc.want)
			}
		})
	}
}
