package db

import (
	"context"
	"fmt"
)

// SelfServiceGroup is what GET /api/me/groups returns per group the recipient belongs to.
type SelfServiceGroup struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      bool   `json:"active"`       // this recipient's current active status in the group
	SelfService bool   `json:"self_service"` // may the member switch this status themselves?
	Role        string `json:"role"`         // role in the group: "user" | "admin"
}

// SelfServiceStore provides self-service read/write access for individual
// recipients. All methods verify group.self_service = TRUE.
type SelfServiceStore struct {
	pool *Pool
}

func NewSelfServiceStore(pool *Pool) *SelfServiceStore {
	return &SelfServiceStore{pool: pool}
}

// GroupsForRecipient returns all groups the recipient belongs to, with the role in
// the group, the current active status and whether the status may be switched
// by the member (self_service).
func (s *SelfServiceStore) GroupsForRecipient(ctx context.Context, recipientID int) ([]SelfServiceGroup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.id, g.name, COALESCE(g.description, ''), gm.active, g.self_service, gm.role
		FROM group_members gm
		JOIN groups g ON g.id = gm.group_id
		WHERE gm.recipient_id = $1
		ORDER BY g.name
	`, recipientID)
	if err != nil {
		return nil, fmt.Errorf("self-service groups: %w", err)
	}
	defer rows.Close()

	var out []SelfServiceGroup
	for rows.Next() {
		var g SelfServiceGroup
		if err := rows.Scan(&g.ID, &g.Name, &g.Description, &g.Active, &g.SelfService, &g.Role); err != nil {
			return nil, fmt.Errorf("scan self-service group: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// SetAllActive sets the recipient's active flag in ALL self-service groups they belong to
// (absence on / off). Returns the number of groups changed.
func (s *SelfServiceStore) SetAllActive(ctx context.Context, recipientID int, active bool) (int, error) {
	res, err := s.pool.Exec(ctx, `
		UPDATE group_members gm
		SET active = $1
		FROM groups g
		WHERE gm.group_id = g.id AND gm.recipient_id = $2 AND g.self_service = TRUE
	`, active, recipientID)
	if err != nil {
		return 0, fmt.Errorf("set all self-service active: %w", err)
	}
	return int(res.RowsAffected()), nil
}

// SetActive sets the recipient's active flag in a self-service group.
// Returns an error if the group is not self-service or the recipient is not a member.
func (s *SelfServiceStore) SetActive(ctx context.Context, groupID, recipientID int, active bool) error {
	res, err := s.pool.Exec(ctx, `
		UPDATE group_members gm
		SET active = $1
		FROM groups g
		WHERE gm.group_id = g.id
		  AND gm.group_id = $2
		  AND gm.recipient_id = $3
		  AND g.self_service = TRUE
	`, active, groupID, recipientID)
	if err != nil {
		return fmt.Errorf("set self-service active: %w", err)
	}
	if res.RowsAffected() == 0 {
		return fmt.Errorf("group not found or not self-service")
	}
	return nil
}
