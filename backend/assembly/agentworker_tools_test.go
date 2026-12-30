package assembly

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bashart/backend/capability/agentgateway"
	"bashart/backend/capability/agentgateway/operations"
	agentgatewayhttp "bashart/backend/capability/agentgateway/surface/http"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/toolapi"
	route "bashart/backend/foundation/toolcatalog"
	agentcontextapi "bashart/backend/foundation/turncontext"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

const (
	agentWorkerTestServiceToken  = "agent-worker-test-service-token"
	agentWorkerTestDelegationKey = "agent-worker-test-delegation-key"
	agentWorkerTestApprovalKey   = "agent-worker-test-approval-key"
	agentWorkerTestOwner         = "alice"
	agentWorkerTestOtherOwner    = "bob"
)

func agentWorkerTestInputSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"report_id":{"type":"string","minLength":1,"maxLength":64}},"required":["report_id"],"additionalProperties":false}`)
}

func agentWorkerTestEmptySchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{}}`)
}

func agentWorkerTestDefaultSpecs() []toolapi.Spec {
	return []toolapi.Spec{
		{Name: "test.tool.read", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"asset", "canvas", "drama", "drama_episode", "platform"}, InputSchema: agentWorkerTestInputSchema(),
			Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "none", PerCall: 0}},
		{Name: "test.tool.write", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"asset"}, InputSchema: agentWorkerTestInputSchema(),
			Write: true, Approval: toolapi.ApprovalAlways, Cost: toolapi.CostHint{Unit: "task", PerCall: 0, Note: "charged by task"}},
		{Name: "test.tool.policy", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"asset"}, InputSchema: agentWorkerTestInputSchema(),
			Write: true, Approval: toolapi.ApprovalByPolicy, Cost: toolapi.CostHint{Unit: "none", PerCall: 0}},
		{Name: "test.tool.drama", Version: 1, Surfaces: []string{"agent"}, Scopes: []string{"drama"}, InputSchema: agentWorkerTestEmptySchema(),
			Write: false, Approval: toolapi.ApprovalNone, Cost: toolapi.CostHint{Unit: "", PerCall: 0}},
	}
}

type agentWorkerTestOwners struct {
	mu          sync.Mutex
	principals  map[string]identityapi.Principal
	lookupErr   map[string]error
	authorizeFn func(identityapi.Principal, identityapi.AccessRequest) error
	authorized  []identityapi.AccessRequest
}

func newAgentWorkerTestOwners() *agentWorkerTestOwners {
	return &agentWorkerTestOwners{
		principals: map[string]identityapi.Principal{
			"alice":     {UserID: "alice", Status: "active"},
			"bob":       {UserID: "bob", Status: "active"},
			"suspended": {UserID: "suspended", Status: "suspended"},
		},
		lookupErr: map[string]error{},
	}
}

func (o *agentWorkerTestOwners) TaskPrincipal(_ context.Context, userID string) (identityapi.Principal, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if err, ok := o.lookupErr[userID]; ok {
		return identityapi.Principal{}, err
	}
	principal, ok := o.principals[userID]
	if !ok {
		return identityapi.Principal{}, identityapi.ErrUnauthenticated
	}
	return principal, nil
}

func (o *agentWorkerTestOwners) Authorize(_ context.Context, principal identityapi.Principal, request identityapi.AccessRequest) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.authorized = append(o.authorized, request)
	if o.authorizeFn != nil {
		return o.authorizeFn(principal, request)
	}
	current, ok := o.principals[principal.UserID]
	if !ok || current.Status != "active" || principal.Status != "active" {
		return identityapi.ErrDenied
	}
	return nil
}

func (o *agentWorkerTestOwners) authorizedCalls() []identityapi.AccessRequest {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]identityapi.AccessRequest(nil), o.authorized...)
}

type agentWorkerTestModels struct {
	mu        sync.Mutex
	items     []logicalmodelapi.LogicalModel
	revisions map[string]logicalmodelapi.Revision
	err       error
}

func (m *agentWorkerTestModels) Models(context.Context, bool) ([]logicalmodelapi.LogicalModel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return nil, m.err
	}
	return append([]logicalmodelapi.LogicalModel(nil), m.items...), nil
}

func (m *agentWorkerTestModels) Revision(_ context.Context, id string) (logicalmodelapi.Revision, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return logicalmodelapi.Revision{}, m.err
	}
	revision, ok := m.revisions[id]
	if !ok {
		return logicalmodelapi.Revision{}, logicalmodelapi.ErrNotFound
	}
	return revision, nil
}

func agentWorkerTestDefaultModels() []logicalmodelapi.LogicalModel {
	return []logicalmodelapi.LogicalModel{
		{ID: "lm-b", Code: "model-b", Capability: "text", Enabled: true},
		{ID: "lm-a2", Code: "model-a", Capability: "text", Enabled: true},
		{ID: "lm-a1", Code: "model-a", Capability: "text", Enabled: true},
		{ID: "lm-img", Code: "image-x", Capability: "image", Enabled: true},
		{ID: "lm-off", Code: "old-text", Capability: "text", Enabled: false},
	}
}

type agentWorkerTestToolProvider struct {
	specs []toolapi.Spec
	mu    sync.Mutex
	calls []toolapi.Call
	fn    func(ctx context.Context, call toolapi.Call) (toolapi.Result, error)
}

func (p *agentWorkerTestToolProvider) Tools() []toolapi.Spec {
	return append([]toolapi.Spec(nil), p.specs...)
}

func (p *agentWorkerTestToolProvider) Invoke(ctx context.Context, call toolapi.Call) (toolapi.Result, error) {
	p.mu.Lock()
	p.calls = append(p.calls, call)
	fn := p.fn
	p.mu.Unlock()
	if fn != nil {
		return fn(ctx, call)
	}
	return toolapi.Result{
		Content: []toolapi.Content{{Kind: "json", Text: `{"ok":true}`}},
		Cost:    []toolapi.CostRecord{{Unit: "microcredits", Amount: 7, Ledger: "test"}},
	}, nil
}

func (p *agentWorkerTestToolProvider) callCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func (p *agentWorkerTestToolProvider) lastCall() toolapi.Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.calls) == 0 {
		return toolapi.Call{}
	}
	return p.calls[len(p.calls)-1]
}

type pricedTestProvider struct {
	*agentWorkerTestToolProvider
	amount int64
}

func (p *pricedTestProvider) PreviewApproval(context.Context, toolapi.Call) (toolapi.ApprovalPreview, error) {
	return toolapi.ApprovalPreview{Summary: "one item", MaxChargeMicrocredits: p.amount}, nil
}

