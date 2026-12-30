package group

import (
	"errors"
	"math"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
)

func TestMultiplier_BoundsAndModelOverride(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "vip", RatioBasisPoints: 15000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}}}
	got, err := g.Multiplier(base)
	if err != nil || got != 15000 {
		t.Fatalf("base multiplier = %d err=%v", got, err)
	}
	got, err = g.Multiplier(base, "video-x")
	if err != nil || got != 30000 {
		t.Fatalf("override multiplier = %d err=%v", got, err)
	}
	badOverride := base
	badOverride.ModelOverrides = []api.GroupOverride{{ModelKey: "bad", RatioBasisPoints: 1000001}}
	if _, err := g.Multiplier(badOverride); !errors.Is(err, api.ErrGroupRatioOutOfRange) {
		t.Fatalf("bad override err = %v", err)
	}
	for _, ratio := range []int64{0, -1, api.MaxUserGroupRatioBPS + 1} {
		bad := base
		bad.ModelOverrides = []api.GroupOverride{}
		bad.RatioBasisPoints = ratio
		if _, err := g.Multiplier(bad); !errors.Is(err, api.ErrGroupRatioOutOfRange) {
			t.Fatalf("ratio %d accepted or wrong error: %v", ratio, err)
		}
	}
	// The largest permitted base and override combine without wrapping and stay
	// under the combined ceiling.
	big := api.UserGroup{Code: "big", RatioBasisPoints: api.MaxUserGroupRatioBPS, PointsPerUSD: 1, PointsPerCNY: 1,
		ModelOverrides: []api.GroupOverride{{ModelKey: "m", RatioBasisPoints: 1000000}}}
	got, err = g.Multiplier(big, "m")
	if err != nil || got != 100_000_000 || got > api.MaxMultiplierBPS {
		t.Fatalf("large multiplier = %d err=%v", got, err)
	}
}

func TestConvertPrice_UsesCurrencyRateAndOverride(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "vip", RatioBasisPoints: 20000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		ModelOverrides: []api.GroupOverride{{ModelKey: "m", RatioBasisPoints: 15000, PointsPerUSD: 8_000_000}}}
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

// TestConvertPrice_OverflowFailsClosed pins that a converted price past int64
// is refused instead of wrapping or truncating.
func TestConvertPrice_OverflowFailsClosed(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "vip", RatioBasisPoints: 10000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000}
	if _, err := g.ConvertPrice(base, math.MaxInt64, "USD"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("overflow conversion = %v, want ErrInvalid", err)
	}
}

// TestValidate_RejectsDuplicateModelKey fails closed when the same model key
// appears twice in the typed override list.
func TestValidate_RejectsDuplicateModelKey(t *testing.T) {
	g, _ := New(Deps{})
	bad := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		ModelOverrides: []api.GroupOverride{{ModelKey: "m"}, {ModelKey: "m"}}}
	if _, err := g.Validate(bad); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate model key = %v, want ErrInvalid", err)
	}
}

func TestValidate_NormalizesEmptyOverrideSet(t *testing.T) {
	g, _ := New(Deps{})
	for _, overrides := range [][]api.GroupOverride{nil, {}} {
		group := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverrides: overrides}
		got, err := g.Validate(group)
		if err != nil {
			t.Fatalf("empty override set accepted: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("empty override set = %+v", got)
		}
	}
}

// TestValidate_RejectsOutOfRangeCurrencyPoints fails closed when an override
// carries a currency point count above the permitted ceiling.
func TestValidate_RejectsOutOfRangeCurrencyPoints(t *testing.T) {
	g, _ := New(Deps{})
	base := api.UserGroup{Code: "x", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1}
	base.ModelOverrides = []api.GroupOverride{{ModelKey: "m", PointsPerUSD: 1_000_000*1_000_000 + 1}}
	if _, err := g.Validate(base); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("out-of-range currency points accepted: %v, want ErrInvalid", err)
	}
}
