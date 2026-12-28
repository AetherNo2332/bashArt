// axis: billing.wallet | root: Result

// Package wallet enforces the balance invariant of capability/billing: every credit
// change is one append-only ledger entry with a unique reference key, the
// available+reserved snapshot chain must stay consistent with the entries, and
// the "income" filter keeps its documented meaning.
package wallet

import (
	"context"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/wallet/internal"
	"bashart/backend/foundation/tx"
)

const (
	// MaxRedeemBatch is the hard cap of one generated redeem batch.
	MaxRedeemBatch = 5000
	// RedeemCodeLength is the fixed length of a redeem code.
	RedeemCodeLength = 32
	// MaxPageLimit is the hard cap of one ledger page.
	MaxPageLimit = 100
)

// ledger is the wallet's own narrow persistence port. It is not api.Ledger:
// ports declared in api/deps.go are injected by assembly/ only (guard G3), so
// every invariant subpackage declares the shape it needs and assembly passes
// the same implementation in.
type ledger interface {
	Apply(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64) (api.Account, bool, error)
	ApplyThen(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (api.Account, bool, error)
	ReverseThen(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (api.Account, bool, error)
	Account(ctx context.Context, userID string) (api.Account, error)
	Entries(ctx context.Context, userID string, entryTypes []string, limit, offset int) ([]api.LedgerEntry, int64, error)
}

// shop is the redeem-code port. Only the two methods the wallet needs are
// declared, even though the assembled adapter implements all of api.Shop.
type shop interface {
	ClaimCode(ctx context.Context, code, userID string, at time.Time) (api.RedeemClaim, error)
	PublishBatchThen(ctx context.Context, batch api.RedeemBatch, then func(tx.Tx) error) error
}

// Deps is the wallet's own dependency statement.
type Deps struct {
	Ledger ledger
	Shop   shop
	Now    func() time.Time
	NewID  func() (string, error)
}

// T is the wallet facade. All fields are immutable references, so every method
// is safe for concurrent use.
type T struct {
	ledger ledger
	shop   shop
	now    func() time.Time
	newID  func() (string, error)
}

// Result is the outcome of one wallet write.
type Result struct {
	Account api.Account
	Batch   api.RedeemBatch
}

// New validates the ports and freezes them.
func New(deps Deps) (*T, error) {
	if deps.Ledger == nil || deps.Shop == nil {
		return nil, internal.Invalid("wallet: Deps.Ledger and Deps.Shop are required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, internal.Invalid("wallet: Deps.Now and Deps.NewID are required")
	}
	return &T{ledger: deps.Ledger, shop: deps.Shop, now: deps.Now, newID: deps.NewID}, nil
}

// ResolveEntryFilter exposes the wallet's single ledger filter vocabulary to
// the sibling records read through the facade edge: the administrator ledger
// resolves its entry_type with this exact rule instead of a second list.
func ResolveEntryFilter(entryType string) []string {
	return internal.ResolveFilter(entryType)
}

// Account returns one balance snapshot.
func (t *T) Account(ctx context.Context, userID string) (api.Account, error) {
	if err := internal.ValidateUserID(userID); err != nil {
		return api.Account{}, err
	}
	account, err := t.ledger.Account(ctx, userID)
	if err != nil {
		return api.Account{}, internal.StoreError(err)
	}
	return account, nil
}

// Ledger pages one user's entries and re-verifies the snapshot chain on the
// newest page. entryType "income" is the seven-type aggregate, never a single
// stored value.
func (t *T) Ledger(ctx context.Context, userID, entryType string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	if err := internal.ValidateUserID(userID); err != nil {
		return nil, 0, err
	}
	limit, offset, err := internal.NormalizePage(limit, offset)
	if err != nil {
		return nil, 0, err
	}
	entryTypes := internal.ResolveFilter(entryType)
	entries, total, err := t.ledger.Entries(ctx, userID, entryTypes, limit, offset)
	if err != nil {
		return nil, 0, internal.StoreError(err)
	}
	if entryTypes == nil && offset == 0 && len(entries) > 0 {
		account, err := t.ledger.Account(ctx, userID)
		if err != nil {
			return nil, 0, internal.StoreError(err)
		}
		if err := internal.VerifyChain(account, entries); err != nil {
			return nil, 0, err
		}
	}
	return entries, total, nil
}

// CreditCommission credits one affiliate commission into the ledger under the
// referral_commission entry type. It is the billing public contract used by
// capability/affiliate: the ledger landing point stays here, the reference key
// makes a replay a no-op (Applied=false).
func (t *T) CreditCommission(ctx context.Context, req api.CommissionCreditRequest) (api.CommissionCreditResult, error) {
	if err := internal.ValidateCommissionCredit(req); err != nil {
		return api.CommissionCreditResult{}, err
	}
	now := req.CreatedAt
	if now.IsZero() {
		now = t.now().UTC()
	}
	entry := api.LedgerEntry{
		ID:           req.EntryID,
		UserID:       req.UserID,
		EntryType:    internal.EntryTypeReferralCommission,
		ReferenceKey: req.ReferenceKey,
		OrderID:      req.OrderID,
		ActorUserID:  req.ActorUserID,
		Memo:         req.Memo,
		CreatedAt:    now.UTC(),
	}
	entry.AmountMicrocredits = req.AmountMicrocredits
	_, applied, err := t.ledger.Apply(ctx, entry, req.AmountMicrocredits, 0)
	if err != nil {
		return api.CommissionCreditResult{}, internal.StoreError(err)
	}
	return api.CommissionCreditResult{Applied: applied}, nil
}

// CreditBonus credits one signup / check-in marketing grant into the ledger
// under the bonus entry type selected by the reference-key prefix. It is the
// billing public contract used by capability/affiliate: the ledger landing
// point stays here, the reference key makes a replay a no-op (Applied=false),
// and the bonus row is never counted in the payment_topup recharge total.
func (t *T) CreditBonus(ctx context.Context, req api.BonusCreditRequest) (api.BonusCreditResult, error) {
	if err := internal.ValidateBonusCredit(req); err != nil {
		return api.BonusCreditResult{}, err
	}
	entryType, err := internal.BonusEntryType(req.ReferenceKey)
	if err != nil {
		return api.BonusCreditResult{}, err
	}
	now := req.CreatedAt
	if now.IsZero() {
		now = t.now().UTC()
	}
	entry := api.LedgerEntry{
		ID:           req.EntryID,
		UserID:       req.UserID,
		EntryType:    entryType,
		ReferenceKey: req.ReferenceKey,
		ActorUserID:  req.ActorUserID,
		Memo:         req.Memo,
		CreatedAt:    now.UTC(),
	}
	entry.AmountMicrocredits = req.AmountMicrocredits
	_, applied, err := t.ledger.Apply(ctx, entry, req.AmountMicrocredits, 0)
	if err != nil {
		return api.BonusCreditResult{}, internal.StoreError(err)
	}
	return api.BonusCreditResult{Applied: applied}, nil
}

// ReverseCredits deducts one fully reversed paid top-up from the available
// balance. The audit callback rides the store's transaction; the persistence
// port refuses an insufficient balance without touching any ledger or audit row,
// and probes the reference key inside the same transaction for a same-body
// replay or a different-body conflict.
func (t *T) ReverseCredits(ctx context.Context, req api.ReversalEntry, then func(tx.Tx) error) (api.ReversalResult, error) {
	if err := internal.ValidateReversalEntry(req); err != nil {
		return api.ReversalResult{}, err
	}
	entryID, err := t.newID()
	if err != nil {
		return api.ReversalResult{}, err
	}
	entry := api.LedgerEntry{
		ID:           entryID,
		UserID:       strings.TrimSpace(req.UserID),
		OrderID:      strings.TrimSpace(req.OrderID),
		EntryType:    api.EntryTypePaymentTopupReversal,
		ReferenceKey: strings.TrimSpace(req.ReferenceKey),
		ActorUserID:  strings.TrimSpace(req.ActorUserID),
		AmountMicrocredits: req.AmountMicrocredits,
		Memo:         strings.TrimSpace(req.Memo),
		CreatedAt:    t.now().UTC(),
	}
	account, applied, err := t.ledger.ReverseThen(ctx, entry, -req.AmountMicrocredits, 0, then)
	if err != nil {
		return api.ReversalResult{}, internal.StoreError(err)
	}
	return api.ReversalResult{
		AvailableMicrocredits: account.AvailableMicrocredits,
		AlreadyReversed:       !applied,
	}, nil
}

// Apply runs the wallet's single write path: redeem a code, grant credits or
// generate a redeem batch. Kind selects the branch; every branch records at
// most one ledger entry through the same port.
func (t *T) Apply(ctx context.Context, cmd api.WalletCommand) (Result, error) {
	switch cmd.Kind {
	case "redeem":
		return t.redeem(ctx, cmd)
	case "grant":
		return t.grant(ctx, cmd)
	case "batch":
		return t.batch(ctx, cmd)
	default:
		return Result{}, internal.Invalid("wallet: unknown command kind %q", cmd.Kind)
	}
}

// redeem claims a 32-character code and credits its value once.
func (t *T) redeem(ctx context.Context, cmd api.WalletCommand) (Result, error) {
	if err := internal.ValidateUserID(cmd.UserID); err != nil {
		return Result{}, err
	}
	code, err := internal.NormalizeCode(cmd.Code)
	if err != nil {
		return Result{}, err
	}
	now := t.now().UTC()
	claim, err := t.shop.ClaimCode(ctx, code, cmd.UserID, now)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	entry := api.LedgerEntry{
		UserID:       cmd.UserID,
		EntryType:    internal.EntryTypeRedeem,
		ReferenceKey: internal.ReferenceRedeem + claim.CodeHash,
		ActorUserID:  cmd.UserID,
		Memo:         "redeem code " + internal.MaskSuffix(claim.CodeSuffix),
		CreatedAt:    now,
	}
	entry.AmountMicrocredits = claim.AmountMicrocredits
	id, err := t.newID()
	if err != nil {
		return Result{}, err
	}
	entry.ID = id
	account, _, err := t.ledger.Apply(ctx, entry, claim.AmountMicrocredits, 0)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	return Result{Account: account}, nil
}

// grant credits (or, for a negative amount, docks) an administrator adjustment.
func (t *T) grant(ctx context.Context, cmd api.WalletCommand) (Result, error) {
	if err := internal.ValidateUserID(cmd.UserID); err != nil {
		return Result{}, err
	}
	if cmd.ActorUserID == "" {
		return Result{}, internal.Invalid("wallet: actor_user_id is required for a grant")
	}
	if cmd.Microcredits == 0 {
		return Result{}, internal.Invalid("wallet: grant amount must not be zero")
	}
	if err := internal.ValidateGrantMicrocredits(cmd.Microcredits); err != nil {
		return Result{}, internal.Invalid("wallet: grant amount: %v", err)
	}
	entryType := internal.EntryTypeAdminGrant
	if cmd.Microcredits < 0 {
		entryType = internal.EntryTypeAdminAdjustment
	}
	referenceKey := cmd.ReferenceKey
	if referenceKey == "" {
		id, err := t.newID()
		if err != nil {
			return Result{}, err
		}
		referenceKey = internal.ReferenceAdminGrant + id
	}
	entry := api.LedgerEntry{
		UserID:       cmd.UserID,
		EntryType:    entryType,
		ReferenceKey: referenceKey,
		ActorUserID:  cmd.ActorUserID,
		Memo:         cmd.Note,
		CreatedAt:    t.now().UTC(),
	}
	entry.AmountMicrocredits = cmd.Microcredits
	id, err := t.newID()
	if err != nil {
		return Result{}, err
	}
	entry.ID = id
	account, _, err := t.ledger.ApplyThen(ctx, entry, cmd.Microcredits, 0, cmd.Then)
	if err != nil {
		return Result{}, internal.StoreError(err)
	}
	return Result{Account: account}, nil
}

// batch generates and stores one redeem batch (at most MaxRedeemBatch codes).
func (t *T) batch(ctx context.Context, cmd api.WalletCommand) (Result, error) {
	if cmd.ActorUserID == "" {
		return Result{}, internal.Invalid("wallet: actor_user_id is required for a batch")
	}
	if err := internal.ValidateBatch(cmd.Count, cmd.Microcredits); err != nil {
		return Result{}, err
	}
	now := t.now().UTC()
	if err := internal.ValidateExpiry(cmd.ExpiresAt, now); err != nil {
		return Result{}, err
	}
	expiresAt := cmd.ExpiresAt
	if !expiresAt.IsZero() {
		expiresAt = expiresAt.UTC()
	}
	batchID := cmd.BatchID
	if batchID == "" {
		var err error
		batchID, err = t.newID()
		if err != nil {
			return Result{}, err
		}
	}
	codes := make([]string, 0, cmd.Count)
	for i := 0; i < cmd.Count; i++ {
		raw, err := t.newID()
		if err != nil {
			return Result{}, err
		}
		code, err := internal.Code(raw)
		if err != nil {
			return Result{}, err
		}
		codes = append(codes, code)
	}
	batch := api.RedeemBatch{
		ID:           batchID,
		CreatedBy:    cmd.ActorUserID,
		Count:        cmd.Count,
		Status:       api.RedeemBatchActive,
		Microcredits: cmd.Microcredits,
		Note:         cmd.Note,
		CreatedAt:    now,
		ExpiresAt:    expiresAt,
		Codes:        codes,
	}
	if err := t.shop.PublishBatchThen(ctx, batch, cmd.Then); err != nil {
		return Result{}, internal.StoreError(err)
	}
	return Result{Batch: batch}, nil
}
