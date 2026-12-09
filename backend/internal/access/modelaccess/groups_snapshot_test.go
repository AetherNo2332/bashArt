package modelaccess

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestSelectionSnapshotKeepsChannelsAndLegacyPricing(t *testing.T) {
	channels := []string{"allowed"}
	group := model.UserGroup{Code: "snapshot", RatioBasisPoints: 12_000, PointsPerUSD: DefaultPointsPerUSDSeed, PointsPerCNY: DefaultPointsPerCNYSeed, ModelOverridesJSON: `[{"modelKey":"m","ratioBasisPoints":90000}]`}
	snapshot := SelectionSnapshotAccess("user", group, false, channels)
	channels[0] = "different"
	if !snapshot.AllowsChannel("allowed") || snapshot.AllowsChannel("different") {
		t.Fatal("selection channels did not retain the transaction snapshot")
	}
	if err := snapshot.RequireChannel("denied"); err == nil {
		t.Fatal("selection allowed a channel outside its snapshot")
	}
	pricing, err := snapshot.Pricing(model.PriceCurrencyCredits, "m")
	if err != nil {
		t.Fatal(err)
	}
	admin := SelectionSnapshotAccess("user", group, true, nil)
	adminPricing, err := admin.Pricing(model.PriceCurrencyCredits, "m")
	if err != nil {
		t.Fatal(err)
	}
	if !admin.AllowsChannel("any") || pricing != adminPricing {
		t.Fatal("admin visibility changed snapshot pricing")
	}
	plain := SelectionSnapshotAccess("user", model.UserGroup{Code: group.Code, RatioBasisPoints: group.RatioBasisPoints, PointsPerUSD: group.PointsPerUSD, PointsPerCNY: group.PointsPerCNY}, false, []string{"allowed"})
	want, err := plain.Pricing(model.PriceCurrencyCredits, "m")
	if err != nil || pricing != want {
		t.Fatalf("legacy selection unexpectedly applied model override: %#v %#v %v", pricing, want, err)
	}
}
