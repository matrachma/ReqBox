package server

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/extract"
	"github.com/matrachma/reqbox/internal/interpolate"
	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/snap"
	"github.com/matrachma/reqbox/internal/store"
)

// historyBodyLimit caps response bodies persisted in history.
const historyBodyLimit = 256 << 10

type executeInput struct {
	Request       model.RequestSpec `json:"request"`
	EnvironmentID *int64            `json:"environmentId"` // nil => active environment
	RequestID     *int64            `json:"requestId"`     // saved request this came from, if any
	SaveHistory   *bool             `json:"saveHistory"`
}

type executeOutput struct {
	Response      *executor.Response    `json:"response"`
	Error         string                `json:"error,omitempty"`
	Proxy         string                `json:"proxy,omitempty"`
	ResolvedURL   string                `json:"resolvedUrl"`
	Unresolved    []string              `json:"unresolved"`
	Extracted     []extract.Result      `json:"extracted"`
	ExtractTarget *int64                `json:"extractEnvironmentId,omitempty"`
	ExtractError  string                `json:"extractError,omitempty"`
	HistoryID     int64                 `json:"historyId,omitempty"`
	Signature     *model.SignatureTrace `json:"signature,omitempty"`
	SentHeaders   []executor.Header     `json:"sentHeaders,omitempty"`
	SentBody      *model.Body           `json:"sentBody,omitempty"`
}

