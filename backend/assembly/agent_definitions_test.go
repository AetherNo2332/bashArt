package assembly

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	"bashart/backend/capability/agent/route"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/toolapi"
)

type definitionTestProvider struct{ specs []toolapi.Spec }

func (p *definitionTestProvider) Tools() []toolapi.Spec {
	return append([]toolapi.Spec(nil), p.specs...)
}
func (p *definitionTestProvider) Invoke(context.Context, toolapi.Call) (toolapi.Result, error) {
	return toolapi.Result{}, errors.New("not invoked in definition resolver tests")
}

type definitionTestModels struct {
	models []logicalmodelapi.LogicalModel
	err    error
	calls  int
}

func (m *definitionTestModels) Models(context.Context, bool) ([]logicalmodelapi.LogicalModel, error) {
	m.calls++
	if m.err != nil {
		return nil, m.err
	}
	return append([]logicalmodelapi.LogicalModel(nil), m.models...), nil
}

func definitionTestCatalog(t *testing.T) *route.T {
	t.Helper()
	p := &definitionTestProvider{specs: []toolapi.Spec{
		{Name: "critique.report.read", Version: 2, InputSchema: json.RawMessage(`{"type":"object"}`),
			Write: false, Approval: toolapi.ApprovalNone},
		{Name: "drama.episode.read", Version: 3, Scopes: []string{"drama"},
			InputSchema: json.RawMessage(`{"type":"object"}`), Write: false, Approval: toolapi.ApprovalNone},
	}}
	catalog, err := route.New(route.Deps{Providers: []toolapi.Provider{p}})
	if err != nil {
		t.Fatalf("route.New: %v", err)
	}
	return catalog
}

func TestPlatformAgentDefinitionResolverUsesFrozenCatalogAndEffectiveScope(t *testing.T) {
	ctx := context.Background()
	models := &definitionTestModels{models: []logicalmodelapi.LogicalModel{
		{ID: "lm_z", Code: "z-text", Capability: "text", Enabled: true},
		{ID: "lm_disabled", Code: "a-disabled", Capability: "text", Enabled: false},
		{ID: "lm_img", Code: "a-image", Capability: "image", Enabled: true},
		{ID: "lm_a", Code: "a-text", Capability: "text", Enabled: true},
	}}
	resolver := newPlatformAgentDefinitionResolver(definitionTestCatalog(t), models)
	def, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{
		Scope: dto.ScopeRef{Type: "drama", ID: "work_01"},
	})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if def.ID != DefaultAgentDefinitionID || def.Version != DefaultAgentDefinitionVersion ||
		def.ModelID != "a-text" || def.ModelContextWindow <= 0 || def.MaxTokensPerStep <= 0 ||
		def.MaxSteps <= 0 || def.MaxCostMicrocredits <= 0 {
		t.Fatalf("resolved definition = %+v", def)
	}
	if len(def.Tools) != 2 || len(def.ToolNames) != 2 ||
		def.Tools[0].Name != "critique.report.read" || def.Tools[0].Version != 2 ||
		def.Tools[1].Name != "drama.episode.read" || def.Tools[1].Version != 3 ||
		def.ToolNames[0] != "critique.report.read" || def.ToolNames[1] != "drama.episode.read" {
		t.Fatalf("scope-filtered tools = %+v names=%v", def.Tools, def.ToolNames)
	}
	asset, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{Scope: dto.ScopeRef{Type: "asset", ID: "asset_01"}})
	if err != nil || len(asset.Tools) != 1 || asset.Tools[0].Name != "critique.report.read" {
		t.Fatalf("asset scope tools = %+v %v", asset.Tools, err)
	}
	episode, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{Scope: dto.ScopeRef{Type: "drama_episode", ID: "ep_01"}})
	if err != nil || len(episode.Tools) != 2 {
		t.Fatalf("drama_episode effective scope must include work-scoped drama tools: %+v %v", episode.Tools, err)
	}
	// Exact-version and exact-id pins fail closed; the resolver never falls
	// back to "latest" or a fabricated definition.
	if _, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{
		Scope: dto.ScopeRef{Type: "drama", ID: "work_01"}, DefinitionID: "someone.else",
	}); !errors.Is(err, agentapi.ErrDefinitionNotFound) {
		t.Fatalf("unknown definition: %v", err)
	}
	if _, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{
		Scope: dto.ScopeRef{Type: "drama", ID: "work_01"}, DefinitionID: DefaultAgentDefinitionID, Version: 2,
	}); !errors.Is(err, agentapi.ErrDefinitionMismatch) {
		t.Fatalf("missing exact version: %v", err)
	}
	if _, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{
		Scope: dto.ScopeRef{Type: "canvas", ID: "c1"},
	}); !errors.Is(err, agentapi.ErrScopeNotEnabled) {
		t.Fatalf("disabled scope: %v", err)
	}
}

