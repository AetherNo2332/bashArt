package workerhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bashart/backend/foundation/agentprotocol"
)

type fakeService struct {
	claimCalls    []string
	renewCalls    []Lease
	snapshotCalls []Lease
	cancelCalls   []Lease
	guardCalls    []Lease
	guardWorkers  []string
	guardErr      error
	claimResult   ClaimResult
	claimErr      error
	renewResult   RenewResult
	snapshotJSON  json.RawMessage
	cancelResult  CancelResult
	serviceErr    error
}

func (f *fakeService) Claim(_ context.Context, workerID string, slotsFree int) (ClaimResult, error) {
	f.claimCalls = append(f.claimCalls, workerID)
	if f.claimErr != nil {
		return ClaimResult{}, f.claimErr
	}
	if f.serviceErr != nil {
		return ClaimResult{}, f.serviceErr
	}
	return f.claimResult, nil
}
func (f *fakeService) Renew(_ context.Context, _ string, lease Lease) (RenewResult, error) {
	f.renewCalls = append(f.renewCalls, lease)
	return f.renewResult, f.serviceErr
}
func (f *fakeService) Snapshot(_ context.Context, _ string, lease Lease) (SnapshotResult, error) {
	f.snapshotCalls = append(f.snapshotCalls, lease)
	return SnapshotResult{Snapshot: f.snapshotJSON}, f.serviceErr
}
func (f *fakeService) Cancel(_ context.Context, _ string, lease Lease, _ string) (CancelResult, error) {
	f.cancelCalls = append(f.cancelCalls, lease)
	return f.cancelResult, f.serviceErr
}
func (f *fakeService) GuardWrite(_ context.Context, workerID string, lease Lease) error {
	f.guardCalls = append(f.guardCalls, lease)
	f.guardWorkers = append(f.guardWorkers, workerID)
	return f.guardErr
}

func newTestHandler(t *testing.T, svc Service) *Handler {
	t.Helper()
	h, err := New(Deps{Service: svc, Authenticate: func(_ context.Context, token string) (string, error) {
		if token == "good-token" {
			return "worker-1", nil
		}
		return "", errors.New("bad token")
	}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return h
}

func doFrame(t *testing.T, h http.Handler, method, path, token string, frame any) (int, map[string]any) {
	t.Helper()
	var body io.Reader
	if frame != nil {
		buf, err := json.Marshal(frame)
		if err != nil {
			t.Fatal(err)
		}
		body = strings.NewReader(string(buf))
	} else {
		body = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func leaseObject() map[string]any {
	return map[string]any{"run_id": "run_01", "lease_id": "lease_01", "fence": 3}
}

func TestClaimRejectsUnauthenticatedAndForgedWorker(t *testing.T) {
	svc := &fakeService{claimResult: ClaimResult{Claim: &Claim{RunID: "run_01", LeaseID: "lease_01", Fence: 3,
		LeaseExpiresAt: time.Date(2026, 12, 17, 6, 0, 0, 0, time.UTC)}, RetryAfterMS: 0}}
	h := newTestHandler(t, svc)
	_, out := doFrame(t, h, http.MethodPost, "/internal-agent/claim", "", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-1", "slots_free": 1})
	if out["type"] != "error" || out["code"] != "unauthenticated" || out["class"] != "stop" {
		t.Fatalf("missing token response = %v", out)
	}
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/claim", "bad-token", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-1", "slots_free": 1})
	if out["code"] != "unauthenticated" {
		t.Fatalf("bad token response = %v", out)
	}
	// Authenticated worker-1 cannot claim as worker-2 by editing the frame.
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/claim", "good-token", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-2", "slots_free": 1})
	if out["code"] != "forbidden" || out["class"] != "stop" {
		t.Fatalf("forged worker id response = %v", out)
	}
	if len(svc.claimCalls) != 0 {
		t.Fatalf("service must not be called for forged claims: %v", svc.claimCalls)
	}
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/claim", "good-token", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-1", "slots_free": 2})
	if out["type"] != "claim.result" || len(svc.claimCalls) != 1 || svc.claimCalls[0] != "worker-1" {
		t.Fatalf("valid claim response = %v calls=%v", out, svc.claimCalls)
	}
	claim, _ := out["claim"].(map[string]any)
	if claim["run_id"] != "run_01" || claim["lease_id"] != "lease_01" {
		t.Fatalf("claim object = %v", out["claim"])
	}
}

