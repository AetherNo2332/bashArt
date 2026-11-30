package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var (
	errBalanceAuth   = errors.New("balance authorization required")
	errBalanceFormat = errors.New("unrecognized balance format")
)

// Balance requests use fixed read-only endpoints, never the generation API or
// a URL supplied by the browser. No cookies, custom relay headers or redirects.
func balanceGET(ctx context.Context, origin, path, token, userID string) (map[string]any, error) {
	if _, err := ValidateOutboundURL(origin + path); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if userID != "" {
		req.Header.Set("New-Api-User", userID)
	}
	client := OutboundHTTPClient(15 * time.Second)
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return errors.New("balance redirects disabled") }
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return nil, errBalanceAuth
	}
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("balance service unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > 1<<20 {
		return nil, errBalanceFormat
	}
	var data map[string]any
	decoder := json.NewDecoder(bytes.NewReader(b))
	decoder.UseNumber()
	if err = decoder.Decode(&data); err != nil || data == nil {
		return nil, errBalanceFormat
	}
	if success, ok := data["success"].(bool); ok && !success {
		return nil, errBalanceAuth
	}
	return data, nil
}

func balanceNumber(value any) (float64, bool) {
	var n float64
	var err error
	switch v := value.(type) {
	case json.Number:
		n, err = v.Float64()
	case float64:
		n = v
	case string:
		n, err = strconv.ParseFloat(v, 64)
	default:
		return 0, false
	}
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && math.Abs(n) <= 1e18
}

func balanceObject(value any) map[string]any { v, _ := value.(map[string]any); return v }

func balanceUnit(value any) string {
	v, _ := value.(string)
	v = strings.ToUpper(strings.TrimSpace(v))
	if validBalanceUnit(v) {
		return v
	}
	return ""
}

// No default conversion: quota is an internal unit, not automatically CNY.
func newAPIBalanceConversion(status map[string]any) (float64, string, error) {
	d := balanceObject(status["data"])
	quota, ok := balanceNumber(d["quota_per_unit"])
	if !ok || quota <= 0 {
		return 0, "", errBalanceFormat
	}
	rate := 1.0
	unit := ""
	switch d["quota_display_type"] {
	case "USD":
		unit = "USD"
	case "CNY":
		unit = "CNY"
		rate, ok = balanceNumber(d["usd_exchange_rate"])
		if !ok || rate <= 0 {
			return 0, "", errBalanceFormat
		}
	case "CUSTOM":
		unit = balanceUnit(d["custom_currency_symbol"])
		rate, ok = balanceNumber(d["custom_currency_exchange_rate"])
		if !ok || rate <= 0 {
			return 0, "", errBalanceFormat
		}
	default:
		return 0, "", errBalanceFormat
	}
	if unit == "" {
		return 0, "", errBalanceFormat
	}
	return rate / quota, unit, nil
}

func parseNewAPIAccountBalance(account, status map[string]any) (*ProviderBalanceSnapshot, error) {
	data := balanceObject(account["data"])
	if success, ok := account["success"].(bool); !ok || !success {
		return nil, errBalanceFormat
	}
	quota, ok := balanceNumber(data["quota"])
	if !ok {
		return nil, errBalanceFormat
	}
	factor, unit, err := newAPIBalanceConversion(status)
	if err != nil {
		return nil, err
	}
	amount := quota * factor
	if !validBalanceNumber(amount) {
		return nil, errBalanceFormat
	}
	now := time.Now().UTC()
	return &ProviderBalanceSnapshot{Amount: &amount, Unit: unit, Scope: "account", Source: "账户接口 /api/user/self", CheckedAt: &now}, nil
}

func parseNewAPIKeyBalance(usage, status map[string]any) (*ProviderBalanceSnapshot, error) {
	d := balanceObject(usage["data"])
	unlimited, ok := d["unlimited_quota"].(bool)
	if !ok {
		return nil, errBalanceFormat
	}
	now := time.Now().UTC()
	snapshot := &ProviderBalanceSnapshot{Scope: "key", Source: "API Key 额度 /api/usage/token/（非账户余额）", CheckedAt: &now, KeyUnlimited: unlimited}
	// Unlimited keys can have negative total_available; it is not account debt.
	if unlimited {
		return snapshot, nil
	}
	factor, unit, err := newAPIBalanceConversion(status)
	if err != nil {
		return nil, err
	}
	quota, ok := balanceNumber(d["total_available"])
	if !ok {
		return nil, errBalanceFormat
	}
	amount := quota * factor
	if !validBalanceNumber(amount) {
		return nil, errBalanceFormat
	}
	snapshot.KeyRemaining = &amount
	snapshot.Unit = unit
	return snapshot, nil
}

func parseErchunBalance(data map[string]any) (*ProviderBalanceSnapshot, error) {
	if data["object"] != "account" || data["currency"] != "credits" {
		return nil, errBalanceFormat
	}
	amount, ok := balanceNumber(balanceObject(data["balances"])["total"])
	if !ok || !validBalanceNumber(amount) {
		return nil, errBalanceFormat
	}
	now := time.Now().UTC()
	return &ProviderBalanceSnapshot{Amount: &amount, Unit: "积分", Scope: "account", Source: "账户总积分 /v1/balance（会员积分可用性依模型而定）", CheckedAt: &now}, nil
}

