package executor

import (
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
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

type socks5Record struct {
	methods  []byte
	username string
	password string
	atyp     byte
	dstAddr  string
	dstPort  uint16
}

type fakeSOCKS5Server struct {
	ln           net.Listener
	mu           sync.Mutex
	records      []socks5Record
	requireUser  string
	requirePass  string
	connectReply byte
	badGreeting  bool
	dialOverride string
}

func startFakeSOCKS5Server(t *testing.T) *fakeSOCKS5Server {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake socks5: %v", err)
	}
	s := &fakeSOCKS5Server{ln: ln}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(c)
		}
	}()
	return s
}

func (s *fakeSOCKS5Server) addr() string { return s.ln.Addr().String() }

func (s *fakeSOCKS5Server) lastRecord() (socks5Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.records) == 0 {
		return socks5Record{}, false
	}
	return s.records[len(s.records)-1], true
}

func (s *fakeSOCKS5Server) handle(c net.Conn) {
	defer c.Close()

	var hdr [2]byte
	if _, err := io.ReadFull(c, hdr[:]); err != nil || hdr[0] != 0x05 {
		return
	}
	methods := make([]byte, hdr[1])
	if _, err := io.ReadFull(c, methods); err != nil {
		return
	}

	s.mu.Lock()
	reqUser, reqPass := s.requireUser, s.requirePass
	badGreeting := s.badGreeting
	replyCode := s.connectReply
	dialOverride := s.dialOverride
	s.mu.Unlock()

	if badGreeting {
		_, _ = c.Write([]byte{0x04, 0x00})
		return
	}

	rec := socks5Record{methods: append([]byte(nil), methods...)}
	hasMethod := func(m byte) bool {
		for _, cand := range methods {
			if cand == m {
				return true
			}
		}
		return false
	}

	if reqUser != "" || reqPass != "" {
		if !hasMethod(0x02) {
			_, _ = c.Write([]byte{0x05, 0xFF})
			return
		}
		_, _ = c.Write([]byte{0x05, 0x02})

		var authHdr [2]byte
		if _, err := io.ReadFull(c, authHdr[:]); err != nil || authHdr[0] != 0x01 {
			return
		}
		ubuf := make([]byte, authHdr[1])
		if _, err := io.ReadFull(c, ubuf); err != nil {
			return
		}
		var plen [1]byte
		if _, err := io.ReadFull(c, plen[:]); err != nil {
			return
		}
		pbuf := make([]byte, plen[0])
		if _, err := io.ReadFull(c, pbuf); err != nil {
			return
		}
		rec.username = string(ubuf)
		rec.password = string(pbuf)
		if rec.username != reqUser || rec.password != reqPass {
			_, _ = c.Write([]byte{0x01, 0x01})
			s.mu.Lock()
			s.records = append(s.records, rec)
			s.mu.Unlock()
			return
		}
		_, _ = c.Write([]byte{0x01, 0x00})
	} else {
		if !hasMethod(0x00) {
			_, _ = c.Write([]byte{0x05, 0xFF})
			return
		}
		_, _ = c.Write([]byte{0x05, 0x00})
	}

	var reqHdr [4]byte
	if _, err := io.ReadFull(c, reqHdr[:]); err != nil || reqHdr[0] != 0x05 || reqHdr[1] != 0x01 {
		return
	}
	rec.atyp = reqHdr[3]
	switch rec.atyp {
	case 0x01:
		var ip [4]byte
		if _, err := io.ReadFull(c, ip[:]); err != nil {
			return
		}
		rec.dstAddr = net.IP(ip[:]).String()
	case 0x03:
		var l [1]byte
		if _, err := io.ReadFull(c, l[:]); err != nil {
			return
		}
		dom := make([]byte, l[0])
		if _, err := io.ReadFull(c, dom); err != nil {
			return
		}
		rec.dstAddr = string(dom)
	case 0x04:
		var ip [16]byte
		if _, err := io.ReadFull(c, ip[:]); err != nil {
			return
		}
		rec.dstAddr = net.IP(ip[:]).String()
	default:
		return
	}
	var portBuf [2]byte
	if _, err := io.ReadFull(c, portBuf[:]); err != nil {
		return
	}
	rec.dstPort = binary.BigEndian.Uint16(portBuf[:])

	s.mu.Lock()
	s.records = append(s.records, rec)
	s.mu.Unlock()

	if replyCode != 0 {
		_, _ = c.Write([]byte{0x05, replyCode, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}

	targetAddr := net.JoinHostPort(rec.dstAddr, strconv.Itoa(int(rec.dstPort)))
	if dialOverride != "" {
		targetAddr = dialOverride
	}
	up, err := net.Dial("tcp", targetAddr)
	if err != nil {
		_, _ = c.Write([]byte{0x05, 0x05, 0x00, 0x01, 0, 0, 0, 0, 0, 0})
		return
	}
	defer up.Close()

	_, _ = c.Write([]byte{0x05, 0x00, 0x00, 0x01, 127, 0, 0, 1, 0, 0})
	errCh := make(chan error, 2)
	go func() {
		_, err := io.Copy(up, c)
		errCh <- err
	}()
	go func() {
		_, err := io.Copy(c, up)
		errCh <- err
	}()
	<-errCh
}

// startFakeDNS starts a minimal UDP DNS server answering A queries with answerIP
// (and empty NODATA for AAAA) while recording all queried domain names.
func startFakeDNS(t *testing.T, answerIP net.IP) (*net.Resolver, *[]string) {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen fake dns: %v", err)
	}
	t.Cleanup(func() { pc.Close() })

	var mu sync.Mutex
	var queries []string
	go func() {
		buf := make([]byte, 512)
		for {
			n, addr, err := pc.ReadFrom(buf)
			if err != nil {
				return
			}
			if n < 12 {
				continue
			}
			pkt := buf[:n]
			// Parse QNAME starting at byte 12.
			pos := 12
			var labels []string
			for pos < n {
				l := int(pkt[pos])
				pos++
				if l == 0 {
					break
				}
				if pos+l > n {
					break
				}
				labels = append(labels, string(pkt[pos:pos+l]))
				pos += l
			}
			if pos+4 > n {
				continue
			}
			qtype := binary.BigEndian.Uint16(pkt[pos : pos+2])
			qEnd := pos + 4

			mu.Lock()
			queries = append(queries, strings.Join(labels, "."))
			mu.Unlock()

			resp := make([]byte, 0, qEnd+16)
			resp = append(resp, pkt[:qEnd]...)
			resp[2] = 0x81 // QR=1, RD=1
			resp[3] = 0x80 // RA=1, RCODE=0
			binary.BigEndian.PutUint16(resp[4:6], 1)
			binary.BigEndian.PutUint16(resp[8:12], 0)
			if qtype == 1 && answerIP.To4() != nil {
				binary.BigEndian.PutUint16(resp[6:8], 1) // ANCOUNT=1
				resp = append(resp,
					0xC0, 0x0C, // pointer to QNAME at offset 12
					0x00, 0x01, // TYPE A
					0x00, 0x01, // CLASS IN
					0x00, 0x00, 0x00, 0x3C, // TTL 60s
					0x00, 0x04, // RDLENGTH 4
				)
				resp = append(resp, answerIP.To4()...)
			} else {
				binary.BigEndian.PutUint16(resp[6:8], 0) // ANCOUNT=0 (NODATA)
			}
			_, _ = pc.WriteTo(resp, addr)
		}
	}()

	dnsAddr := pc.LocalAddr().String()
	res := &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "udp", dnsAddr)
		},
	}
	return res, &queries
}

