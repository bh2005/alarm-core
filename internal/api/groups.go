package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/bh2005/alarm-core/internal/auth"
	"github.com/bh2005/alarm-core/internal/db"
)

type GroupsStore interface {
	List(ctx context.Context) ([]db.Group, error)
	Create(ctx context.Context, name, description string) (db.Group, error)
	Update(ctx context.Context, id int, name, description string, selfService bool) error
	Delete(ctx context.Context, id int) error
	ListMembers(ctx context.Context, groupID int) ([]db.Member, error)
	// AddMember adds the recipient or, if already a member, changes the role ("user" | "admin").
	AddMember(ctx context.Context, groupID, recipientID int, role string) error
	RemoveMember(ctx context.Context, groupID, recipientID int) error
	// MemberRoles maps group id -> role for one recipient.
	MemberRoles(ctx context.Context, recipientID int) (map[int]string, error)
}

// GroupsServer serves groups and their members.
//
// Who may do what:
//   - any account with a role: read groups and members;
//   - admin / konfig (global): everything, including creating and deleting groups;
//   - group admin (role "admin" in the group, via the recipient linked to the account):
//     edit that group and manage its members and their roles — only that group.
type GroupsServer struct {
	Store GroupsStore
	Audit AuditWriter // optional
}

func NewGroupsServer(store GroupsStore) *GroupsServer {
	return &GroupsServer{Store: store}
}

func (s *GroupsServer) audit(r *http.Request, action, target, detail string) {
	if s.Audit == nil {
		return
	}
	actor := ""
	if u, ok := userFromContext(r.Context()); ok {
		actor = u.Username
	}
	_ = s.Audit.Write(r.Context(), actor, action, target, detail, clientIP(r))
}

// isConfig is true for the global roles that manage every group (admin, konfig).
func isConfig(r *http.Request) bool {
	u, ok := userFromContext(r.Context())
	return ok && auth.HasAnyRole(u.Roles, auth.RoleKonfig)
}

// roleIn returns the caller's role in the group ("admin", "user" or "").
func (s *GroupsServer) roleIn(r *http.Request, groupID int) string {
	u, ok := userFromContext(r.Context())
	if !ok || u.RecipientID == nil {
		return ""
	}
	roles, err := s.Store.MemberRoles(r.Context(), *u.RecipientID)
	if err != nil {
		return ""
	}
	return roles[groupID]
}

// canManage: global admin/konfig, or group admin of exactly this group.
func (s *GroupsServer) canManage(r *http.Request, groupID int) bool {
	return isConfig(r) || s.roleIn(r, groupID) == db.GroupRoleAdmin
}

// HandleCollection serves GET (list, with the caller's role per group) and POST (create) on /api/groups.
func (s *GroupsServer) HandleCollection(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		groups, err := s.Store.List(r.Context())
		if err != nil {
			http.Error(w, "could not list groups", http.StatusInternalServerError)
			return
		}
		if groups == nil {
			groups = []db.Group{}
		}
		if u, ok := userFromContext(r.Context()); ok && u.RecipientID != nil {
			if roles, err := s.Store.MemberRoles(r.Context(), *u.RecipientID); err == nil {
				for i := range groups {
					groups[i].MyRole = roles[groups[i].ID]
				}
			}
		}
		writeJSON(w, map[string][]db.Group{"groups": groups})
	case http.MethodPost:
		if !isConfig(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var payload struct{ Name, Description string }
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Name == "" {
			http.Error(w, "name is required", http.StatusBadRequest)
			return
		}
		g, err := s.Store.Create(r.Context(), payload.Name, payload.Description)
		if err != nil {
			http.Error(w, "could not create group (name may already exist)", http.StatusConflict)
			return
		}
		s.audit(r, "group_create", g.Name, "")
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, g)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// HandleItem serves PUT (update) and DELETE on /api/groups/{id}.
func (s *GroupsServer) HandleItem(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIDFromPath(r.URL.Path, "/api/groups/", "")
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodPut:
		if !s.canManage(r, id) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var payload struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			SelfService bool   `json:"self_service"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.Name == "" {
			http.Error(w, "name is required", http.StatusBadRequest)
			return
		}
		if err := s.Store.Update(r.Context(), id, payload.Name, payload.Description, payload.SelfService); err != nil {
			http.Error(w, "could not update group", http.StatusInternalServerError)
			return
		}
		s.audit(r, "group_update", payload.Name, "")
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		if !isConfig(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if err := s.Store.Delete(r.Context(), id); err != nil {
			http.Error(w, "could not delete group", http.StatusInternalServerError)
			return
		}
		s.audit(r, "group_delete", strconv.Itoa(id), "")
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// HandleMembers serves GET (list) and POST (add or change role: {recipient_id, role}) on
// /api/groups/{id}/members.
func (s *GroupsServer) HandleMembers(w http.ResponseWriter, r *http.Request) {
	id, ok := parseIDFromPath(r.URL.Path, "/api/groups/", "/members")
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	switch r.Method {
	case http.MethodGet:
		members, err := s.Store.ListMembers(r.Context(), id)
		if err != nil {
			http.Error(w, "could not list members", http.StatusInternalServerError)
			return
		}
		if members == nil {
			members = []db.Member{}
		}
		writeJSON(w, map[string][]db.Member{"members": members})
	case http.MethodPost:
		if !s.canManage(r, id) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var payload struct {
			RecipientID int    `json:"recipient_id"`
			Role        string `json:"role"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || payload.RecipientID == 0 {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		role := db.NormalizeGroupRole(payload.Role)
		if err := s.Store.AddMember(r.Context(), id, payload.RecipientID, role); err != nil {
			http.Error(w, "could not add member", http.StatusInternalServerError)
			return
		}
		s.audit(r, "group_member_set", "group "+strconv.Itoa(id), "Empfänger "+strconv.Itoa(payload.RecipientID)+" → "+role)
		w.WriteHeader(http.StatusCreated)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// HandleMemberItem serves DELETE on /api/groups/{id}/members/{recipientID}.
func (s *GroupsServer) HandleMemberItem(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	groupID, recipientID, ok := parseGroupMemberPath(r.URL.Path)
	if !ok {
		http.Error(w, "invalid path", http.StatusBadRequest)
		return
	}
	if !s.canManage(r, groupID) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	if err := s.Store.RemoveMember(r.Context(), groupID, recipientID); err != nil {
		http.Error(w, "could not remove member", http.StatusInternalServerError)
		return
	}
	s.audit(r, "group_member_remove", "group "+strconv.Itoa(groupID), "Empfänger "+strconv.Itoa(recipientID))
	w.WriteHeader(http.StatusNoContent)
}

// parseGroupMemberPath parses "/api/groups/{groupID}/members/{recipientID}".
func parseGroupMemberPath(path string) (groupID, recipientID int, ok bool) {
	rest := strings.TrimPrefix(path, "/api/groups/")
	parts := strings.Split(strings.Trim(rest, "/"), "/")
	if len(parts) != 3 || parts[1] != "members" {
		return 0, 0, false
	}
	gid, err1 := strconv.Atoi(parts[0])
	rid, err2 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return gid, rid, true
}
