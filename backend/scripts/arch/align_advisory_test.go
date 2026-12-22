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

// alignmentAxisFixture mirrors the capability contract split: the contract
// interface lives in a per-axis file (capability/<x>/api/<axis>.go), not in a
// file named contract.go. The contract interface mirrors the capability
// Module's Authorize method shape (the canvas <-> identity pattern) and adds
// one method the Module does not have, so the consumer port can only be
// matched through the contract.
func alignmentAxisFixture() map[string]string {
	return map[string]string{
		"capability/identity/api/principal.go": `package api

import "context"

type Principal struct{}
type AccessRequest struct{}

// TargetAuthorizer is the identity contract. Its Authorize method has the same
// shape as identity.Module.Authorize.
type TargetAuthorizer interface {
	Authorize(ctx context.Context, p Principal, request AccessRequest) error
	Revoke(ctx context.Context, p Principal) error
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

type AccessAuthorizer interface {
	Authorize(ctx context.Context, p Principal, request AccessRequest) error
	Revoke(ctx context.Context, p Principal) error
}
`,
	}
}

// TestAlignmentAdvisory_ScansContractInterfacesDeclaredInAnyApiFile is the
// meta fixture for the contract scan range: the contract interface lives in a
// per-axis file, so a scan that only reads files named contract.go finds
// nothing and this test goes red.
func TestAlignmentAdvisory_ScansContractInterfacesDeclaredInAnyApiFile(t *testing.T) {
	notes := alignmentNotes(fixture(t, alignmentAxisFixture()), "")
	if len(notes) != 1 {
		t.Fatalf("expected 1 note, got %d: %v", len(notes), notes)
	}
	if !strings.Contains(notes[0], "capability/identity/api.TargetAuthorizer") {
		t.Fatalf("expected the axis-file contract interface to be scanned, got: %s", notes[0])
	}
	if !strings.Contains(notes[0], "align the consumer port to capability/identity's contract first") {
		t.Fatalf("expected a contract-alignment hint, got: %s", notes[0])
	}
}

// TestAlignmentAdvisory_CollectsContractInterfacesFromEveryApiFile pins the
// collection itself: every exported interface of a capability api package is
// collected, whatever file declares it.
func TestAlignmentAdvisory_CollectsContractInterfacesFromEveryApiFile(t *testing.T) {
	got := collectContractInterfaces(fixture(t, alignmentAxisFixture()), "capability/identity")
	for _, iface := range got {
		if iface.name == "TargetAuthorizer" {
			if len(iface.methods) != 2 {
				t.Fatalf("expected 2 methods on TargetAuthorizer, got %d", len(iface.methods))
			}
			return
		}
	}
	t.Fatalf("TargetAuthorizer (declared in capability/identity/api/principal.go) was not collected: %v", got)
}

// TestAlignmentAdvisory_DoesNotReadCapabilityDependencyPortsAsContracts pins
// the judgment that separates the two axes inside a capability api package:
// deps.go declares the ports a capability REQUIRES, not the contract it
// offers. Reading it as a contract would tell a consumer to align its port
// to a dependency port of the wrong owner.
func TestAlignmentAdvisory_DoesNotReadCapabilityDependencyPortsAsContracts(t *testing.T) {
	files := map[string]string{
		"capability/task/api/deps.go": `package api

import "context"

type Order struct{}

// Orders is the billing order port the task capability needs injected.
type Orders interface {
	Order(ctx context.Context, orderID string) (Order, error)
}
`,
		"capability/task/module.go": `package task

type Module struct{}

func New() (*Module, error) { return &Module{}, nil }
`,
		"modules/drama/api/deps.go": `package api

import "context"

type BillingOrder struct{}

type BillingReader interface {
	Order(ctx context.Context, orderID string) (BillingOrder, error)
}
`,
	}
	if notes := alignmentNotes(fixture(t, files), ""); len(notes) != 0 {
		t.Fatalf("a capability dependency port must not be read as a contract, got %v", notes)
	}
}
