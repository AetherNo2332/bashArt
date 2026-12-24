package assembly

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"bashart/backend/capability/affiliate"
	affiliateapi "bashart/backend/capability/affiliate/api"
	affiliatestore "bashart/backend/capability/affiliate/store"
	affiliatesurface "bashart/backend/capability/affiliate/surface/http"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/identity"
	identityapi "bashart/backend/capability/identity/api"
	"bashart/backend/capability/payment"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/sqldb"
)

// Compile-time contract bindings between capability/affiliate and the
// composition root's adapters.
var (
	_ affiliateapi.Binder           = (*affiliate.Module)(nil)
	_ affiliateapi.Commissioner     = (*affiliate.Module)(nil)
	_ affiliateapi.SettingsReader   = (*affiliate.Module)(nil)
	_ affiliateapi.CommissionReader = (*affiliate.Module)(nil)
	_ affiliateapi.OverviewReader   = (*affiliate.Module)(nil)
	_ affiliateapi.PrincipalReader   = (*payment.Module)(nil)
	// The module is the identity signup hook: the one-time registration bonus
	// fires best-effort after the account has committed.
	_ identityapi.SignupHook = (*affiliate.Module)(nil)
)

// affiliateSettingSpecs is the construction-time catalogue of the affiliate
// policy keys. They live in policysettings (enabled / mode / rate, plus the
// signup / check-in bonus amounts), never in an affiliate-owned config table.
func affiliateSettingSpecs() []policysettingsapi.KeySpec {
	return []policysettingsapi.KeySpec{
		{
			Key:     affiliateapi.SettingKeyEnabled,
			Kind:    "bool",
			Default: json.RawMessage(`false`),
		},
		{
			Key:      affiliateapi.SettingKeyMode,
			Kind:     "json",
			Default:  json.RawMessage(`"all"`),
			Validate: validateAffiliateMode,
		},
		{
			Key:      affiliateapi.SettingKeyRateBPS,
			Kind:     "int",
			Default:  json.RawMessage(`1000`),
			Validate: validateIntBetween(0, affiliateapi.MaxRateBPS),
		},
		{
			Key:      affiliateapi.SettingKeySignupBonus,
			Kind:     "int",
			Default:  json.RawMessage(`0`),
			Validate: validateIntBetween(0, affiliateapi.MaxBonusMicrocredits),
		},
		{
			Key:      affiliateapi.SettingKeyCheckinBonus,
			Kind:     "int",
			Default:  json.RawMessage(`0`),
			Validate: validateIntBetween(0, affiliateapi.MaxBonusMicrocredits),
		},
	}
}

func validateAffiliateMode(raw json.RawMessage) error {
	var mode string
	if err := json.Unmarshal(raw, &mode); err != nil {
		return fmt.Errorf("must be a JSON string")
	}
	if mode != affiliateapi.ModeAll && mode != affiliateapi.ModeAssigned {
		return fmt.Errorf("must be %q or %q", affiliateapi.ModeAll, affiliateapi.ModeAssigned)
	}
	return nil
}

// affiliatePolicy reads the affiliate commission policy snapshot from policysettings.
// Missing, malformed or out-of-range values fail closed (disabled / all / 0).
type affiliatePolicy struct {
	policy *policysettings.Module
}

func (p affiliatePolicy) AffiliateSettings(ctx context.Context) (affiliateapi.Settings, error) {
	settings := affiliateapi.Settings{Enabled: false, Mode: affiliateapi.ModeAll, RateBPS: 0}
	if p.policy == nil {
		return settings, nil
	}
	snapshot, err := p.policy.Snapshot(ctx, []string{
		affiliateapi.SettingKeyEnabled,
		affiliateapi.SettingKeyMode,
		affiliateapi.SettingKeyRateBPS,
	})
	if err != nil {
		return affiliateapi.Settings{}, err
	}
	if raw, ok := snapshot.Values[affiliateapi.SettingKeyEnabled]; ok {
		var enabled bool
		if json.Unmarshal(raw, &enabled) == nil {
			settings.Enabled = enabled
		}
	}
	if raw, ok := snapshot.Values[affiliateapi.SettingKeyMode]; ok {
		var mode string
		if json.Unmarshal(raw, &mode) == nil && (mode == affiliateapi.ModeAll || mode == affiliateapi.ModeAssigned) {
			settings.Mode = mode
		}
	}
	if raw, ok := snapshot.Values[affiliateapi.SettingKeyRateBPS]; ok {
		var rate int64
		if json.Unmarshal(raw, &rate) == nil && rate >= 0 && rate <= affiliateapi.MaxRateBPS {
			settings.RateBPS = rate
		}
	}
	return settings, nil
}

// affiliateLedger adapts billing's public commission-credit contract to the
// affiliate CreditLedger port. Billing remains the only writer of the credit
// ledger; affiliate never touches credit_accounts / credit_ledger_entries.
type affiliateLedger struct {
	billing *billing.Module
}