func TestAgentWorkerApprovalBindsFreshPrice(t *testing.T) {
	provider := &pricedTestProvider{agentWorkerTestToolProvider: &agentWorkerTestToolProvider{specs: agentWorkerTestDefaultSpecs()}, amount: 100}
	catalog, err := route.New(route.Deps{Providers: []toolapi.Provider{provider}})
	if err != nil {
		t.Fatal(err)
	}
	e := newAgentWorkerTestEnv(t, agentWorkerTestConfig{catalog: catalog})
	body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_quote", "test.tool.write")
	body["preview_only"] = true
	rec := e.invoke(body)
	var preview workerApprovalPreview
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &preview) != nil || preview.Summary != "one item" || preview.CallDigest == "" || provider.callCount() != 0 {
		t.Fatalf("invalid preview: %d %s", rec.Code, rec.Body.String())
	}
	delete(body, "preview_only")
	claims := e.approvalClaimsFor(body)
	claims.CallDigest = preview.CallDigest
	body["approval"] = map[string]any{"credential": e.signApproval(claims)}
	provider.amount = 200
	requireAgentWorkerError(t, e.invoke(body), http.StatusForbidden, "approval_invalid")
	if provider.callCount() != 0 {
		t.Fatal("price drift reached the provider")
	}
	provider.amount = 100
	if r := e.invoke(body); r.Code != http.StatusOK || provider.lastCall().MaxChargeMicrocredits != 100 {
		t.Fatalf("approved quote: %d %s", r.Code, r.Body.String())
	}
	provider.amount = 300
	if r := e.invoke(body); r.Code != http.StatusOK || provider.callCount() != 1 {
		t.Fatal("completed operation must replay without another charge")
	}
}

type agentWorkerTestConfig struct {
	catalog          *route.T
	toolSpecs        []toolapi.Spec
	invoke           func(ctx context.Context, call toolapi.Call) (toolapi.Result, error)
	verifyControl    AgentWorkerVerifyControl
	models           []logicalmodelapi.LogicalModel
	modelsErr        error
	contextProviders []agentcontextapi.Provider
	limits           AgentWorkerLimits
	skills           AgentWorkerSkillResolver
	definitionID     string
	definitionVer    int
	clock            *time.Time
}

type agentWorkerTestEnv struct {
	t                *testing.T
	handler          *AgentWorkerPlatform
	mux              *http.ServeMux
	db               *sql.DB
	journal          *operations.T
	clock            *time.Time
	owners           *agentWorkerTestOwners
	models           *agentWorkerTestModels
	provider         *agentWorkerTestToolProvider
	verifyControl    AgentWorkerVerifyControl
	catalog          *route.T
	contextProviders []agentcontextapi.Provider
}

func newAgentWorkerTestEnv(t *testing.T, cfg agentWorkerTestConfig) *agentWorkerTestEnv {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agentgateway-platform.db"))
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.ApplyDialect(ctx, db, "sqlite"); err != nil {
		t.Fatalf("apply migrations: %v", err)
	}
	clock := cfg.clock
	if clock == nil {
		fixed := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
		clock = &fixed
	}
	handle, err := sqldb.Open(db, "sqlite")
	if err != nil {
		t.Fatalf("sqldb handle: %v", err)
	}
	journal, err := operations.New(operations.Deps{
		DB:  handle,
		Now: func() time.Time { return *clock },
	})
	if err != nil {
		t.Fatalf("operations.New: %v", err)
	}
	owners := newAgentWorkerTestOwners()
	models := &agentWorkerTestModels{items: cfg.models, err: cfg.modelsErr}
	if cfg.models == nil && cfg.modelsErr == nil {
		models.items = agentWorkerTestDefaultModels()
	}
	provider := &agentWorkerTestToolProvider{specs: cfg.toolSpecs, fn: cfg.invoke}
	if len(provider.specs) == 0 {
		provider.specs = agentWorkerTestDefaultSpecs()
	}
	catalog := cfg.catalog
	if catalog == nil {
		catalog, err = route.New(route.Deps{Providers: []toolapi.Provider{provider}})
		if err != nil {
			t.Fatalf("route.New: %v", err)
		}
	}
	env := &agentWorkerTestEnv{
		t: t, db: db, journal: journal, clock: clock, owners: owners, models: models,
		provider: provider, verifyControl: cfg.verifyControl, catalog: catalog,
		contextProviders: cfg.contextProviders,
	}
	if env.verifyControl == nil {
		env.verifyControl = func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error { return nil }
	}
	handler, err := NewAgentWorkerPlatform(AgentWorkerPlatformDeps{
		ServiceToken: agentWorkerTestServiceToken, DelegationKey: agentWorkerTestDelegationKey, ApprovalKey: agentWorkerTestApprovalKey,
		Now: func() time.Time { return *clock }, ClockSkew: agentgateway.DefaultClockSkew,
		Catalog: catalog, Models: models, Owners: owners, ContextProviders: cfg.contextProviders,
		Skills:  cfg.skills,
		Journal: journal,
		VerifyControl: func(ctx context.Context, owner, runID string, scope agentWorkerScopeRef, control AgentWorkerControlRef) error {
			return env.verifyControl(ctx, owner, runID, scope, control)
		},
		Limits: cfg.limits, DefinitionID: cfg.definitionID, DefinitionVersion: cfg.definitionVer,
	})
	if err != nil {
		t.Fatalf("NewAgentWorkerPlatform: %v", err)
	}
	mux := http.NewServeMux()
	handler.Register(mux)
	env.handler, env.mux = handler, mux
	return env
}

func (e *agentWorkerTestEnv) delegation(owner string) string {
	e.t.Helper()
	token, err := agentgateway.SignDelegation([]byte(agentWorkerTestDelegationKey), agentgateway.DelegationClaims{
		Sub: owner, Iat: e.clock.Unix(), Exp: e.clock.Add(time.Hour).Unix(),
	})
	if err != nil {
		e.t.Fatalf("sign delegation: %v", err)
	}
	return token
}

func (e *agentWorkerTestEnv) headers(owner string) map[string]string {
	headers := map[string]string{
		"Authorization":                    "Bearer " + agentWorkerTestServiceToken,
		agentgateway.ContractVersionHeader: agentgateway.ContractVersion,
		agentgateway.DelegationHeader:      e.delegation(owner),
	}
	return headers
}

