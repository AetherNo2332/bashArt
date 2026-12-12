package pi

import (
	"encoding/json"
	"testing"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
)

func TestCompactionRequestFallbackUsesProjectedHistory(t *testing.T) {
	start := agentruntime.Checkpoint{Raw: json.RawMessage(`{"canonical":{"messages":[{"content":"old"}],"opaque":9007199254740993},"private":9007199254740995}`)}
	source := json.RawMessage(`{"SourceBytes":12,"CompactedTurnCount":3,"SourceDigest":"digest","FirstKeptEntryID":"kept","FirstKeptIndex":1}`)
	messages := json.RawMessage(`[{"role":"user","content":"projected"},{"role":"assistant","content":"done"}]`)
	called := false
	plan, err := RequestCompactionCheckpoint(start, CompactionStart{}, CompactionSession{Revision: 7, ActiveLeafID: "leaf"}, "operation", source, messages, nil, "preparation_unavailable", 100,
		func(projected agentruntime.Checkpoint) (agentcontext.Checkpoint, error) {
			called = true
			var view struct {
				Canonical struct{ Messages json.RawMessage }
			}
			if err := json.Unmarshal(projected.Raw, &view); err != nil {
				t.Fatal(err)
			}
			var entries []json.RawMessage
			if err := json.Unmarshal(view.Canonical.Messages, &entries); err != nil || len(entries) != 2 {
				t.Fatalf("projected=%s err=%v", projected.Raw, err)
			}
			return agentcontext.Checkpoint{}, nil
		})
	if err != nil || !called {
		t.Fatalf("called=%v err=%v", called, err)
	}
	var view struct {
		Pending RequestedCompaction `json:"contextCompaction"`
		Private json.RawMessage
	}
	if err := json.Unmarshal(plan.Checkpoint.Raw, &view); err != nil {
		t.Fatal(err)
	}
	if view.Pending.Fallback == nil || view.Pending.Fallback.CompactedTurnCount != 3 || view.Pending.SessionRevision != 7 || view.Pending.SourceLeafID != "leaf" || string(view.Private) != "9007199254740995" || plan.Event.RetainedMessages != 1 {
		t.Fatalf("plan=%s event=%+v", plan.Checkpoint.Raw, plan.Event)
	}
}

func TestCompactionViewRequiresMatchingHydratedPreparation(t *testing.T) {
	start := agentruntime.Checkpoint{Raw: json.RawMessage(`{"contextCompaction":{"piOperationId":"operation","piNative":{"preparationDigest":"frozen","calls":{}}}}`)}
	if _, err := ResolveCompactionView(start, "operation", nil, 1, nil); err == nil {
		t.Fatal("accepted missing hydrated preparation")
	}
	if _, err := ResolveCompactionView(start, "operation", nil, 1, &NativeCompaction{PreparationDigest: "other"}); err == nil {
		t.Fatal("accepted different hydrated preparation")
	}
	view, err := ResolveCompactionView(start, "operation", nil, 1, &NativeCompaction{PreparationDigest: "frozen", Preparation: json.RawMessage(`{"frozen":true}`)})
	if err != nil || view.Status != "prepared" || string(view.NativePreparation) != `{"frozen":true}` {
		t.Fatalf("view=%+v err=%v", view, err)
	}
}
