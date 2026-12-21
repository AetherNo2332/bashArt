package internal

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/tx"
)

type saveCall struct {
	key      string
	row      api.ModelDefault
	expected int64
	then     bool
}

type fakeStore struct {
	rows         map[string]api.ModelDefault
	defaultKeys  []string
	defaultsKeys []string
	saves        []saveCall
	saveErr      error
}

func newFakeStore() *fakeStore { return &fakeStore{rows: map[string]api.ModelDefault{}} }

func rowKey(scope, scopeID, capability string) string {
	return scope + "|" + scopeID + "|" + capability
}

func (f *fakeStore) Default(_ context.Context, scope, scopeID, capability string) (api.ModelDefault, error) {
	key := rowKey(scope, scopeID, capability)
	f.defaultKeys = append(f.defaultKeys, key)
	row, ok := f.rows[key]
	if !ok {
		return api.ModelDefault{}, api.ErrDefaultNotFound
	}
	return row, nil
}

func (f *fakeStore) Defaults(_ context.Context, scope, scopeID string) ([]api.ModelDefault, error) {
	prefix := scope + "|" + scopeID + "|"
	f.defaultsKeys = append(f.defaultsKeys, prefix)
	out := make([]api.ModelDefault, 0)
	for key, row := range f.rows {
		if strings.HasPrefix(key, prefix) {
			out = append(out, row)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Capability < out[j].Capability })
	return out, nil
}

func (f *fakeStore) SaveDefault(_ context.Context, row api.ModelDefault, expectedRevision int64, then func(tx.Tx) error) (api.ModelDefault, error) {
	f.saves = append(f.saves, saveCall{key: rowKey(row.Scope, row.ScopeID, row.Capability), row: row, expected: expectedRevision, then: then != nil})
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

func newT(t *testing.T, store Store, valid map[string]bool, audit Audit) *T {
	t.Helper()
	svc, err := New(Deps{
		Store: store,
		ValidateModel: func(_ context.Context, modelID, capability string) (bool, error) {
			return valid[modelID+"|"+capability], nil
		},
		Audit: audit,
		Now:   fixedNow,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return svc
}

func TestResolvePriorityAndFailClosed(t *testing.T) {
	userKey := rowKey(api.ScopeUser, "u1", api.CapabilityImage)
	systemKey := rowKey(api.ScopeSystem, "", api.CapabilityImage)
	validUser := api.ModelDefault{Scope: api.ScopeUser, ScopeID: "u1", Capability: api.CapabilityImage, ModelID: "m-user"}
	validSystem := api.ModelDefault{Scope: api.ScopeSystem, Capability: api.CapabilityImage, ModelID: "m-system"}
	invalidUser := validUser
	invalidUser.ModelID = "m-bad"
	invalidSystem := validSystem
	invalidSystem.ModelID = "m-bad"

	cases := []struct {
		name      string
		rows      map[string]api.ModelDefault
		valid     map[string]bool
		userID    string
		wantModel string
		wantFound bool
		wantErr   error
		wantCalls []string
	}{
		{
			name: "user hit wins", rows: map[string]api.ModelDefault{userKey: validUser, systemKey: validSystem},
			valid: map[string]bool{"m-user|image": true, "m-system|image": true}, userID: "u1",
			wantModel: "m-user", wantFound: true, wantCalls: []string{userKey},
		},
		{
			name: "user miss falls back to system", rows: map[string]api.ModelDefault{systemKey: validSystem},
			valid: map[string]bool{"m-system|image": true}, userID: "u1",
			wantModel: "m-system", wantFound: true, wantCalls: []string{userKey, systemKey},
		},
		{
			name: "all unset", rows: map[string]api.ModelDefault{}, valid: map[string]bool{}, userID: "u1",
			wantFound: false, wantCalls: []string{userKey, systemKey},
		},
		{
			name: "invalid user fails closed", rows: map[string]api.ModelDefault{userKey: invalidUser, systemKey: validSystem},
			valid: map[string]bool{"m-system|image": true}, userID: "u1",
			wantErr: api.ErrDefaultModelInvalid, wantCalls: []string{userKey},
		},
		{
			name: "invalid system fails closed", rows: map[string]api.ModelDefault{systemKey: invalidSystem},
			valid: map[string]bool{}, userID: "",
			wantErr: api.ErrDefaultModelInvalid, wantCalls: []string{systemKey},
		},
		{
			name: "invalid capability", rows: map[string]api.ModelDefault{}, valid: map[string]bool{}, userID: "u1",
			wantErr: api.ErrInvalid, wantCalls: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			for key, row := range tc.rows {
				store.rows[key] = row
			}
			svc := newT(t, store, tc.valid, nil)
			capability := api.CapabilityImage
			if tc.name == "invalid capability" {
				capability = "bad"
			}
			got, found, err := svc.Resolve(context.Background(), capability, tc.userID)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Resolve error = %v, want %v", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if found != tc.wantFound || got.ModelID != tc.wantModel {
				t.Fatalf("Resolve = (%q, %v), want (%q, %v)", got.ModelID, found, tc.wantModel, tc.wantFound)
			}
			if !reflect.DeepEqual(store.defaultKeys, tc.wantCalls) {
				t.Fatalf("default keys = %v, want %v", store.defaultKeys, tc.wantCalls)
			}
		})
	}
}

func TestSetValidationAndRevision(t *testing.T) {
	conflict := api.ModelDefault{Scope: api.ScopeSystem, Capability: api.CapabilityText, ModelID: "m1", Revision: 2, UpdatedBy: "actor"}

	cases := []struct {
		name      string
		actor     string
		scope     string
		scopeID   string
		modelID   string
		expected  int64
		valid     map[string]bool
		existing  *api.ModelDefault
		saveErr   error
		wantKey   string
		wantRev   int64
		wantErr   error
		wantSaves int
		wantAudit int
	}{
		{
			name: "new row", actor: "actor", scope: " SYSTEM ", scopeID: "ignored", modelID: "m1", expected: 0,
			valid: map[string]bool{"m1|text": true}, wantKey: rowKey(api.ScopeSystem, "", api.CapabilityText),
			wantRev: 1, wantSaves: 1, wantAudit: 1,
		},
		{
			name: "existing row", actor: "actor", scope: api.ScopeUser, scopeID: " u1 ", modelID: "m1", expected: 2,
			valid: map[string]bool{"m1|text": true}, existing: &conflict,
			wantKey: rowKey(api.ScopeUser, "u1", api.CapabilityText), wantRev: 3, wantSaves: 1, wantAudit: 1,
		},
		{
			name: "invalid model", actor: "actor", scope: api.ScopeSystem, modelID: "m-bad", expected: 0,
			valid: map[string]bool{}, wantErr: api.ErrDefaultModelInvalid, wantSaves: 0, wantAudit: 0,
		},
		{
			name: "revision conflict", actor: "actor", scope: api.ScopeSystem, modelID: "m1", expected: 1,
			valid: map[string]bool{"m1|text": true}, saveErr: api.ErrDefaultRevisionConflict,
			wantErr: api.ErrDefaultRevisionConflict, wantSaves: 1, wantAudit: 0,
		},
		{
			name: "negative revision", actor: "actor", scope: api.ScopeSystem, modelID: "m1", expected: -1,
			valid: map[string]bool{"m1|text": true}, wantErr: api.ErrInvalid, wantSaves: 0,
		},
		{
			name: "missing actor", actor: "", scope: api.ScopeSystem, modelID: "m1", expected: 0,
			valid: map[string]bool{"m1|text": true}, wantErr: api.ErrInvalid, wantSaves: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := newFakeStore()
			store.saveErr = tc.saveErr
			if tc.existing != nil {
				store.rows[rowKey(tc.existing.Scope, tc.existing.ScopeID, tc.existing.Capability)] = *tc.existing
			}
			audits := 0
			audit := func(_ context.Context, _ tx.Tx, _, action, targetType, _, _ string, metadata map[string]string) error {
				if action != "defaultmodels.set" || targetType != "model_defaults" {
					t.Fatalf("audit action/target = %q/%q", action, targetType)
				}
				for _, field := range []string{"scope", "scope_id", "capability", "model_id", "revision"} {
					if _, ok := metadata[field]; !ok {
						t.Fatalf("audit metadata missing %q", field)
					}
				}
				audits++
				return nil
			}
			svc := newT(t, store, tc.valid, audit)
			got, err := svc.Set(context.Background(), tc.actor, tc.scope, tc.scopeID, api.CapabilityText, tc.modelID, tc.expected)
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("Set error = %v, want %v", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("Set: %v", err)
			}
			if len(store.saves) != tc.wantSaves {
				t.Fatalf("save calls = %d, want %d", len(store.saves), tc.wantSaves)
			}
			if audits != tc.wantAudit {
				t.Fatalf("audit calls = %d, want %d", audits, tc.wantAudit)
			}
			if tc.wantErr == nil {
				if got.Revision != tc.wantRev || got.UpdatedBy != tc.actor {
					t.Fatalf("saved row = %+v, want revision %d actor %q", got, tc.wantRev, tc.actor)
				}
				if got.Scope != api.ScopeSystem && got.Scope != api.ScopeUser {
					t.Fatalf("saved scope = %q", got.Scope)
				}
				if store.saves[0].key != tc.wantKey {
					t.Fatalf("saved key = %q, want %q", store.saves[0].key, tc.wantKey)
				}
			}
		})
	}
}

