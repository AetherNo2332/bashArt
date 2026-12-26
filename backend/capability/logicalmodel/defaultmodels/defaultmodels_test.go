package defaultmodels

import (
	"context"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/capability/logicalmodel/defaultmodels/internal"
	"bashart/backend/foundation/tx"
)

type fakeStore struct {
	rows    map[string]api.ModelDefault
	saveErr error
}

func newFakeStore() *fakeStore { return &fakeStore{rows: map[string]api.ModelDefault{}} }

func rowKey(scope, scopeID, capability string) string {
	return scope + "|" + scopeID + "|" + capability
}

func (f *fakeStore) Default(_ context.Context, scope, scopeID, capability string) (api.ModelDefault, error) {
	row, ok := f.rows[rowKey(scope, scopeID, capability)]
	if !ok {
		return api.ModelDefault{}, api.ErrDefaultNotFound
	}
	return row, nil
}

func (f *fakeStore) Defaults(_ context.Context, scope, scopeID string) ([]api.ModelDefault, error) {
	prefix := scope + "|" + scopeID + "|"
	out := make([]api.ModelDefault, 0)
	for key, row := range f.rows {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			out = append(out, row)
		}
	}
	return out, nil
}

func (f *fakeStore) SaveDefault(_ context.Context, row api.ModelDefault, expectedRevision int64, then func(tx.Tx) error) (api.ModelDefault, error) {
	if f.saveErr != nil {
		return api.ModelDefault{}, f.saveErr
	}
	if then != nil {
		if err := then(nil); err != nil {
			return api.ModelDefault{}, err
		}
	}
	f.rows[rowKey(row.Scope, row.ScopeID, row.Capability)] = row
	return row, nil
}

func fixedNow() time.Time { return time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC) }

func newFacade(t *testing.T, store internal.Store) api.Defaults {
	t.Helper()
	svc, err := New(Deps{
		Store: store,
		ValidateModel: func(_ context.Context, modelID, capability string) (bool, error) {
			return modelID == "m1" || modelID == "m2", nil
		},
		Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc
}

func TestNewRequiresPorts(t *testing.T) {
	valid := func(context.Context, string, string) (bool, error) { return true, nil }
	if _, err := New(Deps{ValidateModel: valid, Now: fixedNow}); err == nil {
		t.Fatal("New with nil Store must fail")
	}
	if _, err := New(Deps{Store: newFakeStore(), Now: fixedNow}); err == nil {
		t.Fatal("New with nil ValidateModel must fail")
	}
	if _, err := New(Deps{Store: newFakeStore(), ValidateModel: valid}); err == nil {
		t.Fatal("New with nil Now must fail")
	}
}

func TestFacadeForwardsDefaults(t *testing.T) {
	ctx := context.Background()
	store := newFakeStore()
	store.rows[rowKey(api.ScopeSystem, "", api.CapabilityText)] = api.ModelDefault{
		Scope: api.ScopeSystem, Capability: api.CapabilityText, ModelID: "m1", Revision: 3,
	}
	svc := newFacade(t, store)

	got, found, err := svc.Resolve(ctx, api.CapabilityText, "")
	if err != nil || !found || got.ModelID != "m1" {
		t.Fatalf("Resolve = (%+v, %v, %v)", got, found, err)
	}
	row, found, err := svc.Get(ctx, api.ScopeSystem, "ignored", api.CapabilityText)
	if err != nil || !found || row.ScopeID != "" {
		t.Fatalf("Get = (%+v, %v, %v)", row, found, err)
	}
	rows, err := svc.List(ctx, api.ScopeSystem, "ignored")
	if err != nil || len(rows) != 1 {
		t.Fatalf("List = (%+v, %v)", rows, err)
	}
	saved, err := svc.Set(ctx, "actor", api.ScopeUser, "u1", api.CapabilityImage, "m2", 0)
	if err != nil || saved.Revision != 1 || saved.ScopeID != "u1" {
		t.Fatalf("Set = (%+v, %v)", saved, err)
	}
}

func TestFacadeImportsOnlyAPIAndInternal(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, filepath.Join(filepath.Dir(file), "defaultmodels.go"), nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse facade: %v", err)
	}
	allowed := map[string]bool{
		"context":                                                   true,
		"time":                                                      true,
		"bashart/backend/capability/logicalmodel/api":                true,
		"bashart/backend/capability/logicalmodel/defaultmodels/internal": true,
	}
	for _, imp := range parsed.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatalf("unquote import: %v", err)
		}
		if !allowed[path] {
			t.Fatalf("facade imports sibling %q", path)
		}
	}
}
