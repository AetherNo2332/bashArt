// axis: billing.admin | root: T

// Package admin enforces the administrator account-snapshot invariant of
// capability/billing: a bounded, read-only projection of billing-owned
// account rows for a set of user IDs. It never reads identity's users table.
package admin

import (
	"context"
	"errors"
	"math/big"
	"strings"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/errclass"
)

// maxAccounts is the hard cap on normalized user IDs in one snapshot call.
const maxAccounts = 100

// ledger is the admin facade's own narrow port (G3): structurally satisfied by
// the billing store through api.Ledger, without importing api/deps.go.
type ledger interface {
	Account(ctx context.Context, userID string) (api.Account, error)
	TotalsByUserIDs(ctx context.Context, userIDs []string) (map[string]api.AdminUserTotals, error)
	TotalAvailableMicrocredits(ctx context.Context) (big.Int, error)
}

// Deps is the admin facade's dependency statement.
type Deps struct {
	Ledger ledger
}

// T is the stateless admin snapshot facade. Its only field is an immutable
// reference initialized in New, so every method is safe for concurrent use.
type T struct {
	ledger ledger
}

// New validates the port and freezes it.
func New(deps Deps) (*T, error) {
	if deps.Ledger == nil {
		return nil, errclass.NewError(errclass.ClassInternal, "billing.admin.wiring", "billing/admin: Deps.Ledger is required")
	}
	return &T{ledger: deps.Ledger}, nil
}

// Snapshots projects the balance snapshots of the trimmed, deduplicated,
// non-empty user IDs. At most maxAccounts distinct IDs are allowed; exceeding
// the cap is a classified invalid request before any read happens. Missing
// accounts are omitted instead of being fabricated as zero balances: the
// billing store reports an absent credit_accounts row as an account with a
// zero version, and another adapter may report api.ErrNotFound / ClassNotFound.
// Any other ledger failure is classified as ClassUnavailable.
func (t *T) Snapshots(ctx context.Context, userIDs []string) (map[string]api.Account, error) {
	ids, err := normalizeIDs(userIDs)
	if err != nil {
		return nil, err
	}
	accounts := make(map[string]api.Account, len(ids))
	for _, id := range ids {
		account, err := t.ledger.Account(ctx, id)
		if err != nil {
			if errors.Is(err, api.ErrNotFound) || errclass.Is(err, errclass.ClassNotFound) {
				continue
			}
			return nil, errclass.Wrap(errclass.ClassUnavailable, "billing.store", "billing admin accounts unavailable", err)
		}
		if account.UserID == "" || account.Version <= 0 {
			continue
		}
		accounts[id] = account
	}
	return accounts, nil
}

// Totals projects the recharge/consumption totals of the trimmed, deduplicated,
// non-empty user IDs, aggregated from the ledger on read. The same maxAccounts
// bound applies as Snapshots; a missing account carries zero totals rather
// than being omitted. Any ledger failure is classified as ClassUnavailable.
func (t *T) Totals(ctx context.Context, userIDs []string) (map[string]api.AdminUserTotals, error) {
	ids, err := normalizeIDs(userIDs)
	if err != nil {
		return nil, err
	}
	totals, err := t.ledger.TotalsByUserIDs(ctx, ids)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) || errclass.Is(err, errclass.ClassNotFound) {
			totals = nil
		} else {
			return nil, errclass.Wrap(errclass.ClassUnavailable, "billing.store", "billing admin totals unavailable", err)
		}
	}
	out := make(map[string]api.AdminUserTotals, len(ids))
	for _, id := range ids {
		if row, ok := totals[id]; ok {
			out[id] = row
		} else {
			out[id] = api.AdminUserTotals{}
		}
	}
	return out, nil
}

// OverviewTotal returns the sum of every account's available balance across
// all users, aggregated from the account rows on read. Reserved credits are
// excluded. A not-found / empty account set yields zero; any other ledger
// failure is classified as ClassUnavailable.
func (t *T) OverviewTotal(ctx context.Context) (big.Int, error) {
	total, err := t.ledger.TotalAvailableMicrocredits(ctx)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) || errclass.Is(err, errclass.ClassNotFound) {
			return big.Int{}, nil
		}
		return big.Int{}, errclass.Wrap(errclass.ClassUnavailable, "billing.store", "billing admin overview total unavailable", err)
	}
	return total, nil
}

// normalizeIDs trims, drops blanks, deduplicates and caps the requested user ID
// list before any read.
func normalizeIDs(userIDs []string) ([]string, error) {
	ids := make([]string, 0, len(userIDs))
	seen := make(map[string]struct{}, len(userIDs))
	for _, raw := range userIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) > maxAccounts {
		return nil, errclass.NewError(errclass.ClassInvalid, "billing.admin.accounts", "billing admin accounts: too many user IDs")
	}
	return ids, nil
}
