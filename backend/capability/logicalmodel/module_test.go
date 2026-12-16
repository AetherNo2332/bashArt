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
