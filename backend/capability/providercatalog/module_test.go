package providercatalog_test

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/providercatalog"
	"bashart/backend/capability/providercatalog/api"
	"bashart/backend/capability/providercatalog/api/contracttest"
)

func TestConstructorContract(t *testing.T) {
	contracttest.Run(t, providercatalog.New)
}

func TestView_ProvenanceNeverForgesLive(t *testing.T) {
	deps, bundle := contracttest.NewDeps()
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	view, err := mod.View(context.Background())
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if view.Source != providercatalog.SourceLive || view.UpdatedAt != "2026-12-24T00:00:00Z" {
		t.Fatalf("first View source=%q updated_at=%q, want live", view.Source, view.UpdatedAt)
	}
	if len(view.Providers) != 1 || view.Providers[0].ID != "alpha" || view.Providers[0].InstalledCount != 2 {
		t.Fatalf("providers = %+v, want only active alpha with 2 installed", view.Providers)
	}
	model := view.Providers[0].Models[0]
	if !model.Supported || model.ModelKey != "alpha/chat" || model.PriceTiers[0].CostOutputMicrocredits != 6_000_000 {
		t.Fatalf("model = %+v", model)
	}
	if view.Providers[0].Models[1].Supported || view.Providers[0].Models[1].UnsupportedReason == "" {
		t.Fatalf("unsupported model must carry a reason: %+v", view.Providers[0].Models[1])
	}
	if len(bundle.Catalog.Calls) != 1 {
		t.Fatalf("catalog fetches = %d, want 1", len(bundle.Catalog.Calls))
	}
	// Fresh cache: no request, and source must be cache, not live.
	view, err = mod.View(context.Background())
	if err != nil || view.Source != providercatalog.SourceCache || len(bundle.Catalog.Calls) != 1 {
		t.Fatalf("cached View = (%+v, %v), fetches=%d", view, err, len(bundle.Catalog.Calls))
	}
	// Refresh forces a fetch and reports live only on success.
	view, err = mod.Refresh(context.Background())
	if err != nil || view.Source != providercatalog.SourceLive || len(bundle.Catalog.Calls) != 2 {
		t.Fatalf("Refresh = (%+v, %v), fetches=%d", view, err, len(bundle.Catalog.Calls))
	}
	// Failed refresh with a valid snapshot degrades to cache, never live.
	bundle.Catalog.Err = errors.New("upstream down")
	view, err = mod.Refresh(context.Background())
	if err != nil || view.Source != providercatalog.SourceCache || view.Notice == "" || len(view.Providers) != 1 {
		t.Fatalf("failed Refresh = (%+v, %v), want cache with notice", view, err)
	}
}

func TestView_UnavailableDisabledAndNilPortsFailClosed(t *testing.T) {
	// No snapshot and fetch failure => unavailable.
	deps, bundle := contracttest.NewDeps()
	bundle.Catalog.Err = errors.New("network down")
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	view, err := mod.View(context.Background())
	if err != nil || view.Source != providercatalog.SourceUnavailable || len(view.Providers) != 0 {
		t.Fatalf("View unavailable = (%+v, %v)", view, err)
	}
	if _, err := mod.Refresh(context.Background()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("Refresh with no snapshot = %v, want ErrUnavailable", err)
	}

	// Disabled never calls the catalog source.
	deps, bundle = contracttest.NewDeps()
	deps.Disabled = true
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	view, err = mod.View(context.Background())
	if err != nil || view.Source != providercatalog.SourceDisabled || len(bundle.Catalog.Calls) != 0 {
		t.Fatalf("disabled View = (%+v, %v), fetches=%d", view, err, len(bundle.Catalog.Calls))
	}

	// Missing installed counter fails closed instead of reporting 0.
	deps, _ = contracttest.NewDeps()
	deps.Installed = nil
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := mod.View(context.Background()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("View with nil Installed = %v, want ErrUnavailable", err)
	}
}

