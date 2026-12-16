package pricingtier

import (
	"errors"
	"testing"

	"bashart/backend/capability/channeladmin/api"
)

func TestNormalize_IsCanonicalAndOrderIndependent(t *testing.T) {
	g, _ := New(Deps{})
	a := api.PriceTierSelector{Resolution: " 1080P ", VideoSeconds: 8, ProviderModelKey: " veo ", BillingMode: "token",
		Attributes: map[string]any{"b": 2, "a": 1}}
	b := api.PriceTierSelector{Resolution: "1080p", VideoSeconds: 8, ProviderModelKey: "veo", BillingMode: "token",
		Attributes: map[string]any{"a": 1, "b": 2}}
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
