package durablejob

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

// New binds the primitive to a database or an existing GORM transaction.
// Passing a transaction is how consumers keep a business write and its terminal
// CAS in the same commit.
func New(db *gorm.DB) (*Store, error) {
	if db == nil {
		return nil, fmt.Errorf("%w: database is nil", ErrInvalidConfig)
	}
	dialect := db.Dialector.Name()
	switch dialect {
	case "sqlite", "postgres":
	default:
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedDialect, dialect)
	}
	return &Store{db: db, dialect: dialect}, nil
}

func (s *Store) ClaimNext(ctx context.Context, table Table, opts ClaimOptions) (Lease, error) {
	opts, err := s.prepareClaim(table, opts)
	if err != nil {
		return Lease{}, err
	}
	var claimed Lease
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for attempt := 0; attempt < 4; attempt++ {
			var candidate struct {
				ID string
			}
			query := tx.Table(table.Name).
				Select(table.Columns.ID).
				Where(s.claimPredicate(table), s.claimArgs(table, opts.Now)...)
			query = applyFilter(query, opts.Filter)
			query = query.Order(orderClause(table)).Limit(1)
			query = s.applyClaimLock(query)
			result := query.Take(&candidate)
			if errors.Is(result.Error, gorm.ErrRecordNotFound) {
				return ErrNoJob
			}
			if result.Error != nil {
				return result.Error
			}
			lease, ok, err := s.tryClaim(tx, table, candidate.ID, opts)
			if err != nil {
				return err
			}
			if ok {
				claimed = lease
				return nil
			}
		}
		return ErrNoJob
	})
	return claimed, err
}

func (s *Store) Claim(ctx context.Context, table Table, id string, opts ClaimOptions) (Lease, error) {
	opts, err := s.prepareClaim(table, opts)
	if err != nil {
		return Lease{}, err
	}
	if err := validateJobID(id); err != nil {
		return Lease{}, err
	}
	var claimed Lease
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lease, ok, err := s.tryClaim(tx, table, id, opts)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotClaimable
		}
		claimed = lease
		return nil
	})
	return claimed, err
}

func (s *Store) Renew(ctx context.Context, table Table, lease Lease, ttl time.Duration, now time.Time) (Lease, error) {
	if err := s.prepareFence(table, lease); err != nil {
		return Lease{}, err
	}
	if ttl <= 0 {
		return Lease{}, fmt.Errorf("%w: lease ttl must be positive", ErrInvalidConfig)
	}
	now = normalizeNow(now)
	expires := now.Add(ttl)
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := s.fenced(tx, table, lease, now).
			Updates(map[string]any{
				table.Columns.LeaseExpiresAt: expires,
				table.Columns.UpdatedAt:      now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		return s.classifyFence(tx, table, lease, now, "")
	})
	if err != nil {
		return Lease{}, err
	}
	lease.ExpiresAt = expires
	return lease, nil
}

func (s *Store) Update(ctx context.Context, table Table, lease Lease, fields []Assignment, filter Filter, now time.Time) error {
	if err := s.prepareFence(table, lease); err != nil {
		return err
	}
	if err := validateAssignments(table, fields); err != nil {
		return err
	}
	if len(fields) == 0 {
		return fmt.Errorf("%w: update requires at least one assignment", ErrInvalidConfig)
	}
	now = normalizeNow(now)
	updates := assignmentsMap(fields)
	updates[table.Columns.UpdatedAt] = now
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		query := s.fenced(tx, table, lease, now)
		query = applyFilter(query, filter)
		result := query.Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		return s.classifyUpdate(tx, table, lease, now)
	})
}

func (s *Store) Retry(ctx context.Context, table Table, lease Lease, nextAttemptAt time.Time, code, message string, fields []Assignment, now time.Time) error {
	if err := s.prepareFence(table, lease); err != nil {
		return err
	}
	if err := validateAssignments(table, fields); err != nil {
		return err
	}
	now = normalizeNow(now)
	if nextAttemptAt.IsZero() {
		nextAttemptAt = now
	}
	updates := assignmentsMap(fields)
	updates[table.Columns.Status] = table.Statuses.Retry
	updates[table.Columns.LeaseOwner] = ""
	updates[table.Columns.LeaseExpiresAt] = nil
	updates[table.Columns.UpdatedAt] = now
	if table.Columns.NextAttemptAt != "" {
		updates[table.Columns.NextAttemptAt] = nextAttemptAt
	}
	setErrorColumns(updates, table, code, message)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := s.fenced(tx, table, lease, now).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		return s.classifyFence(tx, table, lease, now, table.Statuses.Retry)
	})
}

