// Package store is the SQL persistence adapter of capability/announcements.
// It owns announcements, user_announcement_reads and banner_announcements.
// Drivers are registered by cmd/, never here: this package never opens a
// connection. The store holds rows only; whether a write is audited is the
// capability root's decision, expressed through the transaction callback.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects the placeholder and boolean rules.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the announcements store.
type S struct {
	db      tx.DB
	dialect Dialect
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("announcements/store: Deps.DB is required")
	// ErrUnknownDialect is returned for a dialect the store cannot speak.
	ErrUnknownDialect = errors.New("announcements/store: Deps.Dialect must be postgres or sqlite")
)

// New validates the port and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrUnknownDialect
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

func (s *S) sql(statement string) string { return sqltext.Rebind(statement, string(s.dialect)) }

// ---------------------------------------------------------------------------
// Announcement writes
// ---------------------------------------------------------------------------

// Create inserts one announcement and runs the audit callback in the same
// transaction.
func (s *S) Create(ctx context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, s.sql(insertAnnouncementSQL),
			ann.ID, ann.Title, ann.Content, ann.ImageResourceID, ann.Level,
			boolArg(ann.Pinned), ann.Status, ann.CreatedBy,
			timeText(ann.PublishedAt), nilTime(ann.ClosedAt), timeText(ann.CreatedAt), timeText(ann.UpdatedAt),
		)
		if err != nil {
			return err
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Announcement{}, err
	}
	return ann, nil
}

// Update overwrites the mutable announcement fields and runs the audit callback.
func (s *S) Update(ctx context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(updateAnnouncementSQL),
			ann.Title, ann.Content, ann.ImageResourceID, ann.Level, boolArg(ann.Pinned),
			timeText(ann.UpdatedAt), ann.ID,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Announcement{}, err
	}
	return ann, nil
}

// Close marks an announcement closed and runs the audit callback.
func (s *S) Close(ctx context.Context, id string, closedAt time.Time, then func(tx.Tx) error) (api.Announcement, error) {
	var closed api.Announcement
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(closeAnnouncementSQL), timeText(closedAt), id)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		rows, err := txn.Query(ctx, s.sql(getAnnouncementSQL), id)
		if err != nil {
			return err
		}
		defer rows.Close()
		if !rows.Next() {
			return api.ErrNotFound
		}
		if closed, err = scanAnnouncement(rows); err != nil {
			return err
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Announcement{}, err
	}
	return closed, nil
}

