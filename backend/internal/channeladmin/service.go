package channeladmin

import (
	"encoding/json"
	"strings"
	"time"

	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

// Deps contains the cross-domain capabilities still owned by app during the
// composition-root migration. The channel domain never imports app.
type Deps struct {
	EncryptSecret               func(string) (string, error)
	DecryptSecret               func(string) (string, error)
	InvalidateRouteCatalog      func()
	DecodeCapability            func(string) (*generation.ModelCapabilityConfig, error)
	NormalizeCapabilityForModel func(string, string, string, *generation.ModelCapabilityConfig, ...*protocol.Registry) (*generation.ModelCapabilityConfig, error)
	ProtocolRegistry            func() *protocol.Registry
	NormalizePriceTiers         func(ChannelModelRequest, string, model.ChannelInterfaceType, string) ([]model.ChannelModelPriceTier, error)
	ApplyPriceTierSummary       func(*model.ChannelModel, []model.ChannelModelPriceTier)
	ValidateTierCapabilities    func([]model.ChannelModelPriceTier, string, string, string) error
	ApplyReferenceVideoBilling  func(*model.ChannelModel, *bool, string, []model.ChannelModelPriceTier) error
	RuntimePolicy               func() (platform.RuntimePolicySetting, error)
	StorageUsage                func(string, time.Time, bool) (*StorageUsage, error)
	SanitizeTaskNote            func(string) string
}

type Service struct {
	repo *repository.Repository
	deps Deps
}

func New(repo *repository.Repository, deps Deps) *Service {
	return &Service{repo: repo, deps: deps}
}

func RequireAdmin(user *model.User) error {
	if user == nil {
		return kernel.Unauthorized("请先登录")
	}
	if user.Role != model.UserRoleAdmin {
		return kernel.Forbidden("需要管理员权限")
	}
	return nil
}

func normalizeAdminPage(page int, limit int) (int, int) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	return page, limit
}

func channelModelNames(channel model.ModelChannel) []string {
	models := []string{}
	_ = json.Unmarshal([]byte(channel.ModelsJSON), &models)
	return kernel.UniqueNonEmpty(models)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func normalizeCapability(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func normalizePriceCurrency(value string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "", "CREDITS":
		return model.PriceCurrencyCredits, nil
	case model.PriceCurrencyUSD:
		return model.PriceCurrencyUSD, nil
	case model.PriceCurrencyCNY:
		return model.PriceCurrencyCNY, nil
	default:
		return "", kernel.BadAuthRequest("计价货币只支持积分、USD 或 CNY")
	}
}

func (s *Service) invalidateRouteCatalog() {
	if s != nil && s.deps.InvalidateRouteCatalog != nil {
		s.deps.InvalidateRouteCatalog()
	}
}

func (s *Service) protocolRegistry() *protocol.Registry {
	if s != nil && s.deps.ProtocolRegistry != nil {
		return s.deps.ProtocolRegistry()
	}
	return protocol.Builtins()
}
