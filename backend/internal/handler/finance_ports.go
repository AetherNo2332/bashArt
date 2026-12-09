package handler

import (
	"context"
	"encoding/json"
	"time"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
)

type FinanceWalletPort interface {
	Wallet(*model.User, string, int, int) (*billing.WalletSummary, error)
	RedeemCredits(*model.User, string, string) (*model.CreditAccount, error)
	CheckinCredits(*model.User) (*model.CreditAccount, bool, error)
}

type FinanceCreditPolicyPort interface {
	AdminCreditPolicy(*model.User) (billing.CreditPolicy, error)
	UpdateCreditPolicy(*model.User, billing.CreditPolicy) (billing.CreditPolicy, error)
	AdminBillingAutoRefundSetting(*model.User) (billing.BillingAutoRefundSetting, error)
	UpdateBillingAutoRefundSetting(*model.User, billing.BillingAutoRefundSetting) (billing.BillingAutoRefundSetting, error)
}

type FinanceRedemptionPort interface {
	AdminRedeemBatchPage(*model.User, billing.FinanceQuery) (*billing.RedeemBatchPage, error)
	AdminCreateRedeemBatch(*model.User, billing.CreateRedeemBatchRequest) (*billing.CreateRedeemBatchResult, error)
	AdminRedeemCodePage(*model.User, string, string, int, int) (*billing.AdminRedeemCodePage, error)
	AdminDisableRedeemBatch(*model.User, string) (int64, error)
	AdminDisableRedeemCode(*model.User, string, string) error
}

type FinanceOrderPort interface {
	AdminAdjustCredits(*model.User, string, billing.AdminCreditAdjustmentRequest) (*model.CreditAccount, error)
	AdminBillingOrderPage(*model.User, billing.FinanceQuery) (*billing.BillingOrderPage, error)
	ResolveBillingOrders(*model.User, billing.ResolveBillingBatchRequest) (*billing.ResolveBillingBatchResult, error)
	ResolveBillingOrder(*model.User, string, billing.ResolveBillingRequest) (*model.BillingOrder, error)
}

type FinanceIdentitySettingPort interface {
	AdminLinuxDOSetting(*model.User) (*auth.PublicLinuxDOSetting, error)
	UpdateLinuxDOSetting(*model.User, auth.LinuxDOSettingRequest) (*auth.PublicLinuxDOSetting, error)
	AdminRegistrationSetting(*model.User) (*auth.PublicRegistrationSetting, error)
	UpdateRegistrationSetting(*model.User, auth.RegistrationSettingRequest) (*auth.PublicRegistrationSetting, error)
}

type FinanceEmailSettingPort interface {
	AdminEmailSetting(*model.User) (*auth.PublicEmailSetting, error)
	UpdateEmailSetting(*model.User, auth.EmailSettingRequest) (*auth.PublicEmailSetting, error)
}

type FinanceModelListItem struct {
	model.ChannelModel
	ChannelName    string `json:"channelName"`
	ChannelEnabled bool   `json:"channelEnabled"`
}

type FinanceModelHealth struct {
	ChannelID        string     `json:"channelId"`
	ModelKey         string     `json:"modelKey"`
	Requests24h      int        `json:"requests24h"`
	Succeeded24h     int        `json:"succeeded24h"`
	Failed24h        int        `json:"failed24h"`
	SuccessRate24h   *float64   `json:"successRate24h"`
	Requests7d       int        `json:"requests7d"`
	SuccessRate7d    *float64   `json:"successRate7d"`
	P95DurationMs24h int64      `json:"p95DurationMs24h"`
	RecentResults    []bool     `json:"recentResults"`
	LastErrorCode    string     `json:"lastErrorCode,omitempty"`
	LastFailedAt     *time.Time `json:"lastFailedAt,omitempty"`
	LastCalledAt     *time.Time `json:"lastCalledAt,omitempty"`
}

type FinanceModelHealthReport struct {
	Items      []FinanceModelHealth `json:"items"`
	ComputedAt time.Time            `json:"computedAt"`
	Truncated  bool                 `json:"truncated"`
}

type FinanceModelReprice struct {
	ModelID      string               `json:"modelId"`
	PriceVersion int64                `json:"priceVersion"`
	PriceTiers   []FinanceTierReprice `json:"priceTiers"`
}

type FinanceTierReprice struct {
	ID           string          `json:"id"`
	PriceVersion int64           `json:"priceVersion"`
	Prices       json.RawMessage `json:"prices"`
}

type FinanceModelReadPort interface {
	AdminChannelModels(*model.User, string) ([]model.ChannelModel, error)
	AdminAllChannelModels(*model.User) ([]FinanceModelListItem, error)
	AdminChannelModelHealth(*model.User, string) (*FinanceModelHealthReport, error)
	SetAdminChannelModelEnabled(*model.User, string, string, bool) (*model.ChannelModel, error)
}

type FinanceModelImportPort interface {
	PreviewAdminChannelModels(context.Context, *model.User, string) ([]string, error)
	ImportAdminChannelModels(context.Context, *model.User, string, []string) (*channeladmin.AdminChannelModelFetchResult, error)
	TestAdminChannelModel(context.Context, *model.User, string, channeladmin.ChannelModelRequest) (*channeladmin.AdminChannelModelTestResult, error)
	DeleteAdminChannelModels(*model.User, string, []string) (int64, error)
}

type FinanceModelMutationPort interface {
	SaveAdminChannelModel(*model.User, string, string, channeladmin.ChannelModelRequest) (*model.ChannelModel, error)
	UpdateAdminChannelModelSort(*model.User, string, string, channeladmin.ChannelModelSortRequest) error
	DeleteAdminChannelModel(*model.User, string, string) error
}

type FinanceModelBatchPort interface {
	RepriceAdminChannelModels(*model.User, string, []FinanceModelReprice) (int, error)
	RepriceAdminAllChannelModels(*model.User, []FinanceModelReprice) (int, error)
	UpdateAdminChannelModelsProtocol(*model.User, string, []string, string) (int, error)
	UpdateAdminAllChannelModelsProtocol(*model.User, []string, string) (int, error)
}

type FinancePorts struct {
	Identity         CurrentUserReader
	Wallet           FinanceWalletPort
	CreditPolicy     FinanceCreditPolicyPort
	Redemption       FinanceRedemptionPort
	Orders           FinanceOrderPort
	IdentitySettings FinanceIdentitySettingPort
	EmailSettings    FinanceEmailSettingPort
	ModelRead        FinanceModelReadPort
	ModelImport      FinanceModelImportPort
	ModelMutation    FinanceModelMutationPort
	ModelBatch       FinanceModelBatchPort
}
