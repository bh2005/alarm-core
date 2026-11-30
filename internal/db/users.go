package db

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/bh2005/alarm-core/internal/auth"
)

// UserStore implements auth.UserStore plus the CRUD operations the UI's
// user management page needs.
type UserStore struct {
	pool *Pool
}

func NewUserStore(pool *Pool) *UserStore {
	return &UserStore{pool: pool}
}

const userColumns = `id, username, full_name, email, roles, source, active, recipient_id, last_login, password_hash, token_version, given_name, surname, telephone, mobile`

func scanUser(row pgx.Row) (*auth.UserRecord, error) {
	var r auth.UserRecord
	var roles string
	if err := row.Scan(&r.ID, &r.Username, &r.FullName, &r.Email, &roles, &r.Source, &r.Active,
		&r.RecipientID, &r.LastLogin, &r.PasswordHash, &r.TokenVersion, &r.GivenName, &r.Surname, &r.Telephone, &r.Mobile); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, auth.ErrNotFound
		}
		return nil, err
	}
	r.Roles = auth.ParseRoles(roles)
	return &r, nil
}

func (s *UserStore) FindByUsername(ctx context.Context, username string) (*auth.UserRecord, error) {
	r, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE LOWER(username) = LOWER($1)`, username))
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}
	return r, nil
}

func (s *UserStore) FindByID(ctx context.Context, id int) (*auth.UserRecord, error) {
	r, err := scanUser(s.pool.QueryRow(ctx, `SELECT `+userColumns+` FROM users WHERE id = $1`, id))
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}
	return r, nil
}

func (s *UserStore) Count(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return n, nil
}

// CountActiveAdminsExcept counts active accounts holding the admin role, not
// counting the given id — used to protect the last administrator.
func (s *UserStore) CountActiveAdminsExcept(ctx context.Context, id int) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM users
		WHERE active AND id <> $1 AND (',' || roles || ',') LIKE '%,admin,%'
	`, id).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count admins: %w", err)
	}
	return n, nil
}

// CreateParams describes a new local account.
type CreateParams struct {
	Username     string
	PasswordHash string
	FullName     string
	Email        string
	Roles        []string
}

// Create inserts a local account.
func (s *UserStore) Create(ctx context.Context, p CreateParams) (*auth.UserRecord, error) {
	roles := auth.NormalizeRoles(p.Roles)
	r, err := scanUser(s.pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, roles, full_name, email, source)
		VALUES ($1, $2, $3, $4, $5, $6, 'local')
		RETURNING `+userColumns,
		strings.ToLower(p.Username), p.PasswordHash, auth.LegacyRole(roles), auth.JoinRoles(roles), p.FullName, p.Email))
	if err != nil {
		return nil, fmt.Errorf("create user: %w", err)
	}
	return r, nil
}

// CreateDirectoryUser provisions an AD/LDAP account (no local password).
func (s *UserStore) CreateDirectoryUser(ctx context.Context, username string, p auth.Profile, roles []string) (*auth.UserRecord, error) {
	roles = auth.NormalizeRoles(roles)
	r, err := scanUser(s.pool.QueryRow(ctx, `
		INSERT INTO users (username, password_hash, role, roles, full_name, email, given_name, surname, telephone, mobile, source, last_login)
		VALUES ($1, '', $2, $3, $4, $5, $6, $7, $8, $9, 'ldap', NOW())
		RETURNING `+userColumns,
		strings.ToLower(username), auth.LegacyRole(roles), auth.JoinRoles(roles), p.FullName, p.Email, p.GivenName, p.Surname, p.Telephone, p.Mobile))
	if err != nil {
		return nil, fmt.Errorf("create directory user: %w", err)
	}
	return r, nil
}

// UpdateDirectoryUser refreshes the profile of an AD/LDAP account. Roles are
// only written when setRoles is true; a role change raises token_version.
func (s *UserStore) UpdateDirectoryUser(ctx context.Context, id int, p auth.Profile, roles []string, setRoles bool) (*auth.UserRecord, error) {
	roles = auth.NormalizeRoles(roles)
	if !setRoles {
		r, err := scanUser(s.pool.QueryRow(ctx, `
			UPDATE users SET full_name = $2, email = $3, given_name = $4, surname = $5, telephone = $6, mobile = $7
			WHERE id = $1 RETURNING `+userColumns, id, p.FullName, p.Email, p.GivenName, p.Surname, p.Telephone, p.Mobile))
		if err != nil {
			return nil, fmt.Errorf("update directory user: %w", err)
		}
		return r, nil
	}
	r, err := scanUser(s.pool.QueryRow(ctx, `
		UPDATE users SET full_name = $2, email = $3, given_name = $6, surname = $7, telephone = $8, mobile = $9,
		       roles = $4, role = $5,
		       token_version = token_version + CASE WHEN roles IS DISTINCT FROM $4 THEN 1 ELSE 0 END
		WHERE id = $1 RETURNING `+userColumns, id, p.FullName, p.Email, auth.JoinRoles(roles), auth.LegacyRole(roles),
		p.GivenName, p.Surname, p.Telephone, p.Mobile))
	if err != nil {
		return nil, fmt.Errorf("update directory user: %w", err)
	}
	return r, nil
}

func (s *UserStore) TouchLogin(ctx context.Context, id int) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET last_login = NOW() WHERE id = $1`, id)
	return err
}