func (e *agentWorkerTestEnv) do(path string, headers map[string]string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	var payload []byte
	switch typed := body.(type) {
	case nil:
		payload = []byte("{}")
	case []byte:
		payload = typed
	case string:
		payload = []byte(typed)
	default:
		var err error
		payload, err = json.Marshal(typed)
		if err != nil {
			e.t.Fatalf("marshal request: %v", err)
		}
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *agentWorkerTestEnv) invoke(body any) *httptest.ResponseRecorder {
	e.t.Helper()
	owner := agentWorkerTestOwner
	if m, ok := body.(map[string]any); ok {
		if raw, ok := m["owner_user_id"].(string); ok && raw != "" {
			owner = raw
		}
	}
	return e.do(agentgateway.PlatformBasePath+"/tools/invoke", e.headers(owner), body)
}

func (e *agentWorkerTestEnv) result(owner string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	return e.do(agentgateway.PlatformBasePath+"/tools/result", e.headers(owner), body)
}

func agentWorkerInvokeBody(owner, idemKey, toolName string) map[string]any {
	return map[string]any{
		"owner_user_id": owner,
		"run_id":        "run-1",
		"operation_id":  "batch-1:0",
		"idem_key":      idemKey,
		"control":       map[string]any{"worker_id": "worker-1", "lease_id": "lease-1", "fence": 7},
		"tool_name":     toolName,
		"tool_version":  1,
		"args":          map[string]any{"report_id": "report-1"},
		"scope":         map[string]any{"type": "asset", "id": "asset-1"},
	}
}

func (e *agentWorkerTestEnv) approvalClaimsFor(body map[string]any) agentgateway.ApprovalClaims {
	e.t.Helper()
	owner, _ := body["owner_user_id"].(string)
	runID, _ := body["run_id"].(string)
	operationID, _ := body["operation_id"].(string)
	toolName, _ := body["tool_name"].(string)
	toolVersion, _ := body["tool_version"].(int)
	scope, _ := body["scope"].(map[string]any)
	scopeType, _ := scope["type"].(string)
	scopeID, _ := scope["id"].(string)
	args, _ := json.Marshal(body["args"])
	digest, err := agentWorkerArgsDigest(args)
	if err != nil {
		e.t.Fatalf("args digest: %v", err)
	}
	return agentgateway.ApprovalClaims{
		ApprovalID: "ap_test", OwnerUserID: owner, RunID: runID, OperationID: operationID,
		Target:       agentgateway.ApprovalTarget{Type: scopeType, ID: scopeID},
		DefinitionID: "platform.agent", DefinitionVersion: 1,
		ToolName: toolName, ToolVersion: toolVersion, CallDigest: digest,
		Iat: e.clock.Unix(), Exp: e.clock.Add(10 * time.Minute).Unix(),
	}
}

func (e *agentWorkerTestEnv) signApproval(claims agentgateway.ApprovalClaims) string {
	e.t.Helper()
	if claims.Exp <= 0 {
		claims.Exp = e.clock.Add(10 * time.Minute).Unix()
	}
	if claims.Iat == 0 {
		claims.Iat = e.clock.Unix()
	}
	token, err := agentgateway.SignApproval([]byte(agentWorkerTestApprovalKey), claims)
	if err != nil {
		e.t.Fatalf("sign approval: %v", err)
	}
	return token
}

// approvedInvoke adds a valid approval credential bound to the exact body.
func (e *agentWorkerTestEnv) approvedInvoke(body map[string]any) map[string]any {
	e.t.Helper()
	body["approval"] = map[string]any{"credential": e.signApproval(e.approvalClaimsFor(body))}
	return body
}

func decodeAgentWorkerError(t *testing.T, rec *httptest.ResponseRecorder) (code, message string, retryable bool) {
	t.Helper()
	var envelope struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			Retryable bool   `json:"retryable"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("decode platform error (status %d, body %q): %v", rec.Code, rec.Body.String(), err)
	}
	return envelope.Error.Code, envelope.Error.Message, envelope.Error.Retryable
}

func requireAgentWorkerError(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int, wantCode string) {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d; body=%s", rec.Code, wantStatus, rec.Body.String())
	}
	code, _, _ := decodeAgentWorkerError(t, rec)
	if code != wantCode {
		t.Fatalf("error code = %q, want %q; body=%s", code, wantCode, rec.Body.String())
	}
}

func decodeAgentWorkerResult(t *testing.T, rec *httptest.ResponseRecorder) agentWorkerToolResult {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var result agentWorkerToolResult
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode tool result %q: %v", rec.Body.String(), err)
	}
	return result
}

func decodeAgentWorkerLookup(t *testing.T, rec *httptest.ResponseRecorder) agentWorkerToolResultResponse {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var response agentWorkerToolResultResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode result lookup %q: %v", rec.Body.String(), err)
	}
	return response
}

func (e *agentWorkerTestEnv) journalRowCount(key string) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM agent_platform_operations WHERE owner_user_id = ? AND idem_key = ?`, agentWorkerTestOwner, key).Scan(&n); err != nil {
		e.t.Fatalf("count journal rows: %v", err)
	}
	return n
}

func (e *agentWorkerTestEnv) journalRow(key string) (status, resultJSON string) {
	e.t.Helper()
	if err := e.db.QueryRow(`SELECT status, result_json FROM agent_platform_operations WHERE owner_user_id = ? AND idem_key = ?`, agentWorkerTestOwner, key).Scan(&status, &resultJSON); err != nil {
		e.t.Fatalf("read journal row: %v", err)
	}
	return status, resultJSON
}

func assertNoAgentWorkerSecrets(t *testing.T, body string, extras ...string) {
	t.Helper()
	for _, secret := range append([]string{agentWorkerTestServiceToken, agentWorkerTestDelegationKey, agentWorkerTestApprovalKey}, extras...) {
		if secret != "" && strings.Contains(body, secret) {
			t.Fatalf("response leaked a secret (%q) in body: %s", secret, body)
		}
	}
}

