package runlife

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
)

func TestAdmissionStagesAndPreparedTransactionHandoff(t *testing.T) {
	for _, prepared := range []bool{false, true} {
		var stages []string
		mark := func(name string) func() error { return func() error { stages = append(stages, name); return nil } }
		p := AdmissionPorts[string]{Begin: mark("begin"), NewExecution: mark("execution"), PrepareTask: mark("task"), Protect: mark("protect"), RuntimePolicy: func() (int, error) { stages = append(stages, "policy"); return 2, nil }, Prepared: prepared,
			Stage: func() (string, error) { stages = append(stages, "stage"); return "prepared", nil }, Commit: mark("commit"), Read: func() (string, error) { stages = append(stages, "read"); return "stored", nil }, Lookup: func() (Existing[string], error) { t.Fatal("unexpected replay"); return Existing[string]{}, nil }, Classify: func(error) StoreFailure { return StoreOther }}
		got, err := Admit(p)
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"begin", "execution", "task", "protect", "policy", "commit", "read"}
		if prepared {
			want = []string{"begin", "execution", "task", "protect", "policy", "stage"}
		}
		if !reflect.DeepEqual(stages, want) {
			t.Fatalf("stages: %v", stages)
		}
		if (prepared && got != "prepared") || (!prepared && got != "stored") {
			t.Fatalf("result: %s", got)
		}
	}
}

func TestStoreFailurePriorityAndIdentity(t *testing.T) {
	question, stale, conflict := errors.New("question"), errors.New("stale"), errors.New("conflict")
	sentinels := StoreErrors{QuestionPending: question, StaleParent: stale, Conflict: conflict}
	cause := errors.Join(conflict, stale, question)
	if got := ClassifyStoreFailure(cause, sentinels); got != StoreQuestionPending {
		t.Fatalf("priority: %v", got)
	}
	reads := 0
	p := StoreFailurePorts[string]{Lookup: func() (Existing[string], error) {
		reads++
		return Existing[string]{Fingerprint: "same", Read: func() (string, error) { return "replayed", nil }}, nil
	}, Fingerprint: "same", Classify: func(err error) StoreFailure { return ClassifyStoreFailure(err, sentinels) }, StaleParentMessage: stale.Error()}
	_, err := ResolveStoreFailure(p, cause)
	if !errors.Is(err, question) || reads != 0 {
		t.Fatalf("question error=%v reads=%d", err, reads)
	}
	got, err := ResolveStoreFailure(p, stale)
	if err != nil || got != "replayed" {
		t.Fatalf("replay=%q err=%v", got, err)
	}
	p.Fingerprint = "different"
	_, err = ResolveStoreFailure(p, stale)
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("mismatch: %v", err)
	}
}

func TestPreparationReplayRejectsEmptyFingerprintBeforeRead(t *testing.T) {
	read := false
	_, err := ReplayPreparationFailure(func() (Existing[string], error) {
		return Existing[string]{Read: func() (string, error) { read = true; return "", nil }}, nil
	}, "same", errors.New("prepare failed"))
	var appErr *kernel.AppError
	if read || !errors.As(err, &appErr) || appErr.Reason != "agent_idempotency_conflict" {
		t.Fatalf("read=%v err=%v", read, err)
	}
}

func TestHoldingWireAndAdmissionFacts(t *testing.T) {
	req := agentruntime.CloudAgentRequest{CanvasID: "canvas", Prompt: "prompt", ChannelID: "channel", ChannelModelKey: "provider-model", Model: "display-model"}
	req.Budget.MaxCredits = 1.2345679
	raw, err := EncodeHoldingInput(HoldingInput{Request: req, History: json.RawMessage(`[]`), State: json.RawMessage(`{"version":1}`), Canonical: json.RawMessage(`{"messages":[]}`), System: "system", Reasoning: "off", OutputTokens: 1024})
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	keys := []string{"mode", "prompt", "textHistory", "textOptions", "cloudAgent", "agentRequests", "config", "agentEngine"}
	if len(wire) != len(keys) {
		t.Fatalf("wire keys: %v", wire)
	}
	for _, key := range keys {
		if len(wire[key]) == 0 {
			t.Fatalf("missing %s", key)
		}
	}
	var config struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(wire["config"], &config); err != nil {
		t.Fatal(err)
	}
	if config.Model != "provider-model" || string(wire["agentEngine"]) != `"pi"` {
		t.Fatalf("config=%+v engine=%s", config, wire["agentEngine"])
	}
	spec := HoldingTaskFor(req, 1000000)
	if spec.ProjectID != "canvas" || spec.MaxCharge != 1234567 || spec.Status != "holding" || spec.Operation != "cloud_agent_holding" {
		t.Fatalf("holding admission: %+v", spec)
	}
}
