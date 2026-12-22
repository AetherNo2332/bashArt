package assembly

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	billingapi "bashart/backend/capability/billing/api"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/foundation/tx"
)

// keyBillingCreditPolicy is the policysettings key storing billing's
// CreditPolicy JSON document. Registered in the composition root so neither
// policysettings nor billing hardcodes the other package's key catalogue.
const keyBillingCreditPolicy = "billing.credit_policy"

func creditPolicySettingSpecs() []policysettingsapi.KeySpec {
	return []policysettingsapi.KeySpec{
		{
			Key:     keyBillingCreditPolicy,
			Kind:    "json",
			Default: json.RawMessage(`{"signup_bonus_microcredits":0,"checkin_bonus_microcredits":0,"enabled":true,"daily_checkin_enabled":false}`),
			Validate: func(raw json.RawMessage) error {
				var doc billingapi.CreditPolicy
				if err := json.Unmarshal(raw, &doc); err != nil {
					return fmt.Errorf("must be a credit policy JSON object")
				}
				if doc.SignupBonusMicrocredits < 0 || doc.CheckinBonusMicrocredits < 0 {
					return fmt.Errorf("bonus microcredits must be non-negative")
				}
				return nil
			},
		},
	}
}

// creditPolicyStore adapts policysettings' KV/CAS storage to
// billingapi.CreditPolicyStore. No business rules or ledger state live here.
type creditPolicyStore struct {
	policy *policysettings.Module
}

var _ billingapi.CreditPolicyStore = (*creditPolicyStore)(nil)

func (s *creditPolicyStore) Load(ctx context.Context) (billingapi.CreditPolicy, int64, error) {
	setting, ok, err := s.policy.Get(ctx, keyBillingCreditPolicy)
	if err != nil {
		return billingapi.CreditPolicy{}, 0, err
	}
	if !ok || len(setting.Value) == 0 {
		return billingapi.CreditPolicy{Enabled: true}, 0, nil
	}
	var doc billingapi.CreditPolicy
	if err := json.Unmarshal(setting.Value, &doc); err != nil {
		return billingapi.CreditPolicy{}, 0, err
	}
	return doc, setting.Revision, nil
}

func (s *creditPolicyStore) Save(ctx context.Context, actorID string, policy billingapi.CreditPolicy, expectedRevision int64) (int64, error) {
	raw, err := json.Marshal(policy)
	if err != nil {
		return 0, err
	}
	stored, err := s.policy.Set(ctx, actorID, keyBillingCreditPolicy, raw, expectedRevision)
	if err != nil {
		return 0, err
	}
	return stored.Revision, nil
}

func (s *creditPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	return s.Save(ctx, actorID, billingapi.CreditPolicy{Enabled: true}, expectedRevision)
}

// taskRetryPreparerAdapter adapts billing.Module.PrepareRetry onto task's
// optional single-transaction RetryPreparer port so task never imports billing.
type taskRetryPreparerAdapter struct {
	billing billingapi.RetryPreparer
	now     func() time.Time
}

func (a taskRetryPreparerAdapter) PrepareRetry(ctx context.Context, orderID, _ string, idempotencyKey string, then func(tx.Tx) error) error {
	if a.billing == nil {
		return billingapi.ErrStoreUnavailable
	}
	_, err := a.billing.PrepareRetry(ctx, billingapi.PrepareRetryRequest{
		OrderID:        orderID,
		IdempotencyKey: idempotencyKey,
		Now:            a.now(),
		Then:           then,
	})
	return err
}