func TestAgentWorkerTools_AuthenticationAndRequestValidation(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	path := agentgateway.PlatformBasePath + "/tools/invoke"
	body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_auth", "test.tool.read")

	t.Run("missing_service_token", func(t *testing.T) {
		headers := env.headers(agentWorkerTestOwner)
		delete(headers, "Authorization")
		rec := env.do(path, headers, body)
		requireAgentWorkerError(t, rec, http.StatusUnauthorized, "unauthorized")
	})
	t.Run("wrong_service_token", func(t *testing.T) {
		headers := env.headers(agentWorkerTestOwner)
		headers["Authorization"] = "Bearer wrong-service-token"
		rec := env.do(path, headers, body)
		requireAgentWorkerError(t, rec, http.StatusUnauthorized, "unauthorized")
	})
	t.Run("missing_delegation", func(t *testing.T) {
		headers := env.headers(agentWorkerTestOwner)
		delete(headers, agentgateway.DelegationHeader)
		rec := env.do(path, headers, body)
		requireAgentWorkerError(t, rec, http.StatusUnauthorized, "unauthorized")
	})
	t.Run("tampered_delegation", func(t *testing.T) {
		headers := env.headers(agentWorkerTestOwner)
		headers[agentgateway.DelegationHeader] = headers[agentgateway.DelegationHeader] + "x"
		rec := env.do(path, headers, body)
		requireAgentWorkerError(t, rec, http.StatusUnauthorized, "unauthorized")
	})
	t.Run("unsupported_contract_version", func(t *testing.T) {
		headers := env.headers(agentWorkerTestOwner)
		headers[agentgateway.ContractVersionHeader] = "2"
		rec := env.do(path, headers, body)
		requireAgentWorkerError(t, rec, http.StatusUpgradeRequired, "contract_version_unsupported")
	})
	t.Run("owner_mismatch", func(t *testing.T) {
		mismatch := agentWorkerInvokeBody(agentWorkerTestOwner, "op_owner", "test.tool.read")
		rec := env.do(path, env.headers(agentWorkerTestOtherOwner), mismatch)
		requireAgentWorkerError(t, rec, http.StatusForbidden, "forbidden")
	})
	t.Run("malformed_body", func(t *testing.T) {
		rec := env.do(path, env.headers(agentWorkerTestOwner), `{"owner_user_id":`)
		requireAgentWorkerError(t, rec, http.StatusBadRequest, "invalid")
	})
	t.Run("unknown_field", func(t *testing.T) {
		extra := agentWorkerInvokeBody(agentWorkerTestOwner, "op_extra", "test.tool.read")
		extra["approved"] = true
		rec := env.invoke(extra)
		requireAgentWorkerError(t, rec, http.StatusBadRequest, "invalid")
	})
	t.Run("missing_fields", func(t *testing.T) {
		for name, mutate := range map[string]func(map[string]any){
			"owner": func(b map[string]any) { delete(b, "owner_user_id") },
			"run":   func(b map[string]any) { delete(b, "run_id") },
			"op":    func(b map[string]any) { delete(b, "operation_id") },
			"idem":  func(b map[string]any) { delete(b, "idem_key") },
			"tool":  func(b map[string]any) { delete(b, "tool_name") },
			"ver":   func(b map[string]any) { b["tool_version"] = 0 },
			"scope": func(b map[string]any) { delete(b, "scope") },
			"ctl":   func(b map[string]any) { delete(b, "control") },
			"fence": func(b map[string]any) { b["control"].(map[string]any)["fence"] = 0 },
		} {
			candidate := agentWorkerInvokeBody(agentWorkerTestOwner, "op_missing_"+name, "test.tool.read")
			mutate(candidate)
			rec := env.invoke(candidate)
			requireAgentWorkerError(t, rec, http.StatusBadRequest, "invalid")
		}
	})
	if env.provider.callCount() != 0 {
		t.Fatalf("rejected requests invoked the provider %d times", env.provider.callCount())
	}
	t.Run("method_not_allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		env.mux.ServeHTTP(rec, req)
		requireAgentWorkerError(t, rec, http.StatusMethodNotAllowed, "invalid")
	})
}

func TestAgentWorkerTools_ReadToolInvokesProviderAndMapsBusinessResult(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_read_ok", "test.tool.read")
	rec := env.invoke(body)
	result := decodeAgentWorkerResult(t, rec)
	if result.Status != "ok" || len(result.Content) != 1 || result.Content[0].Kind != "json" || result.Error != nil {
		t.Fatalf("read result = %+v (body %s)", result, rec.Body.String())
	}
	if len(result.Cost) != 1 || result.Cost[0].Amount != 7 || result.Cost[0].Unit != "microcredits" {
		t.Fatalf("read cost = %+v", result.Cost)
	}
	if env.provider.callCount() != 1 {
		t.Fatalf("provider calls = %d, want 1", env.provider.callCount())
	}
	call := env.provider.lastCall()
	if string(call.Name) != "test.tool.read" || call.Caller.UserID != agentWorkerTestOwner ||
		call.Run.RunID != "run-1" || call.Run.ScopeID != "asset-1" || call.Run.Surface != "agent" ||
		call.Run.LeaseID != "lease-1" || call.IdemKey != "op_read_ok" || string(call.Args) != `{"report_id":"report-1"}` {
		t.Fatalf("trusted provider call = %+v args=%s", call, call.Args)
	}
	if status, stored := env.journalRow("op_read_ok"); status != operations.StatusSucceeded || !strings.Contains(stored, `"status":"ok"`) {
		t.Fatalf("journal row status=%q result=%s", status, stored)
	}
	// Read-only approval=none tools need no approval credential; a supplied
	// approval input is never required nor echoed.
	authed := env.invoke(body)
	if authed.Code != http.StatusOK {
		t.Fatalf("read replay status = %d body=%s", authed.Code, authed.Body.String())
	}
	if strings.Contains(authed.Body.String(), agentWorkerTestApprovalKey) {
		t.Fatal("read result leaked the approval key")
	}
	// The authorization request used the trusted owner, read capability and
	// the asset target kind.
	calls := env.owners.authorizedCalls()
	if len(calls) < 1 || calls[0].Kind != "asset" || calls[0].Capability != "read" ||
		len(calls[0].Owners) != 1 || calls[0].Owners[0] != agentWorkerTestOwner {
		t.Fatalf("authorize calls = %+v", calls)
	}
}

