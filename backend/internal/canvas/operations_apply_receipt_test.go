package canvas

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/model"
)

func TestApplyCanvasOperationsReceiptUsesCanvasEventWhitelist(t *testing.T) {
	svc := newCanvasOperationTestService(t)
	seedCanvasServiceTestDoc(t, svc.repo, &model.CanvasProject{
		ID: "canvas", UserID: "user", Title: "初始",
	}, `{"nodes":[{"id":"node","metadata":{"title":"旧","prompt":"原始"}}],"connections":[]}`)
	request := CanvasOperationsRequest{
		MutationID: "mutation-1",
		Operations: []CanvasOperation{{Type: "patch_node", ID: "node", Patch: map[string]json.RawMessage{
			"metadata.title": json.RawMessage(`"新"`),
		}, Before: map[string]json.RawMessage{"metadata.title": json.RawMessage(`"旧"`)}}},
	}

	first, err := svc.ApplyUserCanvasOperations("user", "canvas", request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Receipt == nil {
		t.Fatal("first write returned nil receipt")
	}
	receipt := first.Receipt
	if receipt.OperationID != "mutation-1" || receipt.Revision != first.Revision || receipt.EventSeq <= 0 {
		t.Fatalf("receipt = %+v, summary = %+v", receipt, first)
	}
	if len(receipt.Changes.Entities) == 0 {
		t.Fatalf("receipt lost changes: %+v", receipt)
	}
	if receipt.OccurredAt.IsZero() || !receipt.OccurredAt.Equal(first.UpdatedAt) {
		t.Fatalf("occurredAt = %s, want commit row.UpdatedAt = %s", receipt.OccurredAt, first.UpdatedAt)
	}

	encoded, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(fields))
	for key := range fields {
		got = append(got, key)
	}
	sort.Strings(got)
	// 浏览器写 actorKind 为空（omitempty），reset 恒 nil；写面只保留 6 个公共字段。
	want := []string{"changes", "documentEpoch", "eventSeq", "occurredAt", "operationId", "revision"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("receipt fields = %v, want %v (json=%s)", got, want, encoded)
	}
	for _, forbidden := range []string{"protocolVersion", "canvasId", "clientId", "actorId", "entityVersions", "entityGenerations", "inverse", "reset", "actorKind"} {
		if _, ok := fields[forbidden]; ok {
			t.Fatalf("receipt leaked %q: %s", forbidden, encoded)
		}
	}

	// 幂等命中旧回执：CommitDocument 走 BeforeMutate 短路，拿不到新 Receipt，回 nil 而非 panic。
	second, err := svc.ApplyUserCanvasOperations("user", "canvas", request)
	if err != nil {
		t.Fatal(err)
	}
	if second.Revision != first.Revision {
		t.Fatalf("replay revision = %d, want %d", second.Revision, first.Revision)
	}
	if second.Receipt != nil {
		t.Fatalf("replay receipt = %+v, want nil", second.Receipt)
	}
	replayJSON, err := json.Marshal(struct {
		Receipt *commands.CanvasEvent `json:"receipt"`
	}{Receipt: second.Receipt})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(replayJSON), `"receipt":null`) {
		t.Fatalf("replay envelope must carry receipt:null: %s", replayJSON)
	}
}

func TestPublicCanvasWriteReceiptProjectsCanvasEventFieldsOnly(t *testing.T) {
	occurred := time.Date(2026, 12, 10, 1, 2, 3, 0, time.UTC)
	inverse := commands.ChangeSet{Entities: []commands.EntityChange{{Key: "node:node", Delete: true}}}
	event := publicCanvasWriteReceipt(commands.Receipt{
		Protocol:          commands.ProtocolVersion,
		CanvasID:          "canvas",
		DocumentEpoch:     "epoch-1",
		OperationID:       "mutation-1",
		ClientID:          "browser",
		ActorID:           "user",
		ActorKind:         commands.ActorKindAgent,
		Revision:          2,
		EventSeq:          3,
		Changes:           commands.ChangeSet{Entities: []commands.EntityChange{{Key: "node:node"}}},
		Inverse:           &inverse,
		EntityVersions:    map[string]int64{"node:node": 2},
		EntityGenerations: map[string]int64{"node:node": 1},
	}, occurred)
	if event == nil {
		t.Fatal("non-zero receipt projected to nil")
	}
	if event.EventSeq != 3 || event.Revision != 2 || event.DocumentEpoch != "epoch-1" || event.OperationID != "mutation-1" {
		t.Fatalf("forward fields lost: %+v", event)
	}
	if event.ActorKind != commands.ActorKindAgent || !event.OccurredAt.Equal(occurred) || event.Reset != nil {
		t.Fatalf("actor/time/reset projection = %+v", event)
	}
	if len(event.Changes.Entities) != 1 {
		t.Fatalf("changes lost: %+v", event.Changes)
	}

	encoded, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(fields))
	for key := range fields {
		got = append(got, key)
	}
	sort.Strings(got)
	want := []string{"actorKind", "changes", "documentEpoch", "eventSeq", "occurredAt", "operationId", "revision"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("event fields = %v, want %v (json=%s)", got, want, encoded)
	}
	for _, forbidden := range []string{"protocolVersion", "canvasId", "clientId", "actorId", "entityVersions", "entityGenerations", "inverse", "reset"} {
		if _, ok := fields[forbidden]; ok {
			t.Fatalf("event leaked %q: %s", forbidden, encoded)
		}
	}
	if publicCanvasWriteReceipt(commands.Receipt{}, occurred) != nil {
		t.Fatal("zero receipt should project to nil")
	}
}