func TestControlFramesRoundTripWithLease(t *testing.T) {
	svc := &fakeService{
		renewResult:  RenewResult{LeaseExpiresAt: time.Date(2026, 12, 17, 6, 30, 0, 0, time.UTC), CancelRequested: true},
		snapshotJSON: json.RawMessage(`{"run_id":"run_01"}`), cancelResult: CancelResult{Status: "canceled"},
	}
	h := newTestHandler(t, svc)
	_, out := doFrame(t, h, http.MethodPost, "/internal-agent/renew", "good-token", map[string]any{
		"type": "renew.request", "protocol": agentprotocol.Protocol, "lease": leaseObject()})
	if out["type"] != "renew.result" || out["cancel_requested"] != true {
		t.Fatalf("renew response = %v", out)
	}
	if len(svc.renewCalls) != 1 || svc.renewCalls[0].LeaseID != "lease_01" || svc.renewCalls[0].Fence != 3 {
		t.Fatalf("renew service call = %+v", svc.renewCalls)
	}
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/snapshot", "good-token", map[string]any{
		"type": "snapshot.request", "protocol": agentprotocol.Protocol, "lease": leaseObject()})
	if out["type"] != "snapshot.result" {
		t.Fatalf("snapshot response = %v", out)
	}
	if len(svc.snapshotCalls) != 1 || svc.snapshotCalls[0].RunID != "run_01" {
		t.Fatalf("snapshot service call = %+v", svc.snapshotCalls)
	}
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/cancel", "good-token", map[string]any{
		"type": "cancel.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(), "reason": "user"})
	if out["type"] != "cancel.result" || out["status"] != "canceled" {
		t.Fatalf("cancel response = %v", out)
	}
	if len(svc.cancelCalls) != 1 {
		t.Fatalf("cancel service call = %+v", svc.cancelCalls)
	}
}

func TestServiceFailuresMapToClassifiedErrorFrames(t *testing.T) {
	svc := &fakeService{claimErr: &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "stale lease"}}
	h := newTestHandler(t, svc)
	_, out := doFrame(t, h, http.MethodPost, "/internal-agent/claim", "good-token", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-1", "slots_free": 1})
	if out["type"] != "error" || out["code"] != "lease_lost" || out["class"] != "stop" {
		t.Fatalf("classified service error = %v", out)
	}
	svc2 := &fakeService{claimErr: errors.New("db is on fire")}
	h2 := newTestHandler(t, svc2)
	_, out = doFrame(t, h2, http.MethodPost, "/internal-agent/claim", "good-token", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-1", "slots_free": 1})
	if out["type"] != "error" || out["code"] != "internal" || strings.Contains(out["message"].(string), "on fire") {
		t.Fatalf("unclassified error must be internal without detail: %v", out)
	}
}

func TestStrictFrameValidationAndRouting(t *testing.T) {
	h := newTestHandler(t, &fakeService{})
	_, out := doFrame(t, h, http.MethodPost, "/internal-agent/claim", "good-token", map[string]any{
		"type": "claim.request", "protocol": agentprotocol.Protocol, "worker_id": "worker-1", "slots_free": 1, "extra": true})
	if out["code"] != "unknown_field" || out["class"] != "stop" {
		t.Fatalf("unknown field row = %v", out)
	}
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/renew", "good-token", map[string]any{
		"type": "renew.request", "protocol": "agentprotocol/v0", "lease": leaseObject()})
	if out["code"] != "unsupported_version" {
		t.Fatalf("wrong version = %v", out)
	}
	code, _ := doFrame(t, h, http.MethodPost, "/internal-agent/not-a-frame", "good-token", map[string]any{
		"type": "renew.request", "protocol": agentprotocol.Protocol, "lease": leaseObject()})
	if code != http.StatusNotFound {
		t.Fatalf("unhandled path status = %d", code)
	}
	code, _ = doFrame(t, h, http.MethodGet, "/internal-agent/claim", "good-token", nil)
	if code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d", code)
	}
	_, out = doFrame(t, h, http.MethodPost, "/internal-agent/claim", "good-token", map[string]any{
		"type": "renew.request", "protocol": agentprotocol.Protocol, "lease": leaseObject()})
	if out["code"] != "invalid_frame" || out["class"] != "stop" {
		t.Fatalf("endpoint/type mismatch = %v", out)
	}
}

