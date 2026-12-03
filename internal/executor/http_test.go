package executor

import (
	"compress/gzip"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/matrachma/reqbox/internal/model"
)

func newSpec(method, url string) model.RequestSpec {
	s := model.NewRequestSpec()
	s.Method = method
	s.URL = url
	return s
}

func run(t *testing.T, spec model.RequestSpec) *Response {
	t.Helper()
	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(nil))
	resp, err := reg.Execute(context.Background(), &Request{Spec: spec})
	if err != nil {
		t.Fatalf("execute: %v", err)
	}
	return resp
}

func TestExecuteBasics(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/echo?from=redirect", http.StatusFound)
			return
		case "/gzip":
			w.Header().Set("Content-Encoding", "gzip")
			gz := gzip.NewWriter(w)
			gz.Write([]byte(`{"zipped":true}`))
			gz.Close()
			return
		}
		u, p, _ := r.BasicAuth()
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Add("X-Multi", "a")
		w.Header().Add("X-Multi", "b")
		io.WriteString(w, strings.Join([]string{r.Method, r.URL.RawQuery, r.Header.Get("Content-Type"), r.Header.Get("X-Key"), u + ":" + p, string(body)}, "\n"))
	}))
	defer srv.Close()

	// SSL verification must fail against the self-signed test cert.
	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(nil))
	if _, err := reg.Execute(context.Background(), &Request{Spec: newSpec("GET", srv.URL+"/echo")}); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("expected certificate error, got %v", err)
	}

	spec := newSpec("POST", srv.URL+"/echo?q=a b&x=%20")
	spec.Options.VerifySSL = false
	spec.Auth = model.Auth{Type: model.AuthBasic, Username: "u", Password: "p"}
	spec.Headers = []model.KV{{Key: "X-Key", Value: "k", Enabled: true}, {Key: "X-Off", Value: "no", Enabled: false}}
	spec.Body = model.Body{Mode: model.BodyJSON, Raw: `{"a":1}`}
	resp := run(t, spec)
	lines := strings.Split(resp.Body, "\n")
	want := []string{"POST", "q=a%20b&x=%20", "application/json", "k", "u:p", `{"a":1}`}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("line %d = %q, want %q", i, lines[i], w)
		}
	}
	if resp.Status != 200 || resp.TLSVersion == "" || resp.Timings.TLS <= 0 || resp.Timings.Total <= 0 {
		t.Errorf("bad response meta: %+v", resp)
	}
	if v, _ := resp.HeaderValue("x-multi"); v != "a" || len(resp.Headers) < 3 {
		t.Errorf("headers = %+v", resp.Headers)
	}

	// Form body + API key in query.
	spec = newSpec("PUT", srv.URL+"/echo")
	spec.Options.VerifySSL = false
	spec.Auth = model.Auth{Type: model.AuthAPIKey, Key: "api_key", Value: "s e", In: "query"}
	spec.Body = model.Body{Mode: model.BodyForm, Form: []model.KV{{Key: "a", Value: "1&2", Enabled: true}, {Key: "b", Value: "x", Enabled: false}}}
	lines = strings.Split(run(t, spec).Body, "\n")
	if lines[1] != "api_key=s+e" || lines[2] != "application/x-www-form-urlencoded" || lines[5] != "a=1%262" {
		t.Errorf("form/apikey: %q", lines)
	}

	// Multipart with a file part.
	spec = newSpec("POST", srv.URL+"/echo")
	spec.Options.VerifySSL = false
	spec.Body = model.Body{Mode: model.BodyMultipart, Multipart: []model.MultipartField{
		{Key: "name", Value: "box", Type: "text", Enabled: true},
		{Key: "file", Value: base64.StdEncoding.EncodeToString([]byte("FILEDATA")), Type: "file", FileName: "a.txt", Enabled: true},
	}}
	body := run(t, spec).Body
	if !strings.Contains(body, "multipart/form-data; boundary=") || !strings.Contains(body, "FILEDATA") || !strings.Contains(body, `filename="a.txt"`) {
		t.Errorf("multipart body: %s", body)
	}

	// Redirects followed / not followed.
	spec = newSpec("GET", srv.URL+"/redirect")
	spec.Options.VerifySSL = false
	resp = run(t, spec)
	if resp.Redirects != 1 || !strings.Contains(resp.URL, "from=redirect") {
		t.Errorf("follow: redirects=%d url=%s", resp.Redirects, resp.URL)
	}
	spec.Options.FollowRedirects = false
	if resp = run(t, spec); resp.Status != 302 {
		t.Errorf("no-follow status = %d", resp.Status)
	}

	// Gzip with explicit Accept-Encoding is decoded.
	spec = newSpec("GET", srv.URL+"/gzip")
	spec.Options.VerifySSL = false
	spec.Headers = []model.KV{{Key: "Accept-Encoding", Value: "gzip", Enabled: true}}
	if resp = run(t, spec); resp.Body != `{"zipped":true}` {
		t.Errorf("gzip body = %q", resp.Body)
	}
}

