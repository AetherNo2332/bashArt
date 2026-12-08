package credit

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// PolicySettingKey is the system-setting key for the global credit policy.
const PolicySettingKey = "credit_policy"

// Policy is the persisted credit policy.
type Policy struct {
	SignupBonusMicrocredits  int64            `json:"signupBonusMicrocredits"`
	CheckinBonusMicrocredits int64            `json:"checkinBonusMicrocredits"`
	DefaultMultiplierBPS     int64            `json:"defaultMultiplierBasisPoints"`
	ModelMultiplierBPS       map[string]int64 `json:"modelMultiplierBasisPoints"`
}

// PublicPolicy is the user-facing projection of Policy.
type PublicPolicy struct {
	SignupBonusMicrocredits  int64 `json:"signupBonusMicrocredits"`
	CheckinBonusMicrocredits int64 `json:"checkinBonusMicrocredits"`
	CheckedInToday           bool  `json:"checkedInToday"`
}

// SettingStore is the narrow setting persistence port used by policy rules.
type SettingStore interface {
	SystemSettingOptional(key string) (*model.SystemSetting, error)
	SaveSystemSetting(setting *model.SystemSetting) error
}

// DefaultPolicy returns the fail-safe default: no rewards and a neutral multiplier.
func DefaultPolicy() Policy {
	return Policy{
		DefaultMultiplierBPS: 10_000,
		ModelMultiplierBPS:   map[string]int64{},
	}
}

// ValidatePolicy applies the same bounds as the public administrator API.
func ValidatePolicy(policy Policy) error {
	if policy.SignupBonusMicrocredits < 0 || policy.CheckinBonusMicrocredits < 0 {
		return kernel.BadAuthRequest("注册和签到奖励不能小于 0")
	}
	if policy.SignupBonusMicrocredits > 1_000_000*model.CreditScale || policy.CheckinBonusMicrocredits > 100_000*model.CreditScale {
		return kernel.BadAuthRequest("积分奖励超出允许范围")
	}
	if policy.DefaultMultiplierBPS <= 0 || policy.DefaultMultiplierBPS > 1_000_000 {
		return kernel.BadAuthRequest("默认模型倍率必须在 0.0001-100 之间")
	}
	for modelKey, multiplier := range policy.ModelMultiplierBPS {
		if strings.TrimSpace(modelKey) == "" || multiplier <= 0 || multiplier > 1_000_000 {
			return kernel.BadAuthRequest("模型倍率配置无效")
		}
	}
	return nil
}

// LoadPolicy reads and validates the current policy from a narrow setting store.
func LoadPolicy(store SettingStore) (Policy, error) {
	setting, err := store.SystemSettingOptional(PolicySettingKey)
	if err != nil {
		return Policy{}, err
	}
	if setting == nil {
		return DefaultPolicy(), nil
	}
	var policy Policy
	if json.Unmarshal([]byte(setting.ValueJSON), &policy) != nil {
		return Policy{}, errors.New("积分策略配置格式无效")
	}
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	if err := ValidatePolicy(policy); err != nil {
		return Policy{}, err
	}
	return policy, nil
}

// SavePolicy validates and persists a policy while preserving its creation time.
func SavePolicy(store SettingStore, actorID string, policy Policy) (Policy, error) {
	if policy.ModelMultiplierBPS == nil {
		policy.ModelMultiplierBPS = map[string]int64{}
	}
	if err := ValidatePolicy(policy); err != nil {
		return Policy{}, err
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		return Policy{}, err
	}
	setting := model.SystemSetting{
		Key:       PolicySettingKey,
		ValueJSON: string(encoded),
		UpdatedBy: actorID,
	}
	current, err := store.SystemSettingOptional(PolicySettingKey)
	if err != nil {
		return Policy{}, err
	}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := store.SaveSystemSetting(&setting); err != nil {
		return Policy{}, err
	}
	return policy, nil
}

// PublicProjection projects a policy for user wallet responses.
func PublicProjection(policy Policy, checkedInToday bool) PublicPolicy {
	return PublicPolicy{
		SignupBonusMicrocredits:  policy.SignupBonusMicrocredits,
		CheckinBonusMicrocredits: policy.CheckinBonusMicrocredits,
		CheckedInToday:           checkedInToday,
	}
}
