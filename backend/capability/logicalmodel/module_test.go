package logicalmodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/api/contracttest"
)

func bundle(m *Module) contracttest.Bundle {
	return contracttest.Bundle{Directory: m, Admin: m, Router: m, Groups: m, Rules: m, Attempts: m}
}

func TestLogicalModelContractThroughModule(t *testing.T) {
	contracttest.Run(t, New, bundle)
}

func TestNewRejectsMissingPorts(t *testing.T) {
	deps := contracttest.NewMemory().Deps()
	deps.Store = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil store accepted")
	}
	deps = contracttest.NewMemory().Deps()
	deps.Audit = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil audit accepted")
	}
	deps = contracttest.NewMemory().Deps()
	deps.Channels = nil
	if _, err := New(deps); err == nil {
		t.Fatal("nil channels port accepted")
	}
}

var _ api.Groups = (*Module)(nil)
var _ api.GroupRules = (*Module)(nil)

func TestLogicalModelWriteActorIsCheckedBeforeStore(t *testing.T) {
	memory := contracttest.NewMemory()
	store := &contracttest.RecordingStore{Store: memory}
	deps := memory.Deps()
	deps.Store = store
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := module.UpdateModel(ctx, "", api.LogicalModel{ID: "m1", Code: "x", Name: "X", Capability: "video"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("update model empty actor = %v", err)
	}
	if err := module.ArchiveModel(ctx, "", "m1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("archive empty actor = %v", err)
	}
	if _, err := module.PublishRevision(ctx, "", "m1", json.RawMessage(`{}`), json.RawMessage(`{}`)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("publish empty actor = %v", err)
	}
	if _, err := module.SaveRoute(ctx, "", api.Route{LogicalModelRevisionID: "r1", ChannelModelID: "cm1", Weight: 1}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("save route empty actor = %v", err)
	}
	if err := module.DeleteRoute(ctx, "", "r1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("delete route empty actor = %v", err)
	}
	if _, err := module.SavePriceSKU(ctx, "", api.PriceSKU{LogicalModelRevisionID: "r1", Code: "base"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("save sku empty actor = %v", err)
	}
	if err := module.DeletePriceSKU(ctx, "", "s1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("delete sku empty actor = %v", err)
	}
	if _, err := module.Create(ctx, "", api.UserGroup{Code: "x", Name: "X", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverrides: []api.GroupOverride{}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("create group empty actor = %v", err)
	}
	if _, err := module.Update(ctx, "", api.UserGroup{ID: "g1", Code: "x", Name: "X", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverrides: []api.GroupOverride{}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("update group empty actor = %v", err)
	}
	if err := module.Delete(ctx, "", "g1"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("delete group empty actor = %v", err)
	}
	if _, err := module.UpdateChannels(ctx, "", "g1", nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("update channels empty actor = %v", err)
	}
	if store.Calls() != 0 {
		t.Fatalf("store was called %d times before rejecting an empty actor", store.Calls())
	}
}

func TestLogicalModelSentinelChecksUseErrorsIs(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	wrapped := contracttest.FaultStore{Store: memory, WrapModelNotFound: true, WrapGroupNotFound: true}
	deps := memory.Deps()
	deps.Store = wrapped
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}

	// Wrapped ErrNotFound from ModelByCode is absence, not a lookup failure.
	created, err := module.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "video-x", Name: "Video X", Capability: "video", Enabled: true,
	})
	if err != nil {
		t.Fatalf("create model with wrapped ErrNotFound lookup: %v", err)
	}
	created.Name, created.Code = "Video Y", "video-y"
	if _, err := module.UpdateModel(ctx, "admin", created); err != nil {
		t.Fatalf("update model with wrapped ErrNotFound lookup: %v", err)
	}

	// Wrapped ErrGroupNotFound from Group lookup means the code is free.
	if _, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "vip", Name: "VIP", RatioBasisPoints: 15000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: true, ModelOverrides: []api.GroupOverride{},
	}); err != nil {
		t.Fatalf("create group with wrapped ErrGroupNotFound lookup: %v", err)
	}

	// Policy normalizes a wrapped group-not-found to the exact sentinel.
	empty := contracttest.FaultStore{Store: contracttest.NewMemory(), WrapGroupNotFound: true}
	emptyDeps := contracttest.NewMemory().Deps()
	emptyDeps.Store = empty
	emptyModule, err := New(emptyDeps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := emptyModule.Policy(ctx, "vip"); err != api.ErrGroupNotFound {
		t.Fatalf("policy group lookup = %v, want normalized api.ErrGroupNotFound", err)
	}

	// A non-NotFound read failure is still propagated.
	readErr := errors.New("model lookup failed")
	failingDeps := memory.Deps()
	failingDeps.Store = contracttest.FaultStore{Store: memory, ModelByCodeErr: readErr}
	failing, err := New(failingDeps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := failing.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "other", Name: "Other", Capability: "video", Enabled: true,
	}); !errors.Is(err, readErr) {
		t.Fatalf("create model lookup failure = %v, want propagated error", err)
	}
}

