package providercatalog

import "time"

// CatalogView 是管理端服务商目录的稳定输出协议。
type CatalogView struct {
	Source    SourceState   `json:"source"`
	Notice    string        `json:"notice,omitempty"`
	UpdatedAt string        `json:"updatedAt,omitempty"`
	FetchedAt *time.Time    `json:"fetchedAt,omitempty"`
	Tags      []Tag         `json:"tags"`
	Providers []CatalogItem `json:"providers"`
}

// CatalogItem 是单个服务商的可接入视图。
type CatalogItem struct {
	ID             string         `json:"id"`
	Name           string         `json:"name"`
	Tags           []string       `json:"tags"`
	Logo           string         `json:"logo,omitempty"`
	Summary        string         `json:"summary,omitempty"`
	Website        string         `json:"website,omitempty"`
	StartsAt       time.Time      `json:"startsAt"`
	EndsAt         time.Time      `json:"endsAt"`
	Permanent      bool           `json:"permanent"`
	BaseURL        string         `json:"baseUrl"`
	KeyGuide       KeyGuide       `json:"keyGuide"`
	Models         []CatalogModel `json:"models"`
	InstalledCount int64          `json:"installedCount"`
}

// CatalogModel 是目录推荐模型的展示信息与协议解析结果。
type CatalogModel struct {
	ModelKey          string             `json:"modelKey"`
	ProviderModelKey  string             `json:"providerModelKey"`
	DisplayName       string             `json:"displayName"`
	Capability        string             `json:"capability"`
	Protocol          string             `json:"protocol"`
	Description       string             `json:"description,omitempty"`
	Icon              string             `json:"icon,omitempty"`
	Supported         bool               `json:"supported"`
	UnsupportedReason string             `json:"unsupportedReason,omitempty"`
	PriceTiers        []CatalogPriceTier `json:"priceTiers"`
}

// CatalogPriceTier 的成本已按 1 元 = 1 积分换算为 microcredits。
type CatalogPriceTier struct {
	Selector               map[string]string `json:"selector,omitempty"`
	BillingMode            string            `json:"billingMode"`
	CostUnitMicrocredits   int64             `json:"costUnitMicrocredits"`
	CostInputMicrocredits  int64             `json:"costInputMicrocredits"`
	CostOutputMicrocredits int64             `json:"costOutputMicrocredits"`
	CostCachedMicrocredits int64             `json:"costCachedMicrocredits"`
}

// VerifyRequest 是管理员校验目录 Key 的入参。
type VerifyRequest struct {
	APIKey string `json:"apiKey"`
}

// VerifyResult 对比目录推荐模型与上游 /models 的实际返回。
type VerifyResult struct {
	UpstreamModelCount int      `json:"upstreamModelCount"`
	AvailableModels    []string `json:"availableModels"`
	MissingModels      []string `json:"missingModels"`
}

// InstallModel 是安装请求中的单个模型与加价覆盖。
type InstallModel struct {
	ModelKey      string   `json:"modelKey"`
	MarkupPercent *float64 `json:"markupPercent"`
}

// InstallRequest 是一键安装目录服务商的入参。
type InstallRequest struct {
	Name          string         `json:"name"`
	APIKey        string         `json:"apiKey"`
	MarkupPercent float64        `json:"markupPercent"`
	Models        []InstallModel `json:"models"`
	Enabled       *bool          `json:"enabled"`
}

// BuildCatalogItem 把目录服务商映射为管理端视图；协议是否可用由调用方解析。
func BuildCatalogItem(provider Provider, installed int64, resolveProtocol func(Model) (string, string)) CatalogItem {
	item := CatalogItem{
		ID: provider.ID, Name: provider.Name, Tags: append([]string{}, provider.Tags...), Logo: provider.Logo,
		Summary: provider.Summary, Website: provider.Website, StartsAt: provider.StartsAt, EndsAt: provider.EndsAt, Permanent: provider.Permanent,
		BaseURL: provider.Connection.BaseURL, KeyGuide: provider.KeyGuide, InstalledCount: installed,
		Models: make([]CatalogModel, 0, len(provider.Models)),
	}
	if item.KeyGuide.Steps == nil {
		item.KeyGuide.Steps = []string{}
	}
	for _, entry := range provider.Models {
		view := CatalogModel{
			ModelKey: entry.ModelKey, ProviderModelKey: entry.ProviderModelKey, DisplayName: entry.DisplayName,
			Capability: entry.Capability, Protocol: entry.Protocol, Description: entry.Description, Icon: entry.Icon,
			PriceTiers: make([]CatalogPriceTier, 0, len(entry.PriceTiers)),
		}
		if resolveProtocol != nil {
			if protocolID, reason := resolveProtocol(entry); reason != "" {
				view.UnsupportedReason = reason
			} else {
				view.Protocol = protocolID
				view.Supported = true
			}
		}
		for _, tier := range entry.PriceTiers {
			price := PriceFor(entry.Capability, tier, 0)
			view.PriceTiers = append(view.PriceTiers, CatalogPriceTier{
				Selector: tier.Selector, BillingMode: tier.BillingMode,
				CostUnitMicrocredits: price.CostUnit, CostInputMicrocredits: price.CostInput,
				CostOutputMicrocredits: price.CostOutput, CostCachedMicrocredits: price.CostCached,
			})
		}
		item.Models = append(item.Models, view)
	}
	return item
}

// BuildVerifyResult 按目录模型键对比上游返回；catalogKey 负责上游模型键归一。
func BuildVerifyResult(provider Provider, upstream map[string]bool, catalogKey func(string) string) VerifyResult {
	result := VerifyResult{UpstreamModelCount: len(upstream), AvailableModels: []string{}, MissingModels: []string{}}
	for _, entry := range provider.Models {
		if upstream[catalogKey(entry.ProviderModelKey)] {
			result.AvailableModels = append(result.AvailableModels, entry.ModelKey)
		} else {
			result.MissingModels = append(result.MissingModels, entry.ModelKey)
		}
	}
	return result
}