func writeFrameCases() []struct {
	path  string
	frame map[string]any
} {
	return []struct {
		path  string
		frame map[string]any
	}{
		{"/internal-agent/model-step", map[string]any{
			"type": "model-step.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(),
			"step_id": "step_1", "step_index": 0,
			"request": map[string]any{
				"system": "sys", "tools": []any{"critique.report.read"}, "max_output_tokens": 128,
				"messages": []any{map[string]any{"role": "user", "content": "hi"}},
			},
		}},
		{"/internal-agent/tool-batch", map[string]any{
			"type": "tool-batch.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(),
			"batch_id": "batch_1", "step_id": "step_1",
			"calls": []any{map[string]any{"call_id": "call_1", "name": "critique.report.read", "args": map[string]any{}}},
		}},
		{"/internal-agent/tool-advance", map[string]any{
			"type": "tool-advance.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(),
			"batch_id": "batch_1", "after_index": 0,
		}},
		{"/internal-agent/compaction", map[string]any{
			"type": "compaction.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(),
			"compaction_id": "cmp_1", "reason": "manual",
			"checkpoint": map[string]any{"summary": "short summary", "replaces_through_index": 0,
				"tokens_before": 100, "tokens_after": 20},
		}},
		{"/internal-agent/events", map[string]any{
			"type": "events.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(),
			"events": []any{map[string]any{"event_id": "evt_1", "kind": "status", "status": "running"}},
		}},
		{"/internal-agent/terminal", map[string]any{
			"type": "terminal.request", "protocol": agentprotocol.Protocol, "lease": leaseObject(),
			"status": "failed", "error": map[string]any{"code": "canceled", "message": "stopped"},
		}},
	}
}

func TestWriteFramesGateWorkerLeaseAndNeverReportUnimplementedSuccess(t *testing.T) {
	svc := &fakeService{}
	h := newTestHandler(t, svc)
	for _, tc := range writeFrameCases() {
		_, out := doFrame(t, h, http.MethodPost, tc.path, "good-token", tc.frame)
		if out["type"] != "error" || out["class"] != "stop" || out["code"] != "internal" {
			t.Fatalf("%s without a wired capability must be a classified stop, got %v", tc.path, out)
		}
	}
	if len(svc.guardCalls) != len(writeFrameCases()) {
		t.Fatalf("every write frame must pass the gate once: %d", len(svc.guardCalls))
	}
	for i, lease := range svc.guardCalls {
		if lease.RunID != "run_01" || lease.LeaseID != "lease_01" || lease.Fence != 3 || svc.guardWorkers[i] != "worker-1" {
			t.Fatalf("write guard lease/worker = %+v/%q", lease, svc.guardWorkers[i])
		}
	}
	// A stale lease is classified stop and is never turned into a success.
	svc.guardErr = &FrameError{Code: agentprotocol.CodeLeaseLost, Message: "stale lease"}
	for _, tc := range writeFrameCases() {
		_, out := doFrame(t, h, http.MethodPost, tc.path, "good-token", tc.frame)
		if out["type"] != "error" || out["code"] != "lease_lost" || out["class"] != "stop" {
			t.Fatalf("%s stale lease response = %v", tc.path, out)
		}
	}
	// Missing authentication never reaches the write gate.
	before := len(svc.guardCalls)
	tc := writeFrameCases()[0]
	_, out := doFrame(t, h, http.MethodPost, tc.path, "", tc.frame)
	if out["code"] != "unauthenticated" || len(svc.guardCalls) != before {
		t.Fatalf("unauthenticated write frame = %v calls=%d", out, len(svc.guardCalls))
	}
}

type controlOnlyService struct{ Service }

func TestWriteFrameWithoutGateImplementationStillNeverSucceeds(t *testing.T) {
	h := newTestHandler(t, controlOnlyService{Service: &fakeService{}})
	tc := writeFrameCases()[0]
	_, out := doFrame(t, h, http.MethodPost, tc.path, "good-token", tc.frame)
	if out["type"] != "error" || out["code"] != "internal" || out["class"] != "stop" {
		t.Fatalf("service without write capability = %v", out)
	}
}
