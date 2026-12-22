package store

import (
	"context"
	"strings"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/store/internal/query"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// admin page bounds. The caller validates the request; the store clamps to the
// largest page a directory list may read.
const (
	adminDefaultPageSize = 20
	adminMaxPageSize     = 100
)

// List reads a filtered page of accounts for the administrator directory. The
// search term matches username, email, phone or display name; an empty term
// matches every row. A non-nil Promoter restricts the page to promoters (true)
// or non-promoters (false) using the subject's own users.is_promoter column.
func (s *S) List(ctx context.Context, q api.AdminUserQuery) (api.AdminUserPage, error) {
	page := q.Page
	if page < 1 {
		page = 1
	}
	pageSize := q.PageSize
	if pageSize <= 0 {
		pageSize = adminDefaultPageSize
	}
	if pageSize > adminMaxPageSize {
		pageSize = adminMaxPageSize
	}

	where, args := adminWhere(q, sqldb.DialectOf(s.db))
	countRows, err := s.query(ctx, "SELECT COUNT(*) FROM users"+where, args...)
	if err != nil {
		return api.AdminUserPage{}, err
	}
	total := int64(0)
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			countRows.Close()
			return api.AdminUserPage{}, err
		}
	}
	if err := countRows.Err(); err != nil {
		countRows.Close()
		return api.AdminUserPage{}, err
	}
	// Release the count cursor before the list query: holding it open would keep
	// a pooled connection busy (and deadlock a single-connection SQLite store).
	if err := countRows.Close(); err != nil {
		return api.AdminUserPage{}, err
	}

	offset := (page - 1) * pageSize
	listArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.query(ctx, selectUserSQL+" WHERE "+adminOrderBy(where)+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?", listArgs...)
	if err != nil {
		return api.AdminUserPage{}, err
	}
	defer rows.Close()

	pageOut := api.AdminUserPage{Items: []api.AdminUserSummary{}, Total: int(total), Page: page, PageSize: pageSize}
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return api.AdminUserPage{}, err
		}
		pageOut.Items = append(pageOut.Items, adminSummary(user))
	}
	if err := rows.Err(); err != nil {
		return api.AdminUserPage{}, err
	}
	return pageOut, nil
}

// ApplyStatus writes the account status and revokes every session of the account
// in one transaction: disabling an account can never leave an old session alive.
// updatedAt is the injected clock stamp the module owns. The boolean reports
// whether the row changed (false = unknown account or already at target status).
func (s *S) ApplyStatus(ctx context.Context, userID, status string, updatedAt time.Time) (bool, error) {
	changed := false
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx,
			"UPDATE users SET status = ?, updated_at = ? WHERE id = ?",
			status, query.Time(updatedAt), userID)
		if err != nil {
			return conflictOrUnavailable(err)
		}
		changed = affected > 0
		if changed {
			if _, err := txn.Exec(ctx, "DELETE FROM auth_sessions WHERE user_id = ?", userID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// adminWhere builds the WHERE predicate and ordered args. An empty clause is an
// empty string; adminOrderBy prepends a "1 = 1" placeholder when no filter applies.
// Every LIKE arm uses the same escaped pattern so the four placeholders stay in
// lockstep with the four args. The promoter flag goes through sqldb.BoolArg: PG
// binds a native bool to the BOOLEAN column, SQLite binds 0/1 to its stored int.
func adminWhere(q api.AdminUserQuery, dialect sqldb.Dialect) (string, []any) {
	var clauses []string
	var args []any
	if search := strings.TrimSpace(q.Search); search != "" {
		like := "%" + sqldb.EscapeLike(search) + "%"
		clauses = append(clauses, "(username LIKE ? ESCAPE '\\' OR email LIKE ? ESCAPE '\\' OR phone LIKE ? ESCAPE '\\' OR display_name LIKE ? ESCAPE '\\')")
		args = append(args, like, like, like, like)
	}
	if role := strings.TrimSpace(q.Role); role != "" {
		clauses = append(clauses, "role = ?")
		args = append(args, role)
	}
	if status := strings.TrimSpace(q.Status); status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	if group := strings.TrimSpace(q.Group); group != "" {
		clauses = append(clauses, "user_group = ?")
		args = append(args, group)
	}
	if q.Promoter != nil {
		clauses = append(clauses, "is_promoter = ?")
		args = append(args, sqldb.BoolArg(*q.Promoter, dialect))
	}
	if len(clauses) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

// adminOrderBy turns the WHERE predicate into the SELECT list predicate, adding a
// "1 = 1" anchor when no filter applies so the ORDER BY stays valid.
func adminOrderBy(where string) string {
	if where == "" {
		return "1 = 1"
	}
	return strings.TrimPrefix(where, " WHERE ")
}

func adminSummary(user api.User) api.AdminUserSummary {
	return api.AdminUserSummary{
		UserID:        user.ID,
		Username:      user.Username,
		Email:         user.Email,
		DisplayName:   user.DisplayName,
		Role:          user.Role,
		Status:        user.Status,
		UserGroup:     user.UserGroup,
		IsPromoter:    user.IsPromoter,
		EmailVerified: !user.EmailVerifiedAt.IsZero(),
		CreatedAt:     user.CreatedAt,
		LastLoginAt:   user.LastLoginAt,
	}
}
