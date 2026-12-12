package bootstrap

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/agent/pi"
	"yingce/backend/internal/model"
)

// Seed the SDK-shaped durable branch that the hook supplies as its source.
func seedPiCompactionMessages(t *testing.T, db *gorm.DB, run *model.CloudAgentExecution, messages []map[string]any) (int64, string) {
	t.Helper()
	var session model.CloudAgentPiSession
	if err := db.Where("user_id = ? AND conversation_id = ?", run.UserID, run.ConversationID).First(&session).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("session_id = ? AND user_id = ?", session.ID, run.UserID).Delete(&model.CloudAgentPiEntry{}).Error; err != nil {
		t.Fatal(err)
	}
	parentID := ""
	for index, message := range messages {
		id := fmt.Sprintf("pi-compact-message-%d", index+1)
		var parent any
		if parentID != "" {
			parent = parentID
		}
		raw, err := json.Marshal(map[string]any{"type": "message", "id": id, "parentId": parent,
			"timestamp": time.Now().UTC().Format(time.RFC3339Nano), "message": message})
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&model.CloudAgentPiEntry{SessionID: session.ID, Sequence: index + 1,
			EntryID: id, ParentID: parentID, UserID: run.UserID, RunID: run.ID, EntryJSON: string(raw)}).Error; err != nil {
			t.Fatal(err)
		}
		parentID = id
	}
	revision := session.Revision + 1
	if err := db.Model(&session).Updates(map[string]any{"revision": revision, "active_leaf_id": parentID}).Error; err != nil {
		t.Fatal(err)
	}
	return revision, parentID
}

func TestPiCompactionRestoresOnlyDurablyDeliveredInterjectionSources(t *testing.T) {
	s, db, run, state, _ := smallWindowCompactionFixture(t)
	state.InterjectionIDs = []string{"verified-interjection"}
	state.event(run.ID, "user_interjection_delivered", map[string]any{"messageId": "verified-interjection", "text": "保持冷色调"})
	state.event(run.ID, "user_interjection_delivered", map[string]any{"messageId": "uncommitted-id", "text": "不存在的确认"})
	run = saveCloudAgentCompactionState(t, s, run, &state)
	state.Canonical.Messages = append(state.Canonical.Messages,
		map[string]any{"role": "user", "content": "【用户插话】保持冷色调"},
		map[string]any{"role": "user", "content": "【用户插话】不存在的确认"},
		map[string]any{"role": "user", "content": "【用户插话】未送达的文本"},
	)
	seedPiCompactionMessages(t, db, run, state.Canonical.Messages)
	beginPiCompactionForTest(t, s, run, "threshold")
	_, pending := reloadPiRun(t, s, run.ID)
	var restored int
	for _, message := range pending.Canonical.Messages {
		if stringField(message, cloudAgentContextSourceKey) == "user_interjection" {
			restored++
			if stringField(message, "content") != "【用户插话】保持冷色调" {
				t.Fatalf("unverified user text acquired delivery authority: %+v", message)
			}
		}
	}
	if restored != 1 {
		t.Fatalf("durable delivery identity was lost during compaction projection: %d", restored)
	}
}