func TestVerify_StatusAndErrorClassification(t *testing.T) {
	deps, bundle := contracttest.NewDeps()
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	if _, err := mod.Verify(ctx, "alpha", api.VerifyRequest{APIKey: "  "}); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("empty key = %v, want ErrInvalidInput", err)
	}
	if _, err := mod.Verify(ctx, "unknown", api.VerifyRequest{APIKey: "sk-1"}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown provider = %v, want ErrNotFound", err)
	}
	result, err := mod.Verify(ctx, "alpha", api.VerifyRequest{APIKey: "sk-1"})
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	if result.UpstreamModelCount != 3 || len(result.AvailableModels) != 2 || len(result.MissingModels) != 0 {
		t.Fatalf("Verify result = %+v", result)
	}
	if bundle.Upstream.Calls[0] != "https://api.alpha.example.com/v1|sk-1" {
		t.Fatalf("upstream call = %v", bundle.Upstream.Calls)
	}
	bundle.Upstream.Models = []string{"alpha-chat-v1"}
	result, err = mod.Verify(ctx, "alpha", api.VerifyRequest{APIKey: "sk-1"})
	if err != nil || len(result.AvailableModels) != 1 || len(result.MissingModels) != 1 || result.MissingModels[0] != "alpha/image" {
		t.Fatalf("partial Verify = (%+v, %v)", result, err)
	}
	bundle.Upstream.Err = api.ErrInvalidCredentials
	if _, err := mod.Verify(ctx, "alpha", api.VerifyRequest{APIKey: "bad"}); !errors.Is(err, api.ErrInvalidCredentials) {
		t.Fatalf("bad credentials = %v, want ErrInvalidCredentials", err)
	}
	bundle.Upstream.Err = errors.New("dial failure")
	if _, err := mod.Verify(ctx, "alpha", api.VerifyRequest{APIKey: "sk-1"}); !errors.Is(err, api.ErrUpstreamUnavailable) {
		t.Fatalf("upstream transport = %v, want ErrUpstreamUnavailable", err)
	}
	deps.Upstream = nil
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := mod.Verify(ctx, "alpha", api.VerifyRequest{APIKey: "sk-1"}); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("nil Upstream = %v, want ErrUnavailable", err)
	}
}

func TestInstall_StatusSalePricesAndErrorClassification(t *testing.T) {
	deps, bundle := contracttest.NewDeps()
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx := context.Background()
	override := 20.0
	valid := api.InstallRequest{
		Name: "My Alpha", APIKey: "sk-1", MarkupPercent: 10,
		Models:  []api.InstallModel{{ModelKey: "alpha/chat", MarkupPercent: &override}},
		Enabled: true,
	}
	res, err := mod.Install(ctx, "admin-1", "alpha", valid)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if res.ChannelID != "CHANNEL-1" || res.InstalledModelCount != 1 || res.ChannelName != "Alpha Cloud" {
		t.Fatalf("Install result = %+v", res)
	}
	req := bundle.Installer.Last
	if req.Actor != "admin-1" || req.ProviderID != "alpha" || req.Name != "My Alpha" ||
		req.BaseURL != "https://api.alpha.example.com/v1" || req.APIKey != "sk-1" || !req.Enabled || len(req.Models) != 1 {
		t.Fatalf("install command = %+v", req)
	}
	// 2 CNY input = 2_000_000 microcredits; 20% markup => 2_400_000.
	if got := req.Models[0].PriceTiers[0].Sale.Input; got != 2_400_000 {
		t.Fatalf("sale input = %d, want 2400000", got)
	}
	if got := req.Models[0].PriceTiers[0].Cost.Output; got != 6_000_000 {
		t.Fatalf("cost output = %d, want 6000000", got)
	}
	// 0.25 CNY cache-write = 250_000 microcredits; 20% markup => 300_000.
	if got := req.Models[0].PriceTiers[0].Cost.CacheWrite; got != 250_000 {
		t.Fatalf("cost cacheWrite = %d, want 250000", got)
	}
	if got := req.Models[0].PriceTiers[0].Sale.CacheWrite; got != 300_000 {
		t.Fatalf("sale cacheWrite = %d, want 300000", got)
	}
	// Empty name falls back to the provider's display name.
	fallback := valid
	fallback.Name = ""
	if _, err := mod.Install(ctx, "admin-1", "alpha", fallback); err != nil {
		t.Fatalf("Install with empty name: %v", err)
	}
	if bundle.Installer.Last.Name != "Alpha Cloud" {
		t.Fatalf("fallback name = %q, want Alpha Cloud", bundle.Installer.Last.Name)
	}
	bundle.Installer.Result = api.ChannelInstallResult{ChannelID: "CHANNEL-1", ChannelName: "Alpha Cloud", InstalledModelCount: 1}

	badCases := []struct {
		name string
		req  api.InstallRequest
	}{
		{"empty key", api.InstallRequest{MarkupPercent: 10, Models: valid.Models}},
		{"invalid markup", api.InstallRequest{APIKey: "sk-1", MarkupPercent: 1001, Models: valid.Models}},
		{"no models", api.InstallRequest{APIKey: "sk-1", MarkupPercent: 10}},
		{"unknown model", api.InstallRequest{APIKey: "sk-1", MarkupPercent: 10, Models: []api.InstallModel{{ModelKey: "nope"}}}},
	}
	for _, tc := range badCases {
		if _, err := mod.Install(ctx, "admin-1", "alpha", tc.req); !errors.Is(err, api.ErrInvalidInput) {
			t.Errorf("%s: got %v, want ErrInvalidInput", tc.name, err)
		}
	}
	if _, err := mod.Install(ctx, "admin-1", "expired", valid); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("expired provider = %v, want ErrNotFound", err)
	}
	bundle.Installer.Err = api.ErrConflict
	if _, err := mod.Install(ctx, "admin-1", "alpha", valid); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("conflict = %v, want ErrConflict", err)
	}
	bundle.Installer.Err = errors.New("db down")
	if _, err := mod.Install(ctx, "admin-1", "alpha", valid); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("installer failure = %v, want ErrUnavailable", err)
	}
	bundle.Installer.Err = nil
	bundle.Installer.Result = api.ChannelInstallResult{}
	if _, err := mod.Install(ctx, "admin-1", "alpha", valid); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("empty channel id = %v, want ErrUnavailable", err)
	}
	deps.Installer = nil
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := mod.Install(ctx, "admin-1", "alpha", valid); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("nil Installer = %v, want ErrUnavailable", err)
	}
}

