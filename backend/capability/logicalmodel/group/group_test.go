package group

import (
	"errors"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

func TestMultiplier_BoundsAndModelOverride(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "vip", RatioBasisPoints: 15000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		ModelOverridesJSON: `[{"model_key":"video-x","ratio_basis_points":20000}]`}
	got, err := g.Multiplier(base)
	if err != nil || got != 15000 {
		t.Fatalf("base multiplier = %d err=%v", got, err)
	}
	got, err = g.Multiplier(base, "video-x")
	if err != nil || got != 30000 {
		t.Fatalf("override multiplier = %d err=%v", got, err)
	}
	badOverride := base
	badOverride.ModelOverridesJSON = `[{"model_key":"bad","ratio_basis_points":1000001}]`
	if _, err := g.Multiplier(badOverride); !errors.Is(err, api.ErrGroupRatioOutOfRange) {
		t.Fatalf("bad override err = %v", err)
	}
	for _, ratio := range []int64{0, -1, api.MaxUserGroupRatioBPS + 1} {
		bad := base
		bad.ModelOverridesJSON = "[]"
		bad.RatioBasisPoints = ratio
		if _, err := g.Multiplier(bad); !errors.Is(err, api.ErrGroupRatioOutOfRange) {
			t.Fatalf("ratio %d accepted or wrong error: %v", ratio, err)
		}
	}
	// The largest permitted base and override combine without wrapping and stay
	// under the combined ceiling.
	big := api.UserGroup{Code: "big", RatioBasisPoints: api.MaxUserGroupRatioBPS, PointsPerUSD: 1, PointsPerCNY: 1,
		ModelOverridesJSON: `[{"model_key":"m","ratio_basis_points":1000000}]`}
	got, err = g.Multiplier(big, "m")
	if err != nil || got != 100_000_000 || got > api.MaxMultiplierBPS {
		t.Fatalf("large multiplier = %d err=%v", got, err)
	}
}

func TestConvertPrice_UsesCurrencyRateAndOverride(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "vip", RatioBasisPoints: 20000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		ModelOverridesJSON: `[{"model_key":"m","ratio_basis_points":15000,"points_per_usd_microcredits":8000000}]`}
	credits, err := g.ConvertPrice(base, 1_000_000, "credits")
	if err != nil || credits != 2_000_000 {
		t.Fatalf("credits conversion = %d err=%v", credits, err)
	}
	usd, err := g.ConvertPrice(base, 1_000_000, "USD", "m")
	if err != nil {
		t.Fatal(err)
	}
	if usd != 24_000_000 {
		t.Fatalf("usd conversion = %d, want 24000000", usd)
	}
	if _, err := g.ConvertPrice(base, 100, "EUR"); !errors.Is(err, api.ErrCurrencyUnsupported) {
		t.Fatalf("EUR conversion = %v", err)
	}
	if _, err := g.ConvertPrice(base, -1, "credits"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("negative price = %v", err)
	}
}

func TestValidate_RejectsMalformedOverrideJSON(t *testing.T) {
	g, _ := New(Deps{})
	bad := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverridesJSON: `{`}
	if _, err := g.Validate(bad); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad JSON = %v", err)
	}
}

func TestValidate_NormalizesEmptyOverrideSet(t *testing.T) {
	g, _ := New(Deps{})
	for _, raw := range []string{"", "[]"} {
		group := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverridesJSON: raw}
		overrides, err := g.Validate(group)
		if err != nil {
			t.Fatalf("empty override set %q accepted: %v", raw, err)
		}
		if len(overrides) != 0 {
			t.Fatalf("empty override set %q = %+v", raw, overrides)
		}
	}
}

func TestValidate_RejectsTrailingData(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1}
	for _, raw := range []string{`[{"model_key":"m"}] ,`, `[{"model_key":"m"}] {"extra":1}`, `[] }`} {
		base.ModelOverridesJSON = raw
		if _, err := g.Validate(base); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("trailing payload %q accepted: %v, want ErrInvalid", raw, err)
		}
	}
}

func TestValidate_RejectsLegacyCamelCaseKeys(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1}
	legacy := []string{
		// Old camelCase entry: the strict decoder fails closed on the unknown
		// field instead of dropping it onto a zero/default override.
		`[{"modelKey":"video-x","ratioBasisPoints":20000}]`,
		// Mixed shape: a snake_case model key next to a legacy camelCase ratio.
		`[{"model_key":"video-x","ratioBasisPoints":15000}]`,
		`[{"model_key":"m","pointsPerUsdMicrocredits":8000000}]`,
	}
	for _, raw := range legacy {
		base.ModelOverridesJSON = raw
		if _, err := g.Validate(base); !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("legacy camelCase payload %q accepted: %v, want ErrInvalid", raw, err)
		}
	}
}
