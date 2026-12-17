package assembly_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"bashart/backend/assembly"
	"bashart/backend/capability/agent/surface/workerhttp"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	identityapi "bashart/backend/capability/identity/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	"bashart/backend/foundation/outbound"
	"bashart/backend/migrations"

	_ "modernc.org/sqlite"
)

func TestAgentModelStepRealTaskBillingProviderPath(t *testing.T) {
	ctx := context.Background()
	t0 := time.Now().UTC().Truncate(time.Second)
	clock := &e2eClock{now: t0}
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "agent-model-step.db"))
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
	var upstreamCalls atomic.Int64
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"answer"}}],"usage":{"prompt_tokens":10,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2}}}`))
	}))
	defer upstream.Close()

	deps := assembly.WorkbenchDeps{
		Slice1: assembly.Slice1Deps{
			DB: db, SQLDialect: "sqlite", KV: newMemKV(), Now: clock.Now, NewID: slice2ASeqIDs(),
			Assets: assembly.AssetsDeps{Objects: objects, Local: objects, SealKey: bytes.Repeat([]byte("s"), 32)},
			Identity: assembly.IdentityDeps{
				Providers: []identityapi.Provider{{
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
	}
	wb, err := assembly.BuildWorkbench(deps)
	if err != nil {
		t.Fatalf("BuildWorkbench: %v", err)
	}
	user, err := wb.Slice1.Identity.Register(ctx, "agentstep", "agentstep@example.com", "correct-horse", "Agent Step")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	userID := user.UserID
	broke, err := wb.Slice1.Identity.Register(ctx, "agentbroke", "agentbroke@example.com", "correct-horse", "Agent Broke")
	if err != nil {
		t.Fatalf("register broke: %v", err)
	}
	if _, err := wb.Slice1.Billing.AdminGrant(ctx, userID, userID, *big.NewInt(1_000_000), "agent model-step test"); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	channel, err := wb.ChannelAdmin.CreateChannel(ctx, userID, channeladminapi.ChannelWrite{
		Name: "Agent Text Upstream", BaseURL: upstream.URL, APIKey: "test-key", Enabled: true,
		ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := wb.LogicalModel.Create(ctx, userID, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default group: %v", err)
	}
	channelModel, err := wb.ChannelAdmin.SaveChannelModel(ctx, userID, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "mock-text", ProviderModelKey: "mock-text", Capability: "text",
		Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save text channel model: %v", err)
	}
	textSpec, _ := json.Marshal(map[string]any{"version": 1, "capability": "text", "operations": []string{"text"}})
	textModel, err := wb.LogicalModel.CreateModel(ctx, userID, logicalmodelapi.LogicalModel{
		Code: "text-logical", Name: "Text Logical", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 7,
	})
	if err != nil {
		t.Fatalf("create text logical model: %v", err)
	}
	revision, err := wb.LogicalModel.PublishRevision(ctx, userID, textModel.ID, string(textSpec), "{}")
	if err != nil {
		t.Fatalf("publish text revision: %v", err)
	}
	if _, err := wb.LogicalModel.SavePriceSKU(ctx, userID, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "text-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 30, CachedTokenPriceMicrocredits: 3,
	}); err != nil {
		t.Fatalf("save text price sku: %v", err)
	}
	if _, err := wb.LogicalModel.SaveRoute(ctx, userID, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save text route: %v", err)
	}
	runner, err := assembly.NewAgentModelStepRunner(wb)
	if err != nil {
		t.Fatalf("NewAgentModelStepRunner: %v", err)
	}
	request := []byte(`{"messages":[{"role":"user","content":"hi"}],"max_output_tokens":64}`)
	input := workerhttp.ModelStepInput{
		WorkerID: "worker-ts-1", OwnerUserID: userID, RunID: "run-model-step-1", StepID: "ms_step_1",
		StepIndex: 0, ModelID: textModel.Code, MaxOutputTokens: 64, RequestJSON: request,
	}
	out, err := runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep: %v", err)
	}
	if out.StepID != "ms_step_1" || out.Text != "answer" || out.StopReason != "stop" ||
		out.Usage.InputTokens != 10 || out.Usage.OutputTokens != 5 || out.Usage.CachedTokens != 2 ||
		out.CostMicrocredits != 236 {
		t.Fatalf("settled model-step output = %+v", out)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("upstream calls after first step = %d, want 1", upstreamCalls.Load())
	}
	// Replay of the same run/step id and identical request returns the settled
	// Task result with no new upstream call and no new charge.
	replay, err := runner.ModelStep(ctx, input)
	if err != nil {
		t.Fatalf("ModelStep replay: %v", err)
	}
	if !reflect.DeepEqual(replay, out) {
		t.Fatalf("replay output = %+v, want %+v", replay, out)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("replay called upstream: calls=%d", upstreamCalls.Load())
	}
	// Same run/step id with different input is refused by Task fingerprinting.
	changed := input
	changed.RequestJSON = []byte(`{"messages":[{"role":"user","content":"different"}],"max_output_tokens":64}`)
	var frameErr *workerhttp.FrameError
	if _, err := runner.ModelStep(ctx, changed); !errors.As(err, &frameErr) ||
		frameErr.Code != "duplicate_step_mismatch" {
		t.Fatalf("same step id different input: %v", err)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("changed-parameter replay called upstream: calls=%d", upstreamCalls.Load())
	}
	// An account with no credits fails at Task/Billing reserve before any
	// provider call.
	brokeInput := input
	brokeInput.OwnerUserID = broke.UserID
	brokeInput.RunID = "run-model-step-broke"
	brokeInput.StepID = "ms_step_broke"
	if _, err := runner.ModelStep(ctx, brokeInput); !errors.As(err, &frameErr) ||
		frameErr.Code != "budget_exhausted" {
		t.Fatalf("insufficient budget: %v", err)
	}
	if upstreamCalls.Load() != 1 {
		t.Fatalf("budget-exhausted request called upstream: calls=%d", upstreamCalls.Load())
	}
}
