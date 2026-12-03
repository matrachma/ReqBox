package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

// Collection is a top-level container.
type Collection struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	SortOrder   int    `json:"sortOrder"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

// Folder lives in a collection, optionally nested in another folder.
type Folder struct {
	ID           int64  `json:"id"`
	CollectionID int64  `json:"collectionId"`
	ParentID     *int64 `json:"parentId"`
	Name         string `json:"name"`
	SortOrder    int    `json:"sortOrder"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
}

// Request is a saved request.
type Request struct {
	ID           int64             `json:"id"`
	CollectionID int64             `json:"collectionId"`
	FolderID     *int64            `json:"folderId"`
	Name         string            `json:"name"`
	Method       string            `json:"method"`
	URL          string            `json:"url"`
	Spec         model.RequestSpec `json:"spec"`
	SortOrder    int               `json:"sortOrder"`
	CreatedAt    string            `json:"createdAt"`
	UpdatedAt    string            `json:"updatedAt"`
}

// RequestSummary is a lightweight request listing entry.
type RequestSummary struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Method    string `json:"method"`
	URL       string `json:"url"`
	SortOrder int    `json:"sortOrder"`
}

// FolderNode is a folder with its children.
type FolderNode struct {
	Folder
	Folders  []*FolderNode    `json:"folders"`
	Requests []RequestSummary `json:"requests"`
}

// CollectionNode is a collection with its full tree.
type CollectionNode struct {
	Collection
	Folders  []*FolderNode    `json:"folders"`
	Requests []RequestSummary `json:"requests"`
}

// --- collections ---

