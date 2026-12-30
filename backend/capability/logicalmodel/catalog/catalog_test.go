package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"bashart/backend/capability/logicalmodel/api"
)

type fakeStore struct {
	models   map[string]api.LogicalModel
	publish  []api.Revision
	nextVers int64
}

func (f *fakeStore) Model(_ context.Context, id string) (api.LogicalModel, error) {
	if m, ok := f.models[id]; ok {
		return m, nil
	}
	return api.LogicalModel{}, api.ErrNotFound
}
func (f *fakeStore) ModelByCode(_ context.Context, code string) (api.LogicalModel, error) {
	for _, m := range f.models {
		if m.Code == code && m.ArchivedAt.IsZero() {
			return m, nil
		}
	}
	return api.LogicalModel{}, api.ErrNotFound
}
func (f *fakeStore) ModelByLegacyID(_ context.Context, legacy string) (api.LogicalModel, error) {
	for _, m := range f.models {
		if m.ArchivedAt.IsZero() {
			for _, id := range m.LegacyModelIDs {
				if id == legacy {
					return m, nil
				}
			}
		}
	}
	return api.LogicalModel{}, api.ErrNotFound
}
func (f *fakeStore) PublishRevision(_ context.Context, modelID string, spec, defaults json.RawMessage, actor string, now time.Time) (api.Revision, error) {
	m, ok := f.models[modelID]
	if !ok || !m.ArchivedAt.IsZero() {
		return api.Revision{}, api.ErrNotFound
	}
	f.nextVers++
	rev := api.Revision{ID: modelID + ":r" + string(rune('0'+f.nextVers)), LogicalModelID: modelID, Version: f.nextVers,
		CapabilitySpec: spec, DefaultOptions: defaults, CreatedBy: actor, CreatedAt: now}
	f.publish = append(f.publish, rev)
	m.RevisionSequence = f.nextVers
	m.ActiveRevisionID = rev.ID
	f.models[modelID] = m
	return rev, nil
}

func TestPublish_AlwaysCreatesNewImmutableRevision(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store := &fakeStore{models: map[string]api.LogicalModel{"m1": {ID: "m1", Code: "video-x", Capability: "video"}}}
	g, err := New(Deps{Store: store, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	first, err := g.Publish(context.Background(), "m1", json.RawMessage(`{"capability":"video"}`), json.RawMessage(`{}`), "admin")
	if err != nil {
		t.Fatal(err)
	}
	second, err := g.Publish(context.Background(), "m1", json.RawMessage(`{"capability":"video","operations":["text_to_video"]}`), json.RawMessage(`{}`), "admin")
	if err != nil {
		t.Fatal(err)
	}
	if first.ID == second.ID || first.Version != 1 || second.Version != 2 {
		t.Fatalf("revision identities not monotonic: %+v %+v", first, second)
	}
	got, _ := store.Model(context.Background(), "m1")
	if got.ActiveRevisionID != second.ID || got.RevisionSequence != 2 || !got.ArchivedAt.IsZero() {
		t.Fatalf("active revision not advanced atomically: %+v", got)
	}
	if len(store.publish) != 2 {
		t.Fatal("publish mutated an existing revision instead of inserting")
	}
	if _, err := g.Publish(context.Background(), "missing", json.RawMessage(`{}`), json.RawMessage(`{}`), "admin"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("missing model publish = %v", err)
	}
}

func TestResolve_LegacyModelIDFallback(t *testing.T) {
	store := &fakeStore{models: map[string]api.LogicalModel{
		"m1": {ID: "m1", Code: "new-code", LegacyModelIDs: []string{"legacy-one", "legacy-two"}},
	}}
	g, _ := New(Deps{Store: store, Now: time.Now})
	if m, err := g.Resolve(context.Background(), "legacy-two"); err != nil || m.ID != "m1" {
		t.Fatalf("legacy resolve = %+v err=%v", m, err)
	}
	if _, err := g.Resolve(context.Background(), "gone"); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("unknown resolve = %v", err)
	}
}

func TestPublish_RejectsEmptySpecAndNormalizesEmptyDefaults(t *testing.T) {
	store := &fakeStore{models: map[string]api.LogicalModel{"m1": {ID: "m1", Code: "video-x", Capability: "video"}}}
	g, _ := New(Deps{Store: store, Now: time.Now})
	if _, err := g.Publish(context.Background(), "m1", nil, nil, "admin"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty spec = %v, want ErrInvalid", err)
	}
	rev, err := g.Publish(context.Background(), "m1", json.RawMessage(`{"capability":"video"}`), nil, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if string(rev.DefaultOptions) != "{}" {
		t.Fatalf("empty defaults = %q, want normalized \"{}\"", rev.DefaultOptions)
	}
}

func TestValidateRevision_RejectsMalformedJSON(t *testing.T) {
	g, _ := New(Deps{Store: &fakeStore{models: map[string]api.LogicalModel{}}, Now: time.Now})
	if err := g.ValidateRevision(json.RawMessage(`{`), json.RawMessage(`{}`)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad spec = %v", err)
	}
	if err := g.ValidateRevision(json.RawMessage(`[]`), json.RawMessage(`{}`)); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("non-object spec = %v", err)
	}
}