func parseMetasoBalance(data map[string]any) (*ProviderBalanceSnapshot, error) {
	code, ok := balanceNumber(data["errCode"])
	if !ok {
		return nil, errBalanceFormat
	}
	if code != 0 {
		// Business errors can arrive with HTTP 200. Do not retain their payload
		// or guess undocumented error codes from the upstream message.
		return nil, errors.New("metaso balance request failed")
	}
	d := balanceObject(data["data"])
	// lectureBalance belongs to another product; only balance is H3 credits.
	amount, ok := balanceNumber(d["balance"])
	if !ok || !validBalanceNumber(amount) {
		return nil, errBalanceFormat
	}
	now := time.Now().UTC()
	return &ProviderBalanceSnapshot{Amount: &amount, Unit: "积分", Scope: "account", Source: "H3 账户积分 /api/h3/console/credits/balance", CheckedAt: &now}, nil
}

func parseLxmoneBalance(data map[string]any) (*ProviderBalanceSnapshot, error) {
	if valid, ok := data["isValid"].(bool); ok && !valid {
		return nil, errBalanceAuth
	}
	unit := balanceUnit(data["unit"])
	if unit == "" {
		return nil, errBalanceFormat
	}
	now := time.Now().UTC()
	if amount, ok := balanceNumber(data["balance"]); ok && validBalanceNumber(amount) {
		return &ProviderBalanceSnapshot{Amount: &amount, Unit: unit, Scope: "account", Source: "平台余额接口 /v1/usage", CheckedAt: &now}, nil
	}
	// Some keys expose only a remaining key limit; never label it account funds.
	if remaining, ok := balanceNumber(data["remaining"]); ok && validBalanceNumber(remaining) {
		return &ProviderBalanceSnapshot{KeyRemaining: &remaining, Unit: unit, Scope: "key", Source: "密钥剩余额度 /v1/usage（非账户余额）", CheckedAt: &now}, nil
	}
	return nil, errBalanceFormat
}

func balanceFetchFailure(err error) (*ProviderBalanceSnapshot, string, string) {
	if errors.Is(err, errBalanceAuth) {
		return nil, "auth_required", "余额查询未获授权，请检查查询令牌、用户 ID 或渠道密钥"
	}
	if errors.Is(err, errBalanceFormat) {
		return nil, "unsupported", "平台返回格式或币种不明确，未将其换算成余额；请到控制台核对"
	}
	return nil, "unavailable", "本次查询超时或平台暂不可用，保留上次成功记录，请稍后刷新"
}

func fetchMetasoBalance(ctx context.Context, origin, apiKey string) (*ProviderBalanceSnapshot, string, string) {
	if apiKey == "" {
		return nil, "unconfigured", "关联渠道尚未配置秘塔 API Key"
	}
	data, err := balanceGET(ctx, origin, "/api/h3/console/credits/balance", apiKey, "")
	if err != nil {
		return balanceFetchFailure(err)
	}
	snapshot, err := parseMetasoBalance(data)
	if err != nil {
		return balanceFetchFailure(err)
	}
	return snapshot, "ok", "已同步秘塔 H3 账户积分；未换算为人民币"
}

func (s *Service) fetchProviderBalance(ctx context.Context, p balanceProvider, v providerBalanceSetting) (*ProviderBalanceSnapshot, string, string) {
	if hint := p.manualHelp(); hint != "" {
		return nil, "manual", hint
	}
	c, err := s.adminSystemChannel(v.ChannelID)
	if err != nil {
		return nil, "unconfigured", "请先关联已配置的同平台渠道"
	}
	origin, ok := balanceOrigin(p, c.BaseURL)
	if !ok {
		return nil, "unconfigured", "渠道地址与所选平台不匹配"
	}
	if p.ID == "erchun" {
		if c.APIKey == "" {
			return nil, "unconfigured", "关联渠道尚未配置 API Key"
		}
		data, err := balanceGET(ctx, origin, "/v1/balance", c.APIKey, "")
		if err != nil {
			return balanceFetchFailure(err)
		}
		snapshot, err := parseErchunBalance(data)
		if err != nil {
			return balanceFetchFailure(err)
		}
		return snapshot, "ok", "已同步二春账户积分；会员积分可用性依模型而定"
	}
	if p.ID == "metaso" {
		return fetchMetasoBalance(ctx, origin, c.APIKey)
	}
	if p.ID == "lxmone" {
		return fetchLxmoneBalance(ctx, origin, c.APIKey)
	}
	status, err := balanceGET(ctx, origin, "/api/status", "", "")
	if err != nil {
		return balanceFetchFailure(err)
	}
	if v.AccountTokenCipher != "" {
		token, err := s.decryptSettingSecret(v.AccountTokenCipher)
		if err != nil {
			return nil, "auth_required", "账户查询令牌无法解密，请重新保存"
		}
		data, err := balanceGET(ctx, origin, "/api/user/self", token, v.AccountUserID)
		if err != nil {
			return balanceFetchFailure(err)
		}
		snapshot, err := parseNewAPIAccountBalance(data, status)
		if err != nil {
			return balanceFetchFailure(err)
		}
		return snapshot, "ok", "已同步账户余额；按该平台公布的额度单位换算"
	}
	if c.APIKey == "" {
		return nil, "unconfigured", "请配置账户查询令牌，或先为关联渠道配置 API Key"
	}
	data, err := balanceGET(ctx, origin, "/api/usage/token/", c.APIKey, "")
	if err != nil {
		return balanceFetchFailure(err)
	}
	snapshot, err := parseNewAPIKeyBalance(data, status)
	if err != nil {
		return balanceFetchFailure(err)
	}
	return snapshot, "needs_account_token", "已连接密钥；读取账户余额还需平台个人设置里的账户访问令牌（不是模型 API Key）"
}