// ListTree returns all collections with nested folders and request summaries.
func (s *Store) ListTree(ctx context.Context) ([]*CollectionNode, error) {
	cols, err := s.ListCollections(ctx)
	if err != nil {
		return nil, err
	}
	nodes := make([]*CollectionNode, 0, len(cols))
	byCol := map[int64]*CollectionNode{}
	for _, c := range cols {
		n := &CollectionNode{Collection: c, Folders: []*FolderNode{}, Requests: []RequestSummary{}}
		nodes = append(nodes, n)
		byCol[c.ID] = n
	}

	rows, err := s.db.QueryContext(ctx, `SELECT id, collection_id, parent_id, name, sort_order, created_at, updated_at
		FROM folders ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	var folders []*FolderNode
	byFolder := map[int64]*FolderNode{}
	for rows.Next() {
		var f Folder
		var parent sql.NullInt64
		if err := rows.Scan(&f.ID, &f.CollectionID, &parent, &f.Name, &f.SortOrder, &f.CreatedAt, &f.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		f.ParentID = ptrFromNull(parent)
		fn := &FolderNode{Folder: f, Folders: []*FolderNode{}, Requests: []RequestSummary{}}
		folders = append(folders, fn)
		byFolder[f.ID] = fn
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, f := range folders {
		if f.ParentID != nil {
			if p, ok := byFolder[*f.ParentID]; ok {
				p.Folders = append(p.Folders, f)
				continue
			}
		}
		if c, ok := byCol[f.CollectionID]; ok {
			c.Folders = append(c.Folders, f)
		}
	}

	rrows, err := s.db.QueryContext(ctx, `SELECT id, collection_id, folder_id, name, method, url, sort_order
		FROM requests ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rrows.Close()
	for rrows.Next() {
		var r RequestSummary
		var colID int64
		var folder sql.NullInt64
		if err := rrows.Scan(&r.ID, &colID, &folder, &r.Name, &r.Method, &r.URL, &r.SortOrder); err != nil {
			return nil, err
		}
		if folder.Valid {
			if f, ok := byFolder[folder.Int64]; ok {
				f.Requests = append(f.Requests, r)
				continue
			}
		}
		if c, ok := byCol[colID]; ok {
			c.Requests = append(c.Requests, r)
		}
	}
	return nodes, rrows.Err()
}

// ListCollections returns all collections.
func (s *Store) ListCollections(ctx context.Context) ([]Collection, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, description, sort_order, created_at, updated_at
		FROM collections ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Collection{}
	for rows.Next() {
		var c Collection
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// GetCollection fetches a collection.
func (s *Store) GetCollection(ctx context.Context, id int64) (Collection, error) {
	return getCollection(ctx, s.db, id)
}

func getCollection(ctx context.Context, q querier, id int64) (Collection, error) {
	var c Collection
	err := q.QueryRowContext(ctx, `SELECT id, name, description, sort_order, created_at, updated_at
		FROM collections WHERE id = ?`, id).Scan(&c.ID, &c.Name, &c.Description, &c.SortOrder, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

// CreateCollection inserts a collection.
func (s *Store) CreateCollection(ctx context.Context, name, description string) (Collection, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Collection{}, invalidf("collection name is required")
	}
	id, err := createCollection(ctx, s.db, name, description)
	if err != nil {
		return Collection{}, err
	}
	return s.GetCollection(ctx, id)
}

func createCollection(ctx context.Context, q querier, name, description string) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO collections(name, description, sort_order)
		VALUES(?, ?, COALESCE((SELECT MAX(sort_order) + 1 FROM collections), 0))`, name, description)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateCollection renames / re-describes a collection.
func (s *Store) UpdateCollection(ctx context.Context, id int64, name, description string) (Collection, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Collection{}, invalidf("collection name is required")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE collections SET name = ?, description = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, name, description, id)
	if err != nil {
		return Collection{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Collection{}, ErrNotFound
	}
	return s.GetCollection(ctx, id)
}

// DeleteCollection deletes a collection and everything in it.
func (s *Store) DeleteCollection(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM collections WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- folders ---

// GetFolder fetches a folder.
func (s *Store) GetFolder(ctx context.Context, id int64) (Folder, error) {
	return getFolder(ctx, s.db, id)
}

func getFolder(ctx context.Context, q querier, id int64) (Folder, error) {
	var f Folder
	var parent sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT id, collection_id, parent_id, name, sort_order, created_at, updated_at
		FROM folders WHERE id = ?`, id).Scan(&f.ID, &f.CollectionID, &parent, &f.Name, &f.SortOrder, &f.CreatedAt, &f.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return f, ErrNotFound
	}
	f.ParentID = ptrFromNull(parent)
	return f, err
}

// CreateFolder inserts a folder.
func (s *Store) CreateFolder(ctx context.Context, collectionID int64, parentID *int64, name string) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, invalidf("folder name is required")
	}
	var id int64
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := getCollection(ctx, tx, collectionID); err != nil {
			return invalidf("collection %d does not exist", collectionID)
		}
		if parentID != nil {
			p, err := getFolder(ctx, tx, *parentID)
			if err != nil || p.CollectionID != collectionID {
				return invalidf("parent folder must exist in the same collection")
			}
		}
		var err error
		id, err = createFolder(ctx, tx, collectionID, parentID, name)
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	return s.GetFolder(ctx, id)
}

func createFolder(ctx context.Context, q querier, collectionID int64, parentID *int64, name string) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO folders(collection_id, parent_id, name, sort_order)
		VALUES(?, ?, ?, COALESCE((SELECT MAX(sort_order) + 1 FROM folders WHERE collection_id = ?), 0))`,
		collectionID, nullInt(parentID), name, collectionID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateFolder renames and/or re-parents a folder within its collection.
func (s *Store) UpdateFolder(ctx context.Context, id int64, name string, parentID *int64) (Folder, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Folder{}, invalidf("folder name is required")
	}
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		f, err := getFolder(ctx, tx, id)
		if err != nil {
			return err
		}
		if parentID != nil {
			// Walk up from the new parent to make sure we don't create a cycle.
			cur := *parentID
			for {
				if cur == id {
					return invalidf("cannot move a folder into itself")
				}
				p, err := getFolder(ctx, tx, cur)
				if err != nil {
					return invalidf("parent folder does not exist")
				}
				if p.CollectionID != f.CollectionID {
					return invalidf("parent folder must be in the same collection")
				}
				if p.ParentID == nil {
					break
				}
				cur = *p.ParentID
			}
		}
		_, err = tx.ExecContext(ctx, `UPDATE folders SET name = ?, parent_id = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, name, nullInt(parentID), id)
		return err
	})
	if err != nil {
		return Folder{}, err
	}
	return s.GetFolder(ctx, id)
}

