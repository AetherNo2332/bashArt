package logicalmodel

import (
	"errors"
	"testing"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

func TestApplySourceDerivesRouteAndBillingDefaults(t *testing.T) {
	source := model.ChannelModel{
		ID: "channel-model", ChannelID: "channel", Capability: "video",
		Enabled: true, Protocol: model.ChannelInterfaceVolcengineArkVideo,
		PriceTiers: []model.ChannelModelPriceTier{{Enabled: true, PriceConfigured: true}},
	}
	request := LogicalModelRequest{Capability: "video", Enabled: true}
	capability := ApplySource(&request, source, CapabilitySpec{Version: 1, Capability: "video"}, map[string]any{"vquality": "720p"}, true)

	if capability != "video" || request.PricePolicy != "channel" || request.BillingMode != "fixed_request" {
		t.Fatalf("source mapping = capability:%s policy:%s billing:%s", capability, request.PricePolicy, request.BillingMode)
	}
	if !request.Enabled || len(request.Routes) != 1 || request.Routes[0].ChannelModelID != source.ID {
		t.Fatalf("source route/default state = %#v", request)
	}
	if request.DefaultOptions["vquality"] != "720p" {
		t.Fatalf("defaults = %#v", request.DefaultOptions)
	}
}

func TestOptionConstraintCoveredHandlesUnionAndGap(t *testing.T) {
	routes := []CapabilitySpec{
		{Version: 1, Capability: "video", Options: map[string]OptionConstraint{"vquality": {Values: []any{"720p", "1080p"}}}},
		{Version: 1, Capability: "video", Options: map[string]OptionConstraint{"vquality": {Values: []any{"1080p", "4k"}}}},
	}
	if !OptionConstraintCovered(OptionConstraint{Values: []any{"720p", "1080p", "4k"}}, "vquality", routes) {
		t.Fatal("union of route values should cover product values")
	}
	if OptionConstraintCovered(OptionConstraint{Values: []any{"2k"}}, "vquality", routes) {
		t.Fatal("uncovered value was accepted")
	}
}

func TestOptionConstraintCoveredHandlesContinuousAndDiscreteRanges(t *testing.T) {
	ranges := []CapabilitySpec{
		{Version: 1, Capability: "video", Options: map[string]OptionConstraint{
			"duration": {Min: floatPtr(1), Max: floatPtr(5)},
		}},
		{Version: 1, Capability: "video", Options: map[string]OptionConstraint{
			"duration": {Min: floatPtr(5), Max: floatPtr(10)},
		}},
	}
	if !OptionConstraintCovered(OptionConstraint{Min: floatPtr(1), Max: floatPtr(10)}, "duration", ranges) {
		t.Fatal("continuous route ranges should cover candidate")
	}
	step := 1.0
	discrete := []CapabilitySpec{{Version: 1, Capability: "video", Options: map[string]OptionConstraint{
		"duration": {Min: floatPtr(1), Max: floatPtr(10), Step: &step},
	}}}
	if !OptionConstraintCovered(OptionConstraint{Min: floatPtr(1), Max: floatPtr(10), Step: &step}, "duration", discrete) {
		t.Fatal("matching discrete ranges should be covered")
	}
}

func TestBillingAmountAppliesFixedAndRejectsInvalidSecondQuantity(t *testing.T) {
	item := &model.LogicalModel{BillingMode: "fixed_request", UnitPriceMicrocredits: 125}
	amount, quantity, err := BillingAmount(item, &model.ChannelModel{Capability: "image"}, "image", 99, QuoteEstimate{}, 10_000)
	if err != nil || amount != 125 || quantity != 1 {
		t.Fatalf("fixed amount = %d quantity=%d err=%v", amount, quantity, err)
	}
	second := &model.LogicalModel{BillingMode: "per_second", UnitPriceMicrocredits: 10}
	if _, _, err := BillingAmount(second, &model.ChannelModel{Capability: "video"}, "video", 0, QuoteEstimate{}, 10_000); err == nil {
		t.Fatal("per-second quote accepted zero quantity")
	}
}

func TestQuoteFromOrderCarriesReferenceVideoDetail(t *testing.T) {
	order := &model.BillingOrder{
		BillingMode: "per_second", Capability: "video", Quantity: 13, AmountMicrocredits: 260,
		ReferenceVideoBilled: true, ReferenceVideoMillis: 7500,
	}
	estimate := QuoteEstimate{ReferenceVideos: ReferenceVideoUsage{Count: 2, RecordedKnown: true}}
	quote := QuoteFromOrder("logical-video", order, estimate)
	if quote == nil || quote.ReferenceVideo == nil {
		t.Fatalf("quote = %#v", quote)
	}
	if quote.Quantity != 13 || quote.ReferenceVideo.Count != 2 || quote.ReferenceVideo.BilledSeconds != 8 || quote.ReferenceVideo.GeneratedSeconds != 5 {
		t.Fatalf("quote detail = %#v", quote.ReferenceVideo)
	}
}

func TestSimulateRouteSortsAndMarksHighestPriorityPool(t *testing.T) {
	now := time.Unix(1, 0)
	catalog := CatalogModel{
		ProductSpec: CapabilitySpec{Version: 1, Capability: "text"},
		Routes: []CatalogRoute{
			{Route: model.LogicalModelRoute{ID: "low", Enabled: true, Weight: 1, Priority: 1}, CapabilitySpec: CapabilitySpec{Version: 1, Capability: "text"}, ChannelModel: model.ChannelModel{ID: "cm-low"}},
			{Route: model.LogicalModelRoute{ID: "high", Enabled: true, Weight: 1, Priority: 10, CreatedAt: now}, CapabilitySpec: CapabilitySpec{Version: 1, Capability: "text"}, ChannelModel: model.ChannelModel{ID: "cm-high"}},
		},
	}
	result := SimulateRoute(catalog, Intent{Capability: "text"}, SimulationOptions{
		Match: func(spec CapabilitySpec, intent Intent) CapabilityMatch {
			return CapabilityMatch{Matched: spec.Capability == intent.Capability}
		},
		RouteBlocked: func(route CatalogRoute) bool { return route.Route.ID == "low" },
	})
	if !result.ProductMatch.Matched || len(result.Candidates) != 2 || result.Candidates[0].RouteID != "high" {
		t.Fatalf("simulation = %#v", result)
	}
	if result.Candidates[0].InPool != true || result.Candidates[1].Blocked != true || result.Candidates[1].InPool {
		t.Fatalf("candidate pool state = %#v", result.Candidates)
	}
}

func TestBuildCatalogOmitsModelsThatDoNotMatchIntent(t *testing.T) {
	catalog := CatalogModel{
		Model:       model.LogicalModel{ID: "text-model", Code: "text", PricePolicy: "unified"},
		ProductSpec: CapabilitySpec{Version: 1, Capability: "text"},
		Routes: []CatalogRoute{{
			Route:          model.LogicalModelRoute{ID: "text-route", Enabled: true, Weight: 1, Priority: 1},
			CapabilitySpec: CapabilitySpec{Version: 1, Capability: "text"},
			ChannelModel:   model.ChannelModel{ID: "cm-text", ChannelID: "channel"},
		}},
	}
	intent := Intent{Capability: "image"}
	models, err := BuildCatalog([]CatalogModel{catalog}, CatalogAccess{}, CatalogOptions{Intent: &intent})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 0 {
		t.Fatalf("mismatched product was published: %#v", models)
	}
}

func TestBuildCatalogSkipsModelWhenGroupingFails(t *testing.T) {
	route := CatalogRoute{
		Route:          model.LogicalModelRoute{ID: "route", Enabled: true, Weight: 1},
		CapabilitySpec: CapabilitySpec{Version: 1, Capability: "text"},
		ChannelModel:   model.ChannelModel{ID: "channel-model", ChannelID: "channel"},
	}
	catalogs := []CatalogModel{
		{
			Model:       model.LogicalModel{Code: "bad", PricePolicy: "unified"},
			ProductSpec: CapabilitySpec{Version: 1, Capability: "text"},
			Routes:      []CatalogRoute{route},
		},
		{
			Model:       model.LogicalModel{Code: "good", PricePolicy: "unified"},
			ProductSpec: CapabilitySpec{Version: 1, Capability: "text"},
			Routes:      []CatalogRoute{route},
		},
	}
	models, err := BuildCatalog(catalogs, CatalogAccess{
		ModelMultiplierBPS: func(modelCode string) (int64, error) {
			if modelCode == "bad" {
				return 0, errors.New("missing multiplier")
			}
			return 10_000, nil
		},
	}, CatalogOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].Code != "good" {
		t.Fatalf("grouping failure was not isolated: %#v", models)
	}
}

func TestMatchCapabilityReportsStructuredImageIssues(t *testing.T) {
	spec := CapabilitySpec{
		Version: 1, Capability: "image",
		ImageParameters: []protocol.ImageParameter{{
			Name: "imageResolution", Label: "Resolution", Type: "string",
			Values: []any{"1k", "2k"}, Default: "1k", Binding: "resolution",
		}},
		Options: map[string]OptionConstraint{
			"imageResolution": AnyValues([]string{"1k", "2k", "4k"}),
		},
	}
	match := MatchCapability(spec, Intent{
		Capability: "image",
		Options:    map[string]any{"imageResolution": "4k"},
	})
	if match.Matched || len(match.Issues) != 1 {
		t.Fatalf("image parameter match = %#v", match)
	}
	issue := match.Issues[0]
	if issue.Kind != "image_parameter" || issue.Name != "imageResolution" || issue.Reason == "" {
		t.Fatalf("image parameter issue = %#v", issue)
	}
}

func TestPrepareBundleRejectsInvalidTokenPriceBeforeStoreAccess(t *testing.T) {
	service := NewService(nil, stubCapabilities{})
	_, err := service.PrepareBundle("admin", "", LogicalModelRequest{
		Code: "video-test", Name: "Video", Capability: "video",
		PricePolicy: "unified", BillingMode: "token",
		CapabilitySpec:          CapabilitySpec{Version: 1, Capability: "video"},
		OutputPriceMicrocredits: 16_000_000, InputPriceMicrocredits: 1,
	})
	if err == nil {
		t.Fatal("invalid token pricing was accepted")
	}
}

type stubCapabilities struct{}

func (stubCapabilities) NormalizeSpec(spec CapabilitySpec) (CapabilitySpec, error) {
	return spec, nil
}

func (stubCapabilities) DecodeSpec(raw string) (CapabilitySpec, error) {
	return CapabilitySpec{}, nil
}

func (stubCapabilities) DecodeDefaults(raw string, spec CapabilitySpec) (map[string]any, error) {
	return map[string]any{}, nil
}

func (stubCapabilities) SpecForChannelModel(model.ChannelModel) (CapabilitySpec, error) {
	return CapabilitySpec{}, nil
}

func (stubCapabilities) DefaultsForChannelModel(model.ChannelModel, CapabilitySpec) (map[string]any, error) {
	return map[string]any{}, nil
}

func (stubCapabilities) ProjectImageSpec(spec CapabilitySpec, _ []CapabilitySpec) CapabilitySpec {
	return spec
}

func floatPtr(value float64) *float64 {
	return &value
}
