// Package store is the SQL persistence adapter of capability/announcements.
// It owns announcements, user_announcement_reads and banner_announcements.
// Drivers are registered by cmd/, never here: this package never opens a
// connection. The store holds rows only; whether a write is audited is the
// capability root's decision, expressed through the transaction callback.
package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/announcements/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Deps is the store's complete dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the announcements store.
type S struct {
	db tx.DB
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("announcements/store: Deps.DB is required")

// New validates the port. The dialect is frozen by sqldb.Open on the injected
// handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB}, nil
}

// ---------------------------------------------------------------------------
// Announcement writes
// ---------------------------------------------------------------------------

// Create inserts one announcement and runs the audit callback in the same
// transaction.
func (s *S) Create(ctx context.Context, ann api.Announcement, then func(tx.Tx) error) (api.Announcement, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, insertAnnouncementSQL,
			ann.ID, ann.Title, ann.Content, ann.ImageResourceID, ann.Level,
			boolInt(ann.Pinned), ann.Status, ann.CreatedBy, ann.Revision,
			sqldb.TimeText(ann.PublishedAt), nilTime(ann.ClosedAt), sqldb.TimeText(ann.CreatedAt), sqldb.TimeText(ann.UpdatedAt),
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

// Update overwrites the mutable announcement fields and re-publishes the row:
// status returns to active, the close marker and every prior read mark clear,
// and the publish timestamp refreshes, all inside the write transaction. The
// conditional UPDATE only matches while the stored revision still equals
// expectedRevision; a missing row is ErrNotFound and a stale revision is
// ErrRevisionConflict.
func (s *S) Update(ctx context.Context, ann api.Announcement, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, updateAnnouncementSQL,
			ann.Title, ann.Content, ann.ImageResourceID, ann.Level, boolInt(ann.Pinned),
			sqldb.TimeText(ann.PublishedAt), ann.Revision, sqldb.TimeText(ann.UpdatedAt), ann.ID, expectedRevision,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return classifyZeroRowWrite(ctx, txn, `SELECT revision FROM announcements WHERE id = ?`, ann.ID, expectedRevision)
		}
		if _, err := txn.Exec(ctx, deleteReadMarksSQL, ann.ID); err != nil {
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

// Close marks an announcement closed only while it is active at
// expectedRevision, then runs the audit callback. A missing row is
// ErrNotFound, a stale revision is ErrRevisionConflict, and a row already
// closed at the expected revision is returned unchanged (idempotent close).
func (s *S) Close(ctx context.Context, id string, closedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Announcement, error) {
	var closed api.Announcement
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, closeAnnouncementSQL, sqldb.TimeText(closedAt), id, expectedRevision)
		if err != nil {
			return err
		}
		if affected == 0 {
			rows, err := txn.Query(ctx, getAnnouncementSQL, id)
			if err != nil {
				return err
			}
			if !rows.Next() {
				err := rows.Err()
				_ = rows.Close()
				if err != nil {
					return err
				}
				return api.ErrNotFound
			}
			current, err := scanAnnouncement(rows)
			_ = rows.Close()
			if err != nil {
				return err
			}
			if current.Revision != expectedRevision {
				return api.ErrRevisionConflict
			}
			closed = current
			return nil
		}
		rows, err := txn.Query(ctx, getAnnouncementSQL, id)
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
	rows, err := s.db.Query(ctx, getAnnouncementSQL, id)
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
	countRows, err := s.db.Query(ctx, countSQL, args...)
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
	rows, err := s.db.Query(ctx, listSQL, listArgs...)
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
	rows, err := s.db.Query(ctx, feedAnnouncementsSQL, userID)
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

	unreadRows, err := s.db.Query(ctx, countUnreadSQL, userID)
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
			affected, err := txn.Exec(ctx, upsertReadSQL, id, userID, sqldb.TimeText(at))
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
		_, err := txn.Exec(ctx, insertBannerSQL,
			banner.ID, banner.Title, string(runs), banner.NoticeType, banner.Link,
			banner.Status, banner.SortOrder, nilTime(banner.StartsAt), nilTime(banner.EndsAt),
			banner.CreatedBy, banner.Revision, sqldb.TimeText(banner.CreatedAt), sqldb.TimeText(banner.UpdatedAt),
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

// UpdateBanner overwrites the mutable banner fields only while the stored
// revision still equals expectedRevision, then runs the audit callback. A
// missing row is ErrNotFound; a stale revision is ErrRevisionConflict.
func (s *S) UpdateBanner(ctx context.Context, banner api.BannerAnnouncement, expectedRevision int64, then func(tx.Tx) error) (api.BannerAnnouncement, error) {
	runs, err := json.Marshal(banner.TitleRuns)
	if err != nil {
		return api.BannerAnnouncement{}, err
	}
	err = s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, updateBannerSQL,
			banner.Title, string(runs), banner.NoticeType, banner.Link, banner.Status,
			banner.SortOrder, nilTime(banner.StartsAt), nilTime(banner.EndsAt),
			banner.Revision, sqldb.TimeText(banner.UpdatedAt), banner.ID, expectedRevision,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return classifyZeroRowWrite(ctx, txn, `SELECT revision FROM banner_announcements WHERE id = ?`, banner.ID, expectedRevision)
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

// classifyZeroRowWrite explains why a conditional UPDATE matched no row: an
// absent row is ErrNotFound, while an existing row whose revision differs from
// expectedRevision lost a compare-and-swap and is ErrRevisionConflict. The
// read runs on the caller's transaction so it observes the same write snapshot.
func classifyZeroRowWrite(ctx context.Context, txn tx.Tx, query, id string, expectedRevision int64) error {
	rows, err := txn.Query(ctx, query, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return api.ErrNotFound
	}
	var current int64
	if err := rows.Scan(&current); err != nil {
		return err
	}
	if current != expectedRevision {
		return api.ErrRevisionConflict
	}
	// The row is still at the expected revision yet the update matched nothing;
	// treat it as a lost write rather than silently succeeding.
	return api.ErrRevisionConflict
}

// DeleteBanner removes one banner and runs the audit callback.
func (s *S) DeleteBanner(ctx context.Context, id string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, deleteBannerSQL, id)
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
	rows, err := s.db.Query(ctx, getBannerSQL, id)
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
	countRows, err := s.db.Query(ctx, countBannersSQL+where, args...)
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
	rows, err := s.db.Query(ctx, listSQL, listArgs...)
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
	stamp := sqldb.TimeText(now)
	rows, err := s.db.Query(ctx, activeBannersSQL, stamp, stamp)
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
		closedAtRaw sqldb.NullString
		createdAt   string
		updatedAt   string
	)
	if err := rows.Scan(&ann.ID, &ann.Title, &ann.Content, &ann.ImageResourceID, &ann.Level,
		&pinned, &ann.Status, &ann.CreatedBy, &ann.Revision, &published, &closedAtRaw, &createdAt, &updatedAt); err != nil {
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
		closedAtRaw sqldb.NullString
		published   string
		createdAt   string
		updatedAt   string
		readAtRaw   sqldb.NullString
	)
	if err := rows.Scan(&ann.ID, &ann.Title, &ann.Content, &ann.ImageResourceID, &ann.Level,
		&pinned, &ann.Status, &ann.CreatedBy, &ann.Revision, &published, &closedAtRaw, &createdAt, &updatedAt,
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
		startsRaw sqldb.NullString
		endsRaw   sqldb.NullString
		createdAt string
		updatedAt string
	)
	if err := rows.Scan(&banner.ID, &banner.Title, &runsRaw, &banner.NoticeType, &banner.Link,
		&banner.Status, &banner.SortOrder, &startsRaw, &endsRaw, &banner.CreatedBy, &banner.Revision, &createdAt, &updatedAt); err != nil {
		return api.BannerAnnouncement{}, err
	}
	if strings.TrimSpace(runsRaw) == "" {
		banner.TitleRuns = nil
	} else if err := json.Unmarshal([]byte(runsRaw), &banner.TitleRuns); err != nil {
		// Corrupt stored runs degrade to nil: the plain title still renders, the
		// read axis never fails closed over a stale style payload.
		banner.TitleRuns = nil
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
		clauses = append(clauses, "title LIKE ? ESCAPE '\\'")
		args = append(args, "%"+sqldb.EscapeLike(keyword)+"%")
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
		clauses = append(clauses, "title LIKE ? ESCAPE '\\'")
		args = append(args, "%"+sqldb.EscapeLike(keyword)+"%")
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
	(id, title, content, image_resource_id, level, pinned, status, created_by, revision, published_at, closed_at, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateAnnouncementSQL = `UPDATE announcements
	SET title = ?, content = ?, image_resource_id = ?, level = ?, pinned = ?,
	    status = 'active', closed_at = NULL, published_at = ?, revision = ?, updated_at = ?
	WHERE id = ? AND revision = ?`

	deleteReadMarksSQL = `DELETE FROM user_announcement_reads WHERE announcement_id = ?`

	closeAnnouncementSQL = `UPDATE announcements SET status = 'closed', closed_at = ?, revision = revision + 1 WHERE id = ? AND status = 'active' AND revision = ?`

	getAnnouncementSQL = `SELECT id, title, content, image_resource_id, level, pinned, status, created_by, revision,
		published_at, closed_at, created_at, updated_at FROM announcements WHERE id = ?`

	selectAnnouncementsSQL = `SELECT id, title, content, image_resource_id, level, pinned, status, created_by, revision,
		published_at, closed_at, created_at, updated_at FROM announcements`

	countAnnouncementsSQL = `SELECT COUNT(*) FROM announcements`

	feedAnnouncementsSQL = `SELECT a.id, a.title, a.content, a.image_resource_id, a.level, a.pinned, a.status, a.created_by, a.revision,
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
		(id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at, created_by, revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	updateBannerSQL = `UPDATE banner_announcements
		SET title = ?, title_runs = ?, notice_type = ?, link = ?, status = ?, sort_order = ?, starts_at = ?, ends_at = ?, revision = ?, updated_at = ?
		WHERE id = ? AND revision = ?`

	deleteBannerSQL = `DELETE FROM banner_announcements WHERE id = ?`

	getBannerSQL = `SELECT id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at,
		created_by, revision, created_at, updated_at FROM banner_announcements WHERE id = ?`

	selectBannersSQL = `SELECT id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at,
		created_by, revision, created_at, updated_at FROM banner_announcements`

	countBannersSQL = `SELECT COUNT(*) FROM banner_announcements`

	activeBannersSQL = `SELECT id, title, title_runs, notice_type, link, status, sort_order, starts_at, ends_at,
		created_by, revision, created_at, updated_at FROM banner_announcements
		WHERE status = 'active'
		AND (starts_at IS NULL OR starts_at <= ?)
		AND (ends_at IS NULL OR ends_at >= ?)
		ORDER BY sort_order ASC, created_at DESC, id DESC`
)

// ---------------------------------------------------------------------------
// Value helpers
// ---------------------------------------------------------------------------

// boolInt encodes a boolean for the INTEGER-affinity pinned column. The DDL
// declares INTEGER rather than BOOLEAN, so the bound value stays a 1/0 integer
// on both dialects (a native bool would not bind into a PostgreSQL INTEGER
// column); this local encoder preserves that on-disk invariant.
func boolInt(v bool) int64 {
	if v {
		return 1
	}
	return 0
}

// nilTime binds a nullable timestamp: nil stays SQL NULL; otherwise the text
// layout owned by sqldb.TimeText.
func nilTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return sqldb.TimeText(*t)
}

// parseTime reads a TEXT timestamp back through the shared codec.
func parseTime(raw string) (time.Time, error) {
	return sqldb.ParseTimeText(raw)
}