// DeleteFolder deletes a folder and everything in it.
func (s *Store) DeleteFolder(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM folders WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- requests ---

// RequestInput is used to create/update requests.
type RequestInput struct {
	CollectionID int64             `json:"collectionId"`
	FolderID     *int64            `json:"folderId"`
	Name         string            `json:"name"`
	Spec         model.RequestSpec `json:"spec"`
}

func (s *Store) validateLocation(ctx context.Context, q querier, collectionID int64, folderID *int64) error {
	if _, err := getCollection(ctx, q, collectionID); err != nil {
		return invalidf("collection %d does not exist", collectionID)
	}
	if folderID != nil {
		f, err := getFolder(ctx, q, *folderID)
		if err != nil || f.CollectionID != collectionID {
			return invalidf("folder must exist in the same collection")
		}
	}
	return nil
}

// GetRequest fetches a request with its full spec.
func (s *Store) GetRequest(ctx context.Context, id int64) (Request, error) {
	var r Request
	var folder sql.NullInt64
	var spec string
	err := s.db.QueryRowContext(ctx, `SELECT id, collection_id, folder_id, name, method, url, spec, sort_order, created_at, updated_at
		FROM requests WHERE id = ?`, id).Scan(&r.ID, &r.CollectionID, &folder, &r.Name, &r.Method, &r.URL, &spec, &r.SortOrder, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	if err != nil {
		return r, err
	}
	r.FolderID = ptrFromNull(folder)
	if err := json.Unmarshal([]byte(spec), &r.Spec); err != nil {
		r.Spec = model.NewRequestSpec()
	}
	return r, nil
}

// CreateRequest inserts a request.
func (s *Store) CreateRequest(ctx context.Context, in RequestInput) (Request, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = "New Request"
	}
	in.Spec.Normalize()
	var id int64
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if err := s.validateLocation(ctx, tx, in.CollectionID, in.FolderID); err != nil {
			return err
		}
		var err error
		id, err = createRequest(ctx, tx, in)
		return err
	})
	if err != nil {
		return Request{}, err
	}
	return s.GetRequest(ctx, id)
}

func createRequest(ctx context.Context, q querier, in RequestInput) (int64, error) {
	res, err := q.ExecContext(ctx, `INSERT INTO requests(collection_id, folder_id, name, method, url, spec, sort_order)
		VALUES(?, ?, ?, ?, ?, ?, COALESCE((SELECT MAX(sort_order) + 1 FROM requests WHERE collection_id = ?), 0))`,
		in.CollectionID, nullInt(in.FolderID), in.Name, in.Spec.Method, in.Spec.URL, mustJSON(in.Spec), in.CollectionID)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateRequest replaces a request's name, location and spec.
func (s *Store) UpdateRequest(ctx context.Context, id int64, in RequestInput) (Request, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return Request{}, invalidf("request name is required")
	}
	in.Spec.Normalize()
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if err := s.validateLocation(ctx, tx, in.CollectionID, in.FolderID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, `UPDATE requests SET collection_id = ?, folder_id = ?, name = ?, method = ?, url = ?, spec = ?,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`,
			in.CollectionID, nullInt(in.FolderID), in.Name, in.Spec.Method, in.Spec.URL, mustJSON(in.Spec), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return Request{}, err
	}
	return s.GetRequest(ctx, id)
}