func TestExecuteSOCKS5LocalResolution(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "ok host=%s path=%s", r.Host, r.URL.Path)
	}))
	defer target.Close()

	targetU, _ := url.Parse(target.URL)
	_, targetPort, _ := net.SplitHostPort(targetU.Host)

	socks := startFakeSOCKS5Server(t)
	res, queries := startFakeDNS(t, net.ParseIP("127.0.0.1"))

	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(res))

	proxyU, _ := url.Parse("socks5://" + socks.addr())
	resp, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", fmt.Sprintf("http://local-dns.test:%s/ping", targetPort)),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyU,
	})
	if err != nil {
		t.Fatalf("socks5 execute: %v", err)
	}
	if resp.Body != fmt.Sprintf("ok host=local-dns.test:%s path=/ping", targetPort) {
		t.Fatalf("unexpected body: %q", resp.Body)
	}
	if len(*queries) == 0 {
		t.Fatalf("expected local DNS query for socks5://, got none")
	}
	rec, ok := socks.lastRecord()
	if !ok {
		t.Fatalf("expected SOCKS5 connection record")
	}
	if rec.atyp != 0x01 || rec.dstAddr != "127.0.0.1" {
		t.Fatalf("socks5 should send resolved IPv4 ATYP=0x01 (127.0.0.1), got atyp=0x%02x dst=%q", rec.atyp, rec.dstAddr)
	}
}

