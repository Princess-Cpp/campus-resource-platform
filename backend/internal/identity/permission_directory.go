package identity

import (
	"context"
	"database/sql"
	"slices"
	"strings"
)

// PermissionCandidates returns only the authorization fields needed to route a
// task. Explicit candidate IDs still require a current role check by the caller.
// Use the business transaction so a busy pool cannot deadlock on nested reads.
func (s *Store) PermissionCandidates(ctx context.Context, tx *sql.Tx, permission string, candidates []string) ([]Principal, error) {
	query := `SELECT u.id, ur.role_id, rp.permission_id, a.area
		FROM d_users u JOIN d_user_roles ur ON ur.user_id=u.id
		LEFT JOIN d_role_permissions rp ON rp.role_id=ur.role_id AND rp.permission_id=?
		LEFT JOIN d_user_areas a ON a.user_id=u.id
		WHERE u.active=1 AND (rp.permission_id IS NOT NULL`
	args := []any{permission}
	if len(candidates) != 0 {
		query += " OR u.id IN (?" + strings.Repeat(",?", len(candidates)-1) + ")"
		for _, id := range candidates {
			args = append(args, id)
		}
	}
	rows, err := tx.QueryContext(ctx, query+") ORDER BY u.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []Principal
	for rows.Next() {
		var id, role string
		var grant, area sql.NullString
		if err = rows.Scan(&id, &role, &grant, &area); err != nil {
			return nil, err
		}
		if len(result) == 0 || result[len(result)-1].ID != id {
			result = append(result, Principal{ID: id})
		}
		p := &result[len(result)-1]
		if !slices.Contains(p.Roles, role) {
			p.Roles = append(p.Roles, role)
		}
		if grant.Valid && grant.String == permission {
			p.Permissions = []string{permission}
		}
		if area.Valid && !slices.Contains(p.Areas, area.String) {
			p.Areas = append(p.Areas, area.String)
		}
	}
	return result, rows.Err()
}
