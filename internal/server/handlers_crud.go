package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
	"github.com/matrachma/reqbox/internal/store"
)

// --- collections ---

func (s *Server) handleListTree(w http.ResponseWriter, r *http.Request) {
	tree, err := s.store.ListTree(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, tree)
}

type collectionInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	var in collectionInput
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.store.CreateCollection(r.Context(), in.Name, in.Description)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

func (s *Server) handleGetCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	c, err := s.store.GetCollection(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleUpdateCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in collectionInput
	if !readJSON(w, r, &in) {
		return
	}
	c, err := s.store.UpdateCollection(r.Context(), id, in.Name, in.Description)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteCollection(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleExportCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	doc, err := s.store.ExportCollection(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	backup := model.Backup{Format: model.BackupFormat, Version: 1, ExportedAt: nowISO(),
		Collections: []model.CollectionDoc{doc}, Environments: []model.EnvironmentDoc{}}
	w.Header().Set("Content-Disposition", `attachment; filename="`+safeFileName(doc.Name)+`.reqbox.json"`)
	writeJSON(w, http.StatusOK, backup)
}

// --- folders ---

type folderInput struct {
	CollectionID int64  `json:"collectionId"`
	ParentID     *int64 `json:"parentId"`
	Name         string `json:"name"`
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var in folderInput
	if !readJSON(w, r, &in) {
		return
	}
	f, err := s.store.CreateFolder(r.Context(), in.CollectionID, in.ParentID, in.Name)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) handleUpdateFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in folderInput
	if !readJSON(w, r, &in) {
		return
	}
	f, err := s.store.UpdateFolder(r.Context(), id, in.Name, in.ParentID)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteFolder(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- requests ---

func (s *Server) handleCreateRequest(w http.ResponseWriter, r *http.Request) {
	var in store.RequestInput
	in.Spec = model.NewRequestSpec()
	if !readJSON(w, r, &in) {
		return
	}
	req, err := s.store.CreateRequest(r.Context(), in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

func (s *Server) handleGetRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	req, err := s.store.GetRequest(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) handleUpdateRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in store.RequestInput
	if !readJSON(w, r, &in) {
		return
	}
	req, err := s.store.UpdateRequest(r.Context(), id, in)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (s *Server) handleDeleteRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteRequest(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDuplicateRequest(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	req, err := s.store.DuplicateRequest(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, req)
}

// --- environments ---

type envInput struct {
	Name      string           `json:"name"`
	Variables []model.Variable `json:"variables"`
}

type envList struct {
	ActiveID     *int64              `json:"activeId"`
	Environments []store.Environment `json:"environments"`
}

func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	envs, err := s.store.ListEnvironments(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	active, err := s.store.ActiveEnvironmentID(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, envList{ActiveID: active, Environments: envs})
}

func (s *Server) handleCreateEnvironment(w http.ResponseWriter, r *http.Request) {
	var in envInput
	if !readJSON(w, r, &in) {
		return
	}
	e, err := s.store.CreateEnvironment(r.Context(), in.Name, in.Variables)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func (s *Server) handleGetEnvironment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	e, err := s.store.GetEnvironment(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleUpdateEnvironment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in envInput
	if !readJSON(w, r, &in) {
		return
	}
	e, err := s.store.UpdateEnvironment(r.Context(), id, in.Name, in.Variables)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) handleDeleteEnvironment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteEnvironment(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetActiveEnvironment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID *int64 `json:"id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.store.SetActiveEnvironment(r.Context(), in.ID); err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"activeId": in.ID})
}

// --- proxies ---

type proxyInput struct {
	Name     string  `json:"name"`
	URL      string  `json:"url"`
	Username string  `json:"username"`
	Password *string `json:"password"`
}

func (s *Server) handleListProxies(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListProxies(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleCreateProxy(w http.ResponseWriter, r *http.Request) {
	var in proxyInput
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.CreateProxy(r.Context(), store.ProxyInput{
		Name:     in.Name,
		URL:      in.URL,
		Username: in.Username,
		Password: in.Password,
	})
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
	var in proxyInput
	if !readJSON(w, r, &in) {
		return
	}
	p, err := s.store.UpdateProxy(r.Context(), id, store.ProxyInput{
		Name:     in.Name,
		URL:      in.URL,
		Username: in.Username,
		Password: in.Password,
	})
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

// --- history ---

func (s *Server) handleListHistory(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.store.ListHistory(r.Context(), limit)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) handleGetHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	h, err := s.store.GetHistory(r.Context(), id)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, h)
}

func (s *Server) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.store.DeleteHistory(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearHistory(w http.ResponseWriter, r *http.Request) {
	if err := s.store.ClearHistory(r.Context()); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- settings (UI preferences; keys starting with "_" are internal) ---

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	m, err := s.store.AllSettings(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	delete(m, "active_environment_id")
	delete(m, "default_proxy_id")
	writeJSON(w, http.StatusOK, m)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if !readJSON(w, r, &in) {
		return
	}
	for k, v := range in {
		k = strings.TrimSpace(k)
		if k == "" || strings.HasPrefix(k, "_") || k == "active_environment_id" || k == "default_proxy_id" || len(k) > 100 || len(v) > 64<<10 {
			writeError(w, http.StatusBadRequest, "invalid setting key: "+k)
			return
		}
	}
	for k, v := range in {
		if err := s.store.SetSetting(r.Context(), strings.TrimSpace(k), v); err != nil {
			writeStoreError(w, err)
			return
		}
	}
	s.handleGetSettings(w, r)
}
