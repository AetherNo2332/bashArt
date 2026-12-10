package providercatalog

import (
	"strings"
	"testing"
	"time"
)

func TestBuildCatalogItemCarriesPriceAndProtocolState(t *testing.T) {
	provider := Provider{
		ID: "acme", Name: "Acme", Tags: []string{"video"},
		Connection: Connection{BaseURL: "https://api.acme.test"},
		KeyGuide:   KeyGuide{Steps: nil},
		Models: []Model{{
			ModelKey: "video-a", ProviderModelKey: "acme-video", DisplayName: "Video A",
			Capability: "video", Protocol: "openai-video",
			PriceTiers: []PriceTier{{BillingMode: "fixed_request", Cost: 2.5}},
		}, {
			ModelKey: "bad-a", ProviderModelKey: "bad-a", DisplayName: "Bad A",
			Capability: "image", Protocol: "unknown",
			PriceTiers: []PriceTier{{BillingMode: "fixed_request", Cost: 1}},
		}},
	}
	item := BuildCatalogItem(provider, 3, func(entry Model) (string, string) {
		if entry.Protocol == "openai-video" {
			return "openai-video", ""
		}
		return "", "当前版本不支持该模型协议"
	})
	if item.InstalledCount != 3 || item.BaseURL != "https://api.acme.test" {
		t.Fatalf("unexpected item: %+v", item)
	}
	if item.KeyGuide.Steps == nil {
		t.Fatal("key guide steps must be an empty slice, not nil")
	}
	if !item.Models[0].Supported || item.Models[0].PriceTiers[0].CostUnitMicrocredits != 2_500_000 {
		t.Fatalf("supported model = %+v", item.Models[0])
	}
	if item.Models[1].Supported || item.Models[1].UnsupportedReason == "" {
		t.Fatalf("unsupported model = %+v", item.Models[1])
	}
}

func TestBuildVerifyResultComparesProviderModelKeys(t *testing.T) {
	provider := Provider{Models: []Model{
		{ModelKey: "a", ProviderModelKey: "upstream-a"},
		{ModelKey: "b", ProviderModelKey: "upstream-b"},
	}}
	result := BuildVerifyResult(provider, map[string]bool{"UPSTREAM-A": true}, func(value string) string {
		return strings.ToUpper(value)
	})
	if result.UpstreamModelCount != 1 || len(result.AvailableModels) != 1 || result.AvailableModels[0] != "a" {
		t.Fatalf("available = %+v", result)
	}
	if len(result.MissingModels) != 1 || result.MissingModels[0] != "b" {
		t.Fatalf("missing = %+v", result)
	}
}

func TestCatalogViewProtocolShape(t *testing.T) {
	view := CatalogView{
		Source: SourceCache, Notice: "cached",
		FetchedAt: func() *time.Time { value := time.Unix(0, 0); return &value }(),
		Tags:      []Tag{}, Providers: []CatalogItem{},
	}
	if view.Source != SourceCache || view.FetchedAt == nil {
		t.Fatalf("unexpected view: %+v", view)
	}
}
