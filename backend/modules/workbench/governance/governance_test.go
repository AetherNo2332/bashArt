package governance

import (
	"context"
	"errors"
	"testing"

	policysettingsapi "bashart/backend/capability/policysettings/api"
	"bashart/backend/modules/workbench/api"
)

type fakeAccess struct{ allow bool }

func (a *fakeAccess) AllowAdmin(context.Context, api.Principal) error {
	if !a.allow {
		return errors.New("not admin")
	}
	return nil
}

type fakeResources struct{ seen []string }

func (r *fakeResources) CheckReference(_ context.Context, _ string, resourceID, kind string) error {
	r.seen = append(r.seen, resourceID+":"+kind)
	if resourceID == "foreign" {
		return api.ErrDenied
	}
	return nil
}

type fakeFeatures struct {
	values map[string]bool
	errs   map[string]error
}

func newFakeFeatures() *fakeFeatures {
	return &fakeFeatures{
		values: map[string]bool{
			policysettingsapi.KeyWorkbenchEnabled:      true,
			policysettingsapi.KeyWorkbenchImageEnabled: true,
			policysettingsapi.KeyWorkbenchVideoEnabled: true,
		},
		errs: map[string]error{},
	}
}

func (f *fakeFeatures) Enabled(_ context.Context, key string) (bool, error) {
	if err := f.errs[key]; err != nil {
		return false, err
	}
	value, ok := f.values[key]
	if !ok {
		return false, errors.New("setting " + key + " is missing")
	}
	return value, nil
}

type fakeAudit struct{ calls int }

func (a *fakeAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	a.calls++
	return nil
}

func TestRequireAdmin_DelegatesAndFailsClosedOnFeatureError(t *testing.T) {
	access := &fakeAccess{allow: true}
	features := newFakeFeatures()
	audit := &fakeAudit{}
	svc, err := New(Deps{Access: access, Resources: &fakeResources{}, Features: features, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	if err := svc.RequireAdmin(context.Background(), principal); err != nil {
		t.Fatal(err)
	}
	// Admin writes need only the global workbench switch, not a media-kind one.
	features.values[policysettingsapi.KeyWorkbenchImageEnabled] = false
	features.values[policysettingsapi.KeyWorkbenchVideoEnabled] = false
	if err := svc.RequireAdmin(context.Background(), principal); err != nil {
		t.Fatalf("admin write blocked by media switches: %v", err)
	}
	delete(features.values, policysettingsapi.KeyWorkbenchEnabled)
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("missing feature error=%v", err)
	}
	features.errs[policysettingsapi.KeyWorkbenchEnabled] = errors.New("settings unavailable")
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("feature error err=%v", err)
	}
	delete(features.errs, policysettingsapi.KeyWorkbenchEnabled)
	features.values[policysettingsapi.KeyWorkbenchEnabled] = false
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled feature err=%v", err)
	}
	features.values[policysettingsapi.KeyWorkbenchEnabled] = true
	access.allow = false
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("non-admin err=%v", err)
	}
	if audit.calls != 0 {
		t.Fatal("admin check wrote audit")
	}
}

func TestRequireSubmit_ChecksGlobalAndPerKindSwitches(t *testing.T) {
	ctx := context.Background()
	svc, err := New(Deps{Access: &fakeAccess{allow: true}, Resources: &fakeResources{},
		Features: newFakeFeatures(), Audit: &fakeAudit{}})
	if err != nil {
		t.Fatal(err)
	}
	features := svc.features.(*fakeFeatures)

	if err := svc.RequireSubmit(ctx, "image"); err != nil {
		t.Fatalf("enabled image submit: %v", err)
	}
	if err := svc.RequireSubmit(ctx, " VIDEO "); err != nil {
		t.Fatalf("enabled video submit: %v", err)
	}
	if err := svc.RequireSubmit(ctx, "audio"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unknown kind err=%v", err)
	}

	features.values[policysettingsapi.KeyWorkbenchImageEnabled] = false
	if err := svc.RequireSubmit(ctx, "image"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled image switch err=%v", err)
	}
	if err := svc.RequireSubmit(ctx, "video"); err != nil {
		t.Fatalf("video blocked by image switch: %v", err)
	}
	features.values[policysettingsapi.KeyWorkbenchImageEnabled] = true

	features.values[policysettingsapi.KeyWorkbenchVideoEnabled] = false
	if err := svc.RequireSubmit(ctx, "video"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled video switch err=%v", err)
	}
	features.values[policysettingsapi.KeyWorkbenchVideoEnabled] = true

	features.values[policysettingsapi.KeyWorkbenchEnabled] = false
	if err := svc.RequireSubmit(ctx, "image"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled global switch err=%v", err)
	}
	if err := svc.RequireSubmit(ctx, "video"); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled global switch video err=%v", err)
	}
	features.values[policysettingsapi.KeyWorkbenchEnabled] = true

	delete(features.values, policysettingsapi.KeyWorkbenchEnabled)
	if err := svc.RequireSubmit(ctx, "image"); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("missing global switch err=%v", err)
	}
	features.values[policysettingsapi.KeyWorkbenchEnabled] = true
	delete(features.values, policysettingsapi.KeyWorkbenchImageEnabled)
	if err := svc.RequireSubmit(ctx, "image"); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("missing image switch err=%v", err)
	}
	features.values[policysettingsapi.KeyWorkbenchImageEnabled] = true
	features.errs[policysettingsapi.KeyWorkbenchVideoEnabled] = errors.New("settings unavailable")
	if err := svc.RequireSubmit(ctx, "video"); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("video switch error err=%v", err)
	}
	delete(features.errs, policysettingsapi.KeyWorkbenchVideoEnabled)
	features.errs[policysettingsapi.KeyWorkbenchEnabled] = errors.New("settings unavailable")
	if err := svc.RequireSubmit(ctx, "image"); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("global switch error err=%v", err)
	}
}

func TestCheckReferencesAndRecord_Delegate(t *testing.T) {
	resources := &fakeResources{}
	audit := &fakeAudit{}
	svc, _ := New(Deps{Access: &fakeAccess{allow: true}, Resources: resources,
		Features: newFakeFeatures(), Audit: audit})
	ctx := context.Background()
	if err := svc.CheckReferences(ctx, "user-1", []api.Reference{
		{ResourceID: "ok-1", Kind: "image"}, {ResourceID: "ok-2", Kind: "video"},
	}); err != nil {
		t.Fatal(err)
	}
	if len(resources.seen) != 2 {
		t.Fatalf("resource gate calls = %v", resources.seen)
	}
	if err := svc.CheckReferences(ctx, "user-1", []api.Reference{{ResourceID: "foreign", Kind: "image"}}); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("foreign reference err=%v", err)
	}
	if err := svc.Record(ctx, "admin-1", "workbench.tool.save", "tool", "tool-1", "saved", nil); err != nil {
		t.Fatal(err)
	}
	if audit.calls != 1 {
		t.Fatalf("audit calls = %d", audit.calls)
	}
	if err := svc.Record(ctx, "", "x", "tool", "tool-1", "x", nil); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing actor err=%v", err)
	}
}
