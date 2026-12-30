package pricingtier

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

func rawAttributes(pairs map[string]string) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(pairs))
	for key, value := range pairs {
		out[key] = json.RawMessage(value)
	}
	return out
}

func TestNormalize_IsCanonicalAndOrderIndependent(t *testing.T) {
	g, _ := New(Deps{})
	a := api.PriceTierSelector{Resolution: " 1080P ", VideoSeconds: 8, ProviderModelKey: " veo ", BillingMode: "token",
		Attributes: rawAttributes(map[string]string{"b": "2", "a": "1"})}
	b := api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8, ProviderModelKey: "veo", BillingMode: "token",
		Attributes: rawAttributes(map[string]string{"a": "1", "b": "2"})}
	ka, err := g.Normalize(a)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := g.Normalize(b)
	if err != nil {
		t.Fatal(err)
	}
	if ka != kb {
		t.Fatalf("selector keys differ: %q != %q", ka, kb)
	}
	if ka == "{}" || ka == "" {
		t.Fatalf("empty key for non-empty selector: %q", ka)
	}
	if _, err := g.Normalize(api.PriceTierSelector{VideoSeconds: -1}); !errors.Is(err, api.ErrInvalidPriceTier) {
		t.Fatalf("negative seconds = %v", err)
	}
}

func TestSelect_RejectsDisabledTiersAndUnmatchedSelectors(t *testing.T) {
	g, _ := New(Deps{})
	key, _ := g.Normalize(api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8})
	tiers := []api.PriceTier{
		{ID: "old", SelectorKey: key, Enabled: true, PriceVersion: 1},
		{ID: "new", SelectorKey: key, Enabled: true, PriceVersion: 2},
		{ID: "off", SelectorKey: key, Enabled: false, PriceVersion: 9},
		{ID: "fallback", SelectorKey: "{}", Enabled: true, PriceVersion: 1},
	}
	got, err := g.Select(tiers, api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8})
	if err != nil || got.ID != "new" {
		t.Fatalf("selected = %+v, err=%v", got, err)
	}
	// A missing declaration falls back only to the explicit wildcard tier.
	got, err = g.Select(tiers, api.PriceTierSelector{Resolution: "720p"})
	if err != nil || got.ID != "fallback" {
		t.Fatalf("fallback = %+v, err=%v", got, err)
	}
	if _, err := g.Select(tiers[:3], api.PriceTierSelector{Resolution: "720p"}); !errors.Is(err, api.ErrPriceTierNotFound) {
		t.Fatalf("missing tier = %v", err)
	}
}

func TestValidate_RejectsNegativeMicrocredits(t *testing.T) {
	g, _ := New(Deps{})
	base := api.PriceTier{ChannelModelID: "m1", UnitPriceMicrocredits: 100}
	if err := g.Validate(base); err != nil {
		t.Fatalf("valid tier rejected: %v", err)
	}
	for _, mutate := range []func(*api.PriceTier){
		func(v *api.PriceTier) { v.ChannelModelID = "" },
		func(v *api.PriceTier) { v.UnitPriceMicrocredits = -1 },
		func(v *api.PriceTier) { v.ReferenceVideoUnitPriceMicrocredits = -1 },
		func(v *api.PriceTier) { v.VideoSeconds = -1 },
	} {
		tier := base
		mutate(&tier)
		if err := g.Validate(tier); !errors.Is(err, api.ErrInvalidPriceTier) {
			t.Fatalf("bad tier %+v accepted or wrong error: %v", tier, err)
		}
	}
}