// GetAnnouncement reads one announcement. ok=false means no row exists.
func (s *S) GetAnnouncement(ctx context.Context, id string) (api.Announcement, bool, error) {
	rows, err := s.db.Query(ctx, s.sql(getAnnouncementSQL), id)
	if err != nil {
		return api.Announcement{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.Announcement{}, false, nil
	}
	ann, err := scanAnnouncement(rows)
	return ann, err == nil, err
}

// Page returns one admin announcement page plus the total matching rows.
func (s *S) Page(ctx context.Context, query api.AdminAnnouncementQuery) ([]api.Announcement, int64, error) {
	where, args := announcementWhere(query.Keyword, query.Status)
	countSQL := countAnnouncementsSQL + where
	countRows, err := s.db.Query(ctx, s.sql(countSQL), args...)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			countRows.Close()
			return nil, 0, err
		}
	}
	if err := countRows.Err(); err != nil {
		countRows.Close()
		return nil, 0, err
	}
	countRows.Close()

	limit := query.PageSize
	offset := (query.Page - 1) * query.PageSize
	listSQL := selectAnnouncementsSQL + where + ` ORDER BY pinned DESC, published_at DESC, id DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(ctx, s.sql(listSQL), listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var items []api.Announcement
	for rows.Next() {
		ann, err := scanAnnouncement(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, ann)
	}
	return items, total, rows.Err()
}

// Feed returns the active announcements with the caller's read state and the
// unread count.
func (s *S) Feed(ctx context.Context, userID string) ([]api.AnnouncementFeedItem, int64, error) {
	rows, err := s.db.Query(ctx, s.sql(feedAnnouncementsSQL), userID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := []api.AnnouncementFeedItem{}
	for rows.Next() {
		item, err := scanFeedItem(rows)
		if err != nil {
			rows.Close()
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, 0, err
	}
	rows.Close()

	unreadRows, err := s.db.Query(ctx, s.sql(countUnreadSQL), userID)
	if err != nil {
		return nil, 0, err
	}
	defer unreadRows.Close()
	var unread int64
	if unreadRows.Next() {
		if err := unreadRows.Scan(&unread); err != nil {
			return nil, 0, err
		}
	}
	return items, unread, nil
}

// MarkRead upserts the caller's read marks for the given ids.
func (s *S) MarkRead(ctx context.Context, userID string, ids []string, at time.Time) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		for _, id := range ids {
			affected, err := txn.Exec(ctx, s.sql(upsertReadSQL), id, userID, timeText(at))
			if err != nil {
				return err
			}
			if affected == 0 {
				// ON CONFLICT DO UPDATE still reports the conflicted row as affected;
				// a zero affected count means the announcement does not exist.
				return api.ErrNotFound
			}
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Banner writes
// ---------------------------------------------------------------------------

// CreateBanner inserts one banner and runs the audit callback.
func (s *S) CreateBanner(ctx context.Context, banner api.BannerAnnouncement, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	runs, err := json.Marshal(banner.TitleRuns)
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, s.sql(insertBannerSQL),
			banner.ID, banner.Title, string(runs), banner.NoticeType, banner.Link,
			banner.Status, banner.SortOrder, nilTime(banner.StartsAt), nilTime(banner.EndsAt),
			banner.CreatedBy, timeText(banner.CreatedAt), timeText(banner.UpdatedAt),
		)
		if err != nil {
			return err
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	return banner, nil
}

// UpdateBanner overwrites the mutable banner fields and runs the audit callback.
func (s *S) UpdateBanner(ctx context.Context, banner api.BannerAnnouncement, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	runs, err := json.Marshal(banner.TitleRuns)
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(updateBannerSQL),
			banner.Title, string(runs), banner.NoticeType, banner.Link, banner.Status,
			banner.SortOrder, nilTime(banner.StartsAt), nilTime(banner.EndsAt),
			timeText(banner.UpdatedAt), banner.ID,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	return banner, nil
}

// DeleteBanner removes one banner and runs the audit callback.
func (s *S) DeleteBanner(ctx context.Context, id string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, s.sql(deleteBannerSQL), id)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
}

// GetBanner reads one banner.
func (s *S) GetBanner(ctx context.Context, id string) (api.BannerAnnouncement, bool, error) {
	rows, err := s.db.Query(ctx, s.sql(getBannerSQL), id)
	if err != nil {
		return api.BannerAnnouncement{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.BannerAnnouncement{}, false, nil
	}
	banner, err := scanBanner(rows)
	return banner, err == nil, err
}

// PageBanners returns one admin banner page plus the total matching rows.
func (s *S) PageBanners(ctx context.Context, query api.AdminBannerQuery) ([]api.BannerAnnouncement, int64, error) {
	where, args := bannerWhere(query.Keyword, query.Status)
	countRows, err := s.db.Query(ctx, s.sql(countBannersSQL+where), args...)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			countRows.Close()
			return nil, 0, err
		}
	}
	if err := countRows.Err(); err != nil {
		countRows.Close()
		return nil, 0, err
	}
	countRows.Close()

	limit := query.PageSize
	offset := (query.Page - 1) * query.PageSize
	listSQL := selectBannersSQL + where + ` ORDER BY sort_order ASC, created_at DESC, id DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(ctx, s.sql(listSQL), listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var items []api.BannerAnnouncement
	for rows.Next() {
		banner, err := scanBanner(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, banner)
	}
	return items, total, rows.Err()
}