func TestPlatformAgentDefinitionResolverFailsClosedWithoutTextModel(t *testing.T) {
	ctx := context.Background()
	scope := dto.ScopeRef{Type: "asset", ID: "asset_01"}
	noText := &definitionTestModels{models: []logicalmodelapi.LogicalModel{
		{ID: "lm_img", Code: "img", Capability: "image", Enabled: true},
	}}
	resolver := newPlatformAgentDefinitionResolver(definitionTestCatalog(t), noText)
	if _, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{Scope: scope}); !errors.Is(err, agentapi.ErrDefinitionNotFound) {
		t.Fatalf("no enabled text model: %v", err)
	}
	broken := &definitionTestModels{err: errors.New("catalog unavailable")}
	resolver = newPlatformAgentDefinitionResolver(definitionTestCatalog(t), broken)
	if _, err := resolver.Resolve(ctx, agentapi.ResolveDefinitionRequest{Scope: scope}); err == nil {
		t.Fatal("model catalog failure must fail closed")
	}
}

func TestPlatformAgentScopeGateAndAuthorizerFailClosed(t *testing.T) {
	ctx := context.Background()
	gate := newPlatformAgentScopeGate()
	caller := dto.Caller{UserID: "alice"}
	for _, typ := range []string{"asset", "drama", "drama_episode"} {
		if err := gate.CheckScope(ctx, caller, dto.ScopeRef{Type: typ, ID: "id_1"}); err != nil {
			t.Fatalf("%s must be enabled: %v", typ, err)
		}
	}
	if err := gate.CheckScope(ctx, caller, dto.ScopeRef{Type: "canvas", ID: "id_1"}); !errors.Is(err, agentapi.ErrScopeNotEnabled) {
		t.Fatalf("canvas scope must not be advertised before its providers exist: %v", err)
	}
	if err := gate.CheckScope(ctx, caller, dto.ScopeRef{Type: "drama", ID: ""}); !errors.Is(err, agentapi.ErrScopeNotEnabled) {
		t.Fatalf("empty scope id: %v", err)
	}
	if err := gate.CheckScope(ctx, dto.Caller{}, dto.ScopeRef{Type: "drama", ID: "id_1"}); !errors.Is(err, agentapi.ErrDenied) {
		t.Fatalf("missing caller: %v", err)
	}
	// Nil identity is always denied; no fallback principal is invented.
	auth := newPlatformAgentAuthorizer(nil)
	if err := auth.Authorize(ctx, caller, agentapi.ActionWriteSession, agentapi.AuthTarget{OwnerUserID: "alice"}); !errors.Is(err, agentapi.ErrDenied) {
		t.Fatalf("unwired authorizer: %v", err)
	}
	if err := auth.Authorize(ctx, caller, agentapi.ActionReadSession, agentapi.AuthTarget{OwnerUserID: "bob"}); !errors.Is(err, agentapi.ErrDenied) {
		t.Fatalf("cross-owner target: %v", err)
	}
}