type failingChannels struct{ err error }

func (c failingChannels) ChannelAccess(context.Context, string) (api.ChannelAccess, error) {
	return api.ChannelAccess{}, c.err
}

func newSaveRouteFixture(t *testing.T, spec, actual json.RawMessage) (*contracttest.Memory, *Module, api.Revision) {
	t.Helper()
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{Code: "video-x", Name: "Video X", Capability: "video", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	rev, err := module.PublishRevision(ctx, "admin", model.ID, spec, json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(actual) == 0 {
		memory.BindChannelModel("cm-1", "ch-1", true, true)
	} else {
		memory.BindChannelModel("cm-1", "ch-1", true, true, actual)
	}
	return memory, module, rev
}

func saveTestRoute(revID string) api.Route {
	return api.Route{LogicalModelRevisionID: revID, ChannelModelID: "cm-1", Enabled: true, Priority: 5, Weight: 100}
}

func TestSaveRoute_CapabilityMismatchRejected(t *testing.T) {
	ctx := context.Background()
	const spec = `{"version":1,"capability":"video","resolutions":[{"name":"1080p","width":1920,"height":1080}]}`
	const actual = `{"version":1,"capability":"video","resolutions":[{"name":"720p","width":1280,"height":720}]}`
	memory, module, rev := newSaveRouteFixture(t, json.RawMessage(spec), json.RawMessage(actual))
	auditsBefore := memory.Audits()

	_, err := module.SaveRoute(ctx, "admin", saveTestRoute(rev.ID))
	if !errors.Is(err, api.ErrCapabilityMismatch) {
		t.Fatalf("save route with insufficient channel capability = %v, want ErrCapabilityMismatch", err)
	}
	// No store write and no success audit: Routes and audit count stay unchanged.
	routes, err := memory.Routes(ctx, rev.ID)
	if err != nil || len(routes) != 0 {
		t.Fatalf("routes after rejected binding = %+v err=%v", routes, err)
	}
	if memory.Audits() != auditsBefore {
		t.Fatalf("success audit recorded for rejected binding: before=%d after=%d", auditsBefore, memory.Audits())
	}
}

func TestSaveRoute_CapabilityCoveredAllowed(t *testing.T) {
	ctx := context.Background()
	const spec = `{"version":1,"capability":"video","resolutions":[{"name":"1080p","width":1920,"height":1080}]}`
	const actual = `{"version":1,"capability":"video","resolutions":[{"name":"720p","width":1280,"height":720},{"name":"1080p","width":1920,"height":1080}]}`
	memory, module, rev := newSaveRouteFixture(t, json.RawMessage(spec), json.RawMessage(actual))

	saved, err := module.SaveRoute(ctx, "admin", saveTestRoute(rev.ID))
	if err != nil {
		t.Fatalf("save covered route: %v", err)
	}
	routes, err := memory.Routes(ctx, rev.ID)
	if err != nil || saved.ID == "" || len(routes) != 1 || routes[0].ID != saved.ID {
		t.Fatalf("saved route = %+v, routes = %+v err=%v", saved, routes, err)
	}
}

func TestSaveRoute_EmptySpecAllowed(t *testing.T) {
	ctx := context.Background()
	// INV-6: empty promise is unconstrained and must not be blocked by an
	// empty actual capability fact.
	memory, module, rev := newSaveRouteFixture(t, json.RawMessage(`{"version":1,"capability":"video"}`), nil)

	if _, err := module.SaveRoute(ctx, "admin", saveTestRoute(rev.ID)); err != nil {
		t.Fatalf("save route with empty spec: %v", err)
	}
	routes, _ := memory.Routes(ctx, rev.ID)
	if len(routes) != 1 {
		t.Fatalf("routes = %+v, want 1", routes)
	}
}

func TestSaveRoute_ChannelReadFailurePropagated(t *testing.T) {
	_, module, rev := newSaveRouteFixture(t, json.RawMessage(`{"version":1,"capability":"video","resolutions":[{"name":"1080p","width":1920,"height":1080}]}`), nil)
	readErr := errors.New("channel read failed")
	module.channels = failingChannels{err: readErr}

	if _, err := module.SaveRoute(context.Background(), "admin", saveTestRoute(rev.ID)); !errors.Is(err, readErr) {
		t.Fatalf("channel read failure = %v, want propagated error", err)
	}
}

func TestGroupCodeIsImmutableAfterCreate(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	group, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "vip", Name: "VIP", RatioBasisPoints: 15000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: true, BadgeLabel: "VIP", BadgeStyle: api.BadgeStyleVIP, SortOrder: 3,
		ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}},
	})
	if err != nil {
		t.Fatalf("create group: %v", err)
	}

	renamed := group
	renamed.Code = "vip2"
	renamed.Name = "Renamed"
	if _, err := module.Update(ctx, "admin", renamed); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("changing group code = %v, want api.ErrInvalid", err)
	}
	missingCode := group
	missingCode.Code = ""
	if _, err := module.Update(ctx, "admin", missingCode); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty group code = %v, want api.ErrInvalid", err)
	}
	stored, err := module.Group(ctx, "vip")
	if err != nil || stored.Code != "vip" || stored.Name != "VIP" {
		t.Fatalf("group after rejected update = %+v err=%v", stored, err)
	}

	saved, err := module.Update(ctx, "admin", group)
	if err != nil {
		t.Fatalf("same-code update: %v", err)
	}
	if saved.Code != "vip" || saved.BadgeLabel != "VIP" || saved.BadgeStyle != api.BadgeStyleVIP ||
		saved.SortOrder != 3 || !reflect.DeepEqual(saved.ModelOverrides, group.ModelOverrides) {
		t.Fatalf("saved group lost fields: %+v", saved)
	}

	if _, err := module.UpdateChannels(ctx, "admin", group.ID, []string{"ch-1", "ch-2"}); err != nil {
		t.Fatalf("update channels: %v", err)
	}
	channels, err := module.GroupChannels(ctx, group.ID)
	if err != nil || len(channels) != 2 || channels[0] != "ch-1" || channels[1] != "ch-2" {
		t.Fatalf("group channels = %v err=%v", channels, err)
	}
	if _, err := module.GroupChannels(ctx, ""); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty group id = %v, want api.ErrInvalid", err)
	}
}

