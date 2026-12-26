package source_test

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/capability/providercatalog/api/contracttest"
	"bashart/backend/capability/providercatalog/source"
)

func newParser(t *testing.T) *source.T {
	t.Helper()
	p, err := source.New(source.Deps{LogoBase: "https://cdn.example.com"})
	if err != nil {
		t.Fatalf("source.New: %v", err)
	}
	return p
}

func TestParse_ValidCatalogConvertsPricesAndResolvesLogo(t *testing.T) {
	p := newParser(t)
	snapshot, warnings, err := p.Parse([]byte(contracttest.SampleCatalog))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
	if len(snapshot.Tags) != 2 || len(snapshot.Providers) != 2 {
		t.Fatalf("tags=%d providers=%d, want 2/2", len(snapshot.Tags), len(snapshot.Providers))
	}
	alpha := snapshot.Providers[0]
	if alpha.ID != "alpha" || alpha.BaseURL != "https://api.alpha.example.com/v1" || alpha.Logo != "https://cdn.example.com/logos/alpha.png" {
		t.Fatalf("unexpected provider = %+v", alpha)
	}
	if alpha.Models[0].PriceTiers[0].CostInputMicrocredits != 2_000_000 ||
		alpha.Models[0].PriceTiers[0].CostOutputMicrocredits != 6_000_000 ||
		alpha.Models[0].PriceTiers[0].CostCachedMicrocredits != 500_000 ||
		alpha.Models[0].PriceTiers[0].CostCacheWriteMicrocredits != 250_000 {
		t.Fatalf("token prices = %+v", alpha.Models[0].PriceTiers[0])
	}
	if alpha.Models[1].PriceTiers[0].CostUnitMicrocredits != 200_000 {
		t.Fatalf("fixed request price = %+v", alpha.Models[1].PriceTiers[0])
	}
	active := p.Active(snapshot, contracttest.SampleNow())
	if len(active) != 1 || active[0].ID != "alpha" {
		t.Fatalf("active = %v, want only alpha", active)
	}
	if _, ok := p.FindActive(snapshot, "expired", contracttest.SampleNow()); ok {
		t.Fatal("expired provider must not be active")
	}
}

func TestParse_RejectsInsecureBaseURLAndKeepsValidProviders(t *testing.T) {
	raw := `{
		"schemaVersion": 1,
		"tags": [{"id": "t1", "label": "标签", "tone": "blue"}],
		"providers": [
			{
				"id": "bad-http", "name": "Bad", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
				"connection": {"baseUrl": "http://api.bad.example.com/v1"},
				"models": [{"modelKey": "m1", "capability": "text", "protocol": "openai-chat",
					"priceTiers": [{"billingMode": "fixed_request", "cost": 1}]}]
			},
			{
				"id": "bad-userinfo", "name": "Bad2", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
				"connection": {"baseUrl": "https://user:pass@api.bad.example.com/v1"},
				"models": [{"modelKey": "m1", "capability": "text", "protocol": "openai-chat",
					"priceTiers": [{"billingMode": "fixed_request", "cost": 1}]}]
			},
			{
				"id": "good", "name": "Good", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
				"connection": {"baseUrl": "https://api.good.example.com/v1"},
				"models": [{"modelKey": "m1", "capability": "text", "protocol": "openai-chat",
					"priceTiers": [{"billingMode": "fixed_request", "cost": 1}]}]
			}
		]
	}`
	p := newParser(t)
	snapshot, warnings, err := p.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(snapshot.Providers) != 1 || snapshot.Providers[0].ID != "good" {
		t.Fatalf("providers = %+v, want only good", snapshot.Providers)
	}
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v, want 2", warnings)
	}
}

func TestParse_EnforcesCapsAndSchemaVersion(t *testing.T) {
	p := newParser(t)
	if _, _, err := p.Parse([]byte(`{"schemaVersion": 2}`)); err == nil {
		t.Fatal("unsupported schemaVersion must be rejected")
	}
	if _, _, err := p.Parse(make([]byte, api.MaxCatalogBytes+1)); err == nil {
		t.Fatal("oversize catalog must be rejected")
	}
	if _, _, err := p.Parse(nil); err == nil {
		t.Fatal("empty catalog must be rejected")
	}
	var catalog map[string]any
	if err := json.Unmarshal([]byte(contracttest.SampleCatalog), &catalog); err != nil {
		t.Fatal(err)
	}
	providers := catalog["providers"].([]any)
	alpha := providers[0].(map[string]any)
	models := alpha["models"].([]any)
	for i := 0; i < 6; i++ {
		copyModel := map[string]any{
			"modelKey": "extra/" + string(rune('a'+i)), "capability": "text", "protocol": "openai-chat",
			"priceTiers": []any{map[string]any{"billingMode": "fixed_request", "cost": 1}},
		}
		models = append(models, copyModel)
	}
	alpha["models"] = models
	all := make([]any, 0, api.MaxProviders+5)
	all = append(all, alpha)
	for i := 0; i < api.MaxProviders+4; i++ {
		item := map[string]any{
			"id": "p" + fmt.Sprintf("%03d", i), "name": "Provider", "startsAt": "2026-01-01T00:00:00Z",
			"permanent": true, "connection": map[string]any{"baseUrl": "https://api.example.com/v1"},
			"models": []any{map[string]any{
				"modelKey": "m", "capability": "text", "protocol": "openai-chat",
				"priceTiers": []any{map[string]any{"billingMode": "fixed_request", "cost": 1}},
			}},
		}
		all = append(all, item)
	}
	catalog["providers"] = all
	body, err := json.Marshal(catalog)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, warnings, err := p.Parse(body)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(snapshot.Providers) != api.MaxProviders {
		t.Fatalf("providers = %d, want %d", len(snapshot.Providers), api.MaxProviders)
	}
	if len(snapshot.Providers[0].Models) != api.MaxRecommendedModels {
		t.Fatalf("models = %d, want %d", len(snapshot.Providers[0].Models), api.MaxRecommendedModels)
	}
	if len(warnings) == 0 {
		t.Fatal("expected warnings for dropped excess providers/models")
	}
}

