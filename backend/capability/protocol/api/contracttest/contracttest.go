// Package contracttest exercises the protocol registry contract using only api/
// and in-memory adapters.
package contracttest

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/protocol/api"
)

type memoryAdapter struct {
	meta api.Metadata
}

func (m memoryAdapter) Metadata() api.Metadata { return m.meta }
func (m memoryAdapter) Options() map[string]map[string]any {
	return map[string]map[string]any{"ratio": {"values": []string{"16:9", "1:1"}, "default": "16:9"}}
}
func (m memoryAdapter) BuildCreate(context.Context, api.RequestContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, errors.New("not used")
}
func (m memoryAdapter) ParseCreate(context.Context, []byte) (api.CreateResult, error) {
	return api.CreateResult{}, errors.New("not used")
}
func (m memoryAdapter) BuildPoll(context.Context, api.PollContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, errors.New("not used")
}
func (m memoryAdapter) ParsePoll(context.Context, api.PollContext, []byte) (api.PollResult, error) {
	return api.PollResult{}, errors.New("not used")
}
func (m memoryAdapter) BuildCancel(context.Context, api.PollContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, errors.New("not used")
}

func adapter(id string, capability api.Capability, enabled bool, aliases ...string) api.Adapter {
	return memoryAdapter{api.Metadata{
		ID: id, Version: "1.0.0", Name: id, Categories: []api.Capability{capability},
		Scopes: []api.Surface{api.Surface("canvas")}, Enabled: enabled, LegacyAliases: aliases,
	}}
}

// Run proves explicit registration, alias resolution, filtering and frozen
// uniqueness.
func Run[T api.Registry](t *testing.T, newRegistry func(api.Deps) (T, error)) {
	t.Helper()
	t.Run("resolve_alias_and_list_filters", func(t *testing.T) {
		reg, err := newRegistry(api.Deps{Adapters: []api.Adapter{
			adapter("new-video", api.CapabilityVideo, true, "legacy-video"),
			adapter("off-video", api.CapabilityVideo, false),
			adapter("chat", api.CapabilityText, true),
		}})
		if err != nil {
			t.Fatalf("new: %v", err)
		}
		if got, ok := reg.Resolve("legacy-video"); !ok || got.Metadata().ID != "new-video" {
			t.Fatalf("alias resolution failed: %v", got)
		}
		if _, ok := reg.Resolve("missing"); ok {
			t.Fatal("missing id resolved")
		}
		visible := reg.List(api.Surface("canvas"), api.CapabilityVideo, false)
		if len(visible) != 1 || visible[0].ID != "new-video" {
			t.Fatalf("visible video list = %+v", visible)
		}
		if all := reg.List("", "", true); len(all) != 3 {
			t.Fatalf("include unavailable list = %d", len(all))
		}
		if !reg.IsCapability("new-video", api.CapabilityVideo) || reg.IsCapability("off-video", api.CapabilityVideo) {
			t.Fatal("IsCapability did not respect enabled flag")
		}
		optionAdapter, ok := mustResolve(t, reg, "new-video").(api.OptionCapability)
		if !ok || len(optionAdapter.Options()["ratio"]) == 0 {
			t.Fatalf("OptionCapability facet was not exposed: %#v", optionAdapter)
		}
	})
	t.Run("duplicate_id_or_alias_is_rejected", func(t *testing.T) {
		_, err := newRegistry(api.Deps{Adapters: []api.Adapter{
			adapter("first", api.CapabilityText, true, "shared"),
			adapter("second", api.CapabilityImage, true, "shared"),
		}})
		if !errors.Is(err, api.ErrDuplicateAdapter) {
			t.Fatalf("alias collision = %v", err)
		}
		if _, err := newRegistry(api.Deps{Adapters: []api.Adapter{memoryAdapter{}}}); !errors.Is(err, api.ErrInvalidMetadata) {
			t.Fatalf("empty metadata = %v", err)
		}
	})
}

func mustResolve(t *testing.T, reg api.Registry, id string) api.Adapter {
	t.Helper()
	adapter, ok := reg.Resolve(id)
	if !ok {
		t.Fatalf("adapter %q did not resolve", id)
	}
	return adapter
}

// DepsWithManifests is a test-only constructor that keeps api/deps.go names out
// of capability tests (G3 only allows module.go and assembly to spell them).
func DepsWithManifests(raw [][]byte) api.Deps { return api.Deps{Manifests: raw} }