func TestValidate_CostLegsAreNonNegativeAndConsistentWithCostConfigured(t *testing.T) {
	g, _ := New(Deps{})
	// Unknown cost: legs must be zero and the tier is valid.
	unknown := api.PriceTier{ChannelModelID: "m1", CostConfigured: false}
	if err := g.Validate(unknown); err != nil {
		t.Fatalf("unknown-cost zero-legged tier rejected: %v", err)
	}
	// Known cost: legs may be real figures (zero included = free).
	known := api.PriceTier{ChannelModelID: "m1", CostConfigured: true,
		CostUnitPriceMicrocredits: 500, CostInputTokenPriceMicrocredits: 11}
	if err := g.Validate(known); err != nil {
		t.Fatalf("known-cost tier rejected: %v", err)
	}
	for _, mutate := range []func(*api.PriceTier){
		func(v *api.PriceTier) { v.CostUnitPriceMicrocredits = -1 },
		func(v *api.PriceTier) { v.CostInputTokenPriceMicrocredits = -1 },
		func(v *api.PriceTier) { v.CostOutputTokenPriceMicrocredits = -1 },
		func(v *api.PriceTier) { v.CostCachedTokenPriceMicrocredits = -1 },
		func(v *api.PriceTier) { v.CostCacheWriteTokenPriceMicrocredits = -1 },
	} {
		tier := known
		mutate(&tier)
		if err := g.Validate(tier); !errors.Is(err, api.ErrInvalidPriceTier) {
			t.Fatalf("negative cost leg accepted or wrong error: %v", err)
		}
	}
	// Unknown cost with any nonzero leg is a contradiction: unknown must not be
	// read as free.
	for _, mutate := range []func(*api.PriceTier){
		func(v *api.PriceTier) { v.CostUnitPriceMicrocredits = 1 },
		func(v *api.PriceTier) { v.CostInputTokenPriceMicrocredits = 1 },
		func(v *api.PriceTier) { v.CostOutputTokenPriceMicrocredits = 1 },
		func(v *api.PriceTier) { v.CostCachedTokenPriceMicrocredits = 1 },
		func(v *api.PriceTier) { v.CostCacheWriteTokenPriceMicrocredits = 1 },
	} {
		tier := unknown
		mutate(&tier)
		if err := g.Validate(tier); !errors.Is(err, api.ErrInvalidPriceTier) {
			t.Fatalf("unknown-cost nonzero leg accepted or wrong error: %v", err)
		}
	}
}

func TestNormalize_FixedBillingModeAliasesToFixedRequest(t *testing.T) {
	g, _ := New(Deps{})
	legacy, err := g.Normalize(api.PriceTierSelector{BillingMode: " Fixed "})
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := g.Normalize(api.PriceTierSelector{BillingMode: "fixed_request"})
	if err != nil {
		t.Fatal(err)
	}
	if legacy != canonical {
		t.Fatalf("fixed != fixed_request: %q vs %q", legacy, canonical)
	}
	if !strings.Contains(legacy, `"billing_mode":"fixed_request"`) {
		t.Fatalf("fixed not aliased in key: %q", legacy)
	}
	token, err := g.Normalize(api.PriceTierSelector{BillingMode: "Token"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(token, `"billing_mode":"token"`) {
		t.Fatalf("token spelling altered: %q", token)
	}
}

func TestSelect_SubsetMatchPrefersSpecificityThenVersionThenID(t *testing.T) {
	g, _ := New(Deps{})
	key := func(sel api.PriceTierSelector) string {
		k, err := g.Normalize(sel)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	// A: resolution only. B: resolution + video_seconds, version 1.
	// C: resolution + video_seconds, version 2. D: resolution only, version 9.
	a := api.PriceTier{ID: "a", SelectorKey: key(api.PriceTierSelector{Resolution: "1080p"}), Enabled: true, PriceVersion: 1}
	b := api.PriceTier{ID: "b", SelectorKey: key(api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8}), Enabled: true, PriceVersion: 1}
	c := api.PriceTier{ID: "c", SelectorKey: key(api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8}), Enabled: true, PriceVersion: 2}
	d := api.PriceTier{ID: "d", SelectorKey: key(api.PriceTierSelector{Resolution: "1080p"}), Enabled: true, PriceVersion: 9}
	tiers := []api.PriceTier{a, b, c, d}

	// Request carries an extra billing_mode field: every tier whose declared keys
	// are present in the request and match still qualifies.
	got, err := g.Select(tiers, api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8, BillingMode: "token"})
	if err != nil || got.ID != "c" {
		t.Fatalf("specificity/version winner = %+v err=%v", got, err)
	}
	// Narrower request drops the video_seconds key: only resolution-only tiers qualify;
	// among them the highest version wins (D), not the older resolution-only A.
	got, err = g.Select(tiers, api.PriceTierSelector{Resolution: "1080p"})
	if err != nil || got.ID != "d" {
		t.Fatalf("narrow-request winner = %+v err=%v", got, err)
	}
	// Specificity beats version: a less specific high-version tier must not beat a
	// more specific lower-version tier when the request carries its keys.
	got, err = g.Select([]api.PriceTier{b, d}, api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8})
	if err != nil || got.ID != "b" {
		t.Fatalf("specificity over version = %+v err=%v", got, err)
	}
}