// Oversized legacy preparation metadata is rejected and the deterministic Go cut
// is returned directly without enqueueing a second summarization model call.
func TestPiInvalidPreparationUsesDirectBoundedFallback(t *testing.T) {
	s, db, run := piAgentTestLeasedFixture(t)
	declareTestChannelWindow(t, db, 64_000, 8_192)
	messages := []map[string]any{{"role": "user", "content": "把十二个镜头全部补完"}}
	for round := 0; round < 12; round++ {
		call := fmt.Sprintf("call-%d", round)
		messages = append(messages,
			map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "toolCall", "id": call, "name": "canvas_get_state", "arguments": map[string]any{}}}},
			map[string]any{"role": "toolResult", "toolCallId": call, "toolName": "canvas_get_state",
				"content": []any{map[string]any{"type": "text", "text": strings.Repeat("canvas state ", 1_000)}}})
	}
	messages = append(messages, map[string]any{"role": "assistant", "content": "已补完十二个镜头"})
	revision, leaf := seedPiCompactionMessages(t, db, run, messages)
	oversized, err := json.Marshal(map[string]any{"firstKeptEntryId": leaf, "tokensBefore": 40_000,
		"messagesToSummarize": []any{}, "padding": strings.Repeat("x", 1<<20)})
	if err != nil {
		t.Fatal(err)
	}
	operation, err := s.PiBeginContextCompaction(run.UserID, run.ID, run.LeaseOwner, PiContextCompactionStart{
		SessionRevision: revision, ActiveLeafID: leaf, Reason: "threshold", TokensBefore: 40_000, Preparation: oversized,
	})
	if err != nil {
		t.Fatal(err)
	}
	if operation.NativePreparation != nil || operation.Status != "succeeded" || !operation.Fallback ||
		operation.FirstKeptEntryID == "pi-compact-message-1" {
		t.Fatalf("oversized preparation must use a direct bounded fallback: %+v", operation)
	}
	_, pending := reloadPiRun(t, s, run.ID)
	keep := pending.ContextCompaction.PiFirstKeptIndex
	tail := append([]map[string]any(nil), pending.Canonical.Messages[keep:]...)
	if stringField(tail[0], "role") != "assistant" || len(tail) >= len(messages)/2 {
		t.Fatalf("retained suffix starts at %d of %d messages: %+v", keep, len(messages), tail[0])
	}
	requested := cloudAgentCompactionEvents(t, s, run, "context_compaction_requested")
	if len(requested) != 1 || requested[0].Payload["engine"] != "fallback" ||
		requested[0].Payload["nativeFallback"] != "preparation_too_large" || requested[0].Payload["retainedMessages"] != float64(len(tail)) {
		t.Fatalf("direct fallback was not reported: %+v", requested)
	}
	ready := queryPiCompactionForTest(t, s, run, operation.OperationID)
	if ready.FirstKeptEntryID != operation.FirstKeptEntryID {
		t.Fatalf("checkpoint boundary drifted: %q != %q", ready.FirstKeptEntryID, operation.FirstKeptEntryID)
	}
	commitPiCompactionForTest(t, s, run, ready, "bounded-direct-compaction")
	_, state := reloadPiRun(t, s, run.ID)
	if len(state.Canonical.Messages) != 2+len(tail) || stringField(state.Canonical.Messages[0], cloudAgentContextSourceKey) != "checkpoint" {
		t.Fatalf("Go canonical does not match the suffix Pi keeps: %d messages, want %d", len(state.Canonical.Messages), 2+len(tail))
	}
	for index, message := range tail {
		got, _ := json.Marshal(state.Canonical.Messages[2+index])
		want, _ := json.Marshal(message)
		if string(got) != string(want) {
			t.Fatalf("retained message %d changed: %s != %s", index, got, want)
		}
	}
	var after map[string]any
	for _, event := range cloudAgentCompactionEvents(t, s, run, "context_transition") {
		if event.Payload["kind"] == "semantic_compaction" {
			after, _ = event.Payload["after"].(map[string]any)
		}
	}
	if after["historyMessages"] != float64(len(state.Canonical.Messages)) {
		t.Fatalf("context_transition reports %v messages, Go keeps %d", after["historyMessages"], len(state.Canonical.Messages))
	}
}

