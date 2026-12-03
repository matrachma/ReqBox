package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/matrachma/reqbox/internal/exporters"
	"github.com/matrachma/reqbox/internal/importers"
	"github.com/matrachma/reqbox/internal/interpolate"
	"github.com/matrachma/reqbox/internal/model"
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
	Request      *model.RequestSpec `json:"request,omitempty"`
}

func (s *Server) handleImportCurl(w http.ResponseWriter, r *http.Request) {
	var in importInput
	if !readJSON(w, r, &in) {
		return
	}
	spec, err := importers.ParseCurl(in.Content)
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
		spec, err := importers.ParseCurl(in.Content)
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
		for _, c := range b.Collections {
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
	code, err := exporters.Export(in.Format, in.Name, spec)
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
	b := model.Backup{Format: model.BackupFormat, Version: 1, ExportedAt: nowISO(), Collections: cols, Environments: []model.EnvironmentDoc{}}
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
