package app

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"time"

	"yingce/backend/internal/model"
)

type balanceProvider struct {
	ID, Name, ConsoleURL, Unit string
	Hosts                      []string
}

var balanceProviders = [...]balanceProvider{
	{"metaso", "秘塔 · MiniMax H3", "https://metaso.cn/minimax-h3-console", "积分", []string{"metaso.cn"}},
	{"yuxi", "Yuxi", "https://yuxibox.xyz/wallet", "CNY", []string{"yuxibox.xyz"}},
	{"lxmone", "万有引力", "https://lxmone.xyz/dashboard", "CNY", []string{"lxmone.xyz"}},
	{"ddcat", "DDCat 中转站", "https://api.ddcat.pronhubcn.com/wallet", "KFC", []string{"api.yingce.tv", "api.ddcat.pronhubcn.com"}},
	{"xctokens", "XC TOKENS", "https://api.xctokens.com/wallet", "¥", []string{"api.xctokens.com"}},
	{"volcengine", "火山引擎 · 企业方舟", "https://console.volcengine.com/finance", "CNY", []string{"ark.cn-beijing.volces.com"}},
	{"erchun", "二春", "https://ec.tk66.cn/", "积分", []string{"ec.tk66.cn"}},
}

func (p balanceProvider) accountTokenSupported() bool {
	return p.ID == "yuxi" || p.ID == "ddcat" || p.ID == "xctokens"
}

func (p balanceProvider) manualHelp() string {
	switch p.ID {
	case "volcengine":
		return "火山方舟模型 API Key 无法查询资金账户；自动余额需要费用中心 QueryBalanceAcct 的独立 AK/SK 及查询权限，当前请在控制台核对后手动记录"
	default:
		return ""
	}
}

type ProviderBalanceRequest struct {
	ChannelID         string   `json:"channelId"`
	Mode              string   `json:"mode"`
	Threshold         float64  `json:"threshold"`
	ThresholdUnit     string   `json:"thresholdUnit"`
	AccountToken      string   `json:"accountToken"`
	AccountUserID     string   `json:"accountUserId"`
	ClearAccountToken bool     `json:"clearAccountToken"`
	ManualAmount      *float64 `json:"manualAmount"`
	ManualUnit        string   `json:"manualUnit"`
}

type ProviderBalanceSnapshot struct {
	Amount       *float64   `json:"amount"`
	Unit         string     `json:"unit"`
	Scope        string     `json:"scope"`
	Source       string     `json:"source"`
	CheckedAt    *time.Time `json:"checkedAt"`
	KeyRemaining *float64   `json:"keyRemaining"`
	KeyUnlimited bool       `json:"keyUnlimited"`
}

type providerBalanceSetting struct {
	ChannelID          string                  `json:"channelId"`
	Mode               string                  `json:"mode"`
	Threshold          float64                 `json:"threshold"`
	ThresholdUnit      string                  `json:"thresholdUnit"`
	AccountTokenCipher string                  `json:"accountTokenCipher,omitempty"`
	AccountUserID      string                  `json:"accountUserId"`
	Snapshot           ProviderBalanceSnapshot `json:"snapshot"`
	LastAttemptAt      *time.Time              `json:"lastAttemptAt"`
	Status             string                  `json:"status"`
	Message            string                  `json:"message"`
	// Binding changes invalidate a prior account's snapshot, including key rotation.
	ChannelVersion string `json:"channelVersion,omitempty"`
}

type ProviderBalanceView struct {
	ID                    string                   `json:"id"`
	Name                  string                   `json:"name"`
	ConsoleURL            string                   `json:"consoleUrl"`
	Mode                  string                   `json:"mode"`
	ChannelID             string                   `json:"channelId"`
	Channels              []ProviderBalanceChannel `json:"channels"`
	HasAccountToken       bool                     `json:"hasAccountToken"`
	AccountUserID         string                   `json:"accountUserId"`
	AccountTokenSupported bool                     `json:"accountTokenSupported"`
	AutoSupported         bool                     `json:"autoSupported"`
	SetupHint             string                   `json:"setupHint"`
	Threshold             float64                  `json:"threshold"`
	ThresholdUnit         string                   `json:"thresholdUnit"`
	Snapshot              ProviderBalanceSnapshot  `json:"snapshot"`
	LastAttemptAt         *time.Time               `json:"lastAttemptAt"`
	Status                string                   `json:"status"`
	Message               string                   `json:"message"`
	Stale                 bool                     `json:"stale"`
	LowBalance            bool                     `json:"lowBalance"`
	NextRefreshAt         *time.Time               `json:"nextRefreshAt"`
}

type ProviderBalanceChannel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	HasKey bool   `json:"hasKey"`
}

func balanceProviderByID(id string) (int, balanceProvider, error) {
	for i, p := range balanceProviders {
		if p.ID == id {
			return i, p, nil
		}
	}
	return 0, balanceProvider{}, BadAuthRequest("不支持的账户平台")
}