// DeleteRequest deletes a request.
func (s *Store) DeleteRequest(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM requests WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// DuplicateRequest copies a request next to the original.
func (s *Store) DuplicateRequest(ctx context.Context, id int64) (Request, error) {
	r, err := s.GetRequest(ctx, id)
	if err != nil {
		return Request{}, err
	}
	return s.CreateRequest(ctx, RequestInput{
		CollectionID: r.CollectionID, FolderID: r.FolderID, Name: r.Name + " (copy)", Spec: r.Spec,
	})
}

// --- trees (import / export) ---

// ImportCollection creates a collection (with folders and requests) from a
// portable document, returning the new collection id.
func (s *Store) ImportCollection(ctx context.Context, doc model.CollectionDoc) (int64, error) {
	name := strings.TrimSpace(doc.Name)
	if name == "" {
		name = "Imported Collection"
	}
	var colID int64
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var err error
		colID, err = createCollection(ctx, tx, name, doc.Description)
		if err != nil {
			return err
		}
		return importItems(ctx, tx, colID, nil, doc.Folders, doc.Requests)
	})
	return colID, err
}

func importItems(ctx context.Context, tx *sql.Tx, colID int64, parent *int64, folders []model.FolderDoc, reqs []model.RequestDoc) error {
	for _, f := range folders {
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = "Folder"
		}
		fid, err := createFolder(ctx, tx, colID, parent, name)
		if err != nil {
			return err
		}
		if err := importItems(ctx, tx, colID, &fid, f.Folders, f.Requests); err != nil {
			return err
		}
	}
	for _, r := range reqs {
		r.Spec.Normalize()
		name := strings.TrimSpace(r.Name)
		if name == "" {
			name = r.Spec.Method + " " + r.Spec.URL
		}
		if _, err := createRequest(ctx, tx, RequestInput{CollectionID: colID, FolderID: parent, Name: name, Spec: r.Spec}); err != nil {
			return err
		}
	}
	return nil
}

// ExportCollection builds a portable document for a collection.
func (s *Store) ExportCollection(ctx context.Context, id int64) (model.CollectionDoc, error) {
	tree, err := s.ListTree(ctx)
	if err != nil {
		return model.CollectionDoc{}, err
	}
	for _, c := range tree {
		if c.ID == id {
			return s.collectionDoc(ctx, c)
		}
	}
	return model.CollectionDoc{}, ErrNotFound
}

func (s *Store) collectionDoc(ctx context.Context, c *CollectionNode) (model.CollectionDoc, error) {
	doc := model.CollectionDoc{Name: c.Name, Description: c.Description}
	var err error
	if doc.Requests, err = s.requestDocs(ctx, c.Requests); err != nil {
		return doc, err
	}
	if doc.Folders, err = s.folderDocs(ctx, c.Folders); err != nil {
		return doc, err
	}
	return doc, nil
}

func (s *Store) folderDocs(ctx context.Context, fs []*FolderNode) ([]model.FolderDoc, error) {
	out := []model.FolderDoc{}
	for _, f := range fs {
		reqs, err := s.requestDocs(ctx, f.Requests)
		if err != nil {
			return nil, err
		}
		sub, err := s.folderDocs(ctx, f.Folders)
		if err != nil {
			return nil, err
		}
		out = append(out, model.FolderDoc{Name: f.Name, Folders: sub, Requests: reqs})
	}
	return out, nil
}

func (s *Store) requestDocs(ctx context.Context, rs []RequestSummary) ([]model.RequestDoc, error) {
	out := []model.RequestDoc{}
	for _, r := range rs {
		full, err := s.GetRequest(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, model.RequestDoc{Name: full.Name, Spec: full.Spec})
	}
	return out, nil
}

// ExportAllCollections returns every collection as portable documents.
func (s *Store) ExportAllCollections(ctx context.Context) ([]model.CollectionDoc, error) {
	tree, err := s.ListTree(ctx)
	if err != nil {
		return nil, err
	}
	out := []model.CollectionDoc{}
	for _, c := range tree {
		d, err := s.collectionDoc(ctx, c)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}
