package executor

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/matrachma/reqbox/internal/model"
)

// MaxBodyBytes caps how much of a response body is returned to the UI.
const MaxBodyBytes = 20 << 20

const maxRedirects = 10

// UserAgent is sent when the request does not set one.
var UserAgent = "ReqBox/0.1"

// HTTPExecutor executes HTTP/HTTPS requests with httptrace timing.
type HTTPExecutor struct {
	Resolver *net.Resolver
	// EnvProxy picks the proxy for ProxyFromEnvironment requests; nil means
	// http.ProxyFromEnvironment.
	EnvProxy func(*http.Request) (*url.URL, error)
}

// NewHTTPExecutor returns an HTTP executor using resolver for DNS.
func NewHTTPExecutor(resolver *net.Resolver) *HTTPExecutor {
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	return &HTTPExecutor{Resolver: resolver}
}

// Schemes implements Executor.
func (e *HTTPExecutor) Schemes() []string { return []string{"http", "https"} }

// --- URL handling ---

// isQueryChar reports whether c may appear unescaped in a query string.
// Brackets are tolerated because many APIs use "a[]=1" style params.
func isQueryChar(c byte) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("-._~!$&'()*+,;=:@/?[]", c) >= 0
}

func isHex(c byte) bool {
	return ('0' <= c && c <= '9') || ('a' <= c && c <= 'f') || ('A' <= c && c <= 'F')
}

// escapeQuery percent-encodes only characters that are not valid in a query,
// leaving existing escapes and the user's encoding choices untouched.
func escapeQuery(q string) string {
	var b strings.Builder
	for i := 0; i < len(q); i++ {
		c := q[i]
		if c == '%' && i+2 < len(q) && isHex(q[i+1]) && isHex(q[i+2]) {
			b.WriteString(q[i : i+3])
			i += 2
			continue
		}
		if isQueryChar(c) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// BuildURL parses the request URL, fixes up the query encoding and applies
// API-key-in-query auth.
func BuildURL(spec *model.RequestSpec) (*url.URL, error) {
	raw := NormalizeURL(spec.URL)
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		raw = raw[:i]
	}
	base, query, hasQuery := strings.Cut(raw, "?")
	u, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("invalid URL: %w", err)
	}
	if u.Host == "" {
		return nil, fmt.Errorf("invalid URL: missing host")
	}
	if hasQuery {
		u.RawQuery = escapeQuery(query)
	}
	if spec.Auth.Type == model.AuthAPIKey && spec.Auth.In == "query" && spec.Auth.Key != "" {
		pair := url.QueryEscape(spec.Auth.Key) + "=" + url.QueryEscape(spec.Auth.Value)
		if u.RawQuery == "" {
			u.RawQuery = pair
		} else {
			u.RawQuery += "&" + pair
		}
	}
	return u, nil
}

// --- body ---

// BuildBody returns the encoded body and its default content type.
func BuildBody(b model.Body) (io.Reader, string, error) {
	switch b.Mode {
	case model.BodyJSON:
		return strings.NewReader(b.Raw), "application/json", nil
	case model.BodyRaw:
		ct := b.ContentType
		if ct == "" {
			ct = "text/plain; charset=utf-8"
		}
		return strings.NewReader(b.Raw), ct, nil
	case model.BodyForm:
		var parts []string
		for _, kv := range b.Form {
			if kv.Enabled && kv.Key != "" {
				parts = append(parts, url.QueryEscape(kv.Key)+"="+url.QueryEscape(kv.Value))
			}
		}
		return strings.NewReader(strings.Join(parts, "&")), "application/x-www-form-urlencoded", nil
	case model.BodyMultipart:
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for _, f := range b.Multipart {
			if !f.Enabled || f.Key == "" {
				continue
			}
			if f.Type == "file" {
				data, err := base64.StdEncoding.DecodeString(f.Value)
				if err != nil {
					data = []byte(f.Value)
				}
				name := f.FileName
				if name == "" {
					name = "file"
				}
				h := make(textproto.MIMEHeader)
				h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, escapeQuotes(f.Key), escapeQuotes(name)))
				ct := f.ContentType
				if ct == "" {
					ct = "application/octet-stream"
				}
				h.Set("Content-Type", ct)
				pw, err := w.CreatePart(h)
				if err != nil {
					return nil, "", err
				}
				pw.Write(data)
			} else {
				if err := w.WriteField(f.Key, f.Value); err != nil {
					return nil, "", err
				}
			}
		}
		if err := w.Close(); err != nil {
			return nil, "", err
		}
		return &buf, w.FormDataContentType(), nil
	}
	return nil, "", nil
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

