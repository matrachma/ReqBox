package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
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

func (s *Server) handleImportCurl(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !readJSON(w, r, &in) {
		return
	}
	spec, ok := s.importCurlResponse(w, r.Context(), in.Content)
	if !ok {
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
		spec, ok := s.importCurlResponse(w, ctx, in.Content)
		if !ok {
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
		idMap := make(map[string]string, len(b.Proxies))
		for _, p := range b.Proxies {
			pw := p.Password
			created, err := s.store.CreateProxy(ctx, store.ProxyInput{
				Name:     p.Name,
				URL:      p.URL,
				Username: p.Username,
				Password: &pw,
			})
			if err != nil {
				writeStoreError(w, err)
				return
			}
			out.Proxies = append(out.Proxies, importedRef{ID: created.ID, Name: created.Name})
			if p.ID > 0 {
				idMap[strconv.FormatInt(p.ID, 10)] = strconv.FormatInt(created.ID, 10)
			}
		}
		for i := range b.Collections {
			remapCollectionProxies(&b.Collections[i], idMap)
			if !addCollection(b.Collections[i]) {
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
	var opts exporters.ExportOptions
	if strings.EqualFold(in.Format, "curl") {
		proxy, err := s.resolveExportProxy(r.Context(), spec.Options.Proxy)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		opts.Proxy = proxy
	}
	code, err := exporters.ExportWithOptions(in.Format, in.Name, spec, opts)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"format": in.Format, "code": code})
}

func (s *Server) importCurlResponse(w http.ResponseWriter, ctx context.Context, content string) (model.RequestSpec, bool) {
	spec, proxyURL, err := importers.ParseCurlWithProxy(content)
	if err != nil {
		writeError(w, http.StatusBadRequest, "cURL: "+err.Error())
		return spec, false
	}
	if proxyURL != "" {
		matchedID, err := s.matchSavedProxy(ctx, proxyURL)
		if err != nil {
			writeStoreError(w, err)
			return spec, false
		}
		if matchedID != "" {
			spec.Options.Proxy = matchedID
		}
	}
	return spec, true
}

func normalizeProxyMatchURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" {
		u.Scheme = strings.ToLower(u.Scheme)
		return u.String()
	}
	return raw
}

func (s *Server) matchSavedProxy(ctx context.Context, rawURL string) (string, error) {
	target := normalizeProxyMatchURL(rawURL)
	if target == "" {
		return "", nil
	}
	proxies, err := s.store.ListProxies(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range proxies {
		if p.URL == target {
			return strconv.FormatInt(p.ID, 10), nil
		}
	}
	return "", nil
}

func (s *Server) resolveExportProxy(ctx context.Context, choice string) (*exporters.Proxy, error) {
	choice = strings.TrimSpace(choice)
	if choice == "direct" {
		return nil, nil
	}
	var id int64
	if choice == "" {
		defID, err := s.store.DefaultProxyID(ctx)
		if err != nil || defID == nil {
			return nil, err
		}
		id = *defID
	} else {
		parsed, err := strconv.ParseInt(choice, 10, 64)
		if err != nil || parsed <= 0 {
			return nil, nil
		}
		id = parsed
	}
	p, err := s.store.GetProxy(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &exporters.Proxy{URL: p.URL, Username: p.Username, Password: p.Password}, nil
}

func remapCollectionProxies(col *model.CollectionDoc, idMap map[string]string) {
	if len(idMap) == 0 {
		return
	}
	remapRequestProxies(col.Requests, idMap)
	remapFolderProxies(col.Folders, idMap)
}

func remapFolderProxies(folders []model.FolderDoc, idMap map[string]string) {
	for i := range folders {
		remapRequestProxies(folders[i].Requests, idMap)
		remapFolderProxies(folders[i].Folders, idMap)
	}
}

func remapRequestProxies(reqs []model.RequestDoc, idMap map[string]string) {
	for i := range reqs {
		if newID, ok := idMap[reqs[i].Spec.Options.Proxy]; ok {
			reqs[i].Spec.Options.Proxy = newID
		}
	}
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
	proxies, err := s.store.ListProxies(ctx)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	includeSecrets := truthy(r.URL.Query().Get("secrets"))
	b := model.Backup{
		Format:       model.BackupFormat,
		Version:      1,
		ExportedAt:   nowISO(),
		Collections:  cols,
		Environments: []model.EnvironmentDoc{},
		Proxies:      []model.ProxyDoc{},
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
	for _, p := range proxies {
		b.Proxies = append(b.Proxies, model.ProxyDoc{
			ID:       p.ID,
			Name:     p.Name,
			URL:      p.URL,
			Username: p.Username,
			Password: p.Password,
		})
	}
	w.Header().Set("Content-Disposition", `attachment; filename="reqbox-backup-`+time.Now().Format("20060102-150405")+`.json"`)
	writeJSON(w, http.StatusOK, b)
}
