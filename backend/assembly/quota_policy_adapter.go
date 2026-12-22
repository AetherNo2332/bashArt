package assembly

import (
	"context"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	storagequotaapi "bashart/backend/capability/storagequota/api"
)

// quotaPolicyStore adapts policysettings' typed storage.quota_policy
// persistence to the storagequota policy persistence port. It is a thin DTO
// mapping plus single-line forwarding: no rule, default or validation is
// re-implemented here (the capability owns evaluation; policysettings owns
// persistence, CAS and audit).
type quotaPolicyStore struct {
	policy policysettingsModule
}

// policysettingsModule is the narrow method set this adapter needs from the
// policysettings module.
type policysettingsModule interface {
	GetStorageQuotaPolicy(ctx context.Context) (policysettingsapi.StorageQuotaPolicy, int64, error)
	SaveStorageQuotaPolicy(ctx context.Context, actorID string, in policysettingsapi.StorageQuotaPolicy, expectedRevision int64) (policysettingsapi.StorageQuotaPolicy, int64, error)
	ResetStorageQuotaPolicy(ctx context.Context, actorID string, expectedRevision int64) (policysettingsapi.StorageQuotaPolicy, int64, error)
}

var _ storagequotaapi.PolicyStore = (*quotaPolicyStore)(nil)

// Load reads the persisted policy and maps it onto the storagequota contract.
func (s *quotaPolicyStore) Load(ctx context.Context) (storagequotaapi.StorageQuotaPolicy, int64, error) {
	in, rev, err := s.policy.GetStorageQuotaPolicy(ctx)
	if err != nil {
		return storagequotaapi.StorageQuotaPolicy{}, 0, err
	}
	return toQuotaPolicyDTO(in), rev, nil
}

// Save maps one policy document back onto policysettings and forwards the CAS
// write. The returned revision comes from policysettings.
func (s *quotaPolicyStore) Save(ctx context.Context, actorID string, policy storagequotaapi.StorageQuotaPolicy, expectedRevision int64) (int64, error) {
	_, rev, err := s.policy.SaveStorageQuotaPolicy(ctx, actorID, fromQuotaPolicyDTO(policy), expectedRevision)
	if err != nil {
		return 0, err
	}
	return rev, nil
}

// Reset restores the built-in default policy under CAS.
func (s *quotaPolicyStore) Reset(ctx context.Context, actorID string, expectedRevision int64) (int64, error) {
	_, rev, err := s.policy.ResetStorageQuotaPolicy(ctx, actorID, expectedRevision)
	if err != nil {
		return 0, err
	}
	return rev, nil
}

func toQuotaPolicyDTO(in policysettingsapi.StorageQuotaPolicy) storagequotaapi.StorageQuotaPolicy {
	out := storagequotaapi.StorageQuotaPolicy{
		DefaultBaseBytes: in.DefaultBaseBytes,
		GracePeriodDays:  in.GracePeriodDays,
		DailyUploadBytes: in.DailyUploadBytes,
		MaxUploadBytes:   in.MaxUploadBytes,
		MaxUserBytes:     in.MaxUserBytes,
	}
	if len(in.Plans) > 0 {
		out.Plans = make([]storagequotaapi.PlanCapacity, 0, len(in.Plans))
		for _, p := range in.Plans {
			out.Plans = append(out.Plans, storagequotaapi.PlanCapacity{PlanCode: p.PlanCode, BaseBytes: p.BaseBytes})
		}
	}
	if len(in.Overrides) > 0 {
		out.Overrides = make([]storagequotaapi.UserCapacityOverride, 0, len(in.Overrides))
		for _, o := range in.Overrides {
			out.Overrides = append(out.Overrides, storagequotaapi.UserCapacityOverride{
				UserID:    o.UserID,
				BaseBytes: o.BaseBytes,
				MaxBytes:  o.MaxBytes,
			})
		}
	}
	return out
}

func fromQuotaPolicyDTO(in storagequotaapi.StorageQuotaPolicy) policysettingsapi.StorageQuotaPolicy {
	out := policysettingsapi.StorageQuotaPolicy{
		DefaultBaseBytes: in.DefaultBaseBytes,
		GracePeriodDays:  in.GracePeriodDays,
		DailyUploadBytes: in.DailyUploadBytes,
		MaxUploadBytes:   in.MaxUploadBytes,
		MaxUserBytes:     in.MaxUserBytes,
	}
	if len(in.Plans) > 0 {
		out.Plans = make([]policysettingsapi.QuotaPlanCapacity, 0, len(in.Plans))
		for _, p := range in.Plans {
			out.Plans = append(out.Plans, policysettingsapi.QuotaPlanCapacity{PlanCode: p.PlanCode, BaseBytes: p.BaseBytes})
		}
	}
	if len(in.Overrides) > 0 {
		out.Overrides = make([]policysettingsapi.QuotaUserOverride, 0, len(in.Overrides))
		for _, o := range in.Overrides {
			out.Overrides = append(out.Overrides, policysettingsapi.QuotaUserOverride{
				UserID:    o.UserID,
				BaseBytes: o.BaseBytes,
				MaxBytes:  o.MaxBytes,
			})
		}
	}
	return out
}
