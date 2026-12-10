package store

import (
	"context"
	"errors"
	"testing"

	"github.com/matrachma/reqbox/internal/db"
	"github.com/matrachma/reqbox/internal/model"
)

func newTestStore(t *testing.T, limit int) *Store {
	t.Helper()
	d, err := db.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return New(d, limit)
}

func TestMigrateIdempotent(t *testing.T) {
	s := newTestStore(t, 10)
	if err := db.Migrate(s.DB()); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
}

func TestCollectionTreeAndCascade(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t, 10)
	c, err := s.CreateCollection(ctx, "API", "")
	if err != nil {
		t.Fatal(err)
	}
	f1, err := s.CreateFolder(ctx, c.ID, nil, "Users")
	if err != nil {
		t.Fatal(err)
	}
	f2, err := s.CreateFolder(ctx, c.ID, &f1.ID, "Admin")
	if err != nil {
		t.Fatal(err)
	}
	spec := model.NewRequestSpec()
	spec.URL = "https://example.com/users"
	if _, err := s.CreateRequest(ctx, RequestInput{CollectionID: c.ID, FolderID: &f2.ID, Name: "List", Spec: spec}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateRequest(ctx, RequestInput{CollectionID: c.ID, Name: "Root", Spec: spec}); err != nil {
		t.Fatal(err)
	}

	tree, err := s.ListTree(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(tree) != 1 || len(tree[0].Requests) != 1 || len(tree[0].Folders) != 1 {
		t.Fatalf("unexpected tree: %+v", tree)
	}
	if got := tree[0].Folders[0].Folders[0].Requests[0].Name; got != "List" {
		t.Fatalf("nested request = %q", got)
	}

	// Cycle prevention.
	if _, err := s.UpdateFolder(ctx, f1.ID, "Users", &f2.ID); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected cycle error, got %v", err)
	}

	// Export / import round trip.
	doc, err := s.ExportCollection(ctx, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if doc.CountRequests() != 2 {
		t.Fatalf("export count = %d", doc.CountRequests())
	}
	if _, err := s.ImportCollection(ctx, doc); err != nil {
		t.Fatal(err)
	}

	if err := s.DeleteFolder(ctx, f1.ID); err != nil {
		t.Fatal(err)
	}
	tree, _ = s.ListTree(ctx)
	if len(tree[0].Folders) != 0 || len(tree[0].Requests) != 1 {
		t.Fatalf("cascade failed: %+v", tree[0])
	}
	if err := s.DeleteCollection(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	s.DB().QueryRow(`SELECT COUNT(*) FROM requests WHERE collection_id = ?`, c.ID).Scan(&n)
	if n != 0 {
		t.Fatalf("requests not cascaded: %d", n)
	}
}

func TestHistoryPrune(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t, 5)
	for i := 0; i < 12; i++ {
		if _, err := s.AddHistory(ctx, HistoryInput{Method: "GET", URL: "http://x", Request: model.NewRequestSpec()}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListHistory(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 5 || list[0].ID != 12 {
		t.Fatalf("got %d entries, first id %d", len(list), list[0].ID)
	}
}

func TestEnvironmentsAndActive(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t, 5)
	e, err := s.CreateEnvironment(ctx, "dev", []model.Variable{{Key: "host", Value: "a", Enabled: true}, {Key: "token", Value: "x", Secret: true, Enabled: true}})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetActiveEnvironment(ctx, &e.ID); err != nil {
		t.Fatal(err)
	}
	e, err = s.SetVariables(ctx, e.ID, map[string]string{"token": "y", "new": "z"}, []string{"token", "new"})
	if err != nil {
		t.Fatal(err)
	}
	m := e.VarMap()
	if m["token"] != "y" || m["new"] != "z" || !e.Variables[1].Secret {
		t.Fatalf("vars = %+v", e.Variables)
	}
	if err := s.DeleteEnvironment(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
	if id, _ := s.ActiveEnvironmentID(ctx); id != nil {
		t.Fatal("active env not cleared")
	}
}

func TestProxyPasswordPersistence(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t, 5)
	pw := "secret1"
	p, err := s.CreateProxy(ctx, ProxyInput{Name: "Burp", URL: "http://127.0.0.1:8080", Username: "u1", Password: &pw})
	if err != nil {
		t.Fatal(err)
	}
	if p.Password != "secret1" || !p.HasPassword {
		t.Fatalf("created = %+v", p)
	}

	// Update omitting password keeps "secret1".
	p, err = s.UpdateProxy(ctx, p.ID, ProxyInput{Name: "Burp2", URL: "http://127.0.0.1:8081", Username: "u2"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Password != "secret1" || !p.HasPassword {
		t.Fatalf("after nil update = %+v", p)
	}

	// Update with empty string clears password.
	empty := ""
	p, err = s.UpdateProxy(ctx, p.ID, ProxyInput{Name: "Burp2", URL: "http://127.0.0.1:8081", Username: "u2", Password: &empty})
	if err != nil {
		t.Fatal(err)
	}
	if p.Password != "" || p.HasPassword {
		t.Fatalf("after clear = %+v", p)
	}
}

func TestDefaultProxyLifecycle(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t, 5)

	p1, err := s.CreateProxy(ctx, ProxyInput{Name: "P1", URL: "http://127.0.0.1:8080"})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetDefaultProxy(ctx, &p1.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteProxy(ctx, p1.ID); err != nil {
		t.Fatal(err)
	}
	if v, err := s.GetSetting(ctx, defaultProxyKey); err != nil || v != "" {
		t.Fatalf("default_proxy_id not cleared on delete: %q (%v)", v, err)
	}

	// Dangling default_proxy_id is treated as unset.
	if err := s.SetSetting(ctx, defaultProxyKey, "99999"); err != nil {
		t.Fatal(err)
	}
	id, err := s.DefaultProxyID(ctx)
	if err != nil || id != nil {
		t.Fatalf("dangling DefaultProxyID = %v, %v; want nil, nil", id, err)
	}
}

func TestGetHistorySignatureErrors(t *testing.T) {
	ctx := context.Background()
	s := newTestStore(t, 5)

	id, err := s.AddHistory(ctx, HistoryInput{Method: "GET", URL: "http://x", Request: model.NewRequestSpec()})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{"", "null"} {
		if _, err := s.DB().ExecContext(ctx, `UPDATE history SET signature = ? WHERE id = ?`, raw, id); err != nil {
			t.Fatal(err)
		}
		entry, err := s.GetHistory(ctx, id)
		if err != nil || entry.Signature != nil {
			t.Fatalf("GetHistory(%q) = (%+v, %v), want nil signature and nil error", raw, entry.Signature, err)
		}
	}

	if _, err := s.DB().ExecContext(ctx, `UPDATE history SET signature = '{not-json' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetHistory(ctx, id); err == nil {
		t.Fatal("expected error for malformed history.signature JSON")
	}
}
