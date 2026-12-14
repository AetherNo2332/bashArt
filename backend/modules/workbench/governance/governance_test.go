package governance

import (
	"context"
	"errors"
	"testing"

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
	value bool
	err   error
}

func (f *fakeFeatures) Enabled(context.Context, string) (bool, error) { return f.value, f.err }

type fakeAudit struct{ calls int }

func (a *fakeAudit) Record(context.Context, string, string, string, string, string, map[string]string) error {
	a.calls++
	return nil
}

func TestRequireAdmin_DelegatesAndFailsClosedOnFeatureError(t *testing.T) {
	access := &fakeAccess{allow: true}
	features := &fakeFeatures{value: true}
	audit := &fakeAudit{}
	svc, err := New(Deps{Access: access, Resources: &fakeResources{}, Features: features, Audit: audit})
	if err != nil {
		t.Fatal(err)
	}
	principal := api.Principal{UserID: "user-1", OwnerKind: "user"}
	if err := svc.RequireAdmin(context.Background(), principal); err != nil {
		t.Fatal(err)
	}
	features.err = errors.New("settings unavailable")
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrUnavailable) {
		t.Fatalf("feature error err=%v", err)
	}
	features.err = nil
	features.value = false
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("disabled feature err=%v", err)
	}
	access.allow = false
	if err := svc.RequireAdmin(context.Background(), principal); !errors.Is(err, api.ErrDenied) {
		t.Fatalf("non-admin err=%v", err)
	}
	if audit.calls != 0 {
		t.Fatal("admin check wrote audit")
	}
}

func TestCheckReferencesAndRecord_Delegate(t *testing.T) {
	resources := &fakeResources{}
	audit := &fakeAudit{}
	svc, _ := New(Deps{Access: &fakeAccess{allow: true}, Resources: resources,
		Features: &fakeFeatures{value: true}, Audit: audit})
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