func escapeQuotes(s string) string { return quoteEscaper.Replace(s) }

// BuildHTTPRequest converts a resolved spec into an *http.Request.
func BuildHTTPRequest(ctx context.Context, spec model.RequestSpec) (*http.Request, error) {
	u, err := BuildURL(&spec)
	if err != nil {
		return nil, err
	}
	body, defaultCT, err := BuildBody(spec.Body)
	if err != nil {
		return nil, err
	}
	if spec.Method == http.MethodHead {
		body = nil
	}
	req, err := http.NewRequestWithContext(ctx, spec.Method, u.String(), body)
	if err != nil {
		return nil, err
	}
	for _, h := range spec.Headers {
		k := strings.TrimSpace(h.Key)
		if !h.Enabled || k == "" {
			continue
		}
		if strings.EqualFold(k, "Host") {
			req.Host = h.Value
			continue
		}
		req.Header.Add(k, h.Value)
	}
	if body != nil && defaultCT != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", defaultCT)
	} else if spec.Body.Mode == model.BodyMultipart && body != nil {
		// multipart needs the generated boundary
		req.Header.Set("Content-Type", defaultCT)
	}
	switch spec.Auth.Type {
	case model.AuthBearer:
		if spec.Auth.Token != "" {
			req.Header.Set("Authorization", "Bearer "+spec.Auth.Token)
		}
	case model.AuthBasic:
		req.SetBasicAuth(spec.Auth.Username, spec.Auth.Password)
	case model.AuthAPIKey:
		if spec.Auth.In != "query" && spec.Auth.Key != "" {
			req.Header.Set(spec.Auth.Key, spec.Auth.Value)
		}
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", UserAgent)
	}
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "*/*")
	}
	return req, nil
}

// --- tracing ---

type tracer struct {
	mu                            sync.Mutex
	start                         time.Time
	dnsStart, dnsDone             time.Time
	connStart, connDone           time.Time
	tlsStart, tlsDone             time.Time
	wrote, firstByte              time.Time
	remote                        string
	dnsTotal, connTotal, tlsTotal time.Duration
}

func (t *tracer) trace() *httptrace.ClientTrace {
	lock := func(f func()) { t.mu.Lock(); f(); t.mu.Unlock() }
	return &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { lock(func() { t.dnsStart = time.Now() }) },
		DNSDone: func(httptrace.DNSDoneInfo) {
			lock(func() {
				t.dnsDone = time.Now()
				if !t.dnsStart.IsZero() {
					t.dnsTotal += t.dnsDone.Sub(t.dnsStart)
				}
			})
		},
		ConnectStart: func(_, _ string) {
			lock(func() {
				if t.connStart.IsZero() || !t.connDone.IsZero() {
					t.connStart = time.Now()
					t.connDone = time.Time{}
				}
			})
		},
		ConnectDone: func(_, _ string, err error) {
			lock(func() {
				if err == nil && t.connDone.IsZero() {
					t.connDone = time.Now()
					t.connTotal += t.connDone.Sub(t.connStart)
				}
			})
		},
		TLSHandshakeStart: func() { lock(func() { t.tlsStart = time.Now() }) },
		TLSHandshakeDone: func(tls.ConnectionState, error) {
			lock(func() {
				t.tlsDone = time.Now()
				t.tlsTotal += t.tlsDone.Sub(t.tlsStart)
			})
		},
		GotConn: func(info httptrace.GotConnInfo) {
			lock(func() {
				if info.Conn != nil {
					t.remote = info.Conn.RemoteAddr().String()
				}
			})
		},
		WroteRequest:         func(httptrace.WroteRequestInfo) { lock(func() { t.wrote = time.Now() }) },
		GotFirstResponseByte: func() { lock(func() { t.firstByte = time.Now() }) },
	}
}

