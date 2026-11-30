package app

import (
	"context"
	"fmt"
)

func fetchLxmoneBalance(ctx context.Context, origin, apiKey string) (*ProviderBalanceSnapshot, string, string) {
	if apiKey == "" {
		return nil, "unconfigured", "关联渠道尚未配置 API Key"
	}
	data, err := balanceGET(ctx, origin, "/v1/usage", apiKey, "")
	if err != nil {
		return balanceFetchFailure(err)
	}
	snapshot, err := parseLxmoneBalance(data)
	if err != nil {
		return balanceFetchFailure(err)
	}
	if snapshot.Unit == "USD" {
		settings, err := balanceGET(ctx, origin, "/api/v1/settings/public", "", "")
		if err != nil {
			return balanceFetchFailure(err)
		}
		snapshot, err = lxmoneBalanceCNY(snapshot, settings)
		if err != nil {
			return balanceFetchFailure(err)
		}
	}
	if snapshot.Scope == "key" {
		return snapshot, "key_only", "平台仅返回密钥额度，账户余额请在控制台核对"
	}
	return snapshot, "ok", "已同步平台账户余额"
}

// The provider console uses 6.8 when its public usd_to_cny_rate is unset or
// non-positive. This is the provider's display convention, not a market FX rate.
const lxmoneDefaultUSDCNYRate = 6.8

func lxmoneBalanceCNY(snapshot *ProviderBalanceSnapshot, settings map[string]any) (*ProviderBalanceSnapshot, error) {
	if snapshot == nil {
		return nil, errBalanceFormat
	}
	if snapshot.Unit != "USD" {
		return snapshot, nil
	}
	code, ok := balanceNumber(settings["code"])
	data := balanceObject(settings["data"])
	if !ok || code != 0 || data == nil {
		return nil, errBalanceFormat
	}
	rate, ok := balanceNumber(data["usd_to_cny_rate"])
	if !ok || rate <= 0 {
		rate = lxmoneDefaultUSDCNYRate
	}
	result := *snapshot
	if snapshot.Amount != nil {
		amount := *snapshot.Amount * rate
		if !validBalanceNumber(amount) {
			return nil, errBalanceFormat
		}
		result.Amount = &amount
	}
	if snapshot.KeyRemaining != nil {
		remaining := *snapshot.KeyRemaining * rate
		if !validBalanceNumber(remaining) {
			return nil, errBalanceFormat
		}
		result.KeyRemaining = &remaining
	}
	result.Unit = "CNY"
	result.Source += fmt.Sprintf("；按万有引力控制台 1 USD = %g CNY 换算", rate)
	return &result, nil
}
