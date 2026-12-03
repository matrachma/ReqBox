package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/matrachma/reqbox/internal/exporters"
	"github.com/matrachma/reqbox/internal/importers"
	"github.com/matrachma/reqbox/internal/interpolate"
	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

func nowISO() string { return time.Now().UTC().Format(time.RFC3339) }

var unsafeFileChars = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func safeFileName(s string) string {
	s = strings.Trim(unsafeFileChars.ReplaceAllString(s, "-"), "-.")
	if s == "" {
		return "reqbox"
	}
	return s
}

type importInput struct {
	Type     string `json:"type"` // auto|curl|postman|postman_env|http|reqbox
	Content  string `json:"content"`
	FileName string `json:"fileName"`
}

type importedRef struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Requests int    `json:"requests,omitempty"`
}

type importOutput struct {
	Kind         string             `json:"kind"`
	Collections  []importedRef      `json:"collections"`
	Environments []importedRef      `json:"environments"`
	Proxies      []importedRef      `json:"proxies,omitempty"`
	Request      *model.RequestSpec `json:"request,omitempty"`
}

// parseCurl parses a cURL command and maps its -x proxy to a saved proxy with
// the same URL. Unknown proxies are ignored; imports never create proxies.
func (s *Server) parseCurl(ctx context.Context, cmd string) (model.RequestSpec, error) {
	spec, proxy, err := importers.ParseCurlProxy(cmd)
	if err == nil && proxy != "" {
		spec.Options.Proxy = s.matchSavedProxy(ctx, proxy)
	}
	return spec, err
}