func ms(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

// --- execution ---

// Execute implements Executor.
func (e *HTTPExecutor) Execute(ctx context.Context, r *Request) (*Response, error) {
	spec := r.Spec
	timeout := time.Duration(spec.Options.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tr := &tracer{}
	ctx = httptrace.WithClientTrace(ctx, tr.trace())
	req, err := BuildHTTPRequest(ctx, spec)
	if err != nil {
		return nil, err
	}

	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 30 * time.Second, Resolver: e.Resolver}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: !spec.Options.VerifySSL}, //nolint:gosec // user-controlled toggle
		ForceAttemptHTTP2:     true,
		DisableKeepAlives:     true, // fresh connection per request => honest timing breakdown
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
	}
	defer transport.CloseIdleConnections()
	httpProxy := false // an http(s) proxy that may answer 407 itself
	switch r.Proxy.Mode {
	case ProxyFromEnvironment:
		envProxy := e.EnvProxy
		if envProxy == nil {
			envProxy = http.ProxyFromEnvironment
		}
		transport.Proxy = func(req *http.Request) (*url.URL, error) {
			u, err := envProxy(req)
			if u != nil {
				r.UsedEnvProxy = true
				httpProxy = true
			}
			return u, err
		}
	case ProxyNone:
		// direct
	case ProxyFixed:
		if r.Proxy.URL == nil {
			return nil, errors.New("proxy URL is missing")
		}
		switch strings.ToLower(r.Proxy.URL.Scheme) {
		case "http", "https":
			transport.Proxy = http.ProxyURL(r.Proxy.URL)
			httpProxy = true
		case "socks5", "socks5h":
			sd := &socksDialer{proxy: r.Proxy.URL, dialer: dialer, resolver: e.Resolver,
				remoteDNS: strings.EqualFold(r.Proxy.URL.Scheme, "socks5h")}
			transport.DialContext = sd.DialContext
		default:
			return nil, fmt.Errorf("unsupported proxy scheme %q", r.Proxy.URL.Scheme)
		}
	}

	redirects := 0
	client := &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if !spec.Options.FollowRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			redirects = len(via)
			return nil
		},
	}

	userAcceptEncoding := req.Header.Get("Accept-Encoding") != ""
	tr.start = time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return nil, friendlyError(err, timeout)
	}
	defer resp.Body.Close()
	if httpProxy && resp.StatusCode == http.StatusProxyAuthRequired {
		// For plain-http targets the proxy answers 407 itself (for https it
		// fails the CONNECT); report both the same way.
		return nil, errors.New("proxy error: 407 Proxy Authentication Required (check the proxy username and password)")
	}

	var reader io.Reader = resp.Body
	if userAcceptEncoding {
		// The transport only auto-decompresses when it added Accept-Encoding
		// itself; decode common encodings so the body is readable.
		switch strings.ToLower(resp.Header.Get("Content-Encoding")) {
		case "gzip", "x-gzip":
			if gz, err := gzip.NewReader(resp.Body); err == nil {
				defer gz.Close()
				reader = gz
			}
		case "deflate":
			fl := flate.NewReader(resp.Body)
			defer fl.Close()
			reader = fl
		}
	}
	body, err := io.ReadAll(io.LimitReader(reader, MaxBodyBytes+1))
	end := time.Now()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, friendlyError(err, timeout)
	}
	truncated := false
	if len(body) > MaxBodyBytes {
		body = body[:MaxBodyBytes]
		truncated = true
	}

	tr.mu.Lock()
	t := Timings{
		DNS:     ms(tr.dnsTotal),
		Connect: ms(tr.connTotal),
		TLS:     ms(tr.tlsTotal),
		Total:   ms(end.Sub(tr.start)),
	}
	if !tr.firstByte.IsZero() {
		from := tr.wrote
		if from.IsZero() {
			from = tr.start
		}
		t.TTFB = ms(tr.firstByte.Sub(from))
		t.Download = ms(end.Sub(tr.firstByte))
	}
	remote := tr.remote
	tr.mu.Unlock()

	out := &Response{
		Status:      resp.StatusCode,
		StatusText:  strings.TrimSpace(strings.TrimPrefix(resp.Status, fmt.Sprint(resp.StatusCode))),
		Proto:       resp.Proto,
		Size:        int64(len(body)),
		Truncated:   truncated,
		ContentType: resp.Header.Get("Content-Type"),
		URL:         resp.Request.URL.String(),
		Redirects:   redirects,
		RemoteAddr:  remote,
		Timings:     t,
	}
	if out.StatusText == "" {
		out.StatusText = http.StatusText(resp.StatusCode)
	}
	if resp.TLS != nil {
		out.TLSVersion = tls.VersionName(resp.TLS.Version)
	}
	keys := make([]string, 0, len(resp.Header))
	for k := range resp.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out.Headers = make([]Header, 0, len(keys))
	for _, k := range keys {
		for _, v := range resp.Header[k] {
			out.Headers = append(out.Headers, Header{Name: k, Value: v})
			out.HeadersSize += int64(len(k) + len(v) + 4)
		}
	}
	if isBinary(out.ContentType, body) {
		out.Body = base64.StdEncoding.EncodeToString(body)
		out.BodyEncoding = "base64"
	} else {
		out.Body = string(body)
		out.BodyEncoding = "utf8"
	}
	return out, nil
}