func (s *UserStore) List(ctx context.Context) ([]auth.User, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+userColumns+` FROM users ORDER BY username`)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	users := []auth.User{}
	for rows.Next() {
		r, err := scanUser(rows)
		if err != nil {
			return nil, fmt.Errorf("scan user: %w", err)
		}
		users = append(users, r.User)
	}
	return users, rows.Err()
}

// SetRoles replaces the roles and ends the user's sessions (token_version + 1).
func (s *UserStore) SetRoles(ctx context.Context, id int, roles []string) error {
	roles = auth.NormalizeRoles(roles)
	_, err := s.pool.Exec(ctx, `
		UPDATE users SET roles = $2, role = $3, token_version = token_version + 1 WHERE id = $1
	`, id, auth.JoinRoles(roles), auth.LegacyRole(roles))
	if err != nil {
		return fmt.Errorf("set user roles: %w", err)
	}
	return nil
}

// SetActive (de)activates the account and ends its sessions.
func (s *UserStore) SetActive(ctx context.Context, id int, active bool) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET active = $2, token_version = token_version + 1 WHERE id = $1`, id, active)
	if err != nil {
		return fmt.Errorf("set user active: %w", err)
	}
	return nil
}

// SetPassword stores a new local password hash and ends all sessions.
func (s *UserStore) SetPassword(ctx context.Context, id int, hash string) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE users SET password_hash = $2, token_version = token_version + 1 WHERE id = $1 AND source = 'local'
	`, id, hash)
	if err != nil {
		return fmt.Errorf("set password: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return auth.ErrNotFound
	}
	return nil
}

// RevokeSessions ends all sessions of the user.
func (s *UserStore) RevokeSessions(ctx context.Context, id int) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET token_version = token_version + 1 WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return nil
}

// SetProfile changes the personal details of an account.
func (s *UserStore) SetProfile(ctx context.Context, id int, p auth.Profile) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE users SET full_name = $2, email = $3, given_name = $4, surname = $5, telephone = $6, mobile = $7 WHERE id = $1
	`, id, p.FullName, p.Email, p.GivenName, p.Surname, p.Telephone, p.Mobile)
	if err != nil {
		return fmt.Errorf("set profile: %w", err)
	}
	return nil
}

func (s *UserStore) SetRecipientID(ctx context.Context, id int, recipientID *int) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET recipient_id = $1 WHERE id = $2`, recipientID, id)
	if err != nil {
		return fmt.Errorf("set user recipient_id: %w", err)
	}
	return nil
}

func (s *UserStore) Delete(ctx context.Context, id int) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	return nil
}