func (s *Store) Finish(ctx context.Context, table Table, lease Lease, outcome Outcome, fields []Assignment, now time.Time) error {
	if err := s.prepareFence(table, lease); err != nil {
		return err
	}
	if err := validateAssignments(table, fields); err != nil {
		return err
	}
	status, err := terminalStatus(table, outcome)
	if err != nil {
		return err
	}
	now = normalizeNow(now)
	updates := assignmentsMap(fields)
	updates[table.Columns.Status] = status
	updates[table.Columns.LeaseOwner] = ""
	updates[table.Columns.LeaseExpiresAt] = nil
	updates[table.Columns.UpdatedAt] = now
	if table.Columns.FinishedAt != "" {
		updates[table.Columns.FinishedAt] = now
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := s.fenced(tx, table, lease, now).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		return s.classifyFence(tx, table, lease, now, status)
	})
}

func (s *Store) Fail(ctx context.Context, table Table, lease Lease, code, message string, fields []Assignment, now time.Time) error {
	if table.Statuses.Failed == "" {
		return fmt.Errorf("%w: failed status is not configured", ErrUnsupportedOutcome)
	}
	if err := s.prepareFence(table, lease); err != nil {
		return err
	}
	if err := validateAssignments(table, fields); err != nil {
		return err
	}
	now = normalizeNow(now)
	updates := assignmentsMap(fields)
	updates[table.Columns.Status] = table.Statuses.Failed
	updates[table.Columns.LeaseOwner] = ""
	updates[table.Columns.LeaseExpiresAt] = nil
	updates[table.Columns.UpdatedAt] = now
	if table.Columns.FinishedAt != "" {
		updates[table.Columns.FinishedAt] = now
	}
	setErrorColumns(updates, table, code, message)
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		result := s.fenced(tx, table, lease, now).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 1 {
			return nil
		}
		return s.classifyFence(tx, table, lease, now, table.Statuses.Failed)
	})
}

func (s *Store) ReapExpired(ctx context.Context, table Table, now time.Time, limit int) (int, error) {
	if err := ValidateTable(table); err != nil {
		return 0, err
	}
	if limit <= 0 {
		return 0, fmt.Errorf("%w: reap limit must be positive", ErrInvalidConfig)
	}
	now = normalizeNow(now)
	updates := []string{
		quoteIdentifier(table.Columns.Status) + " = ?",
		quoteIdentifier(table.Columns.LeaseOwner) + " = ?",
		quoteIdentifier(table.Columns.LeaseExpiresAt) + " = NULL",
		quoteIdentifier(table.Columns.UpdatedAt) + " = ?",
	}
	args := []any{table.Statuses.Retry, "", now}
	if table.Columns.NextAttemptAt != "" {
		updates = append(updates, quoteIdentifier(table.Columns.NextAttemptAt)+" = ?")
		args = append(args, now)
	}
	if table.Columns.LastErrorCode != "" {
		updates = append(updates, quoteIdentifier(table.Columns.LastErrorCode)+" = ?")
		args = append(args, "lease_expired")
	}
	if table.Columns.LastError != "" {
		updates = append(updates, quoteIdentifier(table.Columns.LastError)+" = ?")
		args = append(args, "lease expired")
	}
	query := fmt.Sprintf(
		"UPDATE %s SET %s WHERE %s IN (SELECT %s FROM %s WHERE %s = ? AND (%s IS NULL OR %s <= ?) ORDER BY %s LIMIT ?)",
		quoteIdentifier(table.Name),
		strings.Join(updates, ", "),
		quoteIdentifier(table.Columns.ID),
		quoteIdentifier(table.Columns.ID),
		quoteIdentifier(table.Name),
		quoteIdentifier(table.Columns.Status),
		quoteIdentifier(table.Columns.LeaseExpiresAt),
		quoteIdentifier(table.Columns.LeaseExpiresAt),
		orderClause(table),
	)
	args = append(args, table.Statuses.Running, now, limit)
	result := s.db.WithContext(ctx).Exec(query, args...)
	if result.Error != nil {
		return 0, result.Error
	}
	return int(result.RowsAffected), nil
}

func (s *Store) prepareClaim(table Table, opts ClaimOptions) (ClaimOptions, error) {
	if err := ValidateTable(table); err != nil {
		return opts, err
	}
	opts.Owner = strings.TrimSpace(opts.Owner)
	if opts.Owner == "" {
		return opts, fmt.Errorf("%w: owner is required", ErrInvalidConfig)
	}
	if opts.LeaseTTL <= 0 {
		return opts, fmt.Errorf("%w: lease ttl must be positive", ErrInvalidConfig)
	}
	opts.Now = normalizeNow(opts.Now)
	return opts, nil
}

