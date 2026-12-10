package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/matrachma/reqbox/internal/model"
)

// HistorySummary is a history list entry.
type HistorySummary struct {
	ID         int64   `json:"id"`
	RequestID  *int64  `json:"requestId"`
	Method     string  `json:"method"`
	URL        string  `json:"url"`
	Status     int     `json:"status"`
	DurationMs float64 `json:"durationMs"`
	Size       int64   `json:"size"`
	Error      string  `json:"error"`
	Proxy      string  `json:"proxy"`
	CreatedAt  string  `json:"createdAt"`
}

// HistoryEntry is a full history record.
type HistoryEntry struct {
	HistorySummary
	Request   model.RequestSpec     `json:"request"`
	Response  json.RawMessage       `json:"response"`
	Signature *model.SignatureTrace `json:"signature,omitempty"`
}

// HistoryInput is used to record an execution.
type HistoryInput struct {
	RequestID  *int64
	Method     string
	URL        string
	Status     int
	DurationMs float64
	Size       int64
	Error      string
	Proxy      string
	Request    model.RequestSpec
	Response   any                   // JSON-serialisable snapshot, may be nil
	Signature  *model.SignatureTrace // SNAP signature trace, may be nil
}

// AddHistory records an execution and prunes old entries beyond the cap.
func (s *Store) AddHistory(ctx context.Context, in HistoryInput) (int64, error) {
	var resp any
	if in.Response != nil {
		resp = mustJSON(in.Response)
	}
	var sig any
	if in.Signature != nil {
		sig = mustJSON(in.Signature)
	}
	var id int64
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		// The linked request may have been deleted meanwhile; drop the link then.
		reqID := in.RequestID
		if reqID != nil {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM requests WHERE id = ?`, *reqID).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				reqID = nil
			}
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO history(request_id, method, url, status, duration_ms, size, error, proxy, request, response, signature)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			nullInt(reqID), in.Method, in.URL, in.Status, in.DurationMs, in.Size, in.Error, in.Proxy, mustJSON(in.Request), resp, sig)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		_, err = tx.ExecContext(ctx, `DELETE FROM history WHERE id NOT IN
			(SELECT id FROM history ORDER BY id DESC LIMIT ?)`, s.historyLimit)
		return err
	})
	return id, err
}

// ListHistory returns the most recent entries (newest first).
func (s *Store) ListHistory(ctx context.Context, limit int) ([]HistorySummary, error) {
	if limit <= 0 || limit > s.historyLimit {
		limit = s.historyLimit
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, request_id, method, url, status, duration_ms, size, error, proxy, created_at
		FROM history ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistorySummary{}
	for rows.Next() {
		var h HistorySummary
		var reqID sql.NullInt64
		if err := rows.Scan(&h.ID, &reqID, &h.Method, &h.URL, &h.Status, &h.DurationMs, &h.Size, &h.Error, &h.Proxy, &h.CreatedAt); err != nil {
			return nil, err
		}
		h.RequestID = ptrFromNull(reqID)
		out = append(out, h)
	}
	return out, rows.Err()
}

// GetHistory returns one entry with request and response.
func (s *Store) GetHistory(ctx context.Context, id int64) (HistoryEntry, error) {
	var h HistoryEntry
	var reqID sql.NullInt64
	var reqJSON string
	var respJSON sql.NullString
	var sigJSON sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, request_id, method, url, status, duration_ms, size, error, proxy, created_at, request, response, signature
		FROM history WHERE id = ?`, id).Scan(&h.ID, &reqID, &h.Method, &h.URL, &h.Status, &h.DurationMs, &h.Size, &h.Error, &h.Proxy, &h.CreatedAt, &reqJSON, &respJSON, &sigJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return h, ErrNotFound
	}
	if err != nil {
		return h, err
	}
	h.RequestID = ptrFromNull(reqID)
	if err := json.Unmarshal([]byte(reqJSON), &h.Request); err != nil {
		h.Request = model.NewRequestSpec()
	}
	if respJSON.Valid {
		h.Response = json.RawMessage(respJSON.String)
	} else {
		h.Response = json.RawMessage("null")
	}
	if sigJSON.Valid {
		if raw := strings.TrimSpace(sigJSON.String); raw != "" && raw != "null" {
			var sig model.SignatureTrace
			if err := json.Unmarshal([]byte(raw), &sig); err != nil {
				return h, fmt.Errorf("unmarshal history signature: %w", err)
			}
			h.Signature = &sig
		}
	}
	return h, nil
}

// DeleteHistory removes one entry.
func (s *Store) DeleteHistory(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM history WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearHistory removes all entries.
func (s *Store) ClearHistory(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM history`)
	return err
}
