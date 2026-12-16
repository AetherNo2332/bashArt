package store

// Durable payment-notification inbox: the four payment_notifications
// operations the billing module uses to record a retryable callback failure,
// list the rows that are due again, and close a row once its callback lands.
//
// The row key is the unique (provider, provider_event_id) index. A callback
// without an event id uses its provider order id as that key, so the key is
// never empty and the unique index stays usable. The SQL stays in the store:
// the module sees only the api.Payments port.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/store/internal/query"
	"bashart/backend/foundation/tx"
)

// payment_notifications.status vocabulary owned by this adapter.
const (
	notificationStatusFailed    = "failed"
	notificationStatusExhausted = "exhausted"
	notificationStatusProcessed = "processed"
)

const (
	selectNotificationAttemptsSQL = `SELECT attempts FROM payment_notifications
	WHERE provider = ? AND provider_event_id = ? LIMIT 1`

	selectNotificationKeySQL = `SELECT id FROM payment_notifications
	WHERE provider = ? AND provider_event_id = ?`

	updateNotificationFailureSQL = `UPDATE payment_notifications
	SET provider_order_id = ?, signature = ?, raw_body = ?, status = ?, attempts = ?, next_attempt_at = ?, last_error = ?
	WHERE provider = ? AND provider_event_id = ?`

	insertNotificationSQL = `INSERT INTO payment_notifications
	(id, provider, provider_event_id, provider_order_id, signature, raw_body, status, created_at, attempts, next_attempt_at, last_error)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectDueNotificationsSQL = `SELECT provider, provider_event_id, provider_order_id, signature, raw_body,
	attempts, next_attempt_at, last_error, created_at
	FROM payment_notifications
	WHERE status = ? AND next_attempt_at <> '' AND next_attempt_at <= ?
	ORDER BY next_attempt_at ASC, id ASC`

	markNotificationProcessedSQL = `UPDATE payment_notifications
	SET status = ?, next_attempt_at = '', last_error = ''
	WHERE provider = ? AND provider_event_id = ?`
)

// NotificationAttempts returns the failed-delivery count stored for the inbox
// key; an absent row is 0 attempts.
func (s *S) NotificationAttempts(ctx context.Context, provider, eventID string) (int, error) {
	rows, err := s.db.Query(ctx, s.sql(selectNotificationAttemptsSQL), provider, eventID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var attempts int64
	if err := rows.Scan(&attempts); err != nil {
		return 0, err
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return int(attempts), nil
}

// RecordNotificationFailure upserts the inbox row keyed by
// (notification.Provider, notification.EventID). The first failure inserts the
// row with id and at as created_at; later failures update the same row in
// place, keeping the original id and created_at. A zero nextAttemptAt marks the
// row exhausted with an empty next_attempt_at (no longer due); otherwise the
// row is failed and due at nextAttemptAt.
func (s *S) RecordNotificationFailure(ctx context.Context, id string, notification api.Notification, attempts int, nextAttemptAt time.Time, lastError string, at time.Time) error {
	provider := strings.TrimSpace(notification.Provider)
	eventID := strings.TrimSpace(notification.EventID)
	if provider == "" || eventID == "" {
		return fmt.Errorf("billing/store: notification provider and event id are required")
	}
	if at.IsZero() {
		at = s.now()
	}
	status := notificationStatusFailed
	next := query.Time(nextAttemptAt)
	if nextAttemptAt.IsZero() {
		status = notificationStatusExhausted
		next = ""
	}
	write := func(tx tx.Tx) error {
		// Lock the existing row on Postgres so two writers for the same event
		// serialize their updates. A missing row cannot be locked, so the
		// insert race is handled below by retrying the whole transaction.
		rows, err := tx.Query(ctx, s.lock(selectNotificationKeySQL), provider, eventID)
		if err != nil {
			return err
		}
		exists := rows.Next()
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		if err := rows.Close(); err != nil {
			return err
		}
		if exists {
			_, err = tx.Exec(ctx, s.sql(updateNotificationFailureSQL),
				notification.ProviderOrderID, notification.Signature, string(notification.Raw), status, attempts, next, lastError,
				provider, eventID)
			return err
		}
		if strings.TrimSpace(id) == "" {
			return fmt.Errorf("billing/store: notification id is required on the first insert")
		}
		_, err = tx.Exec(ctx, s.sql(insertNotificationSQL),
			id, provider, eventID, notification.ProviderOrderID, notification.Signature, string(notification.Raw),
			status, query.Time(at), attempts, next, lastError)
		return err
	}
	err := s.db.Atomic(ctx, write)
	if err == nil {
		return nil
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		return err
	}
	// Another writer may have inserted the same inbox key between our SELECT
	// and INSERT. The lost transaction is retried once; the retry sees the row
	// and takes the UPDATE branch instead.
	exists, existsErr := s.notificationExists(ctx, provider, eventID)
	if existsErr != nil || !exists {
		return err
	}
	return s.db.Atomic(ctx, write)
}

// DueNotifications returns the failed rows whose next attempt is at or before
// now, oldest due first, at most limit rows. Processed and exhausted rows carry
// no next_attempt_at and are never returned.
func (s *S) DueNotifications(ctx context.Context, now time.Time, limit int) ([]api.Notification, error) {
	if limit <= 0 {
		limit = 32
	}
	// Stored timestamps are variable-width RFC3339Nano text: a plain
	// next_attempt_at <= query.Time(now) would drop a due whole-second row when
	// now carries a fractional part ("...15Z" sorts after "...15.5Z"). The SQL
	// bound is deliberately one whole second wider than now; the exact due
	// comparison and the final LIMIT happen on the parsed times below.
	bound := now.UTC().Truncate(time.Second).Add(time.Second)
	rows, err := s.db.Query(ctx, s.sql(selectDueNotificationsSQL), notificationStatusFailed, query.Time(bound))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var due []api.Notification
	for rows.Next() {
		notification, err := scanNotificationRow(rows)
		if err != nil {
			return nil, err
		}
		if notification.NextAttemptAt.IsZero() || notification.NextAttemptAt.After(now) {
			continue
		}
		due = append(due, notification)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// The SQL text order agrees with chronological order for every pair of
	// stored whole-second values; only the fractional-width case could differ,
	// so sort by the parsed time. RFC3339Nano renders equal instants
	// identically, so the SQL id tie-break is preserved by the stable sort.
	sort.SliceStable(due, func(i, j int) bool {
		if due[i].NextAttemptAt.Equal(due[j].NextAttemptAt) {
			return false
		}
		return due[i].NextAttemptAt.Before(due[j].NextAttemptAt)
	})
	if len(due) > limit {
		due = due[:limit]
	}
	return due, nil
}

// MarkNotificationProcessed marks the inbox row processed and clears the retry
// state. The attempt count stays as history. A missing row is a no-op.
func (s *S) MarkNotificationProcessed(ctx context.Context, provider, eventID string) error {
	_, err := s.db.Exec(ctx, s.sql(markNotificationProcessedSQL), notificationStatusProcessed, provider, eventID)
	return err
}

// notificationExists reports whether the inbox key already has a row. It is
// only used after an upsert transaction failed, to decide whether a concurrent
// first insert won.
func (s *S) notificationExists(ctx context.Context, provider, eventID string) (bool, error) {
	rows, err := s.db.Query(ctx, s.sql(selectNotificationKeySQL), provider, eventID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return false, rows.Err()
	}
	return true, nil
}

// scanNotificationRow decodes one inbox row. Status is deliberately left zero:
// the Notification.Status field is the provider's normalized callback status,
// not the inbox row state.
func scanNotificationRow(rows Rows) (api.Notification, error) {
	var (
		notification                                         api.Notification
		providerEventID, providerOrderID, signature, rawBody string
		lastError, nextAttemptRaw, createdRaw                string
		attempts                                             int64
	)
	if err := rows.Scan(&notification.Provider, &providerEventID, &providerOrderID, &signature, &rawBody,
		&attempts, &nextAttemptRaw, &lastError, &createdRaw); err != nil {
		return api.Notification{}, err
	}
	notification.EventID = providerEventID
	notification.ProviderOrderID = providerOrderID
	notification.Signature = signature
	notification.Raw = []byte(rawBody)
	notification.Attempts = int(attempts)
	notification.LastError = lastError
	var err error
	if notification.NextAttemptAt, err = query.ParseTime(nextAttemptRaw); err != nil {
		return api.Notification{}, fmt.Errorf("billing/store: parse notification next_attempt_at: %w", err)
	}
	if notification.ReceivedAt, err = query.ParseTime(createdRaw); err != nil {
		return api.Notification{}, fmt.Errorf("billing/store: parse notification created_at: %w", err)
	}
	return notification, nil
}