func TestNew_DisabledAllowsEmptyURLWithoutEgress(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	deps.CatalogURL = ""
	deps.Disabled = false
	if _, err := providercatalog.New(deps); err == nil {
		t.Fatal("enabled catalog without CatalogURL must fail construction")
	}
	deps.Disabled = true
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("disabled catalog without URL: %v", err)
	}
	view, err := mod.View(context.Background())
	if err != nil {
		t.Fatalf("View: %v", err)
	}
	if view.Source != api.SourceDisabled || len(view.Providers) != 0 {
		t.Fatalf("disabled view = %+v, want source=disabled and empty providers", view)
	}
	view, err = mod.Refresh(context.Background())
	if err != nil || view.Source != api.SourceDisabled {
		t.Fatalf("disabled Refresh = (%+v, %v), want source=disabled", view, err)
	}
}

func TestInstall_RejectsDuplicateUnsupportedAndInvalidOverride(t *testing.T) {
	ctx := context.Background()
	good := func(models []api.InstallModel) api.InstallRequest {
		return api.InstallRequest{
			Name: "My Alpha", APIKey: "sk-1", MarkupPercent: 10, Models: models, Enabled: true,
		}
	}

	// Duplicate model_key must be rejected instead of installed twice.
	deps, _ := contracttest.NewDeps()
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	dup := good([]api.InstallModel{{ModelKey: "alpha/chat"}, {ModelKey: "alpha/chat"}})
	if _, err := mod.Install(ctx, "admin-1", "alpha", dup); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("duplicate model_key = %v, want ErrInvalidInput", err)
	}

	// Unsupported protocol model must be rejected before reaching the installer.
	deps, _ = contracttest.NewDeps()
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	unsupported := good([]api.InstallModel{{ModelKey: "alpha/image"}})
	if _, err := mod.Install(ctx, "admin-1", "alpha", unsupported); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("unsupported model = %v, want ErrInvalidInput", err)
	}

	// Out-of-range per-model markup override must be rejected.
	badOverride := 1001.0
	deps, _ = contracttest.NewDeps()
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	invalid := good([]api.InstallModel{{ModelKey: "alpha/chat", MarkupPercent: &badOverride}})
	if _, err := mod.Install(ctx, "admin-1", "alpha", invalid); !errors.Is(err, api.ErrInvalidInput) {
		t.Fatalf("invalid override markup = %v, want ErrInvalidInput", err)
	}
}

func TestInstall_CachedSaleLegAndNilProtocolPortFailClosed(t *testing.T) {
	deps, bundle := contracttest.NewDeps()
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	override := 20.0
	req := api.InstallRequest{
		Name: "My Alpha", APIKey: "sk-1", MarkupPercent: 10,
		Models:  []api.InstallModel{{ModelKey: "alpha/chat", MarkupPercent: &override}},
		Enabled: true,
	}
	out, err := mod.Install(context.Background(), "admin-1", "alpha", req)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if out.InstalledModelCount != 1 {
		t.Fatalf("installed count = %d", out.InstalledModelCount)
	}
	// 0.5 CNY cached = 500_000 microcredits; 20% markup ceil = 600_000.
	if got := bundle.Installer.Last.Models[0].PriceTiers[0].Sale.Cached; got != 600_000 {
		t.Fatalf("sale cached = %d, want 600000", got)
	}

	// Missing protocol support port fails closed on Install instead of synthesizing.
	deps.Protocols = nil
	mod, err = providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := mod.Install(context.Background(), "admin-1", "alpha", req); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("Install with nil Protocols = %v, want ErrUnavailable", err)
	}
}

func TestView_NilProtocolPortFailsClosed(t *testing.T) {
	deps, _ := contracttest.NewDeps()
	deps.Protocols = nil
	mod, err := providercatalog.New(deps)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := mod.View(context.Background()); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("View with nil Protocols = %v, want ErrUnavailable", err)
	}
}
