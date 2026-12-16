package registry

import (
	"context"
	"errors"
	"testing"

	"bashart/backend/capability/protocol/api"
)

type stubAdapter struct {
	meta api.Metadata
}

func (a stubAdapter) Metadata() api.Metadata { return a.meta }
func (a stubAdapter) BuildCreate(context.Context, api.RequestContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, errors.New("not used")
}
func (a stubAdapter) ParseCreate(context.Context, []byte) (api.CreateResult, error) {
	return api.CreateResult{}, errors.New("not used")
}
func (a stubAdapter) BuildPoll(context.Context, api.PollContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, errors.New("not used")
}
func (a stubAdapter) ParsePoll(context.Context, api.PollContext, []byte) (api.PollResult, error) {
	return api.PollResult{}, errors.New("not used")
}
func (a stubAdapter) BuildCancel(context.Context, api.PollContext) (api.RequestSpec, error) {
	return api.RequestSpec{}, errors.New("not used")
}

func TestRegistryFreezesResolveListAndRejectsAliasCollision(t *testing.T) {
	a := stubAdapter{api.Metadata{ID: "vendor.video.v1", Version: "1", Name: "V", Categories: []api.Capability{api.CapabilityVideo}, Scopes: []api.Surface{api.Surface("canvas")}, LegacyAliases: []string{"legacy-video"}, Enabled: true}}
	b := stubAdapter{api.Metadata{ID: "disabled.video", Version: "1", Categories: []api.Capability{api.CapabilityVideo}, Scopes: []api.Surface{api.Surface("canvas")}, Enabled: false, UnavailableReason: "missing key"}}
	reg, err := New(Deps{Adapters: []api.Adapter{a, b}})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if got, ok := reg.Resolve("legacy-video"); !ok || got.Metadata().ID != a.meta.ID {
		t.Fatalf("legacy alias did not resolve: %v", ok)
	}
	if reg.IsCapability("disabled.video", api.CapabilityVideo) {
		t.Fatal("disabled adapter advertised as usable")
	}
	if got := reg.List(api.Surface("canvas"), api.CapabilityVideo, false); len(got) != 1 || got[0].ID != a.meta.ID {
		t.Fatalf("enabled list = %+v", got)
	}
	if got := reg.List("", "", true); len(got) != 2 {
		t.Fatalf("include-unavailable list = %d", len(got))
	}
	clash := stubAdapter{api.Metadata{ID: "second", Version: "1", Categories: []api.Capability{api.CapabilityText}, LegacyAliases: []string{"legacy-video"}, Enabled: true}}
	if _, err := New(Deps{Adapters: []api.Adapter{a, clash}}); !errors.Is(err, api.ErrDuplicateAdapter) {
		t.Fatalf("alias collision = %v, want ErrDuplicateAdapter", err)
	}
	if _, err := New(Deps{Adapters: []api.Adapter{stubAdapter{}}}); !errors.Is(err, api.ErrInvalidMetadata) {
		t.Fatalf("empty metadata = %v, want ErrInvalidMetadata", err)
	}
}

func TestRegistryIgnoresLaterMutationOfCallerSlice(t *testing.T) {
	meta := api.Metadata{ID: "one", Version: "1", Categories: []api.Capability{api.CapabilityText}, Enabled: true}
	list := []api.Adapter{stubAdapter{meta}}
	reg, err := New(Deps{Adapters: list})
	if err != nil {
		t.Fatal(err)
	}
	list[0] = stubAdapter{api.Metadata{ID: "swapped", Version: "1", Enabled: true}}
	if a, ok := reg.Resolve("one"); !ok || a.Metadata().ID != "one" {
		t.Fatal("registry retained the caller's mutable slice")
	}
}
