package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"bashart/backend/assembly"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/capability/task/delivery"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

type recordingSink struct {
	calls          int
	lastTaskID     string
	lastCompletion taskapi.Completion
}

func (s *recordingSink) Deliver(_ context.Context, taskID string, completion taskapi.Completion) error {
	s.calls++
	s.lastTaskID = taskID
	s.lastCompletion = completion
	return nil
}

// TestAgentTaskCreation_SQLite proves the two trusted creation paths S4 uses:
// an unbilled agent.run control lease and a standard billed agent.model_step
// Task whose real text preflight freezes the four token tiers from the
// logical model / SKU and settles measured usage through Billing once.
func TestAgentTaskCreation_SQLite(t *testing.T) {
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-task.db"))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Apply(ctx, db); err != nil {
		t.Fatalf("migrations.Apply: %v", err)
	}
	objects := newMemObjects()
	outboundClient, err := outbound.New(outbound.Deps{Policy: outbound.Policy{
		AllowPrivate: true, AllowInsecure: true, MaxBodyBytes: 64 << 20, Timeout: time.Minute,
	}})
	if err != nil {
		t.Fatal(err)
	}
	sink := &recordingSink{}
	taskSinks := &delivery.Router{}
	if err := taskSinks.Register("agent", sink); err != nil {
		t.Fatalf("register agent sink: %v", err)
	}
	deps := assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.OAuthProvider{{
					Name: "test-oidc", AuthorizeURL: "https://id.example.com/authorize",
					TokenURL: "https://id.example.com/token", UserInfoURL: "https://id.example.com/userinfo",
					RedirectURL: "https://app.example.com/callback", ClientID: "cid", ClientSecret: "csecret", Scopes: "openid",
				}},
				Scopes:    []string{"user", "asset", "audit", "settings", "workbench", "agent"},
				GrantKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
				Outbound:  outboundClient,
			},
			Billing: assembly.BillingDeps{Provider: "test-provider"},
		},
		AllowInsecureChannelBaseURL: true,
		WorkerID:                    "worker-agent-test",
		WorkerLease:                 10 * time.Minute,
		PollInterval:                time.Millisecond,
		PollTimeout:                 30 * time.Second,
		TaskSinks:                   taskSinks,
	}
	graph, err := assembly.BuildWorkbench(deps)
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	session, err := graph.Slice1.Identity.Register(ctx, "agentuser", "agent@example.com", "correct-horse", "Agent")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	userID := session.UserID
	identityPrincipal, err := graph.Slice1.Identity.TaskPrincipal(ctx, userID)
	if err != nil {
		t.Fatalf("task principal: %v", err)
	}
	principal := e2eTaskPrincipal(t, &identityPrincipal)
	if _, err := graph.Slice1.Billing.AdminGrant(ctx, userID, userID, 1_000_000, "agent step test"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	channel, err := graph.ChannelAdmin.CreateChannel(ctx, userID, channeladminapi.ChannelWrite{
		Name: "Agent Text Upstream", BaseURL: "https://agent.example.invalid", APIKey: "test-key", Enabled: true,
		Models: []string{}, RetiredModels: []string{},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	groups := graph.LogicalModel
	if _, err := groups.Create(ctx, userID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverrides: []logicalmodelapi.GroupOverride{},
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	textChannelModel, err := graph.ChannelAdmin.SaveChannelModel(ctx, userID, channeladminapi.ChannelModelWrite{
		ChannelID: channel.ID, ModelKey: "mock-text", ProviderModelKey: "mock-text", Capability: "text",
		Protocol: "text.openai", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save text channel model: %v", err)
	}
	textSpec, _ := json.Marshal(map[string]any{
		"version": 1, "capability": "text", "operations": []string{"text"},
	})
	textModel, err := graph.LogicalModel.CreateModel(ctx, userID, logicalmodelapi.LogicalModel{
		Code: "text-logical", Name: "Text Logical", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWriteTokenPriceMicrocredits: 7,
	})
	if err != nil {
		t.Fatalf("create text logical model: %v", err)
	}
	revision, err := graph.LogicalModel.PublishRevision(ctx, userID, textModel.ID, json.RawMessage(textSpec), json.RawMessage("{}"))
	if err != nil {
		t.Fatalf("publish text revision: %v", err)
	}
	if _, err := graph.LogicalModel.SavePriceSKU(ctx, userID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "text-default", Name: "default",
		SelectorKey: "{}", Selector: json.RawMessage("{}"), BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 30, CachedTokenPriceMicrocredits: 3,
	}); err != nil {
		t.Fatalf("save text price sku: %v", err)
	}
	if _, err := graph.LogicalModel.SaveRoute(ctx, userID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: textChannelModel.ID,
		Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save text route: %v", err)
	}

	// --- model step: standard billed Task through the real text preflight ---
	stepHandle, err := graph.Task.SubmitForPrincipal(ctx, principal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: userID}, ConsumerKind: "agent",
		BusinessRef: "run-1", OperationID: "step-1", IdempotencyKey: "agent.step:run-1:step-1",
		Intent: taskapi.Intent{Capability: "agent.model_step", Model: "text-logical", Operation: "model_step",
			Options: map[string]any{
				"request": map[string]any{
					"system":            "be helpful",
					"messages":          []any{map[string]any{"role": "user", "content": "hello world"}},
					"max_output_tokens": float64(100),
				},
				"step_index": float64(0),
			}},
	})
	if err != nil {
		t.Fatalf("submit model step: %v", err)
	}
	if stepHandle.TaskID == "" || stepHandle.OrderID == "" || stepHandle.Status != "queued" {
		t.Fatalf("model step handle = %+v", stepHandle)
	}
	var taskType, taskCapability, consumer string
	if err := db.QueryRow(`SELECT type, capability, consumer_kind FROM tasks WHERE id = ?`, stepHandle.TaskID).
		Scan(&taskType, &taskCapability, &consumer); err != nil {
		t.Fatalf("read model step task: %v", err)
	}
	if taskType != "agent_model_step" || taskCapability != "agent.model_step" || consumer != "agent" {
		t.Fatalf("model step task row = type %q capability %q consumer %q", taskType, taskCapability, consumer)
	}
	var orderCapability, billingMode string
	var inputPrice, outputPrice, cachedPrice, cacheWritePrice int64
	if err := db.QueryRow(`SELECT capability, billing_mode, input_token_price_microcredits,
		output_token_price_microcredits, cached_token_price_microcredits, cache_write_token_price_microcredits
		FROM billing_orders WHERE id = ?`, stepHandle.OrderID).Scan(
		&orderCapability, &billingMode, &inputPrice, &outputPrice, &cachedPrice, &cacheWritePrice); err != nil {
		t.Fatalf("read model step order snapshot: %v", err)
	}
	if orderCapability != "agent.model_step" || billingMode != "token" ||
		inputPrice != 10 || outputPrice != 30 || cachedPrice != 3 || cacheWritePrice != 7 {
		t.Fatalf("frozen token tiers = cap %q mode %q in=%d out=%d cached=%d cacheWrite=%d",
			orderCapability, billingMode, inputPrice, outputPrice, cachedPrice, cacheWritePrice)
	}
	claim, err := graph.Task.ClaimScoped(ctx, "agent", "agent.model_step", "agent_model_step", "worker-step", time.Minute)
	if err != nil {
		t.Fatalf("claim model step: %v", err)
	}
	if claim.Task.TaskID != stepHandle.TaskID {
		t.Fatalf("claimed task %s, want %s", claim.Task.TaskID, stepHandle.TaskID)
	}
	var frozen struct {
		RunID   string `json:"run_id"`
		StepID  string `json:"step_id"`
		Request struct {
			System   string `json:"system"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			MaxOutputTokens int64 `json:"max_output_tokens"`
		} `json:"request"`
	}
	if err := json.Unmarshal(claim.Task.InputJSON, &frozen); err != nil {
		t.Fatalf("frozen input json: %v (%s)", err, claim.Task.InputJSON)
	}
	if frozen.RunID != "run-1" || frozen.StepID != "step-1" || frozen.Request.System != "be helpful" ||
		len(frozen.Request.Messages) != 1 || frozen.Request.Messages[0].Content != "hello world" ||
		frozen.Request.MaxOutputTokens != 100 {
		t.Fatalf("frozen input = %+v", frozen)
	}
	// Billable measured usage settles through the single Billing path with all
	// four tiers: 70*10 + 20*3 + 10*7 + 50*30 = 2330.
	if err := graph.Task.CompleteClaimed(ctx, claim.Lease, taskapi.Completion{
		Status: "succeeded",
		Usage:  taskapi.Usage{InputTokens: 100, OutputTokens: 50, CachedTokens: 20, CacheWriteTokens: 10},
	}); err != nil {
		t.Fatalf("complete model step: %v", err)
	}
	stepOrder, err := graph.Slice1.Billing.Order(ctx, stepHandle.OrderID)
	if err != nil {
		t.Fatalf("read settled order: %v", err)
	}
	if stepOrder.Status != "settled" || stepOrder.ActualMicrocredits != 2330 {
		t.Fatalf("settled order = status %q actual %d, want settled/2330", stepOrder.Status, stepOrder.ActualMicrocredits)
	}
	stepSnapshot, err := graph.Task.Snapshot(ctx, principal, stepHandle.TaskID)
	if err != nil || stepSnapshot.Execution.Status != "succeeded" {
		t.Fatalf("model step snapshot = %+v err=%v", stepSnapshot.Execution, err)
	}
	delivered, err := graph.Task.DeliverPending(ctx, "dispatcher-1", 10)
	if err != nil || delivered != 1 || sink.calls != 1 || sink.lastTaskID != stepHandle.TaskID ||
		sink.lastCompletion.Status != "succeeded" {
		t.Fatalf("model step delivery delivered=%d err=%v sink=%+v", delivered, err, sink)
	}
	stepSnapshot, err = graph.Task.Snapshot(ctx, principal, stepHandle.TaskID)
	if err != nil || stepSnapshot.Execution.DeliveryState != "delivered" {
		t.Fatalf("model step delivery state = %q err=%v", stepSnapshot.Execution.DeliveryState, err)
	}

	// --- run control lease: explicit unbilled Task, no order, no Billing call ---
	runHandle, err := graph.Task.SubmitControlLease(ctx, principal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: userID}, ConsumerKind: "agent",
		BusinessRef: "run-2", IdempotencyKey: "agent.run:run-2",
		Intent: taskapi.Intent{Capability: "agent.run", Operation: "run", Options: map[string]any{"scope": map[string]any{"type": "home", "id": "self"}}},
	})
	if err != nil {
		t.Fatalf("submit control lease: %v", err)
	}
	if runHandle.TaskID == "" || runHandle.OrderID != "" || runHandle.Status != "queued" {
		t.Fatalf("control lease handle = %+v", runHandle)
	}
	var runType, runCapability, runKind, runOrder string
	if err := db.QueryRow(`SELECT type, capability, billing_kind, billing_order_id FROM tasks WHERE id = ?`, runHandle.TaskID).
		Scan(&runType, &runCapability, &runKind, &runOrder); err != nil {
		t.Fatalf("read control lease task: %v", err)
	}
	if runType != "agent_run" || runCapability != "agent.run" || runKind != "none" || runOrder != "" {
		t.Fatalf("control lease row = type %q capability %q kind %q order %q", runType, runCapability, runKind, runOrder)
	}
	runClaim, err := graph.Task.ClaimScoped(ctx, "agent", "agent.run", "agent_run", "worker-run", time.Minute)
	if err != nil {
		t.Fatalf("claim control lease: %v", err)
	}
	if runClaim.Task.TaskID != runHandle.TaskID || runClaim.Lease.BillingOrderID != "" {
		t.Fatalf("control lease claim = %+v", runClaim.Lease)
	}
	if err := graph.Task.CompleteClaimed(ctx, runClaim.Lease, taskapi.Completion{Status: "succeeded"}); err != nil {
		t.Fatalf("complete control lease: %v", err)
	}
	if delivered, err := graph.Task.DeliverPending(ctx, "dispatcher-1", 10); err != nil || delivered != 1 || sink.calls != 2 {
		t.Fatalf("control lease delivery delivered=%d err=%v sink.calls=%d", delivered, err, sink.calls)
	}
	runSnapshot, err := graph.Task.Snapshot(ctx, principal, runHandle.TaskID)
	var frozenControlInput struct {
		RunID   string `json:"run_id"`
		Options struct {
			Scope struct {
				Type string `json:"type"`
				ID   string `json:"id"`
			} `json:"scope"`
		} `json:"options"`
	}
	inputErr := json.Unmarshal([]byte(runSnapshot.InputJSON), &frozenControlInput)
	if err != nil || inputErr != nil || runSnapshot.Execution.Status != "succeeded" || !runSnapshot.Execution.Unbilled ||
		runSnapshot.Billing.OrderID != "" || frozenControlInput.RunID != "run-2" ||
		frozenControlInput.Options.Scope.Type != "home" || frozenControlInput.Options.Scope.ID != "self" {
		t.Fatalf("control lease snapshot = %+v inputErr=%v err=%v", runSnapshot, inputErr, err)
	}
	// The paid path must refuse an unbilled plan and the control path must
	// refuse a priced plan: zero price never masquerades as a reservation.
	if _, err := graph.Task.SubmitForPrincipal(ctx, principal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: userID}, ConsumerKind: "agent",
		BusinessRef: "run-3", IdempotencyKey: "agent.run:run-3",
		Intent: taskapi.Intent{Capability: "agent.run"},
	}); err == nil {
		t.Fatal("paid submit accepted an unbilled control lease")
	}
	if _, err := graph.Task.SubmitControlLease(ctx, principal, taskapi.Submission{
		Target: taskapi.Target{Kind: "agent", ID: userID}, ConsumerKind: "agent",
		BusinessRef: "run-4", OperationID: "step-4", IdempotencyKey: "agent.step:run-4:step-4",
		Intent: taskapi.Intent{Capability: "agent.model_step", Model: "text-logical",
			Options: map[string]any{"request": map[string]any{
				"messages": []any{map[string]any{"role": "user", "content": "hi"}},
			}}},
	}); err == nil {
		t.Fatal("control path accepted a priced model step plan")
	}
}
