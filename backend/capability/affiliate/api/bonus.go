// axis: affiliate.api.bonus | root: BonusReader

package api

import (
	"context"
	"time"

	billingapi "bashart/backend/capability/billing/api"
)

// Bonus grant vocabulary. The reference keys are the billing ledger
// idempotency keys: a replay of the same grant applies nothing a second time.
const (
	// GrantTypeSignup marks the one-time registration bonus record.
	GrantTypeSignup = "signup"
	// GrantTypeCheckin marks one daily check-in bonus record.
	GrantTypeCheckin = "checkin"

	// SignupReferencePrefix is the signup bonus reference-key prefix.
	SignupReferencePrefix = "signup:"
	// CheckinReferencePrefix is the check-in bonus reference-key prefix; the
	// day segment makes the per-day key unique.
	CheckinReferencePrefix = "checkin:"

	// TargetTypeAffiliateBonus is the audit target type for affiliate bonus
	// grants. The result vocabulary stays in foundation/audit.
	TargetTypeAffiliateBonus = "affiliate_bonus"
)

// BonusPolicy is the signup / check-in bonus policy snapshot. Amounts are
// microcredits; a zero amount means that grant is disabled. Revision is the
// CAS revision of the persisted policy document (0 when no row is stored).
type BonusPolicy struct {
	SignupBonusMicrocredits  int64 `json:"signup_bonus_microcredits"`
	CheckinBonusMicrocredits int64 `json:"checkin_bonus_microcredits"`
	Revision                 int64 `json:"revision"`
}

// BonusGrantRecord is one persisted affiliate bonus grant record. The billing
// ledger remains the only credit account writer; this row records which
// affiliate grant has already landed so the user-side status and the signup
// hook stay idempotent without reading another domain's ledger.
// seam: affiliate/bonus / 落库记录投影（store 端口形状），不出 wire
type BonusGrantRecord struct {
	ID                 string
	UserID             string
	GrantType          string
	GrantDay           string
	ReferenceKey       string
	AmountMicrocredits int64
	CreatedAt          time.Time
}

// BonusCreditRequest is one bonus credit submitted to billing's ledger
// contract. Billing is the owner of the entry type, the account row and the
// ledger row; affiliate supplies only the credit facts. The shape is declared
// once on billing's public bonus-credit contract and aliased here so the
// affiliate seam keeps its own export name (X13 ①: single owner declaration +
// alias, no same-shape copy).
type BonusCreditRequest = billingapi.BonusCreditRequest

// BonusCreditResult reports whether this call applied a new ledger entry. The
// verdict is declared once on billing's public bonus-credit contract and
// aliased here (X13 ①). It must not be confused with the commission
// CreditResult alias, which backs the commission ledger port only.
type BonusCreditResult = billingapi.BonusCreditResult

// BonusStatus is the user-side bonus view: which grants have already landed and
// the current policy amounts. Empty names and zero amounts never fabricate a
// missing projection.
type BonusStatus struct {
	SignupGranted            bool  `json:"signup_granted"`
	CheckinClaimed           bool  `json:"checkin_claimed"`
	CheckinToday             bool  `json:"checkin_today"`
	SignupBonusMicrocredits  int64 `json:"signup_bonus_microcredits"`
	CheckinBonusMicrocredits int64 `json:"checkin_bonus_microcredits"`
}

// CheckinGrant is the result of one check-in call. Granted reports whether this
// call applied a new credit; AlreadyClaimed reports the day's grant had landed
// before this call (a replay applies nothing again).
type CheckinGrant struct {
	Granted            bool   `json:"granted"`
	AlreadyClaimed     bool   `json:"already_claimed"`
	AmountMicrocredits int64  `json:"amount_microcredits"`
	CheckinDate        string `json:"checkin_date"`
}

// BonusReader exposes the user-facing bonus axis: the current bonus status and
// the daily check-in action.
type BonusReader interface {
	BonusStatus(ctx context.Context, userID string) (BonusStatus, error)
	Checkin(ctx context.Context, userID string) (CheckinGrant, error)
}

// BonusAdmin exposes the administrator read/write path for the bonus policy.
// Reads return the normalized policy plus its revision; writes are CAS: a stale
// expected revision is a conflict, an out-of-range document is an invalid
// request.
type BonusAdmin interface {
	GetBonusPolicy(ctx context.Context) (BonusPolicy, error)
	SaveBonusPolicy(ctx context.Context, actorID string, policy BonusPolicy, expectedRevision int64) (int64, error)
	ResetBonusPolicy(ctx context.Context, actorID string, expectedRevision int64) (int64, error)
}

// BonusCreditor is the narrow port through which affiliate credits a bonus
// grant into billing's ledger. The port shape is declared once on billing's
// public bonus-credit contract and aliased here (X13 ①: single owner
// declaration + alias, no same-shape copy). The port is idempotent on
// ReferenceKey: repeating the same grant returns Applied=false.
type BonusCreditor = billingapi.BonusCreditor
