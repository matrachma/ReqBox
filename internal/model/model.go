// Package model defines the request/collection document types shared by the
// store, executor, importers, exporters and HTTP API.
package model

import (
	"encoding/json"
	"strings"
)

// Supported HTTP methods.
var Methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

// Auth types.
const (
	AuthNone   = "none"
	AuthBearer = "bearer"
	AuthBasic  = "basic"
	AuthAPIKey = "apikey"
	AuthSNAP   = "snap"
)

// SNAP auth modes and defaults.
const (
	SNAPModeAsymmetric         = "asymmetric"
	SNAPModeSymmetric          = "symmetric"
	DefaultSNAPTimestampOffset = "+07:00"
)

// Body modes.
const (
	BodyNone      = "none"
	BodyJSON      = "json"
	BodyForm      = "form"
	BodyMultipart = "multipart"
	BodyRaw       = "raw"
)

// KV is an enable-able key/value pair (query param, header, form field).
type KV struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
}

// UnmarshalJSON defaults Enabled to true when the field is absent.
func (kv *KV) UnmarshalJSON(b []byte) error {
	type alias KV
	a := alias{Enabled: true}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*kv = KV(a)
	return nil
}

// Auth describes request authentication.
type Auth struct {
	Type            string `json:"type"` // none|bearer|basic|apikey|snap
	Token           string `json:"token,omitempty"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	Key             string `json:"key,omitempty"`   // apikey name
	Value           string `json:"value,omitempty"` // apikey value
	In              string `json:"in,omitempty"`    // apikey location: header|query
	Mode            string `json:"mode,omitempty"`
	ClientID        string `json:"clientId,omitempty"`
	PrivateKey      string `json:"privateKey,omitempty"`
	ClientSecret    string `json:"clientSecret,omitempty"`
	AccessToken     string `json:"accessToken,omitempty"`
	TimestampOffset string `json:"timestampOffset,omitempty"`
}

// Normalize fills default Auth values.
func (a *Auth) Normalize() {
	if a.Type == "" {
		a.Type = AuthNone
	}
	if a.Type == AuthSNAP {
		a.Mode = strings.TrimSpace(a.Mode)
		if !strings.Contains(a.Mode, "{{") {
			a.Mode = strings.ToLower(a.Mode)
		}
		if a.Mode == "" {
			a.Mode = SNAPModeSymmetric
		}
		a.TimestampOffset = strings.TrimSpace(a.TimestampOffset)
		if a.TimestampOffset == "" {
			a.TimestampOffset = DefaultSNAPTimestampOffset
		}
	}
}

// UnmarshalJSON fills default Auth values when unmarshaling.
func (a *Auth) UnmarshalJSON(b []byte) error {
	type alias Auth
	var v alias
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	*a = Auth(v)
	a.Normalize()
	return nil
}

// MultipartField is one multipart/form-data part. For file parts, Value holds
// the base64-encoded file content (may be empty if the file wasn't attached,
// e.g. after an import).
type MultipartField struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	Type        string `json:"type"` // text|file
	FileName    string `json:"fileName,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// UnmarshalJSON defaults Enabled to true and Type to "text".
func (m *MultipartField) UnmarshalJSON(b []byte) error {
	type alias MultipartField
	a := alias{Enabled: true, Type: "text"}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*m = MultipartField(a)
	return nil
}

// Body is the request body.
type Body struct {
	Mode        string           `json:"mode"` // none|json|form|multipart|raw
	Raw         string           `json:"raw,omitempty"`
	ContentType string           `json:"contentType,omitempty"` // for raw mode
	Form        []KV             `json:"form,omitempty"`
	Multipart   []MultipartField `json:"multipart,omitempty"`
}

// Options are per-request execution settings.
type Options struct {
	TimeoutMs       int    `json:"timeoutMs"`
	FollowRedirects bool   `json:"followRedirects"`
	VerifySSL       bool   `json:"verifySSL"`
	Proxy           string `json:"proxy,omitempty"` // "" = inherit, "direct" = direct, else saved proxy id
}

// Extraction copies a value from a response into an environment variable.
type Extraction struct {
	Source   string `json:"source"` // body|header|status
	Path     string `json:"path"`   // JSONPath (body) or header name (header)
	Variable string `json:"variable"`
	Enabled  bool   `json:"enabled"`
}

// UnmarshalJSON defaults Enabled to true and Source to "body".
func (e *Extraction) UnmarshalJSON(b []byte) error {
	type alias Extraction
	a := alias{Enabled: true, Source: "body"}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*e = Extraction(a)
	return nil
}

// RequestSpec fully describes an HTTP request as authored by the user.
// The URL is the source of truth for the query string; Params mirrors it for
// the UI (and keeps disabled params around).
type RequestSpec struct {
	Method      string       `json:"method"`
	URL         string       `json:"url"`
	Params      []KV         `json:"params"`
	Headers     []KV         `json:"headers"`
	Auth        Auth         `json:"auth"`
	Body        Body         `json:"body"`
	Options     Options      `json:"options"`
	Extractions []Extraction `json:"extractions"`
}

// DefaultOptions returns the default execution options.
func DefaultOptions() Options {
	return Options{TimeoutMs: 30000, FollowRedirects: true, VerifySSL: true}
}

// NewRequestSpec returns an empty GET request with defaults.
func NewRequestSpec() RequestSpec {
	return RequestSpec{
		Method:      "GET",
		Params:      []KV{},
		Headers:     []KV{},
		Auth:        Auth{Type: AuthNone},
		Body:        Body{Mode: BodyNone},
		Options:     DefaultOptions(),
		Extractions: []Extraction{},
	}
}

// UnmarshalJSON fills defaults for any fields missing from the document.
func (r *RequestSpec) UnmarshalJSON(b []byte) error {
	type alias RequestSpec
	a := alias(NewRequestSpec())
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*r = RequestSpec(a)
	r.Normalize()
	return nil
}

// Normalize fixes up zero values so the spec is always well-formed.
func (r *RequestSpec) Normalize() {
	r.Method = strings.ToUpper(strings.TrimSpace(r.Method))
	if r.Method == "" {
		r.Method = "GET"
	}
	if r.Params == nil {
		r.Params = []KV{}
	}
	if r.Headers == nil {
		r.Headers = []KV{}
	}
	if r.Extractions == nil {
		r.Extractions = []Extraction{}
	}
	r.Auth.Normalize()
	if r.Body.Mode == "" {
		r.Body.Mode = BodyNone
	}
	if r.Options.TimeoutMs <= 0 {
		r.Options.TimeoutMs = 30000
	}
	r.Options.Proxy = strings.TrimSpace(r.Options.Proxy)
}

// SignatureHeader is a header produced by SNAP request signing.
type SignatureHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// SignatureWarning records a SNAP lint warning on a signed payload without altering it.
type SignatureWarning struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// SignatureTrace records the inputs and headers produced during SNAP signing.
// It never includes private keys or client secrets.
type SignatureTrace struct {
	Mode             string             `json:"mode"`
	Timestamp        string             `json:"timestamp"`
	StringToSign     string             `json:"stringToSign"`
	BodyHash         string             `json:"bodyHash,omitempty"`
	MinifiedBody     *string            `json:"minifiedBody,omitempty"`
	GeneratedHeaders []SignatureHeader  `json:"generatedHeaders"`
	Warnings         []SignatureWarning `json:"warnings,omitempty"`
}

// HeaderValue returns the first enabled header value matching name
// (case-insensitive).
func (r *RequestSpec) HeaderValue(name string) (string, bool) {
	for _, h := range r.Headers {
		if h.Enabled && strings.EqualFold(strings.TrimSpace(h.Key), name) {
			return h.Value, true
		}
	}
	return "", false
}

// Variable is an environment variable.
type Variable struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Secret  bool   `json:"secret"`
	Enabled bool   `json:"enabled"`
}