// ActiveBanners returns the banners on the public active axis at the given moment.
func (s *S) ActiveBanners(ctx context.Context, now time.Time) ([]api.BannerAnnouncement, error) {
	stamp := now.UTC().Format(time.RFC3339Nano)
	rows, err := s.db.Query(ctx, s.sql(activeBannersSQL), stamp, stamp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []api.BannerAnnouncement{}
	for rows.Next() {
		banner, err := scanBanner(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, banner)
	}
	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Scan helpers
// ---------------------------------------------------------------------------

func scanAnnouncement(rows tx.Rows) (api.Announcement, error) {
	var (
		ann         api.Announcement
		pinned      int64
		published   string
		closedAtRaw sql.NullString
		createdAt   string
		updatedAt   string
	)
	if err := rows.Scan(&ann.ID, &ann.Title, &ann.Content, &ann.ImageResourceID, &ann.Level,
		&pinned, &ann.Status, &ann.CreatedBy, &published, &closedAtRaw, &createdAt, &updatedAt); err != nil {
		return api.Announcement{}, err
	}
	var err error
	if ann.PublishedAt, err = parseTime(published); err != nil {
		return api.Announcement{}, err
	}
	if ann.CreatedAt, err = parseTime(createdAt); err != nil {
		return api.Announcement{}, err
	}
	if ann.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return api.Announcement{}, err
	}
	if closedAtRaw.Valid && closedAtRaw.String != "" {
		closed, err := parseTime(closedAtRaw.String)
		if err != nil {
			return api.Announcement{}, err
		}
		ann.ClosedAt = &closed
	}
	ann.Pinned = pinned != 0
	return ann, nil
}

func scanFeedItem(rows tx.Rows) (api.AnnouncementFeedItem, error) {
	var (
		ann         api.Announcement
		pinned      int64
		closedAtRaw sql.NullString
		published   string
		createdAt   string
		updatedAt   string
		readAtRaw   sql.NullString
	)
	if err := rows.Scan(&ann.ID, &ann.Title, &ann.Content, &ann.ImageResourceID, &ann.Level,
		&pinned, &ann.Status, &ann.CreatedBy, &published, &closedAtRaw, &createdAt, &updatedAt,
		&readAtRaw); err != nil {
		return api.AnnouncementFeedItem{}, err
	}
	var err error
	if ann.PublishedAt, err = parseTime(published); err != nil {
		return api.AnnouncementFeedItem{}, err
	}
	if ann.CreatedAt, err = parseTime(createdAt); err != nil {
		return api.AnnouncementFeedItem{}, err
	}
	if ann.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return api.AnnouncementFeedItem{}, err
	}
	if closedAtRaw.Valid && closedAtRaw.String != "" {
		closed, err := parseTime(closedAtRaw.String)
		if err != nil {
			return api.AnnouncementFeedItem{}, err
		}
		ann.ClosedAt = &closed
	}
	ann.Pinned = pinned != 0
	if readAtRaw.Valid && readAtRaw.String != "" {
		readAt, err := parseTime(readAtRaw.String)
		if err != nil {
			return api.AnnouncementFeedItem{}, err
		}
		return api.AnnouncementFeedItem{Announcement: ann, ReadAt: &readAt}, nil
	}
	return api.AnnouncementFeedItem{Announcement: ann}, nil
}

func scanBanner(rows tx.Rows) (api.BannerAnnouncement, error) {
	var (
		banner    api.BannerAnnouncement
		runsRaw   string
		startsRaw sql.NullString
		endsRaw   sql.NullString
		createdAt string
		updatedAt string
	)
	if err := rows.Scan(&banner.ID, &banner.Title, &runsRaw, &banner.NoticeType, &banner.Link,
		&banner.Status, &banner.SortOrder, &startsRaw, &endsRaw, &banner.CreatedBy, &createdAt, &updatedAt); err != nil {
		return api.BannerAnnouncement{}, err
	}
	if strings.TrimSpace(runsRaw) == "" {
		banner.TitleRuns = nil
	} else if err := json.Unmarshal([]byte(runsRaw), &banner.TitleRuns); err != nil {
		return api.BannerAnnouncement{}, err
	}
	var err error
	if banner.CreatedAt, err = parseTime(createdAt); err != nil {
		return api.BannerAnnouncement{}, err
	}
	if banner.UpdatedAt, err = parseTime(updatedAt); err != nil {
		return api.BannerAnnouncement{}, err
	}
	if startsRaw.Valid && startsRaw.String != "" {
		starts, err := parseTime(startsRaw.String)
		if err != nil {
			return api.BannerAnnouncement{}, err
		}
		banner.StartsAt = &starts
	}
	if endsRaw.Valid && endsRaw.String != "" {
		ends, err := parseTime(endsRaw.String)
		if err != nil {
			return api.BannerAnnouncement{}, err
		}
		banner.EndsAt = &ends
	}
	return banner, nil
}