func TestMarkupBasisPoints_RejectsInvalidAndRoundsUpSale(t *testing.T) {
	p := newParser(t)
	for _, percent := range []float64{-1, 1000.01, 12.345, 0, 1000} {
		_, err := p.MarkupBasisPoints(percent)
		if percent < 0 || percent > api.MaxMarkupPercent || percent == 12.345 {
			if err == nil {
				t.Errorf("MarkupBasisPoints(%v) accepted invalid value", percent)
			}
		} else if err != nil {
			t.Errorf("MarkupBasisPoints(%v) rejected valid value: %v", percent, err)
		}
	}
	bp, err := p.MarkupBasisPoints(12.5)
	if err != nil || bp != 1250 {
		t.Fatalf("MarkupBasisPoints(12.5) = %d, %v", bp, err)
	}
	sale, err := p.ApplyMarkup(api.CostMicrocredits{Unit: 101, CacheWrite: 101}, bp)
	if err != nil {
		t.Fatalf("ApplyMarkup: %v", err)
	}
	if sale.Unit != 114 {
		t.Fatalf("sale.Unit = %d, want 114", sale.Unit)
	}
	if sale.CacheWrite != 114 {
		t.Fatalf("sale.CacheWrite = %d, want 114", sale.CacheWrite)
	}
	// Zero legs stay zero under any markup.
	zero, err := p.ApplyMarkup(api.CostMicrocredits{CacheWrite: 0}, bp)
	if err != nil {
		t.Fatalf("ApplyMarkup zero: %v", err)
	}
	if zero.CacheWrite != 0 {
		t.Fatalf("zero cacheWrite sale = %d, want 0", zero.CacheWrite)
	}
	// Overflowing markup fails closed instead of truncating.
	if _, err := p.ApplyMarkup(api.CostMicrocredits{Unit: math.MaxInt64}, bp); err == nil {
		t.Fatal("overflowing markup accepted, want error")
	}
}

func TestActive_RespectsExactWindowBoundaries(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	p := newParser(t)
	snapshot := &api.CatalogSnapshot{Providers: []api.Provider{
		{ID: "window", StartsAt: start.Format(time.RFC3339), EndsAt: end.Format(time.RFC3339)},
		{ID: "forever", StartsAt: start.Format(time.RFC3339), Permanent: true},
	}}
	if len(p.Active(snapshot, start.Add(-time.Second))) != 0 {
		t.Fatal("before startsAt must be inactive")
	}
	if len(p.Active(snapshot, start)) != 2 {
		t.Fatal("at startsAt both providers must be active")
	}
	if len(p.Active(snapshot, end)) != 1 || p.Active(snapshot, end)[0].ID != "forever" {
		t.Fatal("at endsAt only permanent provider must be active")
	}
}

func TestParse_VideoTokenTierBillsOutputOnly(t *testing.T) {
	raw := `{
		"schemaVersion": 1,
		"tags": [],
		"providers": [
			{
				"id": "vid", "name": "Vid", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
				"connection": {"baseUrl": "https://api.vid.example.com/v1"},
				"models": [
					{
						"modelKey": "vid/clip", "capability": "video", "protocol": "openai-chat",
						"priceTiers": [{"billingMode": "token", "inputPerMillion": 2, "outputPerMillion": 6, "cachedPerMillion": 1, "cacheWritePerMillion": 0.8}]
					}
				]
			}
		]
	}`
	p := newParser(t)
	snapshot, _, err := p.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	tier := snapshot.Providers[0].Models[0].PriceTiers[0]
	if tier.CostOutputMicrocredits != 6_000_000 {
		t.Fatalf("video output cost = %+v", tier)
	}
	if tier.CostInputMicrocredits != 0 || tier.CostCachedMicrocredits != 0 || tier.CostCacheWriteMicrocredits != 0 {
		t.Fatalf("video token tier must not bill input/cached/cacheWrite legs: %+v", tier)
	}
}