func TestGroupBadgeStyleVocabulary(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}

	// An unknown badge style is rejected and never persisted.
	_, err = module.Create(ctx, "admin", api.UserGroup{
		Code: "solid", Name: "Solid", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, BadgeStyle: "solid", ModelOverrides: []api.GroupOverride{},
	})
	if !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("create with unknown badge_style = %v, want ErrInvalid", err)
	}
	if _, err := memory.Group(ctx, "solid"); !errors.Is(err, api.ErrGroupNotFound) {
		t.Fatalf("rejected group was persisted: %v", err)
	}

	// An empty badge style normalizes to none on create.
	empty, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "plain", Name: "Plain", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{},
	})
	if err != nil {
		t.Fatalf("create with empty badge_style: %v", err)
	}
	if empty.BadgeStyle != api.BadgeStyleNone {
		t.Fatalf("empty badge_style = %q, want %q", empty.BadgeStyle, api.BadgeStyleNone)
	}
	got, err := module.Group(ctx, "plain")
	if err != nil || got.BadgeStyle != api.BadgeStyleNone {
		t.Fatalf("read back = %+v err=%v", got, err)
	}

	// An unknown badge style on update is rejected; the stored row keeps its prior style.
	stored, err := module.Group(ctx, "plain")
	if err != nil {
		t.Fatal(err)
	}
	bad := stored
	bad.BadgeStyle = "solid"
	if _, err := module.Update(ctx, "admin", bad); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("update with unknown badge_style = %v, want ErrInvalid", err)
	}
	persisted, err := module.Group(ctx, "plain")
	if err != nil || persisted.BadgeStyle != api.BadgeStyleNone {
		t.Fatalf("row after rejected update = %+v err=%v", persisted, err)
	}

	// An empty badge style on update normalizes to none.
	cleared := stored
	cleared.BadgeStyle = ""
	updated, err := module.Update(ctx, "admin", cleared)
	if err != nil {
		t.Fatalf("update with empty badge_style: %v", err)
	}
	if updated.BadgeStyle != api.BadgeStyleNone {
		t.Fatalf("updated empty badge_style = %q, want %q", updated.BadgeStyle, api.BadgeStyleNone)
	}
}

