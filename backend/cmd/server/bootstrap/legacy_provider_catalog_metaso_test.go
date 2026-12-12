package bootstrap

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/providercatalog"
)

func TestMetasoCatalogBuild(t *testing.T) {
	body, err := os.ReadFile("../../../../scripts/provider-catalog/catalog.json")
	if err != nil {
		t.Fatal(err)
	}
	catalog, warnings, err := providercatalog.Parse(body, providercatalog.DefaultLogoBase)
	if err != nil || len(warnings) > 0 || len(catalog.Providers) != 1 {
		t.Fatalf("parse: %v, %v", err, warnings)
	}
	svc, _ := newChannelModelTestService(t)
	entry := catalog.Providers[0].Models[0]
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body)
	}))
	defer server.Close()
	// Freeze inside the checked-in promotion window, then exercise the real
	// catalog owner and reload its full persistence rows (including tier costs).
	now := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	injectStep16CatalogTestRuntime(t, svc, providercatalog.NewSourceForTest(server.URL, providercatalog.DefaultLogoBase, server.Client(), "", func() time.Time { return now }))
	channel, err := svc.InstallProviderCatalog(context.Background(), &model.User{ID: "admin", Role: model.UserRoleAdmin}, catalog.Providers[0].ID, providercatalog.InstallRequest{
		APIKey: "catalog-test-key", MarkupPercent: 30, Models: []providercatalog.InstallModel{{ModelKey: entry.ModelKey}},
	})
	if err != nil {
		t.Fatal(err)
	}
	items, err := svc.repo.ChannelModels(channel.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("installed models = %d, want 1", len(items))
	}
	item := items[0]
	tiers := item.PriceTiers
	if item.ChannelLabel != "MiniMax-H3" || len(item.Tags) != 2 || item.Icon != "minimax" {
		t.Fatalf("metadata: %#v", item)
	}
	if len(tiers) != 3 {
		t.Fatalf("tiers: %d", len(tiers))
	}
	for i, cost := range []int64{75000, 90000, 180000} {
		if tiers[i].CostPricing.UnitPriceMicrocredits != cost || tiers[i].BillingMode != "per_second" {
			t.Fatalf("tier: %#v", tiers[i])
		}
	}
}