// UnmarshalJSON defaults Enabled to true.
func (v *Variable) UnmarshalJSON(b []byte) error {
	type alias Variable
	a := alias{Enabled: true}
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	*v = Variable(a)
	return nil
}

// EnvironmentDoc is a portable environment (import/export).
type EnvironmentDoc struct {
	Name      string     `json:"name"`
	Variables []Variable `json:"variables"`
}

// RequestDoc is a named request inside a collection tree.
type RequestDoc struct {
	Name string      `json:"name"`
	Spec RequestSpec `json:"spec"`
}

// FolderDoc is a folder inside a collection tree.
type FolderDoc struct {
	Name     string       `json:"name"`
	Folders  []FolderDoc  `json:"folders,omitempty"`
	Requests []RequestDoc `json:"requests,omitempty"`
}

// CollectionDoc is a portable collection tree (import/export/backup).
type CollectionDoc struct {
	Name        string       `json:"name"`
	Description string       `json:"description,omitempty"`
	Folders     []FolderDoc  `json:"folders,omitempty"`
	Requests    []RequestDoc `json:"requests,omitempty"`
}

// CountRequests returns the number of requests in the tree.
func (c *CollectionDoc) CountRequests() int {
	var count func(fs []FolderDoc) int
	count = func(fs []FolderDoc) int {
		n := 0
		for _, f := range fs {
			n += len(f.Requests) + count(f.Folders)
		}
		return n
	}
	return len(c.Requests) + count(c.Folders)
}

// ProxyDoc is a portable saved proxy (backup export/restore).
type ProxyDoc struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	URL      string `json:"url"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// Backup is the full ReqBox export format.
type Backup struct {
	Format       string           `json:"format"` // "reqbox-backup"
	Version      int              `json:"version"`
	ExportedAt   string           `json:"exportedAt"`
	Collections  []CollectionDoc  `json:"collections"`
	Environments []EnvironmentDoc `json:"environments"`
	Proxies      []ProxyDoc       `json:"proxies,omitempty"`
}

// BackupFormat identifies ReqBox backup documents.
const BackupFormat = "reqbox-backup"
