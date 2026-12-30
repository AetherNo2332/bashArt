package store

import (
	"context"
	"time"

	"bashart/backend/capability/identity/api"
	"bashart/backend/capability/identity/store/internal/query"
)

// RecordLogin upserts one (user_id, day) login fact. The unique index on
// (user_id, day) is the replay boundary: a second login the same day bumps
// login_count and refreshes last_active_at; first_active_at and created_at are
// kept on the insert path. The upsert conflict target is the non-partial
// unique index, so the same statement is valid on SQLite and PostgreSQL.
func (s *S) RecordLogin(ctx context.Context, userID, day string, now time.Time) error {
	stamp := query.Time(now)
	_, err := s.exec(ctx, `INSERT INTO user_activity_days
		(user_id, day, first_active_at, last_active_at, login_count, created_at, updated_at)
		VALUES (?, ?, ?, ?, 1, ?, ?)
		ON CONFLICT (user_id, day) DO UPDATE SET
			last_active_at = ?,
			login_count = login_count + 1,
			updated_at = ?`,
		userID, day, stamp, stamp, stamp, stamp, stamp, stamp)
	if err != nil {
		return conflictOrUnavailable(err)
	}
	return nil
}

// CountActiveUsersInWindow returns COUNT(DISTINCT user_id) over the inclusive
// [startDay, endDay] YYYY-MM-DD range. Empty or absent rows are not an error.
func (s *S) CountActiveUsersInWindow(ctx context.Context, startDay, endDay string) (int, error) {
	rows, err := s.query(ctx,
		"SELECT COUNT(DISTINCT user_id) FROM user_activity_days WHERE day >= ? AND day <= ?",
		startDay, endDay)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	count := int64(0)
	if rows.Next() {
		if err := rows.Scan(&count); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return int(count), nil
}

// DailyActivity groups the ledger by calendar day over the inclusive
// [startDay, endDay] range. Only days present in the ledger are returned;
// missing days are zero-filled by the module. ActiveUsers is the distinct
// active users that day, Logins the summed login_count.
func (s *S) DailyActivity(ctx context.Context, startDay, endDay string) ([]api.ActivityTrendDay, error) {
	rows, err := s.query(ctx, `SELECT day, COUNT(DISTINCT user_id), COALESCE(SUM(login_count), 0)
		FROM user_activity_days WHERE day >= ? AND day <= ? GROUP BY day ORDER BY day ASC`,
		startDay, endDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ActivityTrendDay{}
	for rows.Next() {
		var (
			day         string
			activeUsers int64
			logins      int64
		)
		if err := rows.Scan(&day, &activeUsers, &logins); err != nil {
			return nil, err
		}
		out = append(out, api.ActivityTrendDay{
			Day:         day,
			ActiveUsers: int(activeUsers),
			Logins:      int(logins),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
