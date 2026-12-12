package runlife

import (
	"errors"
	"testing"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

func TestIdentifyRunOwnsDeterministicIdentity(t *testing.T) {
	request := agentruntime.CloudAgentRequest{IdempotencyKey: "key"}
	got, err := IdentifyRun(IdentityFacts{UserID: "user", ParentID: "parent", IdempotencyKey: "key"}, request, IdentityPorts{
		ParentConversation: func(userID, runID, parentID string) (string, error) {
			if userID != "user" || runID != agentruntime.ExecutionID("user", "key") || parentID != "parent" {
				t.Fatalf("lookup args: %s %s %s", userID, runID, parentID)
			}
			return "conversation", nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != agentruntime.ExecutionID("user", "key") || got.ConversationID != "conversation" ||
		got.LinkedParentID != "parent" || got.Fingerprint != agentruntime.Fingerprint(request, "parent") {
		t.Fatalf("identity drift: %+v", got)
	}
}

func TestIdentifyRunScopeOverridesConversation(t *testing.T) {
	got, err := IdentifyRun(IdentityFacts{UserID: "user", ParentID: "parent", IdempotencyKey: "key", HasScope: true, ScopeConversationID: "scoped", ScopeParentID: "scoped-parent"}, agentruntime.CloudAgentRequest{}, IdentityPorts{
		ParentConversation: func(string, string, string) (string, error) { return "conversation", nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ConversationID != "scoped" || got.LinkedParentID != "scoped-parent" {
		t.Fatalf("scope not applied: %+v", got)
	}
}

func TestInheritParentKeepsLegacySequence(t *testing.T) {
	var order []string
	err := InheritParent(ParentPorts{
		Validate:   func() error { order = append(order, "validate"); return nil },
		Superseded: func() bool { order = append(order, "superseded"); return true },
		Run: func() (ParentRunFacts, error) {
			order = append(order, "run")
			return ParentRunFacts{Status: "running"}, nil
		},
		Archive: func() error { order = append(order, "archive"); return nil },
		Execution: func() (*model.CloudAgentExecution, error) {
			order = append(order, "execution")
			return &model.CloudAgentExecution{}, nil
		},
		Decode:  func(*model.CloudAgentExecution) error { order = append(order, "decode"); return nil },
		Mount:   func(*model.CloudAgentExecution) error { order = append(order, "mount"); return nil },
		Inherit: func() error { order = append(order, "inherit"); return nil },
		History: func() error { order = append(order, "history"); return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"validate", "superseded", "run", "archive", "execution", "decode", "mount", "inherit", "history"}
	if len(order) != len(want) {
		t.Fatalf("order: %v", order)
	}
	for index := range want {
		if order[index] != want[index] {
			t.Fatalf("order[%d]=%s, want %s", index, order[index], want[index])
		}
	}
}

func TestInheritParentRequiresFinishedParentWithoutSupersede(t *testing.T) {
	err := InheritParent(ParentPorts{
		Validate:   func() error { return nil },
		Superseded: func() bool { return false },
		Run:        func() (ParentRunFacts, error) { return ParentRunFacts{Status: "running"}, nil },
		Archive:    func() error { return nil },
		Execution:  func() (*model.CloudAgentExecution, error) { return &model.CloudAgentExecution{}, nil },
		Decode:     func(*model.CloudAgentExecution) error { return nil },
		Mount:      func(*model.CloudAgentExecution) error { return nil },
		Inherit:    func() error { return nil },
		History:    func() error { return nil },
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 {
		t.Fatalf("want 409, got %v", err)
	}
}

func TestInheritParentWrapsDecodeFailure(t *testing.T) {
	cause := errors.New("broken checkpoint")
	err := InheritParent(ParentPorts{
		Validate:   func() error { return nil },
		Superseded: func() bool { return false },
		Run:        func() (ParentRunFacts, error) { return ParentRunFacts{Status: "completed"}, nil },
		Archive:    func() error { return nil },
		Execution:  func() (*model.CloudAgentExecution, error) { return &model.CloudAgentExecution{}, nil },
		Decode:     func(*model.CloudAgentExecution) error { return cause },
		Mount:      func(*model.CloudAgentExecution) error { return nil },
		Inherit:    func() error { return nil },
		History:    func() error { return nil },
	})
	var appErr *kernel.AppError
	if !errors.As(err, &appErr) || appErr.Status != 409 || !errors.Is(err, cause) {
		t.Fatalf("want wrapped 409, got %v", err)
	}
}

func TestArchiveSupersededParentOnlyStopsLiveParent(t *testing.T) {
	called := false
	archived, err := ArchiveSupersededParent(&model.CloudAgentExecution{}, false, func() error { called = true; return nil })
	if err != nil || !archived || !called {
		t.Fatalf("live parent: archived=%v called=%v err=%v", archived, called, err)
	}
	archived, err = ArchiveSupersededParent(&model.CloudAgentExecution{}, true, func() error {
		t.Fatal("terminal parent must not be terminated again")
		return nil
	})
	if err != nil || archived {
		t.Fatalf("terminal parent: archived=%v err=%v", archived, err)
	}
	if _, err := ArchiveSupersededParent(nil, false, func() error { return nil }); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil execution: %v", err)
	}
}