func TestSelect_WildcardAppliesOnlyWhenNoSpecificCandidate(t *testing.T) {
	g, _ := New(Deps{})
	key := func(sel api.PriceTierSelector) string {
		k, err := g.Normalize(sel)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	wildcard := api.PriceTier{ID: "wild", SelectorKey: "{}", Enabled: true, PriceVersion: 1}
	specific := api.PriceTier{ID: "spec", SelectorKey: key(api.PriceTierSelector{Resolution: "720p"}), Enabled: true, PriceVersion: 1}

	// A matching specific tier wins over the wildcard.
	got, err := g.Select([]api.PriceTier{wildcard, specific}, api.PriceTierSelector{Resolution: "720p"})
	if err != nil || got.ID != "spec" {
		t.Fatalf("specific over wildcard = %+v err=%v", got, err)
	}
	// Wildcard is the only candidate for an unmatched selector.
	got, err = g.Select([]api.PriceTier{wildcard, specific}, api.PriceTierSelector{Resolution: "4k"})
	if err != nil || got.ID != "wild" {
		t.Fatalf("wildcard fallback = %+v err=%v", got, err)
	}
	// Without a wildcard, an unmatched selector is an error.
	if _, err := g.Select([]api.PriceTier{specific}, api.PriceTierSelector{Resolution: "4k"}); !errors.Is(err, api.ErrPriceTierNotFound) {
		t.Fatalf("unmatched without wildcard = %v", err)
	}
}

func TestSelect_AttributesAreDeepMatchedAsAWhole(t *testing.T) {
	g, _ := New(Deps{})
	key := func(sel api.PriceTierSelector) string {
		k, err := g.Normalize(sel)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	tier := api.PriceTier{
		ID: "voice", SelectorKey: key(api.PriceTierSelector{
			Resolution: "1080p", Attributes: rawAttributes(map[string]string{"voice": `"nova"`, "lang": `"zh"`}),
		}),
		Enabled: true, PriceVersion: 1,
	}
	wildcard := api.PriceTier{ID: "wild", SelectorKey: "{}", Enabled: true, PriceVersion: 1}

	// Equal attributes deep-match: the whole attributes object is compared, not
	// nested key-by-key.
	got, err := g.Select([]api.PriceTier{tier, wildcard}, api.PriceTierSelector{
		Resolution: "1080p", Attributes: rawAttributes(map[string]string{"voice": `"nova"`, "lang": `"zh"`}),
	})
	if err != nil || got.ID != "voice" {
		t.Fatalf("matching attributes = %+v err=%v", got, err)
	}
	// A different attribute value does not match; the wildcard falls back.
	got, err = g.Select([]api.PriceTier{tier, wildcard}, api.PriceTierSelector{
		Resolution: "1080p", Attributes: rawAttributes(map[string]string{"voice": `"nova"`, "lang": `"en"`}),
	})
	if err != nil || got.ID != "wild" {
		t.Fatalf("mismatched attributes fell back to wildcard = %+v err=%v", got, err)
	}
}