func TestAgentWorkerTools_WriteAndByPolicyRequireValidApproval(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	rowCountBefore := env.provider.callCount()

	assertRejected := func(t *testing.T, name string, body map[string]any, wantStatus int, wantCode string, credential string) {
		t.Helper()
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, wantStatus, wantCode)
		assertNoAgentWorkerSecrets(t, rec.Body.String(), credential)
		if env.provider.callCount() != rowCountBefore {
			t.Fatalf("%s: rejected approval reached the provider (calls=%d)", name, env.provider.callCount())
		}
		if n := env.journalRowCount(body["idem_key"].(string)); n != 0 {
			t.Fatalf("%s: rejected approval created %d journal rows", name, n)
		}
	}

	t.Run("write_missing_credential", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_missing", "test.tool.write")
		assertRejected(t, "write_missing_credential", body, http.StatusForbidden, "approval_required", "")
	})
	t.Run("write_empty_credential", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_empty", "test.tool.write")
		body["approval"] = map[string]any{"credential": "   "}
		assertRejected(t, "write_empty_credential", body, http.StatusForbidden, "approval_required", "")
	})
	t.Run("by_policy_missing_credential_never_auto_allows", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_policy_missing", "test.tool.policy")
		assertRejected(t, "by_policy_missing", body, http.StatusForbidden, "approval_required", "")
	})
	t.Run("expired", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_expired", "test.tool.write")
		claims := env.approvalClaimsFor(body)
		claims.Exp = env.clock.Add(-10 * time.Second).Unix()
		token := env.signApproval(claims)
		body["approval"] = map[string]any{"credential": token}
		assertRejected(t, "expired", body, http.StatusForbidden, "approval_expired", token)
	})
	t.Run("tampered_signature", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_tampered", "test.tool.write")
		token := env.signApproval(env.approvalClaimsFor(body))
		replacement := "A"
		if strings.HasSuffix(token, "A") {
			replacement = "B"
		}
		token = token[:len(token)-1] + replacement
		body["approval"] = map[string]any{"credential": token}
		assertRejected(t, "tampered", body, http.StatusForbidden, "approval_invalid", token)
	})
	t.Run("signed_with_wrong_key", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_wrongkey", "test.tool.write")
		wrong, err := agentgateway.SignApproval([]byte("another-approval-key"), env.approvalClaimsFor(body))
		if err != nil {
			t.Fatal(err)
		}
		body["approval"] = map[string]any{"credential": wrong}
		assertRejected(t, "wrongkey", body, http.StatusForbidden, "approval_invalid", wrong)
	})

	// Every binding dimension is re-checked against the actual request.
	bindingCases := []struct {
		name   string
		mutate func(*agentgateway.ApprovalClaims)
	}{
		{"wrong_owner", func(c *agentgateway.ApprovalClaims) { c.OwnerUserID = agentWorkerTestOtherOwner }},
		{"wrong_run", func(c *agentgateway.ApprovalClaims) { c.RunID = "run-other" }},
		{"wrong_operation", func(c *agentgateway.ApprovalClaims) { c.OperationID = "batch-other:0" }},
		{"wrong_tool_name", func(c *agentgateway.ApprovalClaims) { c.ToolName = "test.tool.policy" }},
		{"wrong_tool_version", func(c *agentgateway.ApprovalClaims) { c.ToolVersion = 2 }},
		{"wrong_target_type", func(c *agentgateway.ApprovalClaims) { c.Target.Type = "drama" }},
		{"wrong_target_id", func(c *agentgateway.ApprovalClaims) { c.Target.ID = "asset-other" }},
		{"wrong_args_digest", func(c *agentgateway.ApprovalClaims) {
			other, _ := agentWorkerArgsDigest(json.RawMessage(`{"report_id":"report-other"}`))
			c.CallDigest = other
		}},
		{"wrong_definition_id", func(c *agentgateway.ApprovalClaims) { c.DefinitionID = "platform.other" }},
		{"wrong_definition_version", func(c *agentgateway.ApprovalClaims) { c.DefinitionVersion = 2 }},
	}
	for _, tc := range bindingCases {
		t.Run(tc.name, func(t *testing.T) {
			idemKey := "op_ap_" + tc.name
			body := agentWorkerInvokeBody(agentWorkerTestOwner, idemKey, "test.tool.write")
			claims := env.approvalClaimsFor(body)
			tc.mutate(&claims)
			token := env.signApproval(claims)
			body["approval"] = map[string]any{"credential": token}
			assertRejected(t, tc.name, body, http.StatusForbidden, "approval_invalid", token)
		})
	}

	// A credential bound to different (but schema-valid) request args while
	// the live request carries another arg set is a wrong-args approval.
	t.Run("credential_for_other_args", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_otherargs", "test.tool.write")
		claims := env.approvalClaimsFor(body)
		other, _ := agentWorkerArgsDigest(json.RawMessage(`{"report_id":"report-1"}`))
		body["args"] = map[string]any{"report_id": "report-2"}
		claims.CallDigest = other
		token := env.signApproval(claims)
		body["approval"] = map[string]any{"credential": token}
		assertRejected(t, "other_args", body, http.StatusForbidden, "approval_invalid", token)
	})

	// A valid approval executes exactly once with the trusted call shape.
	t.Run("valid_approval_executes_once", func(t *testing.T) {
		body := env.approvedInvoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_valid", "test.tool.write"))
		credential := body["approval"].(map[string]any)["credential"].(string)
		rec := env.invoke(body)
		result := decodeAgentWorkerResult(t, rec)
		if result.Status != "ok" {
			t.Fatalf("valid write result = %+v body=%s", result, rec.Body.String())
		}
		if env.provider.callCount() != rowCountBefore+1 {
			t.Fatalf("provider calls = %d, want %d", env.provider.callCount(), rowCountBefore+1)
		}
		call := env.provider.lastCall()
		if string(call.Name) != "test.tool.write" || call.Caller.UserID != agentWorkerTestOwner || call.IdemKey != "op_ap_valid" {
			t.Fatalf("trusted write call = %+v", call)
		}
		status, stored := env.journalRow("op_ap_valid")
		if status != operations.StatusSucceeded || strings.Contains(stored, credential) {
			t.Fatalf("journal status=%q stored=%q (credential must never be stored)", status, stored)
		}
		// The approval credential is not written to the row, response or journal.
		if strings.Contains(rec.Body.String(), credential) {
			t.Fatal("write response echoed the approval credential")
		}
		// Write capability was requested for the asset target kind.
		calls := env.owners.authorizedCalls()
		last := calls[len(calls)-1]
		if last.Kind != "asset" || last.Capability != "write" {
			t.Fatalf("write authorize call = %+v", last)
		}
		// A policy-approval tool also requires an explicit credential.
		policyBody := env.approvedInvoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_ap_policy_valid", "test.tool.policy"))
		policyRec := env.invoke(policyBody)
		if policyRec.Code != http.StatusOK {
			t.Fatalf("valid policy write status=%d body=%s", policyRec.Code, policyRec.Body.String())
		}
		if env.provider.callCount() != rowCountBefore+2 {
			t.Fatalf("policy write provider calls = %d", env.provider.callCount())
		}
	})
}

