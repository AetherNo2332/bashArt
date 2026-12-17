package assembly_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	agentapi "bashart/backend/capability/agent/api"
	"bashart/backend/capability/agent/api/dto"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
)

// agentLifecycleOwnerGate and agentLifecycleOccupancy are the injected trust
// gates for tests that construct the agent store directly. The zero values
// allow new work and report clear Task occupancy; lifecycle tests supply fn.
type agentLifecycleOwnerGate struct {
	fn func(ctx context.Context, userID string) error
}

func (g agentLifecycleOwnerGate) CheckActiveOwner(ctx context.Context, userID string) error {
	if g.fn != nil {
		return g.fn(ctx, userID)
	}
	return nil
}

type agentLifecycleOccupancy struct {
	fn func(ctx context.Context, userID, runID string) (bool, error)
}

func (o agentLifecycleOccupancy) InFlightForRun(ctx context.Context, userID, runID string) (bool, error) {
	if o.fn != nil {
		return o.fn(ctx, userID, runID)
	}
	return false, nil
}

// seedPlatformAgentTextModel gives the platform graph one enabled text logical
// model + route so the real agent definition resolver and control Task submit
// can run in the suspension integration test. The model is created by the
// platform admin account, like the other admin-configured catalog rows.
func seedPlatformAgentTextModel(t *testing.T, g *platformTestGraph) {
	t.Helper()
	ctx := g.ctx
	admin := g.admin.UserID
	channel, err := g.graph.ChannelAdmin.CreateChannel(ctx, admin, channeladminapi.ChannelWrite{
		Name: "Agent Lifecycle Upstream", BaseURL: "https://upstream.example.com", APIKey: "test-key",
		Enabled: true, ModelsJSON: "[]", RetiredModelsJSON: "[]",
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}
	if _, err := g.graph.LogicalModel.Create(ctx, admin, logicalmodelapi.UserGroup{
		Code: "default", Name: "Default", RatioBasisPoints: 10000, PointsPerUSD: 7000000,
		PointsPerCNY: 1000000, AllChannels: true, ModelOverridesJSON: "[]",
	}); err != nil {
		t.Fatalf("create default user group: %v", err)
	}
	channelModel, err := g.graph.ChannelAdmin.SaveChannelModel(ctx, admin, channeladminapi.ChannelModel{
		ChannelID: channel.ID, ModelKey: "mock-text", ProviderModelKey: "mock-text", Capability: "text",
		Protocol: "chat-completion", Enabled: true, PriceConfigured: true,
	})
	if err != nil {
		t.Fatalf("save text channel model: %v", err)
	}
	spec, _ := json.Marshal(map[string]any{"version": 1, "capability": "text", "operations": []string{"text"}})
	model, err := g.graph.LogicalModel.CreateModel(ctx, admin, logicalmodelapi.LogicalModel{
		Code: "text-lifecycle", Name: "Text Lifecycle", Capability: "text", Enabled: true,
		BillingMode: "token", CacheWritePriceMicrocredits: 7,
	})
	if err != nil {
		t.Fatalf("create text logical model: %v", err)
	}
	revision, err := g.graph.LogicalModel.PublishRevision(ctx, admin, model.ID, string(spec), "{}")
	if err != nil {
		t.Fatalf("publish text revision: %v", err)
	}
	if _, err := g.graph.LogicalModel.SavePriceSKU(ctx, admin, logicalmodelapi.PriceSKU{
		LogicalModelRevisionID: revision.ID, Code: "text-default", Name: "default",
		SelectorKey: "{}", SelectorJSON: "{}", BillingMode: "token", Enabled: true,
		InputTokenPriceMicrocredits: 10, OutputTokenPriceMicrocredits: 30, CachedTokenPriceMicrocredits: 3,
	}); err != nil {
		t.Fatalf("save text price sku: %v", err)
	}
	if _, err := g.graph.LogicalModel.SaveRoute(ctx, admin, logicalmodelapi.Route{
		LogicalModelRevisionID: revision.ID, ChannelModelID: channelModel.ID, Enabled: true, Priority: 10, Weight: 100,
	}); err != nil {
		t.Fatalf("save text route: %v", err)
	}
}

// TestPlatformAgentSuspendedOwnerIsBlockedAtSendAndDispatchAndResumes uses the
// real platform identity + agent send/dispatcher wiring: a suspended account
// cannot send through HTTP or the send facade and its queued message is not
// claimed or dispatched; after re-activation the same durable message dispatches
// once with a bound control Task.
func TestPlatformAgentSuspendedOwnerIsBlockedAtSendAndDispatchAndResumes(t *testing.T) {
	g := newPlatformTestGraph(t)
	seedPlatformAgentTextModel(t, g)
	ctx := g.ctx
	actorID := g.admin.UserID
	actorToken := g.admin.Token
	caller := dto.Caller{UserID: actorID}
	scope := dto.ScopeRef{Type: "drama", ID: "work_susp"}

	// Active owner: a first send commits a queued message and no Run.
	first, err := g.agent.Send.Send(ctx, dto.SendRequest{
		Caller: caller, Scope: scope, IdempotencyKey: "platform-susp-send-1", Text: "first message",
	})
	if err != nil || first.SessionID == "" || first.MessageID == "" || first.RunID != "" {
		t.Fatalf("active Send = %+v %v", first, err)
	}
	sessionsBefore, err := g.agent.Store.ListSessions(ctx, actorID, "", "", 10)
	if err != nil || len(sessionsBefore) != 1 {
		t.Fatalf("sessions before suspension = %d %v, want 1", len(sessionsBefore), err)
	}

	// Suspend the account in the trusted identity row.
	if _, err := g.db.ExecContext(ctx, `UPDATE users SET status='suspended' WHERE id=?`, actorID); err != nil {
		t.Fatalf("suspend account: %v", err)
	}

	// HTTP entry: the session token no longer resolves; nothing is enqueued.
	sendBody := `{"scope":{"type":"drama","id":"work_susp"},"idempotency_key":"platform-susp-send-2","text":"blocked http"}`
	if rec := g.request(http.MethodPost, "/agent/conversations/messages", actorToken, sendBody); rec.Code != http.StatusUnauthorized {
		t.Fatalf("suspended HTTP send = %d %s, want 401", rec.Code, rec.Body.String())
	}
	// The send facade itself also re-checks the live account through the
	// trusted identity authorizer (not only HTTP session resolution).
	_, err = g.agent.Send.Send(ctx, dto.SendRequest{
		Caller: caller, Scope: scope, IdempotencyKey: "platform-susp-send-3", Text: "blocked direct",
	})
	if !errors.Is(err, agentapi.ErrDenied) {
		t.Fatalf("suspended direct Send = %v, want ErrDenied", err)
	}
	sent, err := g.agent.Send.Send(ctx, dto.SendRequest{
		Caller: caller, Scope: scope, IdempotencyKey: "platform-susp-send-4", Text: "blocked direct 2",
	})
	if err == nil || sent.SessionID != "" {
		t.Fatalf("suspended direct Send returned a result: %+v %v", sent, err)
	}
	sessionsAfter, err := g.agent.Store.ListSessions(ctx, actorID, "", "", 10)
	if err != nil || len(sessionsAfter) != 1 {
		t.Fatalf("suspended sends created sessions: %d %v", len(sessionsAfter), err)
	}
	if _, msgs, err := g.agent.Store.GetQueue(ctx, actorID, first.SessionID); err != nil || len(msgs) != 1 {
		t.Fatalf("suspended sends changed the queue: %+v %v", msgs, err)
	}

	// Dispatch Tick: the queued message stays queued; no Run or control Task.
	if processed, err := g.agent.Dispatcher.Tick(ctx, 10); err != nil || processed != 0 {
		t.Fatalf("tick while suspended: processed=%d err=%v, want 0/nil", processed, err)
	}
	if runs, err := g.agent.Store.ListSessionRuns(ctx, actorID, first.SessionID, 10); err != nil || len(runs) != 0 {
		t.Fatalf("suspended tick created runs: %+v %v", runs, err)
	}
	q, msgs, err := g.agent.Store.GetQueue(ctx, actorID, first.SessionID)
	if err != nil || q.ActiveRunID != "" || q.Revision != 1 || len(msgs) != 1 || msgs[0].Status != "queued" {
		t.Fatalf("suspended tick touched the queue: %+v %+v %v", q, msgs, err)
	}

	// Re-activate: the same durable queued message dispatches exactly once.
	if _, err := g.db.ExecContext(ctx, `UPDATE users SET status='active' WHERE id=?`, actorID); err != nil {
		t.Fatalf("reactivate account: %v", err)
	}
	if processed, err := g.agent.Dispatcher.Tick(ctx, 10); err != nil || processed != 1 {
		t.Fatalf("tick after reactivation: processed=%d err=%v, want 1", processed, err)
	}
	runs, err := g.agent.Store.ListSessionRuns(ctx, actorID, first.SessionID, 10)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs after reactivation = %+v %v", runs, err)
	}
	if taskID, err := g.agent.Store.GetRunControlTask(ctx, actorID, runs[0].ID); err != nil || taskID == "" {
		t.Fatalf("control task association after reactivation = %q %v", taskID, err)
	}
	if processed, err := g.agent.Dispatcher.Tick(ctx, 10); err != nil || processed != 0 {
		t.Fatalf("second tick after reactivation: processed=%d err=%v, want 0", processed, err)
	}
	if runs2, _ := g.agent.Store.ListSessionRuns(ctx, actorID, first.SessionID, 10); len(runs2) != 1 {
		t.Fatalf("second tick created another run: %+v", runs2)
	}
}
