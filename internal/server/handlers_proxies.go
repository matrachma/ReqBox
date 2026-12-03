package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/executor"
	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

// Proxy labels reported in execute output and history.
const (
	proxyLabelDirect = "direct"
	proxyLabelEnv    = "env"
)

func (s *Server) handleListProxies(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProxies(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	var in store.ProxyInput
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.CreateProxy(r.Context(), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) handleUpdateProxy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.ProxyInput
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.UpdateProxy(r.Context(), id, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) handleDeleteProxy(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteProxy(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetDefaultProxy(w http.ResponseWriter, r *http.Request) {
	id, err := s.store.DefaultProxyID(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (s *Server) handleSetDefaultProxy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID *int64 `json:"id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.store.SetDefaultProxy(r.Context(), in.ID); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": in.ID})
}

// errProxyMissing marks a request pinned to a proxy that no longer exists.
var errProxyMissing = errors.New("proxy missing")

// effectiveProxy resolves a request's proxy choice:
//  1. an explicit saved proxy id (missing => error) or "direct";
//  2. otherwise the default proxy, if set and still present;
//  3. otherwise the environment (HTTP_PROXY/HTTPS_PROXY/NO_PROXY).
//
// It returns the proxy record when one is chosen (nil for direct/env).
func (s *Server) effectiveProxy(ctx context.Context, choice string) (*store.Proxy, executor.ProxyMode, error) {
	switch choice {
	case model.ProxyDirect:
		return nil, executor.ProxyNone, nil
	case model.ProxyInherit:
		id, err := s.store.DefaultProxyID(ctx)
		if err != nil {
			return nil, 0, err
		}
		if id != nil {
			p, err := s.store.GetProxy(ctx, *id)
			if err == nil {
				return &p, executor.ProxyFixed, nil
			}
			if !errors.Is(err, store.ErrNotFound) {
				return nil, 0, err
			}
			// a dangling default is treated as unset
		}
		return nil, executor.ProxyFromEnvironment, nil
	}
	id, err := strconv.ParseInt(choice, 10, 64)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: the request's proxy %q is not a saved proxy; pick another in the request settings", errProxyMissing, choice)
	}
	p, err := s.store.GetProxy(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, 0, fmt.Errorf("%w: the request is pinned to proxy #%d, which no longer exists; pick another in the request settings", errProxyMissing, id)
	}
	if err != nil {
		return nil, 0, err
	}
	return &p, executor.ProxyFixed, nil
}

// proxyURL returns the proxy URL with credentials applied as userinfo.
func proxyURL(p *store.Proxy) (*url.URL, error) {
	u, err := url.Parse(p.URL)
	if err != nil {
		return nil, fmt.Errorf("proxy %q has an invalid URL: %w", p.Name, err)
	}
	if p.Username != "" || p.Password != "" {
		u.User = url.UserPassword(p.Username, p.Password)
	}
	return u, nil
}

// normalizeProxyURL canonicalises a proxy URL for comparison: a scheme
// (default http), no credentials, lowercase scheme and host, no trailing slash.
func normalizeProxyURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.User = nil
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	return strings.TrimSuffix(u.String(), "/")
}

// matchSavedProxy returns the id of a saved proxy whose URL equals raw.
func (s *Server) matchSavedProxy(ctx context.Context, raw string) string {
	want := normalizeProxyURL(raw)
	if want == "" {
		return ""
	}
	list, err := s.store.ListProxies(ctx)
	if err != nil {
		return ""
	}
	for _, p := range list {
		if normalizeProxyURL(p.URL) == want {
			return strconv.FormatInt(p.ID, 10)
		}
	}
	return ""
}
