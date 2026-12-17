package main

import (
	"strings"
	"testing"
)

func alignmentFixture(portBody string) map[string]string {
	return map[string]string{
		"capability/identity/api/contract.go": `package api

import "context"

type Principal struct{}
type AccessRequest struct{}

type TargetAuthorizer interface {
	Authorize(ctx context.Context, p Principal, request AccessRequest) error
}
`,
		"capability/identity/module.go": `package identity

import "context"

type Principal struct{}
type AccessRequest struct{}

type Module struct{}

func New() (*Module, error) { return &Module{}, nil }

func (m *Module) Authorize(ctx context.Context, p Principal, req AccessRequest) error { return nil }
`,
		"modules/canvas/api/deps.go": `package api

import "context"

type Principal struct{}
type AccessRequest struct{}

` + portBody,
	}
}

func TestAlignmentAdvisory_DirectInjectionHintWithoutFailing(t *testing.T) {
	files := alignmentFixture(`type Authorizer interface {
	Authorize(ctx context.Context, p Principal, request AccessRequest) error
}
`)
	notes := alignmentNotes(fixture(t, files), "")
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d: %v", len(notes), notes)
	}
	if !strings.Contains(notes[0], "modules/canvas/api.Authorizer") ||
		!strings.Contains(notes[0], "capability/identity.Module") ||
		!strings.Contains(notes[0], "no translation/projection/cache adapter") {
		t.Fatalf("unexpected note: %s", notes[0])
	}
	if !strings.Contains(notes[0], "add var _ api.Authorizer = (*identity.Module)(nil) in assembly/") {
		t.Fatalf("expected compile-time assertion hint, got: %s", notes[0])
	}

	obs := captureObserve(t, func() { runAlignmentAdvisory(fixture(t, files), "") })
	if !strings.Contains(obs, "arch: observe: capability alignment:") {
		t.Fatalf("expected advisory observe output, got %q", obs)
	}
}

func TestAlignmentAdvisory_ReportsExistingCompileTimeAssertion(t *testing.T) {
	files := alignmentFixture(`type Authorizer interface {
	Authorize(ctx context.Context, p Principal, request AccessRequest) error
}
`)
	files["assembly/canvas.go"] = `package assembly

import (
	canvasapi "example.test/backend/modules/canvas/api"
	"example.test/backend/capability/identity"
)

var _ canvasapi.Authorizer = (*identity.Module)(nil)
`
	notes := alignmentNotes(fixture(t, files), "")
	if len(notes) != 1 || !strings.Contains(notes[0], "compile-time assertion present") {
		t.Fatalf("expected assertion-present note, got %v", notes)
	}
}

func TestAlignmentAdvisory_SameShapeAsContractAlignsToCapabilityNotFoundation(t *testing.T) {
	files := map[string]string{
		"capability/assets/api/contract.go": `package api

import "context"

type Asset struct{}
type AssetVersion struct{}

type AssetCatalog interface {
	Get(ctx context.Context, ownerUserID, assetID string) (Asset, error)
	Pin(ctx context.Context, ownerUserID, assetID string, version int32) (AssetVersion, error)
}
`,
		"capability/assets/module.go": `package assets

type Module struct{}

func New() (*Module, error) { return &Module{}, nil }

func (m *Module) Unrelated() {}
`,
		"modules/canvas/api/deps.go": `package api

import "context"

type Asset struct{}

type AssetResolver interface {
	Get(ctx context.Context, ownerUserID, assetID string) (Asset, error)
}
`,
	}
	notes := alignmentNotes(fixture(t, files), "")
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d: %v", len(notes), notes)
	}
	if !strings.Contains(notes[0], "capability/assets/api.AssetCatalog") ||
		!strings.Contains(notes[0], "keep capability DTOs in capability/assets/api") ||
		!strings.Contains(notes[0], "do NOT move assets/business DTOs into foundation") ||
		!strings.Contains(notes[0], "thin DTO forwarding") {
		t.Fatalf("unexpected note: %s", notes[0])
	}
	if strings.Contains(notes[0], "promote the shared pure DTO") {
		t.Fatalf("advisory must not suggest sinking capability DTOs into foundation: %s", notes[0])
	}
}

func TestAlignmentAdvisory_SilentWhenPortHasNoCapabilityCounterpart(t *testing.T) {
	files := map[string]string{
		"capability/identity/module.go": `package identity

type Module struct{}

func New() (*Module, error) { return &Module{}, nil }

func (m *Module) Authorize() error { return nil }
`,
		"modules/canvas/api/deps.go": `package api

import "context"

type Store interface {
	Snapshot(ctx context.Context, ownerScope, canvasID string) (string, error)
}
`,
	}
	if notes := alignmentNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("expected no notes, got %v", notes)
	}
}