func (l affiliateLedger) CreditCommission(ctx context.Context, req affiliateapi.CreditRequest) (affiliateapi.CreditResult, error) {
	result, err := l.billing.CreditCommission(ctx, billingapi.CommissionCreditRequest{
		EntryID:            req.EntryID,
		UserID:             req.UserID,
		OrderID:            req.OrderID,
		ReferenceKey:       req.ReferenceKey,
		ActorUserID:        req.ActorUserID,
		Memo:               req.Memo,
		AmountMicrocredits: req.AmountMicrocredits,
		CreatedAt:          req.CreatedAt,
	})
	if err != nil {
		return affiliateapi.CreditResult{}, err
	}
	return affiliateapi.CreditResult{Applied: result.Applied}, nil
}

// affiliateBonusLedger adapts billing's bonus-credit contract to the affiliate
// BonusCreditor port. The two credit ports differ in their request DTO; this
// adapter projects the seven fields one-for-one and keeps the Applied verdict.
type affiliateBonusLedger struct {
	billing *billing.Module
}

func (l affiliateBonusLedger) CreditBonus(ctx context.Context, req affiliateapi.BonusCreditRequest) (affiliateapi.CreditResult, error) {
	result, err := l.billing.CreditBonus(ctx, billingapi.BonusCreditRequest{
		EntryID:            req.EntryID,
		UserID:             req.UserID,
		ReferenceKey:       req.ReferenceKey,
		ActorUserID:        req.ActorUserID,
		Memo:               req.Memo,
		AmountMicrocredits: req.AmountMicrocredits,
		CreatedAt:          req.CreatedAt,
	})
	if err != nil {
		return affiliateapi.CreditResult{}, err
	}
	return affiliateapi.CreditResult{Applied: result.Applied}, nil
}

// affiliatePromoters answers identity's is_promoter flag through identity's
// public Profile contract; the flag stays owned by identity.
type affiliatePromoters struct {
	identity *identity.Module
}

func (p affiliatePromoters) IsPromoter(ctx context.Context, userID string) (bool, error) {
	profile, err := p.identity.Profile(ctx, userID)
	if err != nil {
		return false, err
	}
	return profile.IsPromoter, nil
}

// affiliateNames projects identity's display-name projection onto the
// affiliate NameProjection vocabulary. The masking rule stays owned by identity.
type affiliateNames struct {
	identity *identity.Module
}

func (n affiliateNames) DisplayNames(ctx context.Context, ids []string) (map[string]affiliateapi.NameProjection, error) {
	if n.identity == nil {
		return map[string]affiliateapi.NameProjection{}, nil
	}
	projection, err := n.identity.DisplayNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make(map[string]affiliateapi.NameProjection, len(projection))
	for id, name := range projection {
		out[id] = affiliateapi.NameProjection{
			UserName:    name.UserName,
			DisplayName: name.DisplayName,
			Account:     name.Account,
		}
	}
	return out, nil
}

// affiliatePrincipal reads collected order principal from payment. The closure
// resolves the live payment module at call time: payment is wired after the
// affiliate module in this composition root, so there is no construction cycle.
type affiliatePrincipal struct {
	payment func() *payment.Module
}

func (p affiliatePrincipal) OrderPrincipalByUserIDs(ctx context.Context, userIDs []string) (map[string]int64, error) {
	module := p.payment()
	if module == nil {
		return map[string]int64{}, nil
	}
	return module.OrderPrincipalByUserIDs(ctx, userIDs)
}

func (p affiliatePrincipal) OrderPrincipalByIDs(ctx context.Context, orderIDs []string) (map[string]int64, error) {
	module := p.payment()
	if module == nil {
		return map[string]int64{}, nil
	}
	return module.OrderPrincipalByIDs(ctx, orderIDs)
}

// affiliateBonusPolicyStore persists the signup / check-in bonus amounts over the
// two int KV keys owned by the affiliate capability. The two keys share one
// policy document: the read returns the higher of the two row revisions, and a
// CAS write forwards the expected revision to each key. Validation and range
// normalization stay in capability/affiliate/policy.
type affiliateBonusPolicyStore struct {
	policy policyDocumentSettings
}

func (s affiliateBonusPolicyStore) Load(ctx context.Context) (affiliateapi.BonusPolicy, int64, error) {
	out := affiliateapi.BonusPolicy{}
	revision := int64(0)
	signup, ok, err := s.policy.Get(ctx, affiliateapi.SettingKeySignupBonus)
	if err != nil {
		return out, 0, err
	}
	if ok {
		if err := json.Unmarshal(signup.Value, &out.SignupBonusMicrocredits); err != nil {
			return out, 0, fmt.Errorf("assembly.affiliate.policy %s: decode: %w", affiliateapi.SettingKeySignupBonus, err)
		}
		revision = signup.Revision
	}
	checkin, ok, err := s.policy.Get(ctx, affiliateapi.SettingKeyCheckinBonus)
	if err != nil {
		return out, 0, err
	}
	if ok {
		if err := json.Unmarshal(checkin.Value, &out.CheckinBonusMicrocredits); err != nil {
			return out, 0, fmt.Errorf("assembly.affiliate.policy %s: decode: %w", affiliateapi.SettingKeyCheckinBonus, err)
		}
		if checkin.Revision > revision {
			revision = checkin.Revision
		}
	}
	return out, revision, nil
}

