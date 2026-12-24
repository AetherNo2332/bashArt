// axis: none

package api

import (
	"context"
	"time"
)

// Profiles is the affiliate profile table read seam: promoter code lookup and
// the per-promoter commission override. Codes are normalized to lowercase by
// the capability before they reach an adapter.
type Profiles interface {
	// Lookup resolves a normalized affiliate code to its owner and commission
	// basis points. A missing code is the zero result and no error.
	Lookup(ctx context.Context, code string) (promoterUserID string, commissionBPS int64, err error)
	// Bind records referredUserID under the code's owner at the given time. The
	// unique referred_user_id index makes a second bind a no-op (bound=false).
	Bind(ctx context.Context, code, referredUserID string, at time.Time) (promoterUserID string, bound bool, err error)
	// Binding returns the promoter currently bound to referredUserID and that
	// promoter's commission basis points. An unbound user is the zero result
	// and no error.
	Binding(ctx context.Context, referredUserID string) (promoterUserID string, commissionBPS int64, err error)
	// EnsureProfile inserts a profile for userID carrying the generated code
	// when no profile exists yet. inserted=false means the profile already
	// existed; a code unique-index conflict surfaces as an error for the retry
	// loop.
	EnsureProfile(ctx context.Context, userID, code string, at time.Time) (bool, error)
}

// Commissions is the affiliate commission table seam: idempotent row write by
// reference key and the admin page read.
type Commissions interface {
	// Record stores one commission row; the unique reference_key makes the
	// write idempotent (recorded=false on replay).
	Record(ctx context.Context, record CommissionRecord) (bool, error)
	// Page lists commission rows newest first with the total count.
	Page(ctx context.Context, query CommissionQuery) ([]CommissionRecord, int64, error)
}

// Reader answers the user-side affiliate read surface: the promoter profile
// lookup, the aggregated referral stats, the invitee list and the caller's own
// commission records. It is a read-only projection over the bindings and
// commissions tables; no state change rides here.
type Reader interface {
	// ProfileByUserID resolves the user's promoter code and per-promoter
	// override. A user with no profile is the zero result and no error.
	ProfileByUserID(ctx context.Context, userID string) (code string, commissionBPS int64, err error)
	// Stats aggregates the referral activity under referrerID.
	Stats(ctx context.Context, referrerID string) (ReferralStats, error)
	// Invitees pages the users bound under referrerID, newest binding first.
	Invitees(ctx context.Context, referrerID string, limit, offset int) ([]ReferralInvitee, int64, error)
	// InviteeUserIDs returns the user IDs bound under referrerID, without the
	// per-invitee summary. It backs the principal aggregate projection.
	InviteeUserIDs(ctx context.Context, referrerID string) ([]string, error)
	// OwnCommissions pages the commission rows where referrerID is the referrer.
	OwnCommissions(ctx context.Context, referrerID string, query CommissionQuery) ([]CommissionRecord, int64, error)
}

// NameProjection is the display-name projection of one account, supplied by the
// identity read-only directory port. The masking rule (user-face masked,
// admin full) stays owned by identity; affiliate only projects the result.
type NameProjection struct {
	UserName    string
	DisplayName string
	Account     string
}

// DisplayNameReader batches display names for the user IDs appearing on an
// affiliate listing. An unknown ID has no entry; the read side falls back to
// the user ID and never fabricates a name.
type DisplayNameReader interface {
	DisplayNames(ctx context.Context, ids []string) (map[string]NameProjection, error)
}

// PrincipalReader is the read-only projection of collected order principal
// (money actually collected, in cents), owned by payment. Affiliate projects
// these facts at read time and keeps no principal column of its own. A missing
// or unpaid order has no entry; the read side leaves zero instead of guessing.
type PrincipalReader interface {
	// OrderPrincipalByUserIDs aggregates collected principal grouped by buyer.
	OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error)
	// OrderPrincipalByIDs returns collected principal keyed by order id.
	OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error)
}

// BonusPolicyStore is the persistence slice for the signup / check-in bonus
// policy. The adapter is assembled by assembly over the policysettings
// catalogue; this capability never imports that sibling's implementation.
type BonusPolicyStore interface {
	// Load reads the current bonus policy and its revision. An absent row
	// reports the built-in default at revision 0.
	Load(ctx context.Context) (BonusPolicy, int64, error)
	// Save persists one normalized, validated policy under CAS.
	Save(ctx context.Context, actorID string, policy BonusPolicy, expectedRevision int64) (int64, error)
	// Reset restores the built-in default policy under CAS.
	Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// BonusGrantStore persists the affiliate bonus grant records. The billing
// ledger stays the only credit account writer; this seam records which grant
// has landed for the idempotent status and signup hook reads.
type BonusGrantStore interface {
	// InsertGrant appends one grant record. The unique reference_key makes the
	// write idempotent (inserted=false on replay).
	InsertGrant(ctx context.Context, record BonusGrantRecord) (bool, error)
	// GrantRecordByType reads the signup grant record of one user; an absent
	// record is the zero result and no error.
	GrantRecordByType(ctx context.Context, userID, grantType string) (BonusGrantRecord, error)
	// CheckinRecord reads the check-in record of one user on one day; an absent
	// record is the zero result and no error.
	CheckinRecord(ctx context.Context, userID, day string) (BonusGrantRecord, error)
}

// CreditLedger is the narrow port through which affiliate credits a commission
// into billing's ledger. Billing is the only writer of credit_accounts and
// credit_ledger_entries; affiliate never touches those tables. The port is
// idempotent on ReferenceKey: repeating the same credit returns Applied=false.
type CreditLedger interface {
	CreditCommission(ctx context.Context, req CreditRequest) (CreditResult, error)
}

// Policy supplies the affiliate policy snapshot from policysettings. A missing
// key is the capability's fail-closed default (disabled), never a process
// environment probe.
type Policy interface {
	AffiliateSettings(ctx context.Context) (Settings, error)
}

// Promoters answers whether a user is an approved promoter (identity's
// is_promoter flag, which stays owned by identity). It is consulted only in
// ModeAssigned; in ModeAll every referrer is eligible.
type Promoters interface {
	IsPromoter(ctx context.Context, userID string) (bool, error)
}

// Deps is the complete dependency statement of capability/affiliate. There is
// no option bag and no post-construction injection. The projection ports
// (Principal, Names) and the bonus slice (BonusPolicy, BonusLedger, BonusStore)
// may be nil: a nil projection port leaves its projection empty, and a nil
// bonus slice disables the bonus axis rather than failing the whole capability.
type Deps struct {
	Profiles    Profiles
	Commissions Commissions
	Reader      Reader
	Ledger      CreditLedger
	Policy      Policy
	Promoters   Promoters
	Now         func() time.Time
	NewID       func() (string, error)
	NewCode     func() (string, error)
	Principal   PrincipalReader
	Names       DisplayNameReader
	BonusPolicy BonusPolicyStore
	BonusLedger BonusCreditor
	BonusStore  BonusGrantStore
}