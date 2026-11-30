package db

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// AlarmRecord is one button of the alarm panel.
type AlarmRecord struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Keyword     string `json:"keyword"`
	GroupID     int    `json:"group_id"`
	GroupName   string `json:"group_name"`
	Message     string `json:"message"`
	Color       string `json:"color"`
	Confirm     bool   `json:"confirm"`
	SortOrder   int    `json:"sort_order"`
	Active      bool   `json:"active"`
	// RuleActive: an active rule with source MANUAL and this keyword exists. Without it a
	// triggered alarm would reach nobody, so triggering is refused.
	RuleActive bool `json:"rule_active"`
}

// AlarmStore persists the alarm definitions.
type AlarmStore struct {
	pool *Pool
}

func NewAlarmStore(pool *Pool) *AlarmStore { return &AlarmStore{pool: pool} }

const alarmSelect = `
	SELECT a.id, a.name, a.description, a.keyword, a.group_id, g.name, a.message, a.color, a.confirm, a.sort_order, a.active,
	       EXISTS (SELECT 1 FROM rules r WHERE r.source = 'MANUAL' AND r.keyword = a.keyword AND r.active)
	FROM alarms a JOIN groups g ON g.id = a.group_id`

func scanAlarm(row pgx.Row) (AlarmRecord, error) {
	var a AlarmRecord
	err := row.Scan(&a.ID, &a.Name, &a.Description, &a.Keyword, &a.GroupID, &a.GroupName, &a.Message, &a.Color,
		&a.Confirm, &a.SortOrder, &a.Active, &a.RuleActive)
	return a, err
}

// List returns all alarms (management view).
func (s *AlarmStore) List(ctx context.Context) ([]AlarmRecord, error) {
	return s.query(ctx, alarmSelect+` ORDER BY a.sort_order, a.name`)
}

// ListForGroups returns the active alarms of the given groups (panel for non-admins).
func (s *AlarmStore) ListForGroups(ctx context.Context, groupIDs []int) ([]AlarmRecord, error) {
	if len(groupIDs) == 0 {
		return []AlarmRecord{}, nil
	}
	return s.query(ctx, alarmSelect+` WHERE a.active AND a.group_id = ANY($1) ORDER BY a.sort_order, a.name`, groupIDs)
}

// ListActive returns all active alarms (panel for administrators).
func (s *AlarmStore) ListActive(ctx context.Context) ([]AlarmRecord, error) {
	return s.query(ctx, alarmSelect+` WHERE a.active ORDER BY a.sort_order, a.name`)
}

func (s *AlarmStore) query(ctx context.Context, sql string, args ...any) ([]AlarmRecord, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list alarms: %w", err)
	}
	defer rows.Close()
	out := []AlarmRecord{}
	for rows.Next() {
		a, err := scanAlarm(rows)
		if err != nil {
			return nil, fmt.Errorf("scan alarm: %w", err)
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Get returns one alarm; (nil, nil) if it does not exist.
func (s *AlarmStore) Get(ctx context.Context, id int) (*AlarmRecord, error) {
	a, err := scanAlarm(s.pool.QueryRow(ctx, alarmSelect+` WHERE a.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get alarm: %w", err)
	}
	return &a, nil
}

// KeywordExists reports whether an alarm uses the keyword (case-insensitive).
func (s *AlarmStore) KeywordExists(ctx context.Context, keyword string) (bool, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM alarms WHERE LOWER(keyword) = LOWER($1)`, keyword).Scan(&n); err != nil {
		return false, fmt.Errorf("alarm keyword: %w", err)
	}
	return n > 0, nil
}

func (s *AlarmStore) Create(ctx context.Context, a AlarmRecord) (AlarmRecord, error) {
	var id int
	err := s.pool.QueryRow(ctx, `
		INSERT INTO alarms (name, description, keyword, group_id, message, color, confirm, sort_order, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id
	`, a.Name, a.Description, a.Keyword, a.GroupID, a.Message, a.Color, a.Confirm, a.SortOrder, a.Active).Scan(&id)
	if err != nil {
		return AlarmRecord{}, fmt.Errorf("create alarm: %w", err)
	}
	got, err := s.Get(ctx, id)
	if err != nil || got == nil {
		return AlarmRecord{}, fmt.Errorf("reload alarm: %w", err)
	}
	return *got, nil
}

// Update changes everything except the keyword (it ties the alarm to its rule).
func (s *AlarmStore) Update(ctx context.Context, a AlarmRecord) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE alarms SET name=$2, description=$3, group_id=$4, message=$5, color=$6, confirm=$7, sort_order=$8, active=$9
		WHERE id = $1
	`, a.ID, a.Name, a.Description, a.GroupID, a.Message, a.Color, a.Confirm, a.SortOrder, a.Active)
	if err != nil {
		return fmt.Errorf("update alarm: %w", err)
	}
	return nil
}

func (s *AlarmStore) Delete(ctx context.Context, id int) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM alarms WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete alarm: %w", err)
	}
	return nil
}
