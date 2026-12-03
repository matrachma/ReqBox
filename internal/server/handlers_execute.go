package server

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/extract"
	"github.com/matrachma/reqbox/internal/interpolate"
	"github.com/matrachma/reqbox/internal/model"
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
	Response      *executor.Response `json:"response"`
	Error         string             `json:"error,omitempty"`
	ResolvedURL   string             `json:"resolvedUrl"`
	Unresolved    []string           `json:"unresolved"`
	Extracted     []extract.Result   `json:"extracted"`
	ExtractTarget *int64             `json:"extractEnvironmentId,omitempty"`
	ExtractError  string             `json:"extractError,omitempty"`
	HistoryID     int64              `json:"historyId,omitempty"`
	Proxy         string             `json:"proxy"` // proxy used: a proxy name, "direct" or "env"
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
	resolver := interpolate.New(env.VarMap())
	resolved := resolver.Spec(in.Request)
	out := executeOutput{
		ResolvedURL: executor.NormalizeURL(resolved.URL),
		Unresolved:  resolver.Unresolved(in.Request.URL),
		Extracted:   []extract.Result{},
	}

	start := time.Now()
	var resp *executor.Response
	var execErr error
	execReq := &executor.Request{Spec: resolved}
	proxy, mode, err := s.effectiveProxy(ctx, in.Request.Options.Proxy)
	switch {
	case errors.Is(err, errProxyMissing):
		execErr = errors.New(strings.TrimPrefix(err.Error(), errProxyMissing.Error()+": "))
		out.Proxy = "missing"
	case err != nil:
		writeStoreError(w, err)
		return
	default:
		execReq.Proxy.Mode = mode
		if proxy != nil {
			out.Proxy = proxy.Name
			execReq.Proxy.URL, execErr = proxyURL(proxy)
		}
		if execErr == nil {
			resp, execErr = s.executors.Execute(ctx, execReq)
		}
		if proxy == nil {
			out.Proxy = proxyLabelDirect
			if execReq.UsedEnvProxy {
				out.Proxy = proxyLabelEnv
			}
		}
	}
	if execErr != nil {
		out.Error = execErr.Error()
	} else {
		out.Response = resp
		if len(in.Request.Extractions) > 0 {
			out.Extracted = extract.Apply(in.Request.Extractions, resp)
			s.applyExtractions(ctx, env, &out)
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
