// Package interpolate resolves {{variable}} references in request specs.
//
// Besides environment variables, a few dynamic variables are supported:
// {{$uuid}}, {{$timestamp}} (unix seconds), {{$isoTimestamp}},
// {{$randomInt}} (0-1000).
package interpolate

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/matrachma/reqbox/internal/model"
)

var varRe = regexp.MustCompile(`\{\{\s*([^{}\s][^{}]*?)\s*\}\}`)

const maxPasses = 5

// Resolver substitutes variables.
type Resolver struct {
	vars map[string]string
	now  func() time.Time
}

// New returns a resolver for the given variables.
func New(vars map[string]string) *Resolver {
	if vars == nil {
		vars = map[string]string{}
	}
	return &Resolver{vars: vars, now: time.Now}
}

func (r *Resolver) lookup(name string) (string, bool) {
	if v, ok := r.vars[name]; ok {
		return v, true
	}
	switch name {
	case "$uuid", "$guid", "$random.uuid":
		return newUUID(), true
	case "$timestamp":
		return fmt.Sprint(r.now().Unix()), true
	case "$isoTimestamp":
		return r.now().UTC().Format(time.RFC3339), true
	case "$randomInt":
		n, _ := rand.Int(rand.Reader, big.NewInt(1001))
		return n.String(), true
	}
	return "", false
}

// String resolves variables in s. Unknown variables are left untouched.
// Values may themselves reference other variables (resolved up to 5 levels).
func (r *Resolver) String(s string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	for i := 0; i < maxPasses; i++ {
		changed := false
		s = varRe.ReplaceAllStringFunc(s, func(m string) string {
			name := strings.TrimSpace(varRe.FindStringSubmatch(m)[1])
			if v, ok := r.lookup(name); ok {
				changed = true
				return v
			}
			return m
		})
		if !changed || !strings.Contains(s, "{{") {
			break
		}
	}
	return s
}

func (r *Resolver) kvs(in []model.KV) []model.KV {
	out := make([]model.KV, len(in))
	for i, kv := range in {
		kv.Key = r.String(kv.Key)
		kv.Value = r.String(kv.Value)
		out[i] = kv
	}
	return out
}

// Spec returns a copy of spec with every variable resolved.
func (r *Resolver) Spec(spec model.RequestSpec) model.RequestSpec {
	out := spec
	out.URL = r.String(spec.URL)
	out.Params = r.kvs(spec.Params)
	out.Headers = r.kvs(spec.Headers)
	out.Auth = model.Auth{
		Type:     spec.Auth.Type,
		Token:    r.String(spec.Auth.Token),
		Username: r.String(spec.Auth.Username),
		Password: r.String(spec.Auth.Password),
		Key:      r.String(spec.Auth.Key),
		Value:    r.String(spec.Auth.Value),
		In:       spec.Auth.In,
	}
	out.Body = model.Body{
		Mode:        spec.Body.Mode,
		Raw:         r.String(spec.Body.Raw),
		ContentType: r.String(spec.Body.ContentType),
		Form:        r.kvs(spec.Body.Form),
	}
	if spec.Body.Multipart != nil {
		out.Body.Multipart = make([]model.MultipartField, len(spec.Body.Multipart))
		for i, f := range spec.Body.Multipart {
			f.Key = r.String(f.Key)
			if f.Type != "file" {
				f.Value = r.String(f.Value)
			}
			out.Body.Multipart[i] = f
		}
	}
	return out
}

// Unresolved lists variable names in s that have no value.
func (r *Resolver) Unresolved(s string) []string {
	seen := map[string]bool{}
	for _, m := range varRe.FindAllStringSubmatch(r.String(s), -1) {
		seen[strings.TrimSpace(m[1])] = true
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}