func (s *Store) prepareFence(table Table, lease Lease) error {
	if err := ValidateTable(table); err != nil {
		return err
	}
	if lease.JobID == "" || lease.Token == "" || lease.Epoch <= 0 {
		return fmt.Errorf("%w: lease identity is incomplete", ErrInvalidConfig)
	}
	if strings.TrimSpace(lease.Owner) == "" {
		return fmt.Errorf("%w: lease owner is required", ErrInvalidConfig)
	}
	if err := validateJobID(lease.JobID); err != nil {
		return err
	}
	return nil
}

func validateJobID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: job id is required", ErrInvalidConfig)
	}
	if len(id) > 240 {
		return fmt.Errorf("%w: job id is too long", ErrInvalidConfig)
	}
	return nil
}

func (s *Store) tryClaim(tx *gorm.DB, table Table, id string, opts ClaimOptions) (Lease, bool, error) {
	token, err := newToken()
	if err != nil {
		return Lease{}, false, err
	}
	expires := opts.Now.Add(opts.LeaseTTL)
	updates := map[string]any{
		table.Columns.Status:         table.Statuses.Running,
		table.Columns.Attempts:       gorm.Expr("COALESCE(" + quoteIdentifier(table.Columns.Attempts) + ", 0) + 1"),
		table.Columns.LeaseOwner:     opts.Owner,
		table.Columns.LeaseExpiresAt: expires,
		table.Columns.ClaimToken:     token,
		table.Columns.ClaimEpoch:     gorm.Expr("COALESCE(" + quoteIdentifier(table.Columns.ClaimEpoch) + ", 0) + 1"),
		table.Columns.UpdatedAt:      opts.Now,
	}
	query := tx.Table(table.Name).
		Where(quoteIdentifier(table.Columns.ID)+" = ?", id).
		Where(s.claimPredicate(table), s.claimArgs(table, opts.Now)...)
	query = applyFilter(query, opts.Filter)
	result := query.Updates(updates)
	if result.Error != nil {
		return Lease{}, false, result.Error
	}
	if result.RowsAffected != 1 {
		return Lease{}, false, nil
	}
	attempt, epoch, err := readClaimResult(tx, table, id)
	if err != nil {
		return Lease{}, false, err
	}
	return Lease{
		JobID:     id,
		Owner:     opts.Owner,
		Token:     token,
		Epoch:     epoch,
		Attempt:   attempt,
		ExpiresAt: expires,
	}, true, nil
}

func (s *Store) fenced(tx *gorm.DB, table Table, lease Lease, now time.Time) *gorm.DB {
	return tx.Table(table.Name).Where(
		quoteIdentifier(table.Columns.ID)+" = ? AND "+
			quoteIdentifier(table.Columns.ClaimToken)+" = ? AND "+
			quoteIdentifier(table.Columns.ClaimEpoch)+" = ? AND "+
			quoteIdentifier(table.Columns.LeaseOwner)+" = ? AND "+
			quoteIdentifier(table.Columns.Status)+" = ? AND "+
			quoteIdentifier(table.Columns.LeaseExpiresAt)+" > ?",
		lease.JobID, lease.Token, lease.Epoch, lease.Owner, table.Statuses.Running, now,
	)
}

func (s *Store) classifyFence(tx *gorm.DB, table Table, lease Lease, now time.Time, idempotentStatus string) error {
	state, err := readFenceState(tx, table, lease.JobID)
	if err != nil {
		return err
	}
	if state.Token != lease.Token || state.Epoch != lease.Epoch {
		return ErrStaleClaim
	}
	if state.Status == idempotentStatus && idempotentStatus != "" {
		return nil
	}
	if state.Status == table.Statuses.Running {
		if state.Owner != lease.Owner {
			return ErrStaleClaim
		}
		if state.LeaseExpires == nil || !state.LeaseExpires.After(now) {
			return ErrLeaseExpired
		}
		return ErrStaleClaim
	}
	if isTerminal(table, state.Status) {
		return ErrTerminalConflict
	}
	return ErrStaleClaim
}

func (s *Store) classifyUpdate(tx *gorm.DB, table Table, lease Lease, now time.Time) error {
	state, err := readFenceState(tx, table, lease.JobID)
	if err != nil {
		return err
	}
	if state.Token != lease.Token || state.Epoch != lease.Epoch {
		return ErrStaleClaim
	}
	if state.Status != table.Statuses.Running || state.Owner != lease.Owner {
		return ErrStaleClaim
	}
	if state.LeaseExpires == nil || !state.LeaseExpires.After(now) {
		return ErrLeaseExpired
	}
	return ErrConditionNotMet
}