func TestModuleSimulateAndAdminModelsShareRoutingFacts(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	channelSpec := `{"version":1,"capability":"video","operations":["text_to_video"]}`
	memory.BindChannelModel("cm-ok", "ch-1", true, true, json.RawMessage(channelSpec))
	memory.BindChannelModel("cm-conflict", "ch-2", true, true, json.RawMessage(`{"version":1,"capability":"video","operations":["reference_to_video"]}`))
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default",
		RatioBasisPoints: 10000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "video-x", Name: "Video X", Capability: "video", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	revision, err := module.PublishRevision(ctx, "admin", model.ID, json.RawMessage(channelSpec), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.SaveRoute(ctx, "admin", api.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: "cm-ok", Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatal(err)
	}
	// Post-publication channel capability shrink: the publish-time guard cannot
	// bind this route, so write the stored row directly to exercise routing-time
	// capability-source conflict classification.
	if _, err := memory.SaveRoute(ctx, api.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: "cm-conflict", Enabled: true, Priority: 5, Weight: 50,
	}); err != nil {
		t.Fatal(err)
	}

	auditsBefore := memory.Audits()
	result, err := module.Simulate(ctx, "admin", model.ID, api.SimulationIntent{
		Capability: "video", Operation: "text_to_video", Input: map[string]int{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.ProductMatch || result.SelectedRouteID == "" || result.ErrorCategory != "" || len(result.Candidates) != 2 {
		t.Fatalf("simulate result = %+v", result)
	}
	if memory.Audits() != auditsBefore+1 {
		t.Fatalf("audit count = %d, want %d", memory.Audits(), auditsBefore+1)
	}

	miss, err := module.Simulate(ctx, "admin", model.ID, api.SimulationIntent{
		Capability: "video", Operation: "reference_to_video",
	})
	if err != nil {
		t.Fatal(err)
	}
	if miss.ErrorCategory != api.AvailabilityIntentUnsupported || miss.SelectedRouteID != "" {
		t.Fatalf("miss simulation = %+v", miss)
	}

	if _, err := module.Simulate(ctx, "admin", "ghost", api.SimulationIntent{
		Capability: "video", Operation: "text_to_video",
	}); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing model = %v, want ErrNotFound", err)
	}
	if _, err := module.Simulate(ctx, "", model.ID, api.SimulationIntent{
		Capability: "video", Operation: "text_to_video",
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty actor = %v, want ErrInvalid", err)
	}
	if _, err := module.Simulate(ctx, "admin", model.ID, api.SimulationIntent{
		Capability: "unknown", Operation: "text_to_video",
	}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("invalid capability = %v, want ErrInvalid", err)
	}

	views, err := module.AdminModels(ctx)
	if err != nil || len(views) != 1 {
		t.Fatalf("admin models = %+v err=%v", views, err)
	}
	view := views[0]
	if !view.RouteAvailable || view.RouteError != "" || len(view.Routes) != 2 {
		t.Fatalf("admin projection = %+v", view)
	}
	if view.Code != "video-x" || view.Name != "Video X" || !view.Enabled {
		t.Fatalf("projection lost base fields: %+v", view)
	}
	conflicts := 0
	for _, r := range view.Routes {
		if r.CapabilityConflict {
			conflicts++
		}
	}
	if conflicts != 1 {
		t.Fatalf("expected one capability conflict route, got %d in %+v", conflicts, view.Routes)
	}
}

func TestAdminModelDetailReusesSharedProjection(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	channelSpec := `{"version":1,"capability":"video","operations":["text_to_video"]}`
	memory.BindChannelModel("cm-ok", "ch-1", true, true, json.RawMessage(channelSpec))
	memory.BindChannelModel("cm-conflict", "ch-2", true, true, json.RawMessage(`{"version":1,"capability":"video","operations":["reference_to_video"]}`))
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default",
		RatioBasisPoints: 10000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "video-x", Name: "Video X", Capability: "video", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	revision, err := module.PublishRevision(ctx, "admin", model.ID, json.RawMessage(channelSpec), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.SaveRoute(ctx, "admin", api.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: "cm-ok", Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatal(err)
	}
	// Post-publication channel capability shrink: bind the stored row directly so
	// routing-time capability-source conflict classification is exercised.
	if _, err := memory.SaveRoute(ctx, api.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: "cm-conflict", Enabled: true, Priority: 5, Weight: 50,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := module.SavePriceSKU(ctx, "admin", api.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "basic", Enabled: true,
	}); err != nil {
		t.Fatal(err)
	}

	detail, err := module.AdminModelDetail(ctx, model.ID)
	if err != nil {
		t.Fatal(err)
	}

	// Detail availability facts must match the list projection field-for-field:
	// both come from the same simulation.Project pass.
	views, err := module.AdminModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var view api.AdminModelView
	for _, candidate := range views {
		if candidate.ID == model.ID {
			view = candidate
		}
	}
	if view.ID == "" {
		t.Fatalf("list view missing for %s: %+v", model.ID, views)
	}
	if detail.RouteAvailable != view.RouteAvailable || detail.RouteError != view.RouteError ||
		detail.CapabilitySourceError != view.CapabilitySourceError || len(detail.Routes) != len(view.Routes) {
		t.Fatalf("detail = %+v, list view = %+v", detail, view)
	}
	for i, route := range detail.Routes {
		if route != view.Routes[i] {
			t.Fatalf("route[%d] detail=%+v list=%+v", i, route, view.Routes[i])
		}
	}

	// Editor prefill facts survive the projection.
	if detail.Model.ID != model.ID || detail.Revision == nil || detail.Revision.ID != revision.ID {
		t.Fatalf("prefill model/revision = %+v", detail)
	}
	if len(detail.PriceSKUs) != 1 || detail.PriceSKUs[0].Code != "basic" {
		t.Fatalf("price skus = %+v", detail.PriceSKUs)
	}

	// A model without an active revision keeps empty array semantics and the
	// no-revision classification.
	bare, err := module.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "bare", Name: "Bare", Capability: "video", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	empty, err := module.AdminModelDetail(ctx, bare.ID)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Revision != nil || empty.Routes == nil || len(empty.Routes) != 0 ||
		empty.PriceSKUs == nil || len(empty.PriceSKUs) != 0 {
		t.Fatalf("empty detail = %+v", empty)
	}
	if empty.RouteAvailable || empty.RouteError != api.AvailabilityNoRevision ||
		empty.CapabilitySourceError != api.AvailabilityNoRevision {
		t.Fatalf("empty projection = %+v", empty)
	}

	if _, err := module.AdminModelDetail(ctx, "ghost"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing model = %v, want ErrNotFound", err)
	}
}

func TestAdminModelsProjectsSpecAndModelFields(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "video-x", Name: "Video X", Icon: "🎬", Description: "Short drama clip",
		Capability: "video", Enabled: true, SortOrder: 3, UnitPriceMicrocredits: 42_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	const spec = `{"capability":"video","operations":["text_to_video"]}`
	rev, err := module.PublishRevision(ctx, "admin", model.ID, json.RawMessage(spec), json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}

	views, err := module.AdminModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 {
		t.Fatalf("admin models = %+v", views)
	}
	view := views[0]
	if view.Icon != model.Icon || view.Description != model.Description ||
		view.SortOrder != model.SortOrder || view.UnitPriceMicrocredits != model.UnitPriceMicrocredits {
		t.Fatalf("list projection lost model fields: %+v", view)
	}
	if !bytes.Equal(view.CapabilitySpec, json.RawMessage(spec)) {
		t.Fatalf("list spec = %q, want %q", view.CapabilitySpec, spec)
	}
	if rev.ID != view.ActiveRevisionID {
		t.Fatalf("active revision id = %q, want %q", view.ActiveRevisionID, rev.ID)
	}

	bare, err := module.CreateModel(ctx, "admin", api.LogicalModel{Code: "bare", Name: "Bare", Capability: "video", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	views, err = module.AdminModels(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var bareView api.AdminModelView
	for _, candidate := range views {
		if candidate.ID == bare.ID {
			bareView = candidate
		}
	}
	if bareView.ID == "" || len(bareView.CapabilitySpec) != 0 {
		t.Fatalf("bare list view = %+v, want empty spec", bareView)
	}
}

func TestAdminModelsPropagatesRevisionBatchReadFailure(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	readErr := errors.New("revision batch read failed")
	deps := memory.Deps()
	deps.Store = contracttest.FaultStore{Store: memory, RevisionsByIDsErr: readErr}
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.CreateModel(ctx, "admin", api.LogicalModel{Code: "video-x", Name: "Video X", Capability: "video", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := module.AdminModels(ctx); !errors.Is(err, readErr) {
		t.Fatalf("admin models revision read failure = %v, want propagated error", err)
	}
}

func TestModelNamesByIDsPropagatesBatchReadFailure(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	readErr := errors.New("model batch read failed")
	deps := memory.Deps()
	deps.Store = contracttest.FaultStore{Store: memory, ModelsByIDsErr: readErr}
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.ModelNamesByIDs(ctx, []string{"m1"}); !errors.Is(err, readErr) {
		t.Fatalf("name projection read failure = %v, want propagated error", err)
	}
}

func TestFrontendModelsPropagatesCatalogAndRevisionReadFailure(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	modelsErr := errors.New("catalog read failed")
	deps := memory.Deps()
	deps.Store = contracttest.FaultStore{Store: memory, ModelsErr: modelsErr}
	module, err := New(deps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.FrontendModels(ctx); !errors.Is(err, modelsErr) {
		t.Fatalf("catalog read failure = %v, want propagated error", err)
	}

	revErr := errors.New("revision batch read failed")
	revDeps := memory.Deps()
	revDeps.Store = contracttest.FaultStore{Store: memory, RevisionsByIDsErr: revErr}
	revModule, err := New(revDeps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := revModule.FrontendModels(ctx); !errors.Is(err, revErr) {
		t.Fatalf("revision read failure = %v, want propagated error", err)
	}
}

type fakeFrontendModelsGate struct {
	enabled bool
	err     error
}

func (f fakeFrontendModelsGate) FrontendModelsEnabled(context.Context) (bool, error) {
	return f.enabled, f.err
}

func TestModuleFrontendModelsEnabled(t *testing.T) {
	ctx := context.Background()

	// Nil gate fails closed: false, nil, no read failure.
	nilModule, err := New(contracttest.NewMemory().Deps())
	if err != nil {
		t.Fatal(err)
	}
	enabled, err := nilModule.FrontendModelsEnabled(ctx)
	if err != nil || enabled {
		t.Fatalf("nil gate = enabled=%v err=%v, want false, nil", enabled, err)
	}

	for _, tc := range []struct {
		name    string
		enabled bool
		err     error
		want    bool
		wantErr bool
	}{
		{name: "open", enabled: true, want: true},
		{name: "closed", enabled: false, want: false},
		{name: "read failure", err: errors.New("feature switch read failed"), wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := contracttest.NewMemory().Deps()
			deps.FrontendModelsGate = fakeFrontendModelsGate{enabled: tc.enabled, err: tc.err}
			module, err := New(deps)
			if err != nil {
				t.Fatal(err)
			}
			enabled, err := module.FrontendModelsEnabled(ctx)
			if tc.wantErr {
				if !errors.Is(err, tc.err) {
					t.Fatalf("gate error = %v, want propagated %v", err, tc.err)
				}
				return
			}
			if err != nil || enabled != tc.want {
				t.Fatalf("gate = enabled=%v err=%v, want %v nil", enabled, err, tc.want)
			}
		})
	}
}

func TestAdminModelsFailsClosedWhenActiveRevisionRowMissing(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{Code: "video-x", Name: "Video X", Capability: "video", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	// Pin an active revision pointer whose row was never persisted.
	model.ActiveRevisionID = "missing-revision"
	if _, err := memory.SaveModel(ctx, model); err != nil {
		t.Fatal(err)
	}
	if _, err := module.AdminModels(ctx); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing active revision = %v, want ErrNotFound", err)
	}
}

func TestAdminModelDetailPropagatesRevisionAndSKUFailures(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{Code: "video-x", Name: "Video X", Capability: "video", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.PublishRevision(ctx, "admin", model.ID, json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}

	revErr := errors.New("revision read failed")
	revDeps := memory.Deps()
	revDeps.Store = contracttest.FaultStore{Store: memory, RevisionErr: revErr}
	revModule, err := New(revDeps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := revModule.AdminModelDetail(ctx, model.ID); !errors.Is(err, revErr) {
		t.Fatalf("detail revision read failure = %v, want propagated error", err)
	}

	skuErr := errors.New("sku read failed")
	skuDeps := memory.Deps()
	skuDeps.Store = contracttest.FaultStore{Store: memory, PriceSKUsErr: skuErr}
	skuModule, err := New(skuDeps)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := skuModule.AdminModelDetail(ctx, model.ID); !errors.Is(err, skuErr) {
		t.Fatalf("detail sku read failure = %v, want propagated error", err)
	}
}

type failingGroupUsers struct{ err error }

func (f failingGroupUsers) CountUsersByGroupCode(context.Context, string) (int, error) {
	return 0, f.err
}

func newGroupDeleteFixture(t *testing.T) (*contracttest.Memory, *Module, api.UserGroup) {
	t.Helper()
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	group, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "vip", Name: "VIP", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{},
	})
	if err != nil {
		t.Fatal(err)
	}
	return memory, module, group
}

func TestGroupDeleteNilPortFailsClosed(t *testing.T) {
	ctx := context.Background()
	memory, module, group := newGroupDeleteFixture(t)

	module.groupUsers = nil
	if err := module.Delete(ctx, "admin", group.ID); !errors.Is(err, api.ErrGroupUserCounterUnavailable) {
		t.Fatalf("delete with nil count port = %v, want ErrGroupUserCounterUnavailable", err)
	}
	// The public Group endpoint fails closed through the same nil count port;
	// verify the store row itself was not released through the memory double.
	if _, err := memory.Group(ctx, "vip"); err != nil {
		t.Fatalf("group released after nil-port refusal: %v", err)
	}
}

func TestGroupDeleteOccupiedGroupRejected(t *testing.T) {
	ctx := context.Background()
	memory, module, group := newGroupDeleteFixture(t)
	memory.BindGroupUserCount("vip", 1)

	err := module.Delete(ctx, "admin", group.ID)
	if !errors.Is(err, api.ErrGroupInUse) {
		t.Fatalf("delete occupied group = %v, want ErrGroupInUse", err)
	}
	if !errors.Is(err, api.ErrConflict) {
		t.Fatalf("occupied-group error = %v, want ErrConflict classification", err)
	}
	if _, err := module.Group(ctx, "vip"); err != nil {
		t.Fatalf("occupied group was deleted: %v", err)
	}
}

func TestGroupDeleteEmptyGroupAllowed(t *testing.T) {
	ctx := context.Background()
	memory, module, group := newGroupDeleteFixture(t)
	memory.BindGroupUserCount("vip", 0)

	if err := module.Delete(ctx, "admin", group.ID); err != nil {
		t.Fatalf("delete group with zero accounts = %v", err)
	}
	if _, err := module.Group(ctx, "vip"); !errors.Is(err, api.ErrGroupNotFound) {
		t.Fatalf("group after delete = %v, want ErrGroupNotFound", err)
	}
}

func TestGroupDeleteCountReadFailurePropagated(t *testing.T) {
	ctx := context.Background()
	memory, module, group := newGroupDeleteFixture(t)
	readErr := errors.New("identity count read failed")
	module.groupUsers = failingGroupUsers{err: readErr}

	if err := module.Delete(ctx, "admin", group.ID); !errors.Is(err, readErr) {
		t.Fatalf("count read failure = %v, want propagated error", err)
	}
	// The public Group endpoint fails closed through the same failing count port;
	// verify the store row itself was not released through the memory double.
	if _, err := memory.Group(ctx, "vip"); err != nil {
		t.Fatalf("group released after count read failure: %v", err)
	}
}

func TestGroupProjectionComputesReadFacts(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{Code: "default", Name: "Default",
		RatioBasisPoints: 10000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
		t.Fatal(err)
	}
	vip, err := module.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP",
		RatioBasisPoints: 15000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels: false, ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}}})
	if err != nil {
		t.Fatal(err)
	}
	memory.BindGroupUserCount("vip", 4)
	updated, err := module.UpdateChannels(ctx, "admin", vip.ID, []string{"ch-1"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.IsDefault || updated.OverrideCount != 1 || updated.UserCount != 4 || len(updated.ChannelIDs) != 1 ||
		updated.ChannelIDs[0] != "ch-1" {
		t.Fatalf("update channels projection = %+v", updated)
	}

	got, err := module.Group(ctx, "vip")
	if err != nil {
		t.Fatal(err)
	}
	if got.IsDefault || got.OverrideCount != 1 || got.UserCount != 4 || len(got.ChannelIDs) != 1 {
		t.Fatalf("vip projection = %+v", got)
	}
	if got.ChannelIDs[0] != "ch-1" {
		t.Fatalf("channel ids = %v", got.ChannelIDs)
	}
	// Dual currency rates ride side by side; the backend does not convert.
	if got.PointsPerUSD != 7_000_000 || got.PointsPerCNY != 1_000_000 {
		t.Fatalf("currency rates = %d/%d", got.PointsPerUSD, got.PointsPerCNY)
	}

	def, err := module.Group(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if !def.IsDefault || def.UserCount != 0 || def.OverrideCount != 0 {
		t.Fatalf("default projection = %+v", def)
	}

	list, err := module.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %+v", list)
	}
	for _, item := range list {
		if item.Code == "vip" && (item.IsDefault || item.UserCount != 4 || item.OverrideCount != 1) {
			t.Fatalf("list vip projection = %+v", item)
		}
		if item.Code == "default" && !item.IsDefault {
			t.Fatalf("list default projection = %+v", item)
		}
	}
}

// TestCreateAndUpdateReturnProjectedGroupPinsWriteReadShape proves the Create
// and Update responses carry the same read-time projection as Group/List/
// UpdateChannels: channel_ids, is_default, override_count, user_count and the
// USD/CNY dual rates, and each write response matches the immediately
// following Group read field-for-field.
func TestCreateAndUpdateReturnProjectedGroupPinsWriteReadShape(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}

	memory.BindGroupUserCount("vip", 4)
	created, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "vip", Name: "VIP",
		RatioBasisPoints: 15000, PointsPerUSD: 7_000_000, PointsPerCNY: 1_000_000,
		AllChannels:        false,
		ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.IsDefault || created.OverrideCount != 1 || created.UserCount != 4 || len(created.ChannelIDs) != 0 {
		t.Fatalf("create projection = %+v", created)
	}
	if created.PointsPerUSD != 7_000_000 || created.PointsPerCNY != 1_000_000 {
		t.Fatalf("create dual currency rates = %d/%d, want 7000000/1000000", created.PointsPerUSD, created.PointsPerCNY)
	}

	readBack, err := module.Group(ctx, "vip")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(created, readBack) {
		t.Fatalf("create response differs from Group read: create=%+v read=%+v", created, readBack)
	}

	// Update keeps the same projection after the row is rewritten.
	updated, err := module.Update(ctx, "admin", api.UserGroup{
		ID: created.ID, Code: "vip", Name: "VIP Plus",
		RatioBasisPoints: 16000, PointsPerUSD: 8_000_000, PointsPerCNY: 2_000_000,
		AllChannels:        false,
		ModelOverrides: []api.GroupOverride{{ModelKey: "video-x", RatioBasisPoints: 20000}, {ModelKey: "image-y", RatioBasisPoints: 18000}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.OverrideCount != 2 || updated.UserCount != 4 || updated.Name != "VIP Plus" || len(updated.ChannelIDs) != 0 {
		t.Fatalf("update projection = %+v", updated)
	}
	if updated.PointsPerUSD != 8_000_000 || updated.PointsPerCNY != 2_000_000 {
		t.Fatalf("update dual currency rates = %d/%d, want 8000000/2000000", updated.PointsPerUSD, updated.PointsPerCNY)
	}
	readAfterUpdate, err := module.Group(ctx, "vip")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(updated, readAfterUpdate) {
		t.Fatalf("update response differs from Group read: update=%+v read=%+v", updated, readAfterUpdate)
	}

	// The protected default group projects IsDefault=true with zero facts.
	def, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000,
		PointsPerUSD: 1, PointsPerCNY: 1, AllChannels: true, ModelOverrides: []api.GroupOverride{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !def.IsDefault || def.UserCount != 0 || def.OverrideCount != 0 || len(def.ChannelIDs) != 0 {
		t.Fatalf("default create projection = %+v", def)
	}
	defRead, err := module.Group(ctx, "default")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(def, defRead) {
		t.Fatalf("default create differs from Group read: %+v vs %+v", def, defRead)
	}
}

// TestCreateAndUpdateFailClosedWhenCountPortMissingOrFailing proves the write
// paths reuse the read-path fail-closed semantics: a nil identity count port
// returns ErrGroupUserCounterUnavailable, and a count read failure propagates
// instead of reporting a zero count.
func TestCreateAndUpdateFailClosedWhenCountPortMissingOrFailing(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "vip", Name: "VIP", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{},
	}); err != nil {
		t.Fatal(err)
	}
	stored, err := memory.Group(ctx, "vip")
	if err != nil {
		t.Fatal(err)
	}

	module.groupUsers = nil
	if _, err := module.Update(ctx, "admin", stored); !errors.Is(err, api.ErrGroupUserCounterUnavailable) {
		t.Fatalf("update with nil count port = %v, want ErrGroupUserCounterUnavailable", err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "ghost", Name: "Ghost", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{},
	}); !errors.Is(err, api.ErrGroupUserCounterUnavailable) {
		t.Fatalf("create with nil count port = %v, want ErrGroupUserCounterUnavailable", err)
	}

	readErr := errors.New("identity count read failed")
	module.groupUsers = failingGroupUsers{err: readErr}
	if _, err := module.Update(ctx, "admin", stored); !errors.Is(err, readErr) {
		t.Fatalf("update count read failure = %v, want propagated error", err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{
		Code: "ghost2", Name: "Ghost", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{},
	}); !errors.Is(err, readErr) {
		t.Fatalf("create count read failure = %v, want propagated error", err)
	}
}

func TestGroupProjectionCountFailurePropagated(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP",
		RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
		t.Fatal(err)
	}
	readErr := errors.New("identity count read failed")
	module.groupUsers = failingGroupUsers{err: readErr}

	if _, err := module.Group(ctx, "vip"); !errors.Is(err, readErr) {
		t.Fatalf("group count read failure = %v, want propagated error", err)
	}
	if _, err := module.List(ctx); !errors.Is(err, readErr) {
		t.Fatalf("list count read failure = %v, want propagated error", err)
	}
}

func TestUpdateChannelsReturnsProjectedGroupAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	vip, err := module.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP",
		RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: false, ModelOverrides: []api.GroupOverride{}})
	if err != nil {
		t.Fatal(err)
	}
	memory.BindGroupUserCount("vip", 2)
	updated, err := module.UpdateChannels(ctx, "admin", vip.ID, []string{"ch-1", "ch-2"})
	if err != nil {
		t.Fatal(err)
	}
	if updated.UserCount != 2 || len(updated.ChannelIDs) != 2 || updated.ChannelIDs[0] != "ch-1" ||
		updated.ChannelIDs[1] != "ch-2" {
		t.Fatalf("update channels return = %+v", updated)
	}

	readErr := errors.New("identity count read failed")
	module.groupUsers = failingGroupUsers{err: readErr}
	if _, err := module.UpdateChannels(ctx, "admin", vip.ID, []string{"ch-1"}); !errors.Is(err, readErr) {
		t.Fatalf("count read failure = %v, want propagated error", err)
	}

	module.groupUsers = nil
	if _, err := module.UpdateChannels(ctx, "admin", vip.ID, []string{"ch-1"}); !errors.Is(err, api.ErrGroupUserCounterUnavailable) {
		t.Fatalf("nil count port = %v, want ErrGroupUserCounterUnavailable", err)
	}
}

func TestGroupProjectionNilCountPortFailsClosed(t *testing.T) {
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := module.Create(ctx, "admin", api.UserGroup{Code: "vip", Name: "VIP",
		RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1,
		AllChannels: true, ModelOverrides: []api.GroupOverride{}}); err != nil {
		t.Fatal(err)
	}
	module.groupUsers = nil

	if _, err := module.Group(ctx, "vip"); !errors.Is(err, api.ErrGroupUserCounterUnavailable) {
		t.Fatalf("group with nil count port = %v, want ErrGroupUserCounterUnavailable", err)
	}
	if _, err := module.List(ctx); !errors.Is(err, api.ErrGroupUserCounterUnavailable) {
		t.Fatalf("list with nil count port = %v, want ErrGroupUserCounterUnavailable", err)
	}
}
