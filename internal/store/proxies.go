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

// Proxy is a saved HTTP/HTTPS/SOCKS5 proxy configuration.
// Password is never serialized to JSON; HasPassword indicates whether one is stored.
type Proxy struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Username    string `json:"username"`
	Password    string `json:"-"`
	HasPassword bool   `json:"hasPassword"`
	CreatedAt   string `json:"createdAt"`
}

// ProxyInput is the payload for creating or updating a saved proxy.
// On update, a nil Password preserves the existing stored password, while an
// empty string clears it.
type ProxyInput struct {
	Name     string
	URL      string
	Username string
	Password *string
}

func validateProxy(in ProxyInput) (name, cleanURL string, err error) {
	name = strings.TrimSpace(in.Name)
	if name == "" {
		return "", "", invalidf("proxy name is required")
	}
	rawURL := strings.TrimSpace(in.URL)
	if rawURL == "" {
		return "", "", invalidf("proxy URL is required")
	}
	if !strings.Contains(rawURL, "://") {
		return "", "", invalidf("proxy URL scheme must be http, https, socks5, or socks5h")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", "", invalidf("invalid proxy URL: %v", err)
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", "", invalidf("proxy URL scheme must be http, https, socks5, or socks5h")
	}
	if u.User != nil {
		return "", "", invalidf("proxy URL must not include credentials; use the username and password fields instead")
	}
	if u.Hostname() == "" {
		return "", "", invalidf("proxy URL must include a host")
	}
	portStr := u.Port()
	if portStr == "" {
		return "", "", invalidf("proxy URL must include a port")
	}
	if port, err := strconv.Atoi(portStr); err != nil || port < 1 || port > 65535 {
		return "", "", invalidf("proxy URL port must be between 1 and 65535")
	}
	u.Scheme = scheme
	return name, u.String(), nil
}

func scanProxy(scan func(dest ...any) error) (Proxy, error) {
	var p Proxy
	if err := scan(&p.ID, &p.Name, &p.URL, &p.Username, &p.Password, &p.CreatedAt); err != nil {
		return p, err
	}
	p.HasPassword = p.Password != ""
	return p, nil
}

func getProxy(ctx context.Context, q querier, id int64) (Proxy, error) {
	p, err := scanProxy(q.QueryRowContext(ctx,
		`SELECT id, name, url, username, password, created_at FROM proxies WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	return p, err
}

// ListProxies returns all saved proxies ordered by creation id.
func (s *Store) ListProxies(ctx context.Context) ([]Proxy, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, url, username, password, created_at FROM proxies ORDER BY id`)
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

// GetProxy fetches a single saved proxy by id.
func (s *Store) GetProxy(ctx context.Context, id int64) (Proxy, error) {
	return getProxy(ctx, s.db, id)
}

// CreateProxy validates and stores a new saved proxy.
func (s *Store) CreateProxy(ctx context.Context, in ProxyInput) (Proxy, error) {
	name, cleanURL, err := validateProxy(in)
	if err != nil {
		return Proxy{}, err
	}
	password := ""
	if in.Password != nil {
		password = *in.Password
	}
	var id int64
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO proxies(name, url, username, password) VALUES(?, ?, ?, ?)`,
			name, cleanURL, in.Username, password)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if err != nil {
		return Proxy{}, err
	}
	return s.GetProxy(ctx, id)
}

// UpdateProxy validates and updates a saved proxy. When in.Password is nil,
// the existing stored password is kept; when non-nil, it replaces it.
func (s *Store) UpdateProxy(ctx context.Context, id int64, in ProxyInput) (Proxy, error) {
	name, cleanURL, err := validateProxy(in)
	if err != nil {
		return Proxy{}, err
	}
	var out Proxy
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		var res sql.Result
		var err error
		if in.Password != nil {
			res, err = tx.ExecContext(ctx,
				`UPDATE proxies SET name = ?, url = ?, username = ?, password = ? WHERE id = ?`,
				name, cleanURL, in.Username, *in.Password, id)
		} else {
			res, err = tx.ExecContext(ctx,
				`UPDATE proxies SET name = ?, url = ?, username = ? WHERE id = ?`,
				name, cleanURL, in.Username, id)
		}
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		out, err = getProxy(ctx, tx, id)
		return err
	})
	return out, err
}

// DeleteProxy deletes a saved proxy by id and clears default_proxy_id in the
// same transaction if the deleted proxy was the default.
func (s *Store) DeleteProxy(ctx context.Context, id int64) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM proxies WHERE id = ?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		v, err := getSetting(ctx, tx, defaultProxyKey)
		if err != nil {
			return err
		}
		if defID, err := strconv.ParseInt(v, 10, 64); err == nil && defID == id {
			return deleteSetting(ctx, tx, defaultProxyKey)
		}
		return nil
	})
}

// DefaultProxyID returns the global default proxy id, or nil if unset or dangling.
func (s *Store) DefaultProxyID(ctx context.Context) (*int64, error) {
	v, err := s.GetSetting(ctx, defaultProxyKey)
	if err != nil || v == "" {
		return nil, err
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return nil, nil
	}
	if _, err := s.GetProxy(ctx, id); err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}
		return nil, err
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