func TestScopeKeyEncoding(t *testing.T) {
	cases := []struct {
		scope, scopeID, capability          string
		wantScope, wantScopeID, wantCapability string
		wantErr                             error
	}{
		{" SYSTEM ", "ignored", " IMAGE ", api.ScopeSystem, "", api.CapabilityImage, nil},
		{"user", " u-1 ", "video", api.ScopeUser, "u-1", api.CapabilityVideo, nil},
		{"system", "ignored", "audio", api.ScopeSystem, "", api.CapabilityAudio, nil},
		{"project", "p1", "text", "", "", "", api.ErrInvalid},
		{"user", " ", "text", "", "", "", api.ErrInvalid},
		{"system", "", "bad", "", "", "", api.ErrInvalid},
	}
	for _, tc := range cases {
		scope, scopeID, capability, err := scopeKey(tc.scope, tc.scopeID, tc.capability)
		if tc.wantErr != nil {
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("scopeKey error = %v, want %v", err, tc.wantErr)
			}
			continue
		}
		if err != nil {
			t.Fatalf("scopeKey: %v", err)
		}
		if scope != tc.wantScope || scopeID != tc.wantScopeID || capability != tc.wantCapability {
			t.Fatalf("scopeKey = (%q,%q,%q), want (%q,%q,%q)", scope, scopeID, capability, tc.wantScope, tc.wantScopeID, tc.wantCapability)
		}
	}
}

func TestNewRequiresPorts(t *testing.T) {
	now := fixedNow
	valid := func(context.Context, string, string) (bool, error) { return true, nil }
	if _, err := New(Deps{ValidateModel: valid, Now: now}); err == nil {
		t.Fatal("New with nil Store must fail")
	}
	if _, err := New(Deps{Store: newFakeStore(), Now: now}); err == nil {
		t.Fatal("New with nil ValidateModel must fail")
	}
	if _, err := New(Deps{Store: newFakeStore(), ValidateModel: valid}); err == nil {
		t.Fatal("New with nil Now must fail")
	}
}
