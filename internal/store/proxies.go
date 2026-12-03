package store

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"strconv"
	"strings"
)

const defaultProxyKey = "default_proxy_id"

// DefaultProxyKey is the settings key holding the global default proxy id.
const DefaultProxyKey = defaultProxyKey

// Proxy is a saved proxy. The password is never serialised; HasPassword
// tells the UI whether one is stored.
type Proxy struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Username    string `json:"username"`
	Password    string `json:"-"`
	HasPassword bool   `json:"hasPassword"`
	CreatedAt   string `json:"createdAt"`
}

// ProxyInput creates or updates a proxy. On update a nil Password keeps the
// stored one; an empty string clears it.
type ProxyInput struct {
	Name     string  `json:"name"`
	URL      string  `json:"url"`
	Username string  `json:"username"`
	Password *string `json:"password"`
}

// ProxySchemes are the accepted proxy URL schemes.
var ProxySchemes = []string{"http", "https", "socks5", "socks5h"}

// ValidateProxyURL checks a proxy URL: a supported scheme, a host, a port and
// no userinfo (credentials go in the username/password fields).
func ValidateProxyURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return invalidf("proxy URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.Contains(raw, "://") {
		return invalidf("proxy URL must look like scheme://host:port, e.g. http://127.0.0.1:8080")
	}
	scheme := strings.ToLower(u.Scheme)
	ok := false
	for _, s := range ProxySchemes {
		ok = ok || s == scheme
	}
	if !ok {
		return invalidf("proxy URL scheme must be http, https, socks5 or socks5h (got %q)", u.Scheme)
	}
	if u.User != nil {
		return invalidf("don't put credentials in the proxy URL; use the username and password fields")
	}
	if u.Hostname() == "" {
		return invalidf("proxy URL needs a host")
	}
	if u.Port() == "" {
		return invalidf("proxy URL needs a port, e.g. %s://%s:8080", scheme, u.Hostname())
	}
	if p, err := strconv.Atoi(u.Port()); err != nil || p <= 0 || p > 65535 {
		return invalidf("proxy URL port must be between 1 and 65535")
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return invalidf("proxy URL must not have a path or query")
	}
	return nil
}

func cleanProxyInput(in *ProxyInput) error {
	in.Name = strings.TrimSpace(in.Name)
	in.URL = strings.TrimSuffix(strings.TrimSpace(in.URL), "/")
	in.Username = strings.TrimSpace(in.Username)
	if in.Name == "" {
		return invalidf("proxy name is required")
	}
	return ValidateProxyURL(in.URL)
}

func scanProxy(scan func(dest ...any) error) (Proxy, error) {
	var p Proxy
	err := scan(&p.ID, &p.Name, &p.URL, &p.Username, &p.Password, &p.CreatedAt)
	p.HasPassword = p.Password != ""
	return p, err
}

const proxyCols = `id, name, url, username, password, created_at`

// ListProxies returns all saved proxies, oldest first.
func (s *Store) ListProxies(ctx context.Context) ([]Proxy, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+proxyCols+` FROM proxies ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Proxy{}
	for rows.Next() {
		p, err := scanProxy(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// GetProxy fetches one proxy, including its password.
func (s *Store) GetProxy(ctx context.Context, id int64) (Proxy, error) {
	p, err := scanProxy(s.db.QueryRowContext(ctx, `SELECT `+proxyCols+` FROM proxies WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// CreateProxy validates and inserts a proxy.
func (s *Store) CreateProxy(ctx context.Context, in ProxyInput) (Proxy, error) {
	if err := cleanProxyInput(&in); err != nil {
		return Proxy{}, err
	}
	pw := ""
	if in.Password != nil {
		pw = *in.Password
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO proxies(name, url, username, password) VALUES(?, ?, ?, ?)`,
		in.Name, in.URL, in.Username, pw)
	if err != nil {
		return Proxy{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetProxy(ctx, id)
}

// UpdateProxy validates and replaces a proxy. A nil password keeps the
// stored one.
func (s *Store) UpdateProxy(ctx context.Context, id int64, in ProxyInput) (Proxy, error) {
	if err := cleanProxyInput(&in); err != nil {
		return Proxy{}, err
	}
	var (
		res sql.Result
		err error
	)
	if in.Password == nil {
		res, err = s.db.ExecContext(ctx, `UPDATE proxies SET name = ?, url = ?, username = ? WHERE id = ?`,
			in.Name, in.URL, in.Username, id)
	} else {
		res, err = s.db.ExecContext(ctx, `UPDATE proxies SET name = ?, url = ?, username = ?, password = ? WHERE id = ?`,
			in.Name, in.URL, in.Username, *in.Password, id)
	}
	if err != nil {
		return Proxy{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Proxy{}, ErrNotFound
	}
	return s.GetProxy(ctx, id)
}

// DeleteProxy removes a proxy and, in the same transaction, clears the
// default if it pointed at it. Requests referencing the proxy are left as-is
// so a later send fails loudly instead of silently going direct.
func (s *Store) DeleteProxy(ctx context.Context, id int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM proxies WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ? AND value = ?`, defaultProxyKey, strconv.FormatInt(id, 10))
		return err
	})
}

// DefaultProxyID returns the global default proxy id, if any.
func (s *Store) DefaultProxyID(ctx context.Context) (*int64, error) {
	v, err := s.GetSetting(ctx, defaultProxyKey)
	if err != nil || v == "" {
		return nil, err
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil, nil
	}
	return &id, nil
}

// SetDefaultProxy sets (or clears, when id is nil) the global default proxy.
func (s *Store) SetDefaultProxy(ctx context.Context, id *int64) error {
	if id == nil {
		return s.DeleteSetting(ctx, defaultProxyKey)
	}
	if _, err := s.GetProxy(ctx, *id); err != nil {
		return err
	}
	return s.SetSetting(ctx, defaultProxyKey, strconv.FormatInt(*id, 10))
}
