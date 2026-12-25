package logicalmodel

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/api/contracttest"
)

func bundle(m *Module) contracttest.Bundle {
	return contracttest.Bundle{Directory: m, Admin: m, Router: m, Groups: m, Attempts: m}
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
	if _, err := module.PublishRevision(ctx, "", "m1", "{}", "{}"); !errors.Is(err, api.ErrInvalid) {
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
	if _, err := module.Create(ctx, "", api.UserGroup{Code: "x", Name: "X", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverridesJSON: "[]"}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("create group empty actor = %v", err)
	}
	if _, err := module.Update(ctx, "", api.UserGroup{ID: "g1", Code: "x", Name: "X", RatioBasisPoints: 10000, PointsPerUSD: 1, PointsPerCNY: 1, ModelOverridesJSON: "[]"}); !errors.Is(err, api.ErrInvalid) {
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
		AllChannels: true, ModelOverridesJSON: "[]",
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

func newSaveRouteFixture(t *testing.T, specJSON, actualJSON string) (*contracttest.Memory, *Module, api.Revision) {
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
	rev, err := module.PublishRevision(ctx, "admin", model.ID, specJSON, "{}")
	if err != nil {
		t.Fatal(err)
	}
	if actualJSON == "" {
		memory.BindChannelModel("cm-1", "ch-1", true, true)
	} else {
		memory.BindChannelModel("cm-1", "ch-1", true, true, actualJSON)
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
	memory, module, rev := newSaveRouteFixture(t, spec, actual)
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
	memory, module, rev := newSaveRouteFixture(t, spec, actual)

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
	memory, module, rev := newSaveRouteFixture(t, `{"version":1,"capability":"video"}`, "")

	if _, err := module.SaveRoute(ctx, "admin", saveTestRoute(rev.ID)); err != nil {
		t.Fatalf("save route with empty spec: %v", err)
	}
	routes, _ := memory.Routes(ctx, rev.ID)
	if len(routes) != 1 {
		t.Fatalf("routes = %+v, want 1", routes)
	}
}

func TestSaveRoute_ChannelReadFailurePropagated(t *testing.T) {
	_, module, rev := newSaveRouteFixture(t, `{"version":1,"capability":"video","resolutions":[{"name":"1080p","width":1920,"height":1080}]}`, "")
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
		AllChannels: true, BadgeLabel: "VIP", BadgeStyle: "solid", SortOrder: 3,
		ModelOverridesJSON: `[{"modelKey":"video-x","ratioBasisPoints":20000}]`,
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
	if saved.Code != "vip" || saved.BadgeLabel != "VIP" || saved.SortOrder != 3 ||
		saved.ModelOverridesJSON != group.ModelOverridesJSON {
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

func newPublishRevisionFixture(t *testing.T) (*contracttest.Memory, *Module, api.LogicalModel) {
	t.Helper()
	ctx := context.Background()
	memory := contracttest.NewMemory()
	module, err := New(memory.Deps())
	if err != nil {
		t.Fatal(err)
	}
	model, err := module.CreateModel(ctx, "admin", api.LogicalModel{
		Code: "text-window", Name: "Text Window", Capability: "text", Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return memory, module, model
}

func TestPublishRevision_AcceptsOptionalTokenWindowAndOtherSpecFields(t *testing.T) {
	ctx := context.Background()
	_, module, model := newPublishRevisionFixture(t)
	specs := []string{
		`{}`,
		`{"capability":"text"}`,
		`{"context_window":null,"max_output_tokens":null}`,
		`{"context_window":131072}`,
		`{"max_output_tokens":8192}`,
		`{"version":1,"capability":"text","context_window":131072,"max_output_tokens":8192,"reasoning":{"supported":true,"levels":["low"]},"custom_block":{"kept":true},"resolutions":[{"name":"1080p","width":1920,"height":1080}]}`,
	}
	for i, spec := range specs {
		rev, err := module.PublishRevision(ctx, "admin", model.ID, spec, "{}")
		if err != nil {
			t.Fatalf("PublishRevision(%s): %v", spec, err)
		}
		if rev.CapabilitySpecJSON != spec {
			t.Fatalf("PublishRevision(%s) stored spec %q", spec, rev.CapabilitySpecJSON)
		}
		if rev.Version != int64(i+1) {
			t.Fatalf("PublishRevision(%s) version = %d, want %d", spec, rev.Version, i+1)
		}
	}
}

func TestPublishRevision_RejectsInvalidTokenWindowBeforeWrite(t *testing.T) {
	ctx := context.Background()
	memory, module, model := newPublishRevisionFixture(t)
	auditsBefore := memory.Audits()
	invalid := []string{
		`{"context_window":0}`,
		`{"context_window":-1}`,
		`{"context_window":1.5}`,
		`{"context_window":"131072"}`,
		`{"context_window":true}`,
		`{"max_output_tokens":0}`,
		`{"max_output_tokens":-5}`,
		`{"max_output_tokens":4096.0}`,
		`{"max_output_tokens":"4096"}`,
		`{"reasoning":{"supported":true,"levels":["low"]},"context_window":131072,"max_output_tokens":0}`,
	}
	for _, spec := range invalid {
		_, err := module.PublishRevision(ctx, "admin", model.ID, spec, "{}")
		if !errors.Is(err, api.ErrInvalid) {
			t.Fatalf("PublishRevision(%s) error = %v, want api.ErrInvalid", spec, err)
		}
		if memory.Audits() != auditsBefore {
			t.Fatalf("rejected PublishRevision(%s) recorded a success audit", spec)
		}
		stored, err := memory.Model(ctx, model.ID)
		if err != nil {
			t.Fatal(err)
		}
		if stored.RevisionSequence != 0 || stored.ActiveRevisionID != "" {
			t.Fatalf("rejected PublishRevision(%s) advanced model: %+v", spec, stored)
		}
	}
	rev, err := module.PublishRevision(ctx, "admin", model.ID, `{"context_window":131072,"max_output_tokens":8192}`, "{}")
	if err != nil {
		t.Fatalf("valid PublishRevision after rejections: %v", err)
	}
	if rev.Version != 1 {
		t.Fatalf("valid PublishRevision version = %d, want 1", rev.Version)
	}
}
