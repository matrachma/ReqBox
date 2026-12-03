package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

const activeEnvKey = "active_environment_id"

// Environment is a named set of variables.
type Environment struct {
	ID        int64            `json:"id"`
	Name      string           `json:"name"`
	Variables []model.Variable `json:"variables"`
	SortOrder int              `json:"sortOrder"`
	CreatedAt string           `json:"createdAt"`
	UpdatedAt string           `json:"updatedAt"`
}

// VarMap returns enabled variables as a map.
func (e *Environment) VarMap() map[string]string {
	m := map[string]string{}
	if e == nil {
		return m
	}
	for _, v := range e.Variables {
		if v.Enabled && strings.TrimSpace(v.Key) != "" {
			m[strings.TrimSpace(v.Key)] = v.Value
		}
	}
	return m
}

func scanEnv(scan func(dest ...any) error) (Environment, error) {
	var e Environment
	var vars string
	if err := scan(&e.ID, &e.Name, &vars, &e.SortOrder, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return e, err
	}
	if err := json.Unmarshal([]byte(vars), &e.Variables); err != nil || e.Variables == nil {
		e.Variables = []model.Variable{}
	}
	return e, nil
}

// ListEnvironments returns all environments.
func (s *Store) ListEnvironments(ctx context.Context) ([]Environment, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, variables, sort_order, created_at, updated_at
		FROM environments ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Environment{}
	for rows.Next() {
		e, err := scanEnv(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// GetEnvironment fetches one environment.
func (s *Store) GetEnvironment(ctx context.Context, id int64) (Environment, error) {
	e, err := scanEnv(s.db.QueryRowContext(ctx, `SELECT id, name, variables, sort_order, created_at, updated_at
		FROM environments WHERE id = ?`, id).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return e, ErrNotFound
	}
	return e, err
}

func cleanVars(vars []model.Variable) []model.Variable {
	out := []model.Variable{}
	for _, v := range vars {
		v.Key = strings.TrimSpace(v.Key)
		if v.Key == "" && v.Value == "" {
			continue
		}
		out = append(out, v)
	}
	return out
}

// CreateEnvironment inserts an environment.
func (s *Store) CreateEnvironment(ctx context.Context, name string, vars []model.Variable) (Environment, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Environment{}, invalidf("environment name is required")
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO environments(name, variables, sort_order)
		VALUES(?, ?, COALESCE((SELECT MAX(sort_order) + 1 FROM environments), 0))`, name, mustJSON(cleanVars(vars)))
	if err != nil {
		return Environment{}, err
	}
	id, _ := res.LastInsertId()
	return s.GetEnvironment(ctx, id)
}

// UpdateEnvironment replaces name and variables.
func (s *Store) UpdateEnvironment(ctx context.Context, id int64, name string, vars []model.Variable) (Environment, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Environment{}, invalidf("environment name is required")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE environments SET name = ?, variables = ?,
		updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?`, name, mustJSON(cleanVars(vars)), id)
	if err != nil {
		return Environment{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Environment{}, ErrNotFound
	}
	return s.GetEnvironment(ctx, id)
}

// DeleteEnvironment deletes an environment (and clears it if active).
func (s *Store) DeleteEnvironment(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM environments WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if active, _ := s.ActiveEnvironmentID(ctx); active != nil && *active == id {
		return s.DeleteSetting(ctx, activeEnvKey)
	}
	return nil
}

// SetVariables upserts the given key/value pairs into an environment,
// preserving existing secret flags. Returns the updated environment.
func (s *Store) SetVariables(ctx context.Context, id int64, values map[string]string, order []string) (Environment, error) {
	e, err := s.GetEnvironment(ctx, id)
	if err != nil {
		return e, err
	}
	for _, k := range order {
		v, ok := values[k]
		if !ok {
			continue
		}
		found := false
		for i := range e.Variables {
			if e.Variables[i].Key == k {
				e.Variables[i].Value = v
				e.Variables[i].Enabled = true
				found = true
				break
			}
		}
		if !found {
			e.Variables = append(e.Variables, model.Variable{Key: k, Value: v, Enabled: true})
		}
	}
	return s.UpdateEnvironment(ctx, id, e.Name, e.Variables)
}

// ActiveEnvironmentID returns the active environment id, if any.
func (s *Store) ActiveEnvironmentID(ctx context.Context) (*int64, error) {
	v, err := s.GetSetting(ctx, activeEnvKey)
	if err != nil || v == "" {
		return nil, err
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return nil, nil
	}
	return &id, nil
}

// SetActiveEnvironment sets (or clears, when id is nil) the active environment.
func (s *Store) SetActiveEnvironment(ctx context.Context, id *int64) error {
	if id == nil {
		return s.DeleteSetting(ctx, activeEnvKey)
	}
	if _, err := s.GetEnvironment(ctx, *id); err != nil {
		return err
	}
	return s.SetSetting(ctx, activeEnvKey, strconv.FormatInt(*id, 10))
}

// ImportEnvironment creates an environment from a portable document.
func (s *Store) ImportEnvironment(ctx context.Context, doc model.EnvironmentDoc) (Environment, error) {
	name := strings.TrimSpace(doc.Name)
	if name == "" {
		name = "Imported Environment"
	}
	return s.CreateEnvironment(ctx, name, doc.Variables)
}