func TestParse_TokenCacheWriteLegMapsToCost(t *testing.T) {
	raw := `{
		"schemaVersion": 1,
		"tags": [],
		"providers": [
			{
				"id": "text", "name": "Text", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
				"connection": {"baseUrl": "https://api.text.example.com/v1"},
				"models": [
					{
						"modelKey": "text/chat", "capability": "text", "protocol": "openai-chat",
						"priceTiers": [{"billingMode": "token", "inputPerMillion": 2, "outputPerMillion": 6, "cachedPerMillion": 0.5, "cacheWritePerMillion": 0.4}]
					},
					{
						"modelKey": "text/fixed", "capability": "text", "protocol": "openai-chat",
						"priceTiers": [{"billingMode": "fixed_request", "cost": 0.2, "cacheWritePerMillion": 0.4}]
					}
				]
			}
		]
	}`
	p := newParser(t)
	snapshot, _, err := p.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	tokenTier := snapshot.Providers[0].Models[0].PriceTiers[0]
	if tokenTier.CostCacheWriteMicrocredits != 400_000 {
		t.Fatalf("token cacheWrite cost = %+v", tokenTier)
	}
	fixedTier := snapshot.Providers[0].Models[1].PriceTiers[0]
	if fixedTier.CostCacheWriteMicrocredits != 0 {
		t.Fatalf("fixed tier cacheWrite must be 0: %+v", fixedTier)
	}
}

func TestParse_RejectsInvalidCacheWritePrice(t *testing.T) {
	cases := []struct {
		name  string
		price string
	}{
		{"negative", "-0.1"},
		{"over cap", "2000000"},
	}
	for _, tc := range cases {
		raw := `{
			"schemaVersion": 1,
			"tags": [],
			"providers": [
				{
					"id": "bad", "name": "Bad", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
					"connection": {"baseUrl": "https://api.bad.example.com/v1"},
					"models": [
						{
							"modelKey": "bad/chat", "capability": "text", "protocol": "openai-chat",
							"priceTiers": [{"billingMode": "token", "inputPerMillion": 1, "outputPerMillion": 1, "cacheWritePerMillion": ` + tc.price + `}]
						}
					]
				}
			]
		}`
		p := newParser(t)
		snapshot, warnings, err := p.Parse([]byte(raw))
		if err != nil {
			t.Fatalf("%s: Parse returned error: %v", tc.name, err)
		}
		if len(snapshot.Providers) != 0 {
			t.Fatalf("%s: invalid tier must drop the model/provider: %+v", tc.name, snapshot.Providers)
		}
		if len(warnings) == 0 {
			t.Fatalf("%s: expected a warning for the rejected tier", tc.name)
		}
	}
}

func TestParse_NormalizesCatalogSelectorIntoSharedVocabulary(t *testing.T) {
	raw := `{
		"schemaVersion": 1,
		"tags": [],
		"providers": [
			{
				"id": "sel", "name": "Selector", "startsAt": "2026-01-01T00:00:00Z", "permanent": true,
				"connection": {"baseUrl": "https://api.sel.example.com/v1"},
				"models": [
					{
						"modelKey": "sel/null", "capability": "text", "protocol": "openai-chat",
						"priceTiers": [{"selector": null, "billingMode": "fixed_request", "cost": 1}]
					},
					{
						"modelKey": "sel/all", "capability": "video", "protocol": "openai-chat",
						"priceTiers": [{
							"selector": {
								"Resolution": " 1080P ",
								"videoSeconds": 8.0,
								"providerModelKey": "veo",
								"billingmode": "token",
								"referenceVideo": "true",
								"referenceSeconds": 5.0,
								"attributes": {"voice": "nova", "nested": {"b": 1, "a": 2}},
								"extra": {"z": [1, 2]}
							},
							"billingMode": "token", "inputPerMillion": 1, "outputPerMillion": 1
						}]
					}
				]
			}
		]
	}`
	p := newParser(t)
	snapshot, warnings, err := p.Parse([]byte(raw))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
	if len(snapshot.Providers) != 1 || len(snapshot.Providers[0].Models) != 2 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	empty := snapshot.Providers[0].Models[0].PriceTiers[0].Selector
	if empty.Resolution != "" || empty.VideoSeconds != 0 || empty.ProviderModelKey != "" || empty.BillingMode != "" ||
		empty.ReferenceVideo || empty.ReferenceSeconds != 0 || len(empty.Attributes) != 0 {
		t.Fatalf("null selector = %+v, want zero value", empty)
	}
	got := snapshot.Providers[0].Models[1].PriceTiers[0].Selector
	if got.Resolution != "1080P" || got.VideoSeconds != 8 || got.ProviderModelKey != "veo" ||
		got.BillingMode != "token" || !got.ReferenceVideo || got.ReferenceSeconds != 5 {
		t.Fatalf("normalized selector = %+v", got)
	}
	if string(got.Attributes["voice"]) != `"nova"` || string(got.Attributes["nested"]) != `{"a":2,"b":1}` || string(got.Attributes["extra"]) != `{"z":[1,2]}` {
		t.Fatalf("normalized attributes = %+v", got.Attributes)
	}
}