func TestAgentWorkerTools_ControlOwnerScopeAndArgGates(t *testing.T) {
	t.Run("control_verifier_failure_blocks_provider", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{
			verifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error {
				return errors.New("task says lease is stale")
			},
		})
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_ctl_fail", "test.tool.read")
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, http.StatusConflict, "lease_lost")
		if env.provider.callCount() != 0 || env.journalRowCount("op_ctl_fail") != 0 {
			t.Fatalf("control failure reached provider or journal: calls=%d rows=%d", env.provider.callCount(), env.journalRowCount("op_ctl_fail"))
		}
		assertNoAgentWorkerSecrets(t, rec.Body.String(), "task says lease is stale")
	})
	t.Run("control_verifier_classified_error_preserved", func(t *testing.T) {
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{
			verifyControl: func(context.Context, string, string, agentWorkerScopeRef, AgentWorkerControlRef) error {
				return agentgatewayhttp.NewPlatformError(http.StatusForbidden, "owner_inactive", "owner is not active", false)
			},
		})
		rec := env.invoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_ctl_owner", "test.tool.read"))
		requireAgentWorkerError(t, rec, http.StatusForbidden, "owner_inactive")
		if env.provider.callCount() != 0 {
			t.Fatal("control owner_inactive reached provider")
		}
	})
	t.Run("control_receives_trusted_binding", func(t *testing.T) {
		var gotOwner, gotRun string
		var gotControl AgentWorkerControlRef
		env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{
			verifyControl: func(_ context.Context, owner, runID string, scope agentWorkerScopeRef, control AgentWorkerControlRef) error {
				gotOwner, gotRun, gotControl = owner, runID, control
				return nil
			},
		})
		if rec := env.invoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_ctl_ok", "test.tool.read")); rec.Code != http.StatusOK {
			t.Fatalf("valid control status=%d body=%s", rec.Code, rec.Body.String())
		}
		if gotOwner != agentWorkerTestOwner || gotRun != "run-1" || gotControl.WorkerID != "worker-1" || gotControl.LeaseID != "lease-1" || gotControl.Fence != 7 {
			t.Fatalf("control verifier inputs = owner=%q run=%q control=%+v", gotOwner, gotRun, gotControl)
		}
	})

	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	expectNoCall := func(t *testing.T, name string, mutate func(map[string]any), wantStatus int, wantCode string) {
		t.Helper()
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_"+name, "test.tool.read")
		if mutate != nil {
			mutate(body)
		}
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, wantStatus, wantCode)
		if env.provider.callCount() != 0 {
			t.Fatalf("%s: gate failure reached provider", name)
		}
		if n := env.journalRowCount("op_gate_" + name); n != 0 {
			t.Fatalf("%s: gate failure created %d journal rows", name, n)
		}
	}

	t.Run("suspended_owner", func(t *testing.T) {
		body := agentWorkerInvokeBody("suspended", "op_gate_suspended", "test.tool.read")
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, http.StatusForbidden, "owner_inactive")
	})
	t.Run("unknown_owner", func(t *testing.T) {
		body := agentWorkerInvokeBody("ghost", "op_gate_ghost", "test.tool.read")
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, http.StatusForbidden, "owner_inactive")
	})
	t.Run("target_authorization_denied", func(t *testing.T) {
		env.owners.mu.Lock()
		env.owners.authorizeFn = func(identityapi.Principal, identityapi.AccessRequest) error { return identityapi.ErrDenied }
		env.owners.mu.Unlock()
		defer func() {
			env.owners.mu.Lock()
			env.owners.authorizeFn = nil
			env.owners.mu.Unlock()
		}()
		rec := env.invoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_denied", "test.tool.read"))
		requireAgentWorkerError(t, rec, http.StatusForbidden, "forbidden")
		if env.provider.callCount() != 0 {
			t.Fatal("denied target reached provider")
		}
	})
	t.Run("unknown_tool", func(t *testing.T) {
		expectNoCall(t, "unknown_tool", func(b map[string]any) { b["tool_name"] = "test.tool.unregistered" }, http.StatusBadRequest, "invalid")
	})
	t.Run("wrong_tool_version", func(t *testing.T) {
		expectNoCall(t, "wrong_version", func(b map[string]any) { b["tool_version"] = 2 }, http.StatusBadRequest, "invalid")
	})
	t.Run("unknown_scope_type", func(t *testing.T) {
		expectNoCall(t, "unknown_scope", func(b map[string]any) { b["scope"] = map[string]any{"type": "workbench", "id": "wb-1"} }, http.StatusForbidden, "scope_not_enabled")
	})
	t.Run("platform_scope_requires_self_and_explicit_read_only_tool", func(t *testing.T) {
		platformEnv := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_platform_read", "test.tool.read")
		body["scope"] = map[string]any{"type": "platform", "id": "self"}
		rec := platformEnv.invoke(body)
		if rec.Code != http.StatusOK {
			t.Fatalf("platform/self read status=%d body=%s", rec.Code, rec.Body.String())
		}
		result := decodeAgentWorkerResult(t, rec)
		if result.Status != "ok" || platformEnv.provider.callCount() != 1 {
			t.Fatalf("platform/self read result=%+v calls=%d", result, platformEnv.provider.callCount())
		}
		calls := platformEnv.owners.authorizedCalls()
		last := calls[len(calls)-1]
		if last.Kind != "user" || last.Capability != "read" || len(last.Owners) != 1 || last.Owners[0] != agentWorkerTestOwner {
			t.Fatalf("platform authorize request = %+v, want user/read/self owner", last)
		}
		// Platform scope only accepts the owner's own workspace id.
		expectNoCall(t, "platform_other", func(b map[string]any) {
			b["scope"] = map[string]any{"type": "platform", "id": "other"}
		}, http.StatusForbidden, "scope_not_enabled")
		// The asset-scoped write tool is not declared for platform.
		writeBody := agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_platform_write", "test.tool.write")
		writeBody["scope"] = map[string]any{"type": "platform", "id": "self"}
		requireAgentWorkerError(t, env.invoke(writeBody), http.StatusForbidden, "scope_not_enabled")
	})
	t.Run("tool_not_allowed_in_scope", func(t *testing.T) {
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_scope_mismatch", "test.tool.write")
		body["scope"] = map[string]any{"type": "drama", "id": "work-1"}
		rec := env.invoke(body)
		requireAgentWorkerError(t, rec, http.StatusForbidden, "scope_not_enabled")
		if env.provider.callCount() != 0 || env.journalRowCount("op_gate_scope_mismatch") != 0 {
			t.Fatal("scope mismatch reached provider or journal")
		}
	})
	t.Run("invalid_args_schema", func(t *testing.T) {
		for name, args := range map[string]any{
			"missing_required": map[string]any{},
			"unknown_field":    map[string]any{"report_id": "r", "extra": "x"},
			"wrong_type":       map[string]any{"report_id": 5},
			"too_short":        map[string]any{"report_id": ""},
			"too_long":         map[string]any{"report_id": strings.Repeat("x", 65)},
		} {
			body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_args_"+name, "test.tool.read")
			body["args"] = args
			rec := env.invoke(body)
			requireAgentWorkerError(t, rec, http.StatusBadRequest, "invalid")
			if env.provider.callCount() != 0 || env.journalRowCount("op_gate_args_"+name) != 0 {
				t.Fatalf("invalid args %s reached provider or journal", name)
			}
		}
		// Missing args is an empty object: schema requires report_id, so invalid.
		body := agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_args_absent", "test.tool.read")
		delete(body, "args")
		requireAgentWorkerError(t, env.invoke(body), http.StatusBadRequest, "invalid")
		// Args that are not an object are rejected before schema/intent.
		body = agentWorkerInvokeBody(agentWorkerTestOwner, "op_gate_args_array", "test.tool.read")
		body["args"] = []any{"report-1"}
		requireAgentWorkerError(t, env.invoke(body), http.StatusBadRequest, "invalid")
	})
}