func beginPiCompactionForTest(t *testing.T, s *Host, run *model.CloudAgentExecution, reason string) *PiContextCompactionView {
	t.Helper()
	session, _, err := s.repo.CloudAgentPiSession(run.UserID, run.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	operation, err := s.PiBeginContextCompaction(run.UserID, run.ID, run.LeaseOwner,
		PiContextCompactionStart{SessionRevision: session.Revision, ActiveLeafID: session.ActiveLeafID,
			Reason: reason, WillRetry: reason == "overflow", TokensBefore: 24000})
	if err != nil {
		t.Fatal(err)
	}
	return operation
}

func queryPiCompactionForTest(t *testing.T, s *Host, run *model.CloudAgentExecution, operationID string) *PiContextCompactionView {
	t.Helper()
	ready, err := s.PiContextCompaction(run.UserID, run.ID, run.LeaseOwner, operationID)
	if err != nil || ready.Status != "succeeded" || ready.Summary == "" {
		t.Fatalf("server compaction fallback did not yield a checkpoint: ready=%+v err=%v", ready, err)
	}
	return ready
}

func piCompactionCommitForTest(t *testing.T, s *Host, run *model.CloudAgentExecution, ready *PiContextCompactionView, id string) PiContextCompactionCommit {
	t.Helper()
	_, state := reloadPiRun(t, s, run.ID)
	compaction := state.ContextCompaction
	if compaction == nil {
		t.Fatal("missing pending Pi compaction source")
	}
	if ready.Details == nil || ready.Details.ProtocolVersion != cloudAgentPiCompactionProtocol ||
		ready.Details.OperationID != ready.OperationID || ready.Details.SourceDigest != ready.SourceDigest ||
		ready.Details.CheckpointDigest != cloudAgentTextDigest(ready.Summary) {
		t.Fatalf("compaction commit details do not match the checkpoint: %+v", ready)
	}
	raw, err := json.Marshal(map[string]any{"type": "compaction", "id": id,
		"parentId": compaction.PiSourceLeafID, "timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"summary": ready.Summary, "firstKeptEntryId": ready.FirstKeptEntryID, "tokensBefore": ready.TokensBefore,
		"details": ready.Details, "fromHook": true})
	if err != nil {
		t.Fatal(err)
	}
	return PiContextCompactionCommit{SessionRevision: compaction.PiSessionRevision, Entry: raw}
}

func commitPiCompactionForTest(t *testing.T, s *Host, run *model.CloudAgentExecution, ready *PiContextCompactionView, id string) {
	t.Helper()
	input := piCompactionCommitForTest(t, s, run, ready, id)
	revision, err := s.PiCommitContextCompaction(run.UserID, run.ID, run.LeaseOwner, ready.OperationID, input)
	if err != nil || revision != input.SessionRevision+1 {
		t.Fatalf("Pi checkpoint commit failed: revision=%d err=%v", revision, err)
	}
}

func TestPiContextCompactionRejectsSourceIdentityDrift(t *testing.T) {
	for _, kind := range []string{"revision", "leaf", "run", "entry-parent", "entry-digest", "entry-summary", "entry-boundary"} {
		t.Run(kind, func(t *testing.T) {
			s, db, run, _, _ := smallWindowCompactionFixture(t)
			operation := beginPiCompactionForTest(t, s, run, "threshold")
			ready := queryPiCompactionForTest(t, s, run, operation.OperationID)
			input := piCompactionCommitForTest(t, s, run, ready, "conflicted-compaction")
			var sessionChanges map[string]any
			switch kind {
			case "revision":
				sessionChanges = map[string]any{"revision": input.SessionRevision + 1}
			case "leaf":
				sessionChanges = map[string]any{"active_leaf_id": "pi-compact-message-1"}
			case "run":
				sessionChanges = map[string]any{"active_run_id": "another-run"}
			default:
				var entry map[string]json.RawMessage
				if err := json.Unmarshal(input.Entry, &entry); err != nil {
					t.Fatal(err)
				}
				switch kind {
				case "entry-parent":
					entry["parentId"] = json.RawMessage(`"pi-compact-message-1"`)
				case "entry-digest":
					var details pi.CompactionViewDetails
					if err := json.Unmarshal(entry["details"], &details); err != nil {
						t.Fatal(err)
					}
					details.SourceDigest = "forged"
					encoded, err := json.Marshal(details)
					if err != nil {
						t.Fatal(err)
					}
					entry["details"] = encoded
				case "entry-summary":
					encoded, err := json.Marshal(ready.Summary + "forged")
					if err != nil {
						t.Fatal(err)
					}
					entry["summary"] = encoded
				case "entry-boundary":
					entry["firstKeptEntryId"] = json.RawMessage(`"pi-compact-message-1"`)
				}
				encoded, err := json.Marshal(entry)
				if err != nil {
					t.Fatal(err)
				}
				input.Entry = encoded
			}
			if sessionChanges != nil {
				if err := db.Model(&model.CloudAgentPiSession{}).Where("conversation_id = ? AND user_id = ?", run.ConversationID, run.UserID).Updates(sessionChanges).Error; err != nil {
					t.Fatal(err)
				}
			}
			if _, err := s.PiCommitContextCompaction(run.UserID, run.ID, run.LeaseOwner, ready.OperationID, input); err == nil {
				t.Fatal("source identity drift permitted a stale checkpoint commit")
			}
			_, state := reloadPiRun(t, s, run.ID)
			if state.ContextCompaction == nil || state.ContextCheckpoint != nil || state.ContextCompactionCount != 0 {
				t.Fatalf("rejected commit changed canonical state: %+v", state)
			}
			var committed int64
			if err := db.Model(&model.CloudAgentPiEntry{}).Where("entry_id = ?", "conflicted-compaction").Count(&committed).Error; err != nil || committed != 0 {
				t.Fatalf("rejected commit leaked a Pi entry: %d, %v", committed, err)
			}
		})
	}
}

func TestPiContextCompactionRecoversAfterLeaseTakeoverWithoutNewCharge(t *testing.T) {
	s, db, run, _, _ := smallWindowCompactionFixture(t)
	operation := beginPiCompactionForTest(t, s, run, "overflow")
	var ordersBefore int64
	if err := db.Model(&model.BillingOrder{}).Where("user_id = ?", run.UserID).Count(&ordersBefore).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CloudAgentExecution{}).Where("id = ?", run.ID).Update("lease_expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.CloudAgentPiSession{}).Where("conversation_id = ? AND user_id = ?", run.ConversationID, run.UserID).Update("lease_expires_at", time.Now().UTC().Add(-time.Minute)).Error; err != nil {
		t.Fatal(err)
	}
	recovered, err := s.ClaimPiAgent("worker-recovered")
	if err != nil || recovered == nil || recovered.RunID != run.ID || recovered.PendingContextCompaction == nil ||
		recovered.PendingContextCompaction.OperationID != operation.OperationID {
		t.Fatalf("lease takeover did not restore pending compaction: snapshot=%+v err=%v", recovered, err)
	}
	if _, err := s.PiContextCompaction(run.UserID, run.ID, run.LeaseOwner, operation.OperationID); err == nil {
		t.Fatal("old worker retained compaction authority after lease takeover")
	}
	run.LeaseOwner = "worker-recovered"
	resumed, err := s.PiBeginContextCompaction(run.UserID, run.ID, run.LeaseOwner, PiContextCompactionStart{
		SessionRevision: recovered.PendingContextCompaction.SessionRevision, ActiveLeafID: recovered.PendingContextCompaction.ActiveLeafID,
		Reason: "overflow", WillRetry: true, TokensBefore: 24000})
	if err != nil || resumed.OperationID != operation.OperationID || resumed.Summary != operation.Summary {
		t.Fatalf("resume changed the fallback checkpoint: operation=%+v err=%v", resumed, err)
	}
	var ordersAfter int64
	if err := db.Model(&model.BillingOrder{}).Where("user_id = ?", run.UserID).Count(&ordersAfter).Error; err != nil || ordersBefore != ordersAfter {
		t.Fatalf("retry created another bill: before=%d after=%d err=%v", ordersBefore, ordersAfter, err)
	}
	beforeRelease, _, err := s.repo.CloudAgentPiSession("user", run.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.ReleasePiAgentLease("user", run.ID, run.LeaseOwner, beforeRelease.LeaseEpoch); err != nil {
		t.Fatal(err)
	}
	afterRelease, _, err := s.repo.CloudAgentPiSession("user", run.ConversationID)
	if err != nil || afterRelease.Revision != beforeRelease.Revision {
		t.Fatalf("lease release changed compaction source revision: before=%+v after=%+v err=%v", beforeRelease, afterRelease, err)
	}
	reclaimed, err := s.ClaimPiAgent("worker-after-release")
	if err != nil || reclaimed == nil || reclaimed.PendingContextCompaction == nil ||
		reclaimed.PiSessionRevision != beforeRelease.Revision ||
		reclaimed.PendingContextCompaction.SessionRevision != reclaimed.PiSessionRevision {
		t.Fatalf("graceful worker release did not preserve pending compaction source: snapshot=%+v err=%v", reclaimed, err)
	}
	run.LeaseOwner = "worker-after-release"
	ready := queryPiCompactionForTest(t, s, run, operation.OperationID)
	input := piCompactionCommitForTest(t, s, run, ready, "recovered-compaction")
	first, err := s.PiCommitContextCompaction(run.UserID, run.ID, run.LeaseOwner, operation.OperationID, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.PiCommitContextCompaction(run.UserID, run.ID, run.LeaseOwner, operation.OperationID, input)
	if err != nil || second != first {
		t.Fatalf("recovered commit is not idempotent: first=%d second=%d err=%v", first, second, err)
	}
	var conflicting map[string]any
	json.Unmarshal(input.Entry, &conflicting)
	conflicting["id"] = "other-entry"
	input.Entry, _ = json.Marshal(conflicting)
	if _, err := s.PiCommitContextCompaction(run.UserID, run.ID, run.LeaseOwner, operation.OperationID, input); err == nil {
		t.Fatal("idempotent retry accepted a different Pi entry identity")
	}
}
