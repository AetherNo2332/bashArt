package assembly

import (
	"context"
	"database/sql"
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
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/errclass"
)

// Compile-time contract bindings between capability/affiliate and the
// composition root's adapters.
var (
	_ affiliateapi.Binder           = (*affiliate.Module)(nil)
	_ affiliateapi.Commissioner     = (*affiliate.Module)(nil)
	_ affiliateapi.SettingsReader   = (*affiliate.Module)(nil)
	_ affiliateapi.CommissionReader = (*affiliate.Module)(nil)
	_ billingapi.CommissionCreditor = (*billing.Module)(nil)
)

// affiliateSettingSpecs is the construction-time catalogue of the affiliate
// policy keys. They live in policysettings (enabled / mode / rate), never in an
// affiliate-owned configuration table.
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

// affiliatePolicy reads the affiliate policy snapshot from policysettings.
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

// affiliateRegistrationBinder is the late-bound narrow port identity calls after
// a registration that carried an affiliate code. identity is built before
// affiliate, and affiliate needs billing, so assembly binds the target once the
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

// affiliateTopupHook is the late-bound narrow port billing calls after a paid
// top-up credit commits. Payment never imports affiliate; assembly injects the
// affiliate module here before any request is served.
type affiliateTopupHook struct {
	mu     sync.RWMutex
	module *affiliate.Module
}

func (h *affiliateTopupHook) set(module *affiliate.Module) {
	h.mu.Lock()
	h.module = module
	h.mu.Unlock()
}

func (h *affiliateTopupHook) TopupPaid(ctx context.Context, event billingapi.TopupPaidEvent) error {
	h.mu.RLock()
	module := h.module
	h.mu.RUnlock()
	if module == nil {
		return errors.New("assembly.affiliate: topup paid hook is not wired")
	}
	_, err := module.CommissionForOrder(ctx, affiliateapi.CommissionForOrderRequest{
		OrderID:          event.OrderID,
		ReferredUserID:   event.UserID,
		BaseMicrocredits: event.CreditedMicrocredits,
	})
	return err
}

// wireAffiliate builds the affiliate store, module and HTTP surface and mounts
// them at /affiliate/.
func wireAffiliate(db *sql.DB, dialect string, now func() time.Time, newID func() (string, error), auth *identity.Module,
	policy *policysettings.Module, billingModule *billing.Module) (*affiliate.Module, http.Handler, error) {
	store, err := affiliatestore.New(affiliatestore.Deps{
		DB:      affiliatestore.WrapSQL(db),
		Dialect: affiliatestore.Dialect(dialect),
		Now:     now,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.affiliate.store", "affiliate store wiring failed", err)
	}
	module, err := affiliate.New(affiliateapi.Deps{
		Profiles:    store,
		Commissions: store,
		Ledger:      affiliateLedger{billing: billingModule},
		Policy:      affiliatePolicy{policy: policy},
		Promoters:   affiliatePromoters{identity: auth},
		Now:         now,
		NewID:       newID,
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.affiliate", "affiliate module wiring failed", err)
	}
	handler, err := affiliatesurface.New(affiliatesurface.Deps{
		Binder:      module,
		Settings:    module,
		Commissions: module,
		UserID:      sessionUserID(auth),
		AdminActor: func(r *http.Request) (string, error) {
			return adminActor(auth)(r.Context(), r)
		},
	})
	if err != nil {
		return nil, nil, errclass.Wrap(errclass.ClassInternal, "assembly.affiliate.surface", "affiliate http wiring failed", err)
	}
	return module, handler, nil
}