func TestAgentWorkerTools_ReplayConflictAndUnknownIntent(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	body := env.approvedInvoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_replay", "test.tool.write"))
	first := env.invoke(body)
	firstResult := decodeAgentWorkerResult(t, first)
	if firstResult.Status != "ok" || env.provider.callCount() != 1 {
		t.Fatalf("first invoke result=%+v calls=%d", firstResult, env.provider.callCount())
	}

	// Same key + same params replays the stored result; the provider is not
	// called again. This holds even though the request carries no credential
	// now: a stored real result is replayed, never re-executed.
	replayBody := agentWorkerInvokeBody(agentWorkerTestOwner, "op_replay", "test.tool.write")
	replay := env.invoke(replayBody)
	if replay.Code != http.StatusOK {
		t.Fatalf("replay status=%d body=%s", replay.Code, replay.Body.String())
	}
	if replay.Body.String() != first.Body.String() {
		t.Fatalf("replay body = %s, want stored %s", replay.Body.String(), first.Body.String())
	}
	if env.provider.callCount() != 1 {
		t.Fatalf("replay invoked provider again: calls=%d", env.provider.callCount())
	}
	if n := env.journalRowCount("op_replay"); n != 1 {
		t.Fatalf("replay rows = %d, want 1", n)
	}

	// Same idem_key with differing args, tool, scope, run or operation is an
	// idempotency conflict and never reaches the provider.
	conflicts := []struct {
		name   string
		mutate func(map[string]any)
	}{
		{"args", func(b map[string]any) { b["args"] = map[string]any{"report_id": "report-2"} }},
		{"tool", func(b map[string]any) { b["tool_name"] = "test.tool.read" }},
		{"scope", func(b map[string]any) { b["scope"] = map[string]any{"type": "asset", "id": "asset-2"} }},
		{"run", func(b map[string]any) { b["run_id"] = "run-2" }},
		{"operation", func(b map[string]any) { b["operation_id"] = "batch-2:0" }},
	}
	for _, tc := range conflicts {
		t.Run("conflict_"+tc.name, func(t *testing.T) {
			conflict := agentWorkerInvokeBody(agentWorkerTestOwner, "op_replay", "test.tool.write")
			tc.mutate(conflict)
			rec := env.invoke(conflict)
			requireAgentWorkerError(t, rec, http.StatusConflict, "idempotency_conflict")
			if env.provider.callCount() != 1 {
				t.Fatalf("conflict %s invoked provider: calls=%d", tc.name, env.provider.callCount())
			}
			if n := env.journalRowCount("op_replay"); n != 1 {
				t.Fatalf("conflict %s created extra rows: %d", tc.name, n)
			}
		})
	}

	// An existing intent (the row written before a provider call whose result
	// was never persisted) is reported as tools/result intent/unknown and is
	// never re-dispatched by invoke.
	intentBody := agentWorkerInvokeBody(agentWorkerTestOwner, "op_intent", "test.tool.read")
	argsRaw, _ := json.Marshal(intentBody["args"])
	canonicalArgs, _ := agentWorkerCanonicalArguments(argsRaw)
	argsDigest, _ := agentWorkerArgsDigest(canonicalArgs)
	scopeJSON, _ := json.Marshal(agentWorkerScopeRef{Type: "asset", ID: "asset-1"})
	bindingDigest, _ := agentWorkerOperationBindingDigest(agentWorkerOperationBinding{
		OwnerUserID: agentWorkerTestOwner, RunID: "run-1", OperationID: "batch-1:0",
		ToolName: "test.tool.read", ToolVersion: 1, ArgsDigest: argsDigest, Scope: agentWorkerScopeRef{Type: "asset", ID: "asset-1"},
	})
	if _, created, err := env.journal.Begin(context.Background(), operations.Intent{
		OwnerUserID: agentWorkerTestOwner, IdemKey: "op_intent", RunID: "run-1",
		OperationID: "batch-1:0", ToolName: "test.tool.read", ToolVersion: 1,
		RequestDigest: bindingDigest, ScopeJSON: string(scopeJSON),
	}); err != nil || !created {
		t.Fatalf("seed intent created=%v err=%v", created, err)
	}
	intentRec := env.invoke(intentBody)
	if intentRec.Code != http.StatusOK {
		t.Fatalf("intent invoke status=%d body=%s", intentRec.Code, intentRec.Body.String())
	}
	var intentView agentWorkerToolResultResponse
	if err := json.Unmarshal(intentRec.Body.Bytes(), &intentView); err != nil || !intentView.Found || intentView.Status != operations.StatusIntent || string(intentView.Result) != "null" {
		t.Fatalf("invoke intent response = %s err=%v", intentRec.Body.String(), err)
	}
	if env.provider.callCount() != 1 {
		t.Fatalf("intent invoke re-dispatched provider: calls=%d", env.provider.callCount())
	}
	lookup := decodeAgentWorkerLookup(t, env.result(agentWorkerTestOwner, map[string]any{
		"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_intent",
	}))
	if !lookup.Found || lookup.Status != operations.StatusIntent || string(lookup.Result) != "null" {
		t.Fatalf("intent lookup = %+v", lookup)
	}
	// Once the intent is settled (e.g. via reconciliation), invoke replays the
	// settled business result and still never calls the provider.
	if _, err := env.journal.Complete(context.Background(), agentWorkerTestOwner, "op_intent", bindingDigest, `{"status":"ok","content":[{"kind":"text","text":"reconciled"}]}`); err != nil {
		t.Fatalf("complete seeded intent: %v", err)
	}
	settled := env.invoke(intentBody)
	settledResult := decodeAgentWorkerResult(t, settled)
	if settledResult.Status != "ok" || len(settledResult.Content) != 1 || settledResult.Content[0].Text != "reconciled" {
		t.Fatalf("settled intent invoke = %+v body=%s", settledResult, settled.Body.String())
	}
	if env.provider.callCount() != 1 {
		t.Fatalf("settled intent re-dispatched provider: calls=%d", env.provider.callCount())
	}
}

func TestAgentWorkerTools_CrossOwnerSameIdemKeyIsIsolated(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{
		invoke: func(_ context.Context, call toolapi.Call) (toolapi.Result, error) {
			return toolapi.Result{Content: []toolapi.Content{{Kind: "text", Text: "owner:" + call.Caller.UserID}}}, nil
		},
	})
	aliceBody := agentWorkerInvokeBody(agentWorkerTestOwner, "op_shared_key", "test.tool.read")
	alice := decodeAgentWorkerResult(t, env.invoke(aliceBody))
	if alice.Status != "ok" || len(alice.Content) != 1 || alice.Content[0].Text != "owner:alice" {
		t.Fatalf("alice result = %+v", alice)
	}
	bobBody := agentWorkerInvokeBody(agentWorkerTestOtherOwner, "op_shared_key", "test.tool.read")
	bob := decodeAgentWorkerResult(t, env.invoke(bobBody))
	if bob.Status != "ok" || len(bob.Content) != 1 || bob.Content[0].Text != "owner:bob" {
		t.Fatalf("bob result = %+v (must not replay alice's row)", bob)
	}
	if env.provider.callCount() != 2 {
		t.Fatalf("provider calls = %d, want 2 distinct owner operations", env.provider.callCount())
	}
	var rows int
	if err := env.db.QueryRow(`SELECT COUNT(*) FROM agent_platform_operations WHERE idem_key = ?`, "op_shared_key").Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 2 {
		t.Fatalf("journal rows for shared key across owners = %d, want 2", rows)
	}
	// Each owner's lookup resolves only its own result; bob can never observe
	// alice's stored content for the same idem_key.
	aliceLookup := decodeAgentWorkerLookup(t, env.result(agentWorkerTestOwner, map[string]any{
		"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_shared_key",
	}))
	bobLookup := decodeAgentWorkerLookup(t, env.result(agentWorkerTestOtherOwner, map[string]any{
		"owner_user_id": agentWorkerTestOtherOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_shared_key",
	}))
	if !aliceLookup.Found || !bobLookup.Found || !strings.Contains(string(aliceLookup.Result), "owner:alice") || !strings.Contains(string(bobLookup.Result), "owner:bob") || strings.Contains(string(bobLookup.Result), "owner:alice") {
		t.Fatalf("owner lookups crossed: alice=%s bob=%s", aliceLookup.Result, bobLookup.Result)
	}
}

