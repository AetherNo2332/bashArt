package catalog

import (
	"context"
	"errors"
	"testing"
	"time"

	"bashart/backend/modules/workbench/api"
)

type fakeStore struct {
	tools   map[string]api.Tool
	presets map[string]api.Preset
}

func newFakeStore() *fakeStore {
	return &fakeStore{tools: map[string]api.Tool{}, presets: map[string]api.Preset{}}
}
func (s *fakeStore) ListTools(context.Context, bool) ([]api.Tool, error) {
	out := make([]api.Tool, 0, len(s.tools))
	for _, tool := range s.tools {
		out = append(out, tool)
	}
	return out, nil
}
func (s *fakeStore) Tool(_ context.Context, id string) (api.Tool, error) {
	tool, ok := s.tools[id]
	if !ok {
		return api.Tool{}, api.ErrNotFound
	}
	return tool, nil
}
func (s *fakeStore) SaveTool(_ context.Context, tool api.Tool, _ time.Time) (api.Tool, error) {
	s.tools[tool.ID] = tool
	return tool, nil
}
func (s *fakeStore) DeleteTool(_ context.Context, id string) error {
	delete(s.tools, id)
	return nil
}
func (s *fakeStore) ListPresets(_ context.Context, toolID string, _ bool) ([]api.Preset, error) {
	out := []api.Preset{}
	for _, preset := range s.presets {
		if toolID == "" || preset.ToolID == toolID {
			out = append(out, preset)
		}
	}
	return out, nil
}
func (s *fakeStore) Preset(_ context.Context, id string) (api.Preset, error) {
	preset, ok := s.presets[id]
	if !ok {
		return api.Preset{}, api.ErrNotFound
	}
	return preset, nil
}
func (s *fakeStore) SavePreset(_ context.Context, preset api.Preset, _ time.Time) (api.Preset, error) {
	s.presets[preset.ID] = preset
	return preset, nil
}
func (s *fakeStore) DeletePreset(_ context.Context, id string) error {
	delete(s.presets, id)
	return nil
}

func catalogFixture() (*T, *fakeStore) {
	store := newFakeStore()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	store.tools["tool-1"] = api.Tool{ID: "tool-1", Kind: "video", Name: "Video", Enabled: true,
		Version: 1, CreatedAt: now, UpdatedAt: now,
		CapabilityJSON: `{"capability":"video","operation":"","options":["resolution"],"reference_slots":[{"key":"first","kind":"image","roles":["first_frame"],"required":false},{"key":"refs","kind":"image","roles":["reference"]}]}`}
	store.presets["preset-1"] = api.Preset{ID: "preset-1", ToolID: "tool-1", Name: "Preset", Enabled: true, DefaultParamsJSON: `{}`}
	seq := 0
	svc, err := New(Deps{Store: store, Now: func() time.Time { return now },
		NewID: func() (string, error) { seq++; return "id-" + string(rune('a'+seq)), nil }})
	if err != nil {
		panic(err)
	}
	return svc, store
}

func TestResolve_ValidatesPresetAndReferenceSlots(t *testing.T) {
	svc, store := catalogFixture()
	out, err := svc.Resolve(context.Background(), ResolveInput{ToolID: "tool-1", PresetID: "preset-1", EnabledOnly: true,
		References: []api.Reference{{ResourceID: "res-1", Kind: "image", Role: "first-frame"}}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Tool.ID != "tool-1" || out.Preset.ID != "preset-1" || out.Capability != "video" ||
		out.References[0].Role != "first_frame" || len(out.Options) != 1 {
		t.Fatalf("resolve output = %+v", out)
	}
	if _, err := svc.Resolve(context.Background(), ResolveInput{ToolID: "tool-1",
		References: []api.Reference{{ResourceID: "res-1", Kind: "image", Role: "first_frame"},
			{ResourceID: "res-2", Kind: "image", Role: "first_frame"}}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("duplicate frame err=%v", err)
	}
	if _, err := svc.Resolve(context.Background(), ResolveInput{ToolID: "tool-1",
		References: []api.Reference{{ResourceID: "res-1", Kind: "audio", Role: "reference"}}}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("unaccepted reference err=%v", err)
	}
	store.tools["tool-1"] = api.Tool{ID: "tool-1", Kind: "image", Enabled: false,
		CapabilityJSON: `{"capability":"image","reference_slots":[{"key":"must","kind":"image","required":true}]}`}
	if _, err := svc.Resolve(context.Background(), ResolveInput{ToolID: "tool-1", EnabledOnly: true}); !errors.Is(err, api.ErrDisabled) {
		t.Fatalf("disabled tool err=%v", err)
	}
	if _, err := svc.Resolve(context.Background(), ResolveInput{ToolID: "tool-1", EnabledOnly: false}); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("missing required slot err=%v", err)
	}
}

func TestCatalogApply_SaveIncrementsVersionAndValidatesJSON(t *testing.T) {
	svc, store := catalogFixture()
	ctx := context.Background()
	cmd := &Command{Kind: "save_tool", Actor: "admin-1", Tool: api.Tool{ID: "tool-1", Kind: "video", Name: "Updated",
		CapabilityJSON: `{"capability":"video","operation":"text_to_video"}`}}
	if err := svc.Apply(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	if cmd.Tool.Version != 2 || cmd.Tool.CreatedAt.IsZero() || cmd.Tool.UpdatedBy != "admin-1" {
		t.Fatalf("saved tool = %+v", cmd.Tool)
	}
	bad := &Command{Kind: "save_tool", Actor: "admin-1", Tool: api.Tool{Kind: "image", Name: "Bad",
		CapabilityJSON: `{broken`}}
	if err := svc.Apply(ctx, bad); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("bad tool json err=%v", err)
	}
	preset := &Command{Kind: "save_preset", Actor: "admin-1", Preset: api.Preset{ToolID: "tool-1", Name: "New", DefaultParamsJSON: `{}`}}
	if err := svc.Apply(ctx, preset); err != nil || preset.Preset.ID == "" || preset.Preset.Version != 1 {
		t.Fatalf("preset = %+v err=%v", preset, err)
	}
	if err := svc.Apply(ctx, &Command{Kind: "delete_preset", Actor: "admin-1", ID: preset.Preset.ID}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.presets[preset.Preset.ID]; ok {
		t.Fatal("deleted preset still stored")
	}
	if err := svc.Apply(ctx, &Command{Kind: "delete_tool", Actor: "admin-1", ID: "tool-1"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.tools["tool-1"]; ok {
		t.Fatal("deleted tool still stored")
	}
}