func balanceOrigin(p balanceProvider, raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return "", false
	}
	for _, host := range p.Hosts {
		if strings.EqualFold(u.Hostname(), host) {
			return "https://" + host, true
		}
	}
	return "", false
}

func (s *Service) loadProviderBalance(p balanceProvider) (providerBalanceSetting, error) {
	v := providerBalanceSetting{Mode: "auto", Threshold: 20, ThresholdUnit: p.Unit, Status: "unconfigured", Message: "尚未查询账户"}
	if hint := p.manualHelp(); hint != "" {
		v.Mode = "manual"
		v.Message = hint
	}
	setting, err := s.repo.SystemSettingOptional("studio_provider_balance_" + p.ID)
	if err != nil {
		return v, err
	}
	if setting != nil {
		if err := json.Unmarshal([]byte(setting.ValueJSON), &v); err != nil {
			return v, errors.New("账户余额配置读取失败")
		}
	}
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return v, err
	}
	if v.ChannelID == "" {
		for _, c := range channels {
			if _, ok := balanceOrigin(p, c.BaseURL); ok {
				v.ChannelID = c.ID
				break
			}
		}
	}
	if v.Mode == "auto" && v.ChannelID != "" {
		version := "missing"
		for _, c := range channels {
			if c.ID == v.ChannelID {
				version = c.UpdatedAt.UTC().Format(time.RFC3339Nano)
				break
			}
		}
		if v.ChannelVersion != "" && v.ChannelVersion != version {
			v.Snapshot = ProviderBalanceSnapshot{}
			v.LastAttemptAt = nil
			v.Status = "unconfigured"
			v.Message = "渠道已更改，请重新查询余额"
		}
		v.ChannelVersion = version
	}
	return v, nil
}

func (s *Service) persistProviderBalance(p balanceProvider, v providerBalanceSetting, actor string) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.repo.SaveSystemSetting(&model.SystemSetting{Key: "studio_provider_balance_" + p.ID, ValueJSON: string(b), UpdatedBy: actor})
}

func (s *Service) providerBalanceView(p balanceProvider, v providerBalanceSetting) (ProviderBalanceView, error) {
	channels, err := s.repo.SystemChannels(true)
	if err != nil {
		return ProviderBalanceView{}, err
	}
	options := []ProviderBalanceChannel{}
	for _, c := range channels {
		if _, ok := balanceOrigin(p, c.BaseURL); ok {
			options = append(options, ProviderBalanceChannel{c.ID, c.Name, c.APIKey != ""})
		}
	}
	stale := v.Snapshot.CheckedAt == nil || v.Mode == "manual" || v.Status != "ok" || time.Since(*v.Snapshot.CheckedAt) > 3*time.Minute
	low := v.Snapshot.Amount != nil && v.Snapshot.Unit == v.ThresholdUnit && *v.Snapshot.Amount <= v.Threshold
	var next *time.Time
	if v.LastAttemptAt != nil {
		t := v.LastAttemptAt.Add(time.Minute)
		next = &t
	}
	return ProviderBalanceView{ID: p.ID, Name: p.Name, ConsoleURL: p.ConsoleURL, Mode: v.Mode, ChannelID: v.ChannelID, Channels: options,
		HasAccountToken: v.AccountTokenCipher != "", AccountUserID: v.AccountUserID, AccountTokenSupported: p.accountTokenSupported(), AutoSupported: p.manualHelp() == "", SetupHint: p.manualHelp(),
		Threshold: v.Threshold, ThresholdUnit: v.ThresholdUnit, Snapshot: v.Snapshot, LastAttemptAt: v.LastAttemptAt, Status: v.Status, Message: v.Message, Stale: stale, LowBalance: low, NextRefreshAt: next}, nil
}

func (s *Service) AdminProviderBalances(actor *model.User) ([]ProviderBalanceView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	result := make([]ProviderBalanceView, 0, len(balanceProviders))
	for _, p := range balanceProviders {
		v, err := s.loadProviderBalance(p)
		if err != nil {
			return nil, err
		}
		view, err := s.providerBalanceView(p, v)
		if err != nil {
			return nil, err
		}
		result = append(result, view)
	}
	return result, nil
}

func validBalanceUnit(unit string) bool {
	// A custom ¥ symbol is preserved as the upstream unit, not guessed to be CNY.
	return unit == "CNY" || unit == "USD" || unit == "KFC" || unit == "积分" || unit == "¥"
}
func validBalanceNumber(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && math.Abs(n) <= 1e9
}