func TestAgentWorkerTools_ProviderFailuresPersistAsBusinessResults(t *testing.T) {
	cases := []struct {
		name       string
		invokeErr  error
		wantStatus string
		wantClass  string
		wantMsg    string
	}{
		{"denied", &toolapi.Error{Class: toolapi.ErrDenied, Message: "review access denied"}, "denied", "denied", "review access denied"},
		{"unavailable", &toolapi.Error{Class: toolapi.ErrUnavailable, Message: "review service unavailable", Retryable: true}, "error", "unavailable", "review service unavailable"},
		{"invalid", &toolapi.Error{Class: toolapi.ErrInvalid, Message: "report id is invalid"}, "error", "invalid", "report id is invalid"},
		{"rate_limited", &toolapi.Error{Class: toolapi.ErrRateLimited, Message: "slow down", Retryable: true}, "error", "rate_limited", "slow down"},
		{"unclassified_internal", errors.New("database dsn postgres://secret@db leaked in raw error"), "error", "internal", "tool execution failed"},
	}
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			idemKey := "op_fail_" + tc.name
			env.provider.mu.Lock()
			env.provider.fn = func(context.Context, toolapi.Call) (toolapi.Result, error) { return toolapi.Result{}, tc.invokeErr }
			env.provider.mu.Unlock()
			body := agentWorkerInvokeBody(agentWorkerTestOwner, idemKey, "test.tool.read")
			rec := env.invoke(body)
			result := decodeAgentWorkerResult(t, rec)
			if result.Status != tc.wantStatus || result.Error == nil || result.Error.Class != tc.wantClass || result.Error.Message != tc.wantMsg {
				t.Fatalf("provider failure result = %+v (body %s)", result, rec.Body.String())
			}
			if tc.name == "unclassified_internal" && strings.Contains(rec.Body.String(), "postgres://") {
				t.Fatal("raw provider error leaked into business result")
			}
			status, stored := env.journalRow(idemKey)
			if status != operations.StatusFailed || !strings.Contains(stored, `"status":"`+tc.wantStatus+`"`) {
				t.Fatalf("failed journal row status=%q stored=%s", status, stored)
			}
			// The failure is a real terminal result: lookups and replays return
			// it and never call the provider again.
			lookup := decodeAgentWorkerLookup(t, env.result(agentWorkerTestOwner, map[string]any{
				"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": idemKey,
			}))
			if !lookup.Found || lookup.Status != operations.StatusFailed {
				t.Fatalf("failed lookup = %+v", lookup)
			}
			var storedResult agentWorkerToolResult
			if err := json.Unmarshal(lookup.Result, &storedResult); err != nil || storedResult.Status != tc.wantStatus || storedResult.Error == nil || storedResult.Error.Class != tc.wantClass {
				t.Fatalf("lookup stored result = %s err=%v", string(lookup.Result), err)
			}
			callsBefore := env.provider.callCount()
			replay := env.invoke(body)
			replayResult := decodeAgentWorkerResult(t, replay)
			if replayResult.Status != tc.wantStatus || replayResult.Error == nil || replayResult.Error.Class != tc.wantClass {
				t.Fatalf("failure replay = %+v body=%s", replayResult, replay.Body.String())
			}
			if env.provider.callCount() != callsBefore {
				t.Fatalf("failure replay invoked provider again: before=%d after=%d", callsBefore, env.provider.callCount())
			}
		})
	}
}

func TestAgentWorkerTools_ResultLookupIsolationAndShape(t *testing.T) {
	env := newAgentWorkerTestEnv(t, agentWorkerTestConfig{})
	body := env.approvedInvoke(agentWorkerInvokeBody(agentWorkerTestOwner, "op_lookup", "test.tool.write"))
	first := env.invoke(body)
	if first.Code != http.StatusOK {
		t.Fatalf("seed invoke status=%d body=%s", first.Code, first.Body.String())
	}
	wantBody := first.Body.String()

	t.Run("found_succeeded_owner", func(t *testing.T) {
		rec := env.result(agentWorkerTestOwner, map[string]any{
			"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_lookup",
		})
		lookup := decodeAgentWorkerLookup(t, rec)
		if !lookup.Found || lookup.Status != operations.StatusSucceeded || string(lookup.Result) != wantBody {
			t.Fatalf("lookup = %+v body=%s", lookup, rec.Body.String())
		}
		assertNoAgentWorkerSecrets(t, rec.Body.String(), body["approval"].(map[string]any)["credential"].(string))
	})
	t.Run("cross_owner_not_found", func(t *testing.T) {
		rec := env.result(agentWorkerTestOtherOwner, map[string]any{
			"owner_user_id": agentWorkerTestOtherOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_lookup",
		})
		lookup := decodeAgentWorkerLookup(t, rec)
		if lookup.Found || lookup.Status != "" || len(lookup.Result) != 0 {
			t.Fatalf("cross-owner lookup = %+v body=%s", lookup, rec.Body.String())
		}
	})
	t.Run("unknown_key_not_found", func(t *testing.T) {
		lookup := decodeAgentWorkerLookup(t, env.result(agentWorkerTestOwner, map[string]any{
			"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_unknown",
		}))
		if lookup.Found {
			t.Fatalf("unknown lookup = %+v", lookup)
		}
	})
	t.Run("wrong_run_or_operation_not_found", func(t *testing.T) {
		for name, mutate := range map[string]func(map[string]any){
			"run": func(m map[string]any) { m["run_id"] = "run-other" },
			"op":  func(m map[string]any) { m["operation_id"] = "batch-other:0" },
		} {
			req := map[string]any{"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_lookup"}
			mutate(req)
			lookup := decodeAgentWorkerLookup(t, env.result(agentWorkerTestOwner, req))
			if lookup.Found {
				t.Fatalf("wrong %s lookup = %+v", name, lookup)
			}
		}
	})
	t.Run("auth_and_owner_checks", func(t *testing.T) {
		req := map[string]any{"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_lookup"}
		headers := env.headers(agentWorkerTestOwner)
		delete(headers, agentgateway.DelegationHeader)
		requireAgentWorkerError(t, env.do(agentgateway.PlatformBasePath+"/tools/result", headers, req), http.StatusUnauthorized, "unauthorized")
		mismatch := map[string]any{"owner_user_id": agentWorkerTestOwner, "run_id": "run-1", "operation_id": "batch-1:0", "idem_key": "op_lookup"}
		requireAgentWorkerError(t, env.do(agentgateway.PlatformBasePath+"/tools/result", env.headers(agentWorkerTestOtherOwner), mismatch), http.StatusForbidden, "forbidden")
		requireAgentWorkerError(t, env.result(agentWorkerTestOwner, map[string]any{"owner_user_id": agentWorkerTestOwner, "idem_key": "op_lookup"}), http.StatusBadRequest, "invalid")
		requireAgentWorkerError(t, env.result(agentWorkerTestOwner, `{"owner_user_id":"alice","unknown":1}`), http.StatusBadRequest, "invalid")
	})
}
