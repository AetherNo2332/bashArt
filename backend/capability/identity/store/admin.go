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
	users := make([]api.User, 0)
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return api.AdminUserPage{}, err
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return api.AdminUserPage{}, err
	}
	providers, err := s.primaryProviders(ctx, users)
	if err != nil {
		return api.AdminUserPage{}, err
	}
	for _, user := range users {
		pageOut.Items = append(pageOut.Items, adminSummary(user, providers[user.ID]))
	}
	return pageOut, nil
}

// primaryProviders resolves the oldest (primary) federated binding's provider
// for each account, one ordered read. The first binding by created_at, then id,
// is the primary identity; accounts without a binding get an empty provider.
func (s *S) primaryProviders(ctx context.Context, users []api.User) (map[string]string, error) {
	out := make(map[string]string, len(users))
	if len(users) == 0 {
		return out, nil
	}
	ids := make([]any, len(users))
	placeholders := make([]string, len(users))
	for i, user := range users {
		ids[i] = user.ID
		placeholders[i] = "?"
		out[user.ID] = ""
	}
	rows, err := s.query(ctx,
		"SELECT user_id, provider FROM user_identities WHERE user_id IN ("+strings.Join(placeholders, ", ")+
			") ORDER BY created_at ASC, id ASC", ids...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var userID, provider string
		if err := rows.Scan(&userID, &provider); err != nil {
			return nil, err
		}
		if out[userID] == "" {
			out[userID] = provider
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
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

// BatchByIDs resolves summaries for the given ids, omitting unknown ones.
func (s *S) BatchByIDs(ctx context.Context, ids []string) ([]api.AdminUserSummary, error) {
	unique := dedupeIDs(ids)
	if len(unique) == 0 {
		return []api.AdminUserSummary{}, nil
	}
	placeholders := make([]string, len(unique))
	args := make([]any, len(unique))
	for i, id := range unique {
		placeholders[i] = "?"
		args[i] = id
	}
	rows, err := s.query(ctx, selectUserSQL+" WHERE id IN ("+strings.Join(placeholders, ", ")+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := make([]api.User, 0, len(unique))
	for rows.Next() {
		user, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	providers, err := s.primaryProviders(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make([]api.AdminUserSummary, 0, len(users))
	for _, user := range users {
		out = append(out, adminSummary(user, providers[user.ID]))
	}
	return out, nil
}

// SearchIDs returns account ids whose username, email, phone or display name
// matches the term, bounded by limit.
func (s *S) SearchIDs(ctx context.Context, query string, limit int) ([]string, error) {
	term := strings.TrimSpace(query)
	if term == "" || limit <= 0 {
		return []string{}, nil
	}
	like := "%" + sqldb.EscapeLike(term) + "%"
	rows, err := s.query(ctx,
		`SELECT id FROM users WHERE username LIKE ? ESCAPE '\' OR email LIKE ? ESCAPE '\' OR phone LIKE ? ESCAPE '\' OR display_name LIKE ? ESCAPE '\'
		 ORDER BY created_at DESC, id DESC LIMIT ?`, like, like, like, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// OverviewTotals aggregates the account lifecycle counts owned by identity for
// the administrator overview in one portable read over the users table. CASE
// WHEN / SUM / COALESCE are valid on both SQLite and PostgreSQL; an empty table
// still returns one row whose sums COALESCE to zero.
func (s *S) OverviewTotals(ctx context.Context) (api.UserOverviewTotals, error) {
	rows, err := s.query(ctx,
		`SELECT
			COUNT(*),
			COALESCE(SUM(CASE WHEN status = 'active' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN status = 'disabled' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN role = 'admin' AND status = 'active' THEN 1 ELSE 0 END), 0)
		FROM users`)
	if err != nil {
		return api.UserOverviewTotals{}, err
	}
	defer rows.Close()
	out := api.UserOverviewTotals{}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.UserOverviewTotals{}, err
		}
		return out, nil
	}
	var total, active, disabled, admins int64
	if err := rows.Scan(&total, &active, &disabled, &admins); err != nil {
		return api.UserOverviewTotals{}, err
	}
	if err := rows.Err(); err != nil {
		return api.UserOverviewTotals{}, err
	}
	return api.UserOverviewTotals{
		TotalUsers:    int(total),
		ActiveUsers:   int(active),
		DisabledUsers: int(disabled),
		Admins:        int(admins),
	}, nil
}

func dedupeIDs(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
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

func adminSummary(user api.User, provider string) api.AdminUserSummary {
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
		Provider:      provider,
		CreatedAt:     user.CreatedAt,
		LastLoginAt:   user.LastLoginAt,
	}
}
