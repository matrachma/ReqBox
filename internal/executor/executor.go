// Package executor runs requests on behalf of the UI. Protocol support is
// pluggable: each Executor handles a set of URL schemes, so WebSocket, SSE or
// raw TCP/UDP executors can be registered alongside HTTP later.
package executor

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/matrachma/reqbox/internal/model"
)

// ProxyMode says how a request picks its proxy.
type ProxyMode int

const (
	// ProxyFromEnvironment honours HTTP_PROXY / HTTPS_PROXY / NO_PROXY.
	ProxyFromEnvironment ProxyMode = iota
	// ProxyNone connects directly, ignoring the environment.
	ProxyNone
	// ProxyFixed sends the request through Proxy.URL.
	ProxyFixed
)

// Proxy is the effective proxy for one request. The zero value means "from
// environment". For ProxyFixed, URL carries any credentials as userinfo and
// its scheme is http, https, socks5 (local DNS) or socks5h (remote DNS).
type Proxy struct {
	Mode ProxyMode
	URL  *url.URL
}

// Request is a fully resolved request (variables already interpolated).
type Request struct {
	Spec  model.RequestSpec
	Proxy Proxy

	// UsedEnvProxy is set by the executor when an environment proxy matched
	// the request (only possible with ProxyFromEnvironment).
	UsedEnvProxy bool
}

// Header is a single response header line (order and duplicates preserved).
type Header struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Timings is a breakdown in milliseconds. Phases that did not happen (e.g.
// TLS on plain HTTP, DNS for IP literals) are zero.
type Timings struct {
	DNS      float64 `json:"dns"`
	Connect  float64 `json:"connect"`
	TLS      float64 `json:"tls"`
	TTFB     float64 `json:"ttfb"`     // request written → first response byte
	Download float64 `json:"download"` // first byte → body fully read
	Total    float64 `json:"total"`
}

// Response is a protocol-agnostic execution result.
type Response struct {
	Status       int      `json:"status"`
	StatusText   string   `json:"statusText"`
	Proto        string   `json:"proto"`
	Headers      []Header `json:"headers"`
	Body         string   `json:"body"`
	BodyEncoding string   `json:"bodyEncoding"` // "utf8" or "base64"
	Size         int64    `json:"size"`         // decoded body size in bytes
	HeadersSize  int64    `json:"headersSize"`  // approximate header bytes
	Truncated    bool     `json:"truncated"`
	ContentType  string   `json:"contentType"`
	URL          string   `json:"url"` // final URL after redirects
	Redirects    int      `json:"redirects"`
	RemoteAddr   string   `json:"remoteAddr,omitempty"`
	TLSVersion   string   `json:"tlsVersion,omitempty"`
	Timings      Timings  `json:"timings"`
}

// HeaderValue returns the first header value matching name (case-insensitive).
func (r *Response) HeaderValue(name string) (string, bool) {
	for _, h := range r.Headers {
		if strings.EqualFold(h.Name, name) {
			return h.Value, true
		}
	}
	return "", false
}

// Executor executes requests for one family of protocols.
type Executor interface {
	// Schemes returns the URL schemes handled, e.g. ["http", "https"].
	Schemes() []string
	Execute(ctx context.Context, req *Request) (*Response, error)
}

// ErrUnsupportedScheme is returned when no executor handles a URL scheme.
var ErrUnsupportedScheme = errors.New("unsupported URL scheme")

// Registry dispatches requests to executors by URL scheme.
type Registry struct {
	mu       sync.RWMutex
	bySchema map[string]Executor
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{bySchema: map[string]Executor{}}
}

// Register adds an executor for all of its schemes.
func (r *Registry) Register(e Executor) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, s := range e.Schemes() {
		r.bySchema[strings.ToLower(s)] = e
	}
}

// Schemes lists the registered schemes.
func (r *Registry) Schemes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]string, 0, len(r.bySchema))
	for s := range r.bySchema {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

// NormalizeURL trims the URL and adds http:// when no scheme is present.
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	if i := strings.Index(raw, "://"); i > 0 && !strings.ContainsAny(raw[:i], "/?#") {
		return raw
	}
	return "http://" + raw
}

// Execute dispatches to the executor for the request URL's scheme.
func (r *Registry) Execute(ctx context.Context, req *Request) (*Response, error) {
	req.Spec.URL = NormalizeURL(req.Spec.URL)
	if req.Spec.URL == "" {
		return nil, errors.New("URL is required")
	}
	u, err := url.Parse(req.Spec.URL)
	scheme := ""
	if err == nil {
		scheme = strings.ToLower(u.Scheme)
	} else if i := strings.Index(req.Spec.URL, "://"); i > 0 {
		scheme = strings.ToLower(req.Spec.URL[:i])
	}
	r.mu.RLock()
	e, ok := r.bySchema[scheme]
	r.mu.RUnlock()
	if !ok {
		return nil, errors.Join(ErrUnsupportedScheme, errors.New(scheme))
	}
	return e.Execute(ctx, req)
}