func (s *Store) claimPredicate(table Table) string {
	predicate := fmt.Sprintf(
		"(%s IN ? OR (%s = ? AND (%s IS NULL OR %s <= ?)))",
		quoteIdentifier(table.Columns.Status),
		quoteIdentifier(table.Columns.Status),
		quoteIdentifier(table.Columns.LeaseExpiresAt),
		quoteIdentifier(table.Columns.LeaseExpiresAt),
	)
	if table.Columns.NextAttemptAt != "" {
		predicate += fmt.Sprintf(
			" AND (%s IS NULL OR %s <= ?)",
			quoteIdentifier(table.Columns.NextAttemptAt),
			quoteIdentifier(table.Columns.NextAttemptAt),
		)
	}
	return predicate
}

func (s *Store) claimArgs(table Table, now time.Time) []any {
	args := []any{table.Statuses.Claimable, table.Statuses.Running, now}
	if table.Columns.NextAttemptAt != "" {
		args = append(args, now)
	}
	return args
}

func terminalStatus(table Table, outcome Outcome) (string, error) {
	switch outcome {
	case OutcomeSucceeded:
		if table.Statuses.Succeeded == "" {
			return "", fmt.Errorf("%w: succeeded status is not configured", ErrUnsupportedOutcome)
		}
		return table.Statuses.Succeeded, nil
	case OutcomeCancelled:
		if table.Statuses.Cancelled == "" {
			return "", fmt.Errorf("%w: cancelled status is not configured", ErrUnsupportedOutcome)
		}
		return table.Statuses.Cancelled, nil
	case OutcomeFailed:
		if table.Statuses.Failed == "" {
			return "", fmt.Errorf("%w: failed status is not configured", ErrUnsupportedOutcome)
		}
		return table.Statuses.Failed, nil
	default:
		return "", fmt.Errorf("%w: %q", ErrUnsupportedOutcome, outcome)
	}
}

func isTerminal(table Table, status string) bool {
	return status == table.Statuses.Succeeded || status == table.Statuses.Failed || status == table.Statuses.Cancelled
}

func setErrorColumns(updates map[string]any, table Table, code, message string) {
	if table.Columns.LastErrorCode != "" {
		updates[table.Columns.LastErrorCode] = code
	}
	if table.Columns.LastError != "" {
		updates[table.Columns.LastError] = message
	}
}

func applyFilter(query *gorm.DB, filter Filter) *gorm.DB {
	if filter == nil {
		return query
	}
	return filter(query)
}

func orderClause(table Table) string {
	terms := make([]string, 0, len(table.OrderBy))
	for _, term := range table.OrderBy {
		column, direction, err := parseOrderTerm(term)
		if err != nil {
			continue
		}
		terms = append(terms, column+" "+direction)
	}
	return strings.Join(terms, ", ")
}

func readClaimResult(tx *gorm.DB, table Table, id string) (int, int64, error) {
	query := fmt.Sprintf(
		"SELECT %s, %s FROM %s WHERE %s = ?",
		"COALESCE("+quoteIdentifier(table.Columns.Attempts)+", 0)",
		"COALESCE("+quoteIdentifier(table.Columns.ClaimEpoch)+", 0)",
		quoteIdentifier(table.Name),
		quoteIdentifier(table.Columns.ID),
	)
	var attempt int
	var epoch int64
	if err := tx.Raw(query, id).Row().Scan(&attempt, &epoch); err != nil {
		return 0, 0, err
	}
	return attempt, epoch, nil
}

type fenceState struct {
	Status       string
	Owner        string
	LeaseExpires *time.Time
	Token        string
	Epoch        int64
}

func readFenceState(tx *gorm.DB, table Table, id string) (fenceState, error) {
	query := fmt.Sprintf(
		"SELECT %s, %s, %s, %s, %s FROM %s WHERE %s = ?",
		quoteIdentifier(table.Columns.Status),
		"COALESCE("+quoteIdentifier(table.Columns.LeaseOwner)+", '')",
		quoteIdentifier(table.Columns.LeaseExpiresAt),
		"COALESCE("+quoteIdentifier(table.Columns.ClaimToken)+", '')",
		"COALESCE("+quoteIdentifier(table.Columns.ClaimEpoch)+", 0)",
		quoteIdentifier(table.Name),
		quoteIdentifier(table.Columns.ID),
	)
	var state fenceState
	var expires sql.NullTime
	if err := tx.Raw(query, id).Row().Scan(&state.Status, &state.Owner, &expires, &state.Token, &state.Epoch); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fenceState{}, ErrStaleClaim
		}
		return fenceState{}, err
	}
	if expires.Valid {
		state.LeaseExpires = &expires.Time
	}
	return state, nil
}

func newToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

func normalizeNow(now time.Time) time.Time {
	if now.IsZero() {
		return time.Now().UTC()
	}
	return now.UTC()
}