func isBinary(contentType string, body []byte) bool {
	ct := strings.ToLower(contentType)
	for _, p := range []string{"image/", "audio/", "video/", "application/octet-stream", "application/pdf", "application/zip", "font/"} {
		if strings.HasPrefix(ct, p) {
			return !strings.HasPrefix(ct, "image/svg")
		}
	}
	return !utf8.Valid(body) || bytes.IndexByte(body, 0) >= 0
}

func friendlyError(err error, timeout time.Duration) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var unknownAuth x509.UnknownAuthorityError
	var hostErr x509.HostnameError
	var opErr *net.OpError
	var socksErr *socksError
	switch {
	case errors.As(err, &socksErr):
		return socksErr
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return fmt.Errorf("request timed out after %s", timeout)
	case errors.Is(err, context.Canceled):
		return errors.New("request cancelled")
	case errors.As(err, &dnsErr):
		return fmt.Errorf("DNS lookup failed for %s: %s", dnsErr.Name, dnsErr.Err)
	case errors.As(err, &certErr), errors.As(err, &unknownAuth), errors.As(err, &hostErr):
		return fmt.Errorf("TLS certificate error: %v (disable SSL verification in the request settings to ignore)", err)
	case errors.As(err, &opErr) && opErr.Op == "proxyconnect":
		return fmt.Errorf("proxy error: cannot connect to proxy: %v", opErr.Err)
	case errors.As(err, &opErr) && opErr.Op == "dial":
		return fmt.Errorf("connection failed: %v", opErr.Err)
	case strings.Contains(err.Error(), "Proxy Authentication Required"):
		return errors.New("proxy error: 407 Proxy Authentication Required (check the proxy username and password)")
	}
	return err
}