func TestTimeoutAndErrors(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-block
	}))
	defer srv.Close()
	defer close(block)
	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(nil))
	spec := newSpec("GET", srv.URL)
	spec.Options.TimeoutMs = 100
	if _, err := reg.Execute(context.Background(), &Request{Spec: spec}); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("expected timeout, got %v", err)
	}
	if _, err := reg.Execute(context.Background(), &Request{Spec: newSpec("GET", "ftp://x")}); err == nil {
		t.Fatal("expected unsupported scheme")
	}
}

func TestNormalizeURL(t *testing.T) {
	cases := map[string]string{
		"example.com":            "http://example.com",
		" https://a.b/c ":        "https://a.b/c",
		"localhost:3000/x?y=://": "http://localhost:3000/x?y=://",
	}
	for in, want := range cases {
		if got := NormalizeURL(in); got != want {
			t.Errorf("NormalizeURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExecuteProxyModes(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "target-ok:"+r.URL.Path)
	}))
	defer target.Close()

	var seenProxyAuth string
	var proxyHits int
	reject407 := false
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits++
		seenProxyAuth = r.Header.Get("Proxy-Authorization")
		if reject407 {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		dest := r.RequestURI
		if r.URL.Host == "proxy-target.test" {
			dest = target.URL + r.URL.RequestURI()
		}
		outReq, err := http.NewRequestWithContext(r.Context(), r.Method, dest, r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		resp, err := http.DefaultTransport.RoundTrip(outReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		io.Copy(w, resp.Body)
	}))
	defer proxy.Close()

	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(nil))

	proxyU, _ := url.Parse(proxy.URL)
	proxyU.User = url.UserPassword("alice", "s3cr3t")

	// Explicit ProxyURL sends credentials and relays through proxy.
	resp, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL+"/hello"),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyU,
	})
	if err != nil {
		t.Fatalf("explicit proxy: %v", err)
	}
	if resp.Body != "target-ok:/hello" || proxyHits != 1 {
		t.Fatalf("unexpected response/hits: body=%q hits=%d", resp.Body, proxyHits)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cr3t"))
	if seenProxyAuth != wantAuth {
		t.Fatalf("Proxy-Authorization = %q, want %q", seenProxyAuth, wantAuth)
	}

	// 407 from proxy is returned as an error.
	reject407 = true
	if _, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL+"/hello"),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyU,
	}); err == nil || !strings.Contains(err.Error(), "407") {
		t.Fatalf("expected 407 error, got %v", err)
	}
	reject407 = false

	// Direct bypasses HTTP_PROXY env var; Env uses HTTP_PROXY (non-loopback target).
	t.Setenv("HTTP_PROXY", proxy.URL)
	t.Setenv("NO_PROXY", "")
	before := proxyHits
	resp, err = reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL+"/direct"),
		ProxyMode: ProxyDirect,
	})
	if err != nil {
		t.Fatalf("direct: %v", err)
	}
	if resp.Body != "target-ok:/direct" || proxyHits != before {
		t.Fatalf("direct should bypass env proxy: hits %d -> %d", before, proxyHits)
	}
	// Also verify Direct bypasses HTTP_PROXY even for a non-loopback host.
	_, _ = reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", "http://proxy-target.test/direct"),
		ProxyMode: ProxyDirect,
	})
	if proxyHits != before {
		t.Fatalf("direct non-loopback hit env proxy: hits %d -> %d", before, proxyHits)
	}

	resp, err = reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", "http://proxy-target.test/env"),
		ProxyMode: ProxyEnv,
	})
	if err != nil {
		t.Fatalf("env: %v", err)
	}
	if resp.Body != "target-ok:/env" || proxyHits != before+1 {
		t.Fatalf("env should hit proxy: body=%q hits %d -> %d", resp.Body, before, proxyHits)
	}
}