func TestExecuteSOCKS5hRemoteDNS(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "ok host=%s path=%s", r.Host, r.URL.Path)
	}))
	defer target.Close()

	targetU, _ := url.Parse(target.URL)
	_, targetPort, _ := net.SplitHostPort(targetU.Host)

	socks := startFakeSOCKS5Server(t)
	socks.dialOverride = targetU.Host

	res, queries := startFakeDNS(t, net.ParseIP("127.0.0.1"))
	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(res))

	proxyU, _ := url.Parse("socks5h://" + socks.addr())
	resp, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", fmt.Sprintf("http://tunnel-only.onion:%s/secret", targetPort)),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyU,
	})
	if err != nil {
		t.Fatalf("socks5h execute: %v", err)
	}
	if resp.Body != fmt.Sprintf("ok host=tunnel-only.onion:%s path=/secret", targetPort) {
		t.Fatalf("unexpected body: %q", resp.Body)
	}
	if len(*queries) != 0 {
		t.Fatalf("socks5h must not query local DNS, got queries: %v", *queries)
	}
	rec, ok := socks.lastRecord()
	if !ok {
		t.Fatalf("expected SOCKS5 connection record")
	}
	if rec.atyp != 0x03 || rec.dstAddr != "tunnel-only.onion" {
		t.Fatalf("socks5h should send domain ATYP=0x03 (tunnel-only.onion), got atyp=0x%02x dst=%q", rec.atyp, rec.dstAddr)
	}

	// IP literal targets still send IP ATYP directly without DNS lookup.
	resp, err = reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL+"/literal"),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyU,
	})
	if err != nil {
		t.Fatalf("socks5h ip literal: %v", err)
	}
	if !strings.Contains(resp.Body, "path=/literal") || len(*queries) != 0 {
		t.Fatalf("unexpected ip literal result: body=%q queries=%v", resp.Body, *queries)
	}
	rec, _ = socks.lastRecord()
	if rec.atyp != 0x01 || rec.dstAddr != "127.0.0.1" {
		t.Fatalf("ip literal should send ATYP=0x01, got atyp=0x%02x dst=%q", rec.atyp, rec.dstAddr)
	}

	// HTTPS through socks5h preserves TLS handshake and ServerName.
	tlsTarget := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "tls sni=%s host=%s", r.TLS.ServerName, r.Host)
	}))
	defer tlsTarget.Close()
	tlsU, _ := url.Parse(tlsTarget.URL)
	_, tlsPort, _ := net.SplitHostPort(tlsU.Host)
	socks.mu.Lock()
	socks.dialOverride = tlsU.Host
	socks.mu.Unlock()

	tlsSpec := newSpec("GET", fmt.Sprintf("https://tunnel-tls.onion:%s/", tlsPort))
	tlsSpec.Options.VerifySSL = false
	resp, err = reg.Execute(context.Background(), &Request{
		Spec:      tlsSpec,
		ProxyMode: ProxyURL,
		ProxyURL:  proxyU,
	})
	if err != nil {
		t.Fatalf("https over socks5h: %v", err)
	}
	if resp.Body != fmt.Sprintf("tls sni=tunnel-tls.onion host=tunnel-tls.onion:%s", tlsPort) {
		t.Fatalf("unexpected tls body: %q", resp.Body)
	}
}

func TestExecuteSOCKS5AuthAndErrors(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "auth-ok")
	}))
	defer target.Close()

	socks := startFakeSOCKS5Server(t)
	socks.mu.Lock()
	socks.requireUser = "alice"
	socks.requirePass = "s3cr3t"
	socks.mu.Unlock()

	reg := NewRegistry()
	reg.Register(NewHTTPExecutor(nil))

	// Valid username/password succeeds.
	proxyAuth, _ := url.Parse("socks5://" + socks.addr())
	proxyAuth.User = url.UserPassword("alice", "s3cr3t")
	resp, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyAuth,
	})
	if err != nil {
		t.Fatalf("socks5 valid auth: %v", err)
	}
	if resp.Body != "auth-ok" {
		t.Fatalf("unexpected body: %q", resp.Body)
	}
	rec, _ := socks.lastRecord()
	if rec.username != "alice" || rec.password != "s3cr3t" {
		t.Fatalf("recorded auth = %q:%q, want alice:s3cr3t", rec.username, rec.password)
	}

	// Wrong password fails.
	proxyBadAuth, _ := url.Parse("socks5://" + socks.addr())
	proxyBadAuth.User = url.UserPassword("alice", "wrong")
	if _, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyBadAuth,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "auth") {
		t.Fatalf("expected auth error for bad password, got %v", err)
	}

	// Missing credentials when proxy requires auth fails.
	proxyNoAuth, _ := url.Parse("socks5://" + socks.addr())
	if _, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyNoAuth,
	}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "auth") {
		t.Fatalf("expected auth error when credentials omitted, got %v", err)
	}

	// CONNECT failure reply (0x05 connection refused) returns clean error.
	socks.mu.Lock()
	socks.requireUser = ""
	socks.requirePass = ""
	socks.connectReply = 0x05
	socks.mu.Unlock()
	if _, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyNoAuth,
	}); err == nil || !strings.Contains(err.Error(), "connection refused") {
		t.Fatalf("expected SOCKS5 connect refused error, got %v", err)
	}

	// Bad handshake greeting returns clean error.
	socks.mu.Lock()
	socks.connectReply = 0
	socks.badGreeting = true
	socks.mu.Unlock()
	if _, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL),
		ProxyMode: ProxyURL,
		ProxyURL:  proxyNoAuth,
	}); err == nil || !strings.Contains(err.Error(), "SOCKS5") {
		t.Fatalf("expected SOCKS5 handshake error, got %v", err)
	}

	// Unreachable SOCKS5 proxy returns connection error.
	closedLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	deadAddr := closedLn.Addr().String()
	closedLn.Close()
	deadProxy, _ := url.Parse("socks5://" + deadAddr)
	if _, err := reg.Execute(context.Background(), &Request{
		Spec:      newSpec("GET", target.URL),
		ProxyMode: ProxyURL,
		ProxyURL:  deadProxy,
	}); err == nil {
		t.Fatal("expected error dialing unreachable SOCKS5 proxy")
	}
}