func (s *Server) handleImportCurl(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !readJSON(w, r, &in) {
		return
	}
	spec, err := s.parseCurl(r.Context(), in.Content)
	if err != nil {
		writeError(w, http.StatusBadRequest, "cURL: "+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, importOutput{Kind: importers.KindCurl, Request: &spec,
		Collections: []importedRef{}, Environments: []importedRef{}})
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !readJSON(w, r, &in) {
		return
	}
	kind := in.Type
	if kind == "" || kind == "auto" {
		kind = importers.Detect(in.Content)
	}
	ctx := r.Context()
	out := importOutput{Kind: kind, Collections: []importedRef{}, Environments: []importedRef{}}

	addCollection := func(doc model.CollectionDoc) bool {
		id, err := s.store.ImportCollection(ctx, doc)
		if err != nil {
			writeStoreError(w, err)
			return false
		}
		c, _ := s.store.GetCollection(ctx, id)
		out.Collections = append(out.Collections, importedRef{ID: id, Name: c.Name, Requests: doc.CountRequests()})
		return true
	}
	addEnv := func(doc *model.EnvironmentDoc) bool {
		if doc == nil {
			return true
		}
		e, err := s.store.ImportEnvironment(ctx, *doc)
		if err != nil {
			writeStoreError(w, err)
			return false
		}
		out.Environments = append(out.Environments, importedRef{ID: e.ID, Name: e.Name})
		return true
	}

	switch kind {
	case importers.KindCurl:
		spec, err := s.parseCurl(ctx, in.Content)
		if err != nil {
			writeError(w, http.StatusBadRequest, "cURL: "+err.Error())
			return
		}
		out.Request = &spec
	case importers.KindPostman:
		doc, env, err := importers.ParsePostmanCollection([]byte(in.Content))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !addCollection(doc) || !addEnv(env) {
			return
		}
	case importers.KindPostmanEnv:
		env, err := importers.ParsePostmanEnvironment([]byte(in.Content))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if !addEnv(&env) {
			return
		}
	case importers.KindHTTPFile:
		name := in.FileName
		if name == "" {
			name = "HTTP file " + time.Now().Format("2006-01-02 15:04")
		}
		doc, env, err := importers.ParseHTTPFile(name, in.Content)
		if err != nil {
			writeError(w, http.StatusBadRequest, ".http: "+err.Error())
			return
		}
		if !addCollection(doc) || !addEnv(env) {
			return
		}
	case importers.KindReqBox:
		var b model.Backup
		if err := json.Unmarshal([]byte(in.Content), &b); err != nil {
			writeError(w, http.StatusBadRequest, "invalid ReqBox backup: "+err.Error())
			return
		}
		if b.Format != model.BackupFormat {
			writeError(w, http.StatusBadRequest, "not a ReqBox backup")
			return
		}
		// Proxies first, so request references can be remapped to new ids.
		ids := map[string]string{}
		for _, p := range b.Proxies {
			pw := p.Password
			np, err := s.store.CreateProxy(ctx, store.ProxyInput{Name: p.Name, URL: p.URL, Username: p.Username, Password: &pw})
			if err != nil {
				writeStoreError(w, fmt.Errorf("proxy %q: %w", p.Name, err))
				return
			}
			if p.ID != "" {
				ids[p.ID] = strconv.FormatInt(np.ID, 10)
			}
			out.Proxies = append(out.Proxies, importedRef{ID: np.ID, Name: np.Name})
		}
		for _, c := range b.Collections {
			c.RemapProxies(ids)
			if !addCollection(c) {
				return
			}
		}
		for i := range b.Environments {
			if !addEnv(&b.Environments[i]) {
				return
			}
		}
	default:
		writeError(w, http.StatusBadRequest, "unrecognised import format; paste a cURL command, Postman v2.1 collection/environment JSON, a .http file or a ReqBox backup")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

type exportCodeInput struct {
	Request       model.RequestSpec `json:"request"`
	Format        string            `json:"format"`
	Name          string            `json:"name"`
	Resolve       bool              `json:"resolve"` // substitute environment variables
	EnvironmentID *int64            `json:"environmentId"`
}

func (s *Server) handleExportCode(w http.ResponseWriter, r *http.Request) {
	in := exportCodeInput{Request: model.NewRequestSpec()}
	if !readJSON(w, r, &in) {
		return
	}
	spec := in.Request
	if in.Resolve {
		env, err := s.envFor(r.Context(), in.EnvironmentID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		spec = interpolate.New(env.VarMap()).Spec(spec)
	}
	var opts exporters.Options
	if strings.EqualFold(in.Format, "curl") {
		p, _, err := s.effectiveProxy(r.Context(), in.Request.Options.Proxy)
		if err != nil && !errors.Is(err, errProxyMissing) {
			writeStoreError(w, err)
			return
		}
		if p != nil {
			opts.Proxy = &exporters.Proxy{URL: p.URL, Username: p.Username, Password: p.Password}
		}
	}
	code, err := exporters.ExportWith(in.Format, in.Name, spec, opts)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"format": in.Format, "code": code})
}

func (s *Server) handleExportBackup(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cols, err := s.store.ExportAllCollections(ctx)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	envs, err := s.store.ListEnvironments(ctx)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	includeSecrets := truthy(r.URL.Query().Get("secrets"))
	proxies, err := s.store.ListProxies(ctx)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	b := model.Backup{Format: model.BackupFormat, Version: 1, ExportedAt: nowISO(), Collections: cols, Environments: []model.EnvironmentDoc{}}
	// Proxy credentials are always included so a restore brings back the full setup.
	for _, p := range proxies {
		b.Proxies = append(b.Proxies, model.ProxyDoc{ID: strconv.FormatInt(p.ID, 10), Name: p.Name, URL: p.URL, Username: p.Username, Password: p.Password})
	}
	for _, e := range envs {
		doc := model.EnvironmentDoc{Name: e.Name, Variables: []model.Variable{}}
		for _, v := range e.Variables {
			if v.Secret && !includeSecrets {
				v.Value = ""
			}
			doc.Variables = append(doc.Variables, v)
		}
		b.Environments = append(b.Environments, doc)
	}
	w.Header().Set("Content-Disposition", `attachment; filename="reqbox-backup-`+time.Now().Format("20060102-150405")+`.json"`)
	writeJSON(w, http.StatusOK, b)
}