// ---------------------------------------------------------------------------
// Query builders and statements
// ---------------------------------------------------------------------------

func announcementWhere(keyword, status string) (string, []any) {
	var clauses []string
	var args []any
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		clauses = append(clauses, "title LIKE ?")
		args = append(args, "%"+keyword+"%")
	}
	if status = strings.TrimSpace(status); status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func bannerWhere(keyword, status string) (string, []any) {
	var clauses []string
	var args []any
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		clauses = append(clauses, "title LIKE ?")
		args = append(args, "%"+keyword+"%")
	}
	if status = strings.TrimSpace(status); status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

const (
	insertAnnouncementSQL = `INSERT INTO announcements
	(id, title, content, image_resource_id, level, pinned, status, created_by, published_at, closed_at, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateAnnouncementSQL = `UPDATE announcements
	SET title = ?, content = ?, image_resource_id = ?, level = ?, pinned = ?, updated_at = ?
	WHERE id = ?`

	closeAnnouncementSQL = `UPDATE announcements SET status = 'closed', closed_at = ? WHERE id = ? AND status = 'active'`

	getAnnouncementSQL = `SELECT id, title, content, image_resource_id, level, pinned, status, created_by,
		published_at, closed_at, created_at, updated_at FROM announcements WHERE id = ?`

	selectAnnouncementsSQL = `SELECT id, title, content, image_resource_id, level, pinned, status, created_by,
		published_at, closed_at, created_at, updated_at FROM announcements`

	countAnnouncementsSQL = `SELECT COUNT(*) FROM announcements`

	feedAnnouncementsSQL = `SELECT a.id, a.title, a.content, a.image_resource_id, a.level, a.pinned, a.status, a.created_by,
		a.published_at, a.closed_at, a.created_at, a.updated_at, r.read_at
		FROM announcements a
		LEFT JOIN user_announcement_reads r ON r.announcement_id = a.id AND r.user_id = ?
		WHERE a.status = 'active'
		ORDER BY a.pinned DESC, a.published_at DESC, a.id DESC`

	countUnreadSQL = `SELECT COUNT(*) FROM announcements a
		WHERE a.status = 'active'
		AND NOT EXISTS (SELECT 1 FROM user_announcement_reads r WHERE r.announcement_id = a.id AND r.user_id = ?)`

	upsertReadSQL = `INSERT INTO user_announcement_reads (announcement_id, user_id, read_at)
		VALUES (?, ?, ?)
		ON CONFLICT (announcement_id, user_id) DO UPDATE SET read_at = excluded.read_at`

	insertBannerSQL = `INSERT INTO banner_announcements
	(id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at, created_by, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateBannerSQL = `UPDATE banner_announcements
	SET title = ?, title_runs = ?, notice_type = ?, link = ?, status = ?, sort_order = ?, starts_at = ?, ends_at = ?, updated_at = ?
	WHERE id = ?`

	deleteBannerSQL = `DELETE FROM banner_announcements WHERE id = ?`

	getBannerSQL = `SELECT id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at,
		created_by, created_at, updated_at FROM banner_announcements WHERE id = ?`

	selectBannersSQL = `SELECT id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at,
		created_by, created_at, updated_at FROM banner_announcements`

	countBannersSQL = `SELECT COUNT(*) FROM banner_announcements`

	activeBannersSQL = `SELECT id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at,
		created_by, created_at, updated_at FROM banner_announcements
		WHERE status = 'active'
		AND (starts_at IS NULL OR starts_at <= ?)
		AND (ends_at IS NULL OR ends_at >= ?)
		ORDER BY sort_order ASC, created_at DESC, id DESC`
)

// ---------------------------------------------------------------------------
// Value helpers
// ---------------------------------------------------------------------------

func boolArg(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

func timeText(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func nilTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return timeText(*t)
}

func parseTime(raw string) (time.Time, error) {
	if raw == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse timestamp %q: %w", raw, err)
	}
	return parsed.UTC(), nil
}

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

type sqlDB struct{ conn *sql.DB }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}