// envFor returns the requested (or active) environment, or nil.
func (s *Server) envFor(ctx context.Context, id *int64) (*store.Environment, error) {
	if id == nil {
		active, err := s.store.ActiveEnvironmentID(ctx)
		if err != nil || active == nil {
			return nil, err
		}
		id = active
	}
	if *id <= 0 {
		return nil, nil
	}
	e, err := s.store.GetEnvironment(ctx, *id)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func (s *Server) handleExecute(w http.ResponseWriter, r *http.Request) {
	in := executeInput{Request: model.NewRequestSpec()}
	if !readJSON(w, r, &in) {
		return
	}
	in.Request.Normalize()
	ctx := r.Context()

	env, err := s.envFor(ctx, in.EnvironmentID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	resolver, execNow := s.resolverFor(env)
	resolved := resolver.Spec(in.Request)

	out := executeOutput{
		ResolvedURL: executor.NormalizeURL(resolved.URL),
		Unresolved:  resolver.Unresolved(in.Request.URL),
		Extracted:   []extract.Result{},
	}

	if resolved.Auth.Type == model.AuthSNAP {
		u, urlErr := executor.BuildURL(&resolved)
		if urlErr != nil {
			out.Error = urlErr.Error()
		} else {
			urlPath := u.EscapedPath()
			if urlPath == "" {
				urlPath = "/"
			}
			signedSpec, trace, signErr := snap.Sign(resolved, execNow, urlPath)
			if signErr != nil {
				out.Error = signErr.Error()
			} else {
				appendUnresolvedSNAPAuthWarnings(trace, in.Request.Auth, resolver)
				resolved = signedSpec
				out.Signature = trace
				out.SentHeaders = collectSentHeaders(resolved.Headers)
				if trace.MinifiedBody == nil {
					out.SentBody = sanitizedSentBody(resolved.Method, resolved.Body)
				}
			}
		}
	}

	start := time.Now()
	var resp *executor.Response
	if out.Error == "" {
		proxyMode, proxyURL, proxyLabel, proxyErr, err := s.resolveExecutionProxy(ctx, resolved)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		out.Proxy = proxyLabel
		if proxyErr != "" {
			out.Error = proxyErr
		} else {
			var execErr error
			resp, execErr = s.executors.Execute(ctx, &executor.Request{
				Spec:      resolved,
				ProxyMode: proxyMode,
				ProxyURL:  proxyURL,
			})
			if execErr != nil {
				out.Error = execErr.Error()
			} else {
				out.Response = resp
				if len(in.Request.Extractions) > 0 {
					out.Extracted = extract.Apply(in.Request.Extractions, resp)
					s.applyExtractions(ctx, env, &out)
				}
			}
		}
	}

	if in.SaveHistory == nil || *in.SaveHistory {
		h := store.HistoryInput{
			RequestID: in.RequestID,
			Method:    in.Request.Method,
			URL:       out.ResolvedURL,
			Request:   in.Request,
			Error:     out.Error,
			Proxy:     out.Proxy,
			Signature: out.Signature,
		}
		if resp != nil {
			h.Status = resp.Status
			h.DurationMs = resp.Timings.Total
			h.Size = resp.Size
			h.Response = historySnapshot(resp)
		} else {
			h.DurationMs = float64(time.Since(start).Microseconds()) / 1000
		}
		// Use a detached context so a client disconnect doesn't lose history.
		if id, err := s.store.AddHistory(context.WithoutCancel(ctx), h); err == nil {
			out.HistoryID = id
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func proxyToExecutorURL(p store.Proxy) (*url.URL, string) {
	u, err := url.Parse(p.URL)
	if err != nil {
		return nil, fmt.Sprintf("invalid proxy URL for %q: %v", p.Name, err)
	}
	if p.Username != "" || p.Password != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u, ""
}

// lookupEffectiveSavedProxy resolves a request's proxy option ("", "direct", or a saved proxy ID)
// to a stored proxy when one applies. missing is true only when an explicit proxy ID cannot be
// parsed or no longer exists; a dangling global default is treated as unset (nil, false, nil).
func (s *Server) lookupEffectiveSavedProxy(ctx context.Context, choice string) (proxy *store.Proxy, missing bool, err error) {
	choice = strings.TrimSpace(choice)
	switch choice {
	case "direct":
		return nil, false, nil
	case "":
		defID, err := s.store.DefaultProxyID(ctx)
		if err != nil || defID == nil {
			return nil, false, err
		}
		p, err := s.store.GetProxy(ctx, *defID)
		if errors.Is(err, store.ErrNotFound) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		return &p, false, nil
	default:
		id, err := strconv.ParseInt(choice, 10, 64)
		if err != nil || id <= 0 {
			return nil, true, nil
		}
		p, err := s.store.GetProxy(ctx, id)
		if errors.Is(err, store.ErrNotFound) {
			return nil, true, nil
		}
		if err != nil {
			return nil, false, err
		}
		return &p, false, nil
	}
}

func (s *Server) resolveExecutionProxy(ctx context.Context, resolved model.RequestSpec) (mode executor.ProxyMode, proxyURL *url.URL, label string, execErrMsg string, storeErr error) {
	choice := strings.TrimSpace(resolved.Options.Proxy)
	if choice == "direct" {
		return executor.ProxyDirect, nil, "direct", "", nil
	}
	p, missing, err := s.lookupEffectiveSavedProxy(ctx, choice)
	if err != nil {
		return "", nil, "", "", err
	}
	if missing {
		return "", nil, "", fmt.Sprintf("selected proxy %q was not found", choice), nil
	}
	if p != nil {
		u, errMsg := proxyToExecutorURL(*p)
		if errMsg != "" {
			return "", nil, p.Name, errMsg, nil
		}
		return executor.ProxyURL, u, p.Name, "", nil
	}
	label = "direct"
	if u, err := executor.BuildURL(&resolved); err == nil {
		if envURL, pErr := executor.ProxyFromEnv(&http.Request{URL: u}); pErr == nil && envURL != nil {
			label = "env"
		}
	}
	return executor.ProxyEnv, nil, label, "", nil
}

func (s *Server) applyExtractions(ctx context.Context, env *store.Environment, out *executeOutput) {
	values := map[string]string{}
	var order []string
	for _, res := range out.Extracted {
		if res.OK {
			if _, seen := values[res.Variable]; !seen {
				order = append(order, res.Variable)
			}
			values[res.Variable] = res.Value
		}
	}
	if len(order) == 0 {
		return
	}
	if env == nil {
		out.ExtractError = "no active environment: select or create one to store extracted variables"
		return
	}
	if _, err := s.store.SetVariables(ctx, env.ID, values, order); err != nil {
		out.ExtractError = "failed to save variables: " + err.Error()
		return
	}
	out.ExtractTarget = &env.ID
}

// historySnapshot copies the response with the body truncated for storage.
func historySnapshot(resp *executor.Response) *executor.Response {
	snap := *resp
	if len(snap.Body) > historyBodyLimit {
		snap.Truncated = true
		if snap.BodyEncoding == "base64" {
			raw, _ := base64.StdEncoding.DecodeString(snap.Body)
			if len(raw) > historyBodyLimit*3/4 {
				raw = raw[:historyBodyLimit*3/4]
			}
			snap.Body = base64.StdEncoding.EncodeToString(raw)
		} else {
			b := snap.Body[:historyBodyLimit]
			for len(b) > 0 && !utf8.ValidString(b) {
				b = b[:len(b)-1]
			}
			snap.Body = b
		}
	}
	return &snap
}

func appendUnresolvedSNAPAuthWarnings(trace *model.SignatureTrace, rawAuth model.Auth, resolver *interpolate.Resolver) {
	if trace == nil {
		return
	}
	type fieldCheck struct {
		path string
		raw  string
	}
	var checks []fieldCheck
	switch trace.Mode {
	case model.SNAPModeSymmetric:
		checks = []fieldCheck{
			{path: "auth.accessToken", raw: rawAuth.AccessToken},
			{path: "auth.clientSecret", raw: rawAuth.ClientSecret},
		}
	case model.SNAPModeAsymmetric:
		checks = []fieldCheck{
			{path: "auth.clientId", raw: rawAuth.ClientID},
		}
	}
	for _, fc := range checks {
		for _, name := range resolver.Unresolved(fc.raw) {
			trace.Warnings = append(trace.Warnings, model.SignatureWarning{
				Path:    fc.path,
				Message: fmt.Sprintf("unresolved variable {{%s}} was signed literally", name),
			})
		}
	}
}

func collectSentHeaders(headers []model.KV) []executor.Header {
	var out []executor.Header
	for _, h := range headers {
		k := strings.TrimSpace(h.Key)
		if !h.Enabled || k == "" {
			continue
		}
		out = append(out, executor.Header{Name: k, Value: h.Value})
	}
	return out
}

func sanitizedSentBody(method string, b model.Body) *model.Body {
	if method == http.MethodHead || b.Mode == "" || b.Mode == model.BodyNone {
		return nil
	}
	cp := b
	if b.Form != nil {
		cp.Form = append([]model.KV(nil), b.Form...)
	}
	if b.Multipart != nil {
		cp.Multipart = make([]model.MultipartField, len(b.Multipart))
		for i, f := range b.Multipart {
			if f.Type == "file" {
				f.Value = ""
			}
			cp.Multipart[i] = f
		}
	}
	return &cp
}