func validateProviderBalanceConfig(p balanceProvider, req ProviderBalanceRequest) error {
	if req.Mode == "auto" && req.ChannelID == "" {
		return BadAuthRequest("请先选择已配置的同平台渠道")
	}
	if (req.Mode != "auto" && req.Mode != "manual") || !validBalanceNumber(req.Threshold) || req.Threshold < 0 || !validBalanceUnit(req.ThresholdUnit) {
		return BadAuthRequest("请选择同步方式，并设置有效的预警金额和单位")
	}
	if hint := p.manualHelp(); hint != "" && req.Mode == "auto" {
		return BadAuthRequest(hint)
	}
	if len(req.AccountToken) > 4096 || strings.ContainsAny(req.AccountToken, "\r\n") || len(req.AccountUserID) > 20 || strings.Trim(req.AccountUserID, "0123456789") != "" {
		return BadAuthRequest("查询令牌或用户 ID 格式不正确")
	}
	if req.AccountToken != "" && !p.accountTokenSupported() {
		return BadAuthRequest("此平台不使用独立账户查询令牌")
	}
	if req.ManualAmount != nil {
		if req.Mode != "manual" || !validBalanceNumber(*req.ManualAmount) || !validBalanceUnit(req.ManualUnit) {
			return BadAuthRequest("手动余额或单位不正确")
		}
	}
	return nil
}

func (s *Service) AdminSaveProviderBalance(actor *model.User, id string, req ProviderBalanceRequest) (*ProviderBalanceView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	i, p, err := balanceProviderByID(id)
	if err != nil {
		return nil, err
	}
	s.providerBalanceLocks[i].Lock()
	defer s.providerBalanceLocks[i].Unlock()
	if err := validateProviderBalanceConfig(p, req); err != nil {
		return nil, err
	}
	v, err := s.loadProviderBalance(p)
	if err != nil {
		return nil, err
	}
	if req.ChannelID != "" {
		c, err := s.repo.AdminSystemChannel(req.ChannelID)
		if err != nil {
			return nil, BadAuthRequest("所选渠道不存在")
		}
		if _, ok := balanceOrigin(p, c.BaseURL); !ok {
			return nil, BadAuthRequest("渠道地址与所选平台不匹配")
		}
		v.ChannelVersion = c.UpdatedAt.UTC().Format(time.RFC3339Nano)
	}
	if v.ChannelID != req.ChannelID || v.Mode != req.Mode || req.AccountToken != "" || req.ClearAccountToken || v.AccountUserID != req.AccountUserID {
		v.Snapshot = ProviderBalanceSnapshot{}
		v.LastAttemptAt = nil
		v.Status = "unconfigured"
		v.Message = "配置已保存，等待查询"
	}
	if v.ChannelID != req.ChannelID {
		v.AccountTokenCipher = ""
	}
	v.ChannelID = req.ChannelID
	v.Mode = req.Mode
	v.Threshold = req.Threshold
	v.ThresholdUnit = req.ThresholdUnit
	v.AccountUserID = req.AccountUserID
	if req.ClearAccountToken {
		v.AccountTokenCipher = ""
	}
	if req.AccountToken != "" {
		v.AccountTokenCipher, err = s.encryptSettingSecret(strings.TrimSpace(req.AccountToken))
		if err != nil {
			return nil, err
		}
	}
	if req.ManualAmount != nil {
		now := time.Now().UTC()
		v.Snapshot = ProviderBalanceSnapshot{Amount: req.ManualAmount, Unit: req.ManualUnit, Scope: "manual", Source: "管理员手动记录", CheckedAt: &now}
		v.Status = "manual"
		v.Message = "手动记录，不随上游扣费自动更新"
	}
	if err := s.persistProviderBalance(p, v, actor.ID); err != nil {
		return nil, err
	}
	view, err := s.providerBalanceView(p, v)
	return &view, err
}

func (s *Service) AdminRefreshProviderBalance(ctx context.Context, actor *model.User, id string) (*ProviderBalanceView, error) {
	if err := s.RequireAdmin(actor); err != nil {
		return nil, err
	}
	i, p, err := balanceProviderByID(id)
	if err != nil {
		return nil, err
	}
	s.providerBalanceLocks[i].Lock()
	defer s.providerBalanceLocks[i].Unlock()
	v, err := s.loadProviderBalance(p)
	if err != nil {
		return nil, err
	}
	if v.Mode == "manual" || (v.LastAttemptAt != nil && time.Since(*v.LastAttemptAt) < time.Minute) {
		view, err := s.providerBalanceView(p, v)
		return &view, err
	}
	now := time.Now().UTC()
	v.LastAttemptAt = &now
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	snapshot, status, msg := s.fetchProviderBalance(ctx, p, v)
	v.Status = status
	v.Message = msg
	if snapshot != nil {
		v.Snapshot = *snapshot
	}
	// Failed refresh never substitutes zero for a previously observed balance.
	if err := s.persistProviderBalance(p, v, actor.ID); err != nil {
		return nil, err
	}
	view, err := s.providerBalanceView(p, v)
	return &view, err
}