func (s affiliateBonusPolicyStore) Save(ctx context.Context, actorID string, policy affiliateapi.BonusPolicy, expectedRevision int64) (int64, error) {
	signupRevision, err := s.policy.Set(ctx, actorID, affiliateapi.SettingKeySignupBonus,
		json.RawMessage(fmt.Sprintf(`%d`, policy.SignupBonusMicrocredits)), expectedRevision)
	if err != nil {
		return 0, err
	}
	checkinRevision, err := s.policy.Set(ctx, actorID, affiliateapi.SettingKeyCheckinBonus,
		json.RawMessage(fmt.Sprintf(`%d`, policy.CheckinBonusMicrocredits)), expectedRevision)
	if err != nil {
		return 0, err
	}
	if checkinRevision.Revision > signupRevision.Revision {
		return checkinRevision.Revision, nil
	}
	return signupRevision.Revision, nil
}

func (s affiliateBonusPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.Save(ctx, actorID, affiliateapi.BonusPolicy{}, expectedRevision)
}

// affiliateRegistrationBinder is the late-bound narrow port identity calls after
// a registration that carried an affiliate code. identity is built before
// affiliate, and affiliate only needs billing, so assembly binds the target once the
// affiliate module exists (before any request is served).
type affiliateRegistrationBinder struct {
	mu     sync.RWMutex
	module *affiliate.Module
}

func (b *affiliateRegistrationBinder) set(module *affiliate.Module) {
	b.mu.Lock()
	b.module = module
	b.mu.Unlock()
}

func (b *affiliateRegistrationBinder) BindReferral(ctx context.Context, userID, code string) error {
	b.mu.RLock()
	module := b.module
	b.mu.RUnlock()
	if module == nil {
		return errors.New("assembly.affiliate: registration binder is not wired")
	}
	_, err := module.Bind(ctx, affiliateapi.BindRequest{Code: code, ReferredUserID: userID})
	return err
}

// OnRegistered forwards the post-registration signup-hook call to the affiliate
// module (the one-time registration bonus). A nil module is a no-op: the hook
// is best-effort and the registration has already committed.
func (b *affiliateRegistrationBinder) OnRegistered(ctx context.Context, userID string) error {
	b.mu.RLock()
	module := b.module
	b.mu.RUnlock()
	if module == nil {
		return nil
	}
	return module.OnRegistered(ctx, userID)
}

// newAffiliateCodeSeed supplies a ≥8-byte random seed the affiliate profile
// derives its promoter code from. The seed is hex-encoded random bytes; the
// derivation alphabet and code length stay owned by the capability.
func newAffiliateCodeSeed() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

// wireAffiliate builds the affiliate store, module and HTTP surface and mounts
// them at /affiliate/. payment is resolved through the late-bound closure: it is
// wired after affiliate, so the principal projection never observes a nil cycle.
func wireAffiliate(handle *sqldb.DB, now func() time.Time, newID func() (string, error), auth *identity.Module,
	policy *policysettings.Module, billingModule *billing.Module, paymentReader func() *payment.Module) (*affiliate.Module, http.Handler, error) {
	store, err := affiliatestore.New(affiliatestore.Deps{
		DB:  handle,
		Now: now,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.affiliate.store", "affiliate store wiring failed", err)
	}
	module, err := affiliate.New(affiliateapi.Deps{
		Profiles:    store,
		Commissions: store,
		Reader:      store,
		Ledger:      affiliateLedger{billing: billingModule},
		Policy:      affiliatePolicy{policy: policy},
		Promoters:   affiliatePromoters{identity: auth},
		Now:         now,
		NewID:       newID,
		NewCode:     newAffiliateCodeSeed,
		Principal:   affiliatePrincipal{payment: paymentReader},
		Names:       affiliateNames{identity: auth},
		BonusPolicy: affiliateBonusPolicyStore{policy: policy},
		BonusLedger: affiliateBonusLedger{billing: billingModule},
		BonusStore:  store,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.affiliate", "affiliate module wiring failed", err)
	}
	handler, err := affiliatesurface.New(affiliatesurface.Deps{
		Binder:        module,
		Settings:      module,
		Commissions:   module,
		Overview:      module,
		AdminPromoter: module,
		Eligibility:   module,
		Bonus:         module,
		BonusAdmin:    module,
		UserID:        sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(auth)(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.affiliate.surface", "affiliate http wiring failed", err)
	}
	return module, handler, nil
}
