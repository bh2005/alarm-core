package db

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SettingsStore persists small app-wide key/value settings (session secret, LDAP).
type SettingsStore struct {
	pool *Pool
}

func NewSettingsStore(pool *Pool) *SettingsStore { return &SettingsStore{pool: pool} }

func (s *SettingsStore) Get(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.pool.QueryRow(ctx, `SELECT value FROM app_settings WHERE key = $1`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get setting %s: %w", key, err)
	}
	return v, true, nil
}

func (s *SettingsStore) Set(ctx context.Context, key, value string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO app_settings (key, value, updated_at) VALUES ($1, $2, NOW())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = NOW()
	`, key, value)
	if err != nil {
		return fmt.Errorf("set setting %s: %w", key, err)
	}
	return nil
}

// UserAuditEntry is one line of the user/login audit log.
type UserAuditEntry struct {
	ID     int64     `json:"id"`
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Detail string    `json:"detail"`
	IP     string    `json:"ip"`
}

// UserAuditStore writes and reads the user audit log.
type UserAuditStore struct {
	pool *Pool
}

func NewUserAuditStore(pool *Pool) *UserAuditStore { return &UserAuditStore{pool: pool} }

func (s *UserAuditStore) Write(ctx context.Context, actor, action, target, detail, ip string) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO user_audit (actor, action, target, detail, ip) VALUES ($1, $2, $3, $4, $5)
	`, actor, action, target, detail, ip)
	if err != nil {
		return fmt.Errorf("write user audit: %w", err)
	}
	return nil
}

// List returns the newest entries first. q matches actor, target and detail
// (case-insensitive); action filters exactly when set.
func (s *UserAuditStore) List(ctx context.Context, q, action string, limit int) ([]UserAuditEntry, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	like := "%" + strings.ToLower(q) + "%"
	rows, err := s.pool.Query(ctx, `
		SELECT id, at, actor, action, target, detail, ip FROM user_audit
		WHERE ($1 = '' OR action = $1)
		  AND ($2 = '%%' OR LOWER(actor) LIKE $2 OR LOWER(target) LIKE $2 OR LOWER(detail) LIKE $2)
		ORDER BY at DESC, id DESC LIMIT $3
	`, action, like, limit)
	if err != nil {
		return nil, fmt.Errorf("list user audit: %w", err)
	}
	defer rows.Close()
	out := []UserAuditEntry{}
	for rows.Next() {
		var e UserAuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.Actor, &e.Action, &e.Target, &e.Detail, &e.IP); err != nil {
			return nil, fmt.Errorf("scan user audit: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
