package snapshot

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"bashart/backend/foundation/agentprotocol"
)

func takeoverPriorRecovery() *RecoveryInput {
	return &RecoveryInput{
		Entries: []RecoveryEntry{
			{ID: "e_1", RunID: "run_prev", Role: "user", MessageID: "msg_prev",
				Content: []RecoveryPart{{Type: "text", Text: "earlier question"}}},
		},
		InjectedMessageIDs: []string{"msg_prev"},
		ConfirmedSeq:       0,
	}
}

func takeoverStoredInput() Input {
	in := snapshotTestInput()
	in.RunID = "run_cur"
	in.MessageID = "msg_cur"
	in.Text = "current question"
	in.Recovery = takeoverPriorRecovery()
	return in
}

func takeoverProgress() []RecoveryEntry {
	return []RecoveryEntry{
		{RunID: "run_cur", Role: "assistant", Content: []RecoveryPart{{Type: "text", Text: "checking"}},
			ToolCalls: []RecoveryToolCall{{CallID: "call_1", Name: "critique.report.read",
				Args: json.RawMessage(`{"report_id":"r1"}`), ReceiptID: "op_receipt_1"}}},
		{RunID: "run_cur", Role: "tool", ToolCallID: "call_1", Name: "critique.report.read", ReceiptID: "op_receipt_1",
			Content: []RecoveryPart{
				{Type: "text", Text: `{"ok":true}`},
				{Type: "asset", Ref: "asset_01", Version: "v3", Kind: "image", MimeType: "image/png", Alt: "cover"},
			}},
		{RunID: "run_cur", Role: "assistant", Content: []RecoveryPart{{Type: "text", Text: "done"}}},
	}
}

type takeoverDoc struct {
	RunID             string `json:"run_id"`
	SessionID         string `json:"session_id"`
	DefinitionID      string `json:"definition_id"`
	DefinitionVersion int    `json:"definition_version"`
	OwnerUserID       string `json:"owner_user_id"`
	Status            string `json:"status"`
	Scope             struct {
		Type string `json:"type"`
		ID   string `json:"id"`
	} `json:"scope"`
	Model struct {
		ID              string `json:"id"`
		ContextWindow   int    `json:"context_window"`
		MaxOutputTokens int    `json:"max_output_tokens"`
	} `json:"model"`
	Input struct {
		Text       string `json:"text"`
		Selections []any  `json:"selections"`
	} `json:"input"`
	History []any `json:"history"`
	Tools   []struct {
		Name     string `json:"name"`
		Version  int    `json:"version"`
		Approval string `json:"approval"`
	} `json:"tools"`
	Budget struct {
		MaxSteps int   `json:"max_steps"`
		MaxCost  int64 `json:"max_cost_microcredits"`
	} `json:"budget"`
	CancelRequested bool `json:"cancel_requested"`
	Recovery        struct {
		Format  string `json:"format"`
		Entries []struct {
			ID        string  `json:"id"`
			ParentID  *string `json:"parent_id"`
			RunID     string  `json:"run_id"`
			Role      string  `json:"role"`
			MessageID string  `json:"message_id"`
			Content   []struct {
				Type     string `json:"type"`
				Text     string `json:"text"`
				Ref      string `json:"ref"`
				Version  string `json:"version"`
				Kind     string `json:"kind"`
				MimeType string `json:"mime_type"`
				Alt      string `json:"alt"`
			} `json:"content"`
			ToolCalls []struct {
				CallID    string          `json:"call_id"`
				Name      string          `json:"name"`
				Args      json.RawMessage `json:"args"`
				ReceiptID string          `json:"receipt_id"`
			} `json:"tool_calls"`
			ToolCallID string `json:"tool_call_id"`
			Name       string `json:"name"`
			IsError    bool   `json:"is_error"`
			ReceiptID  string `json:"receipt_id"`
		} `json:"entries"`
		LeafID             *string  `json:"leaf_id"`
		InjectedMessageIDs []string `json:"injected_message_ids"`
		ConfirmedSeq       int64    `json:"confirmed_seq"`
		Checkpoint         *struct {
			ID             string `json:"id"`
			Summary        string `json:"summary"`
			ThroughEntryID string `json:"through_entry_id"`
			ConfirmedSeq   int64  `json:"confirmed_seq"`
		} `json:"checkpoint"`
	} `json:"recovery"`
}

func TestTakeoverProjectsProgressPreservingFrozenFields(t *testing.T) {
	p := snapshotTestProjector(t)
	stored, err := p.Build(takeoverStoredInput())
	if err != nil {
		t.Fatalf("Build stored: %v", err)
	}
	in := TakeoverInput{
		Stored: stored, RunID: "run_cur", SessionID: "sess_snap_01", OwnerUserID: "alice",
		MessageID: "msg_cur", Progress: takeoverProgress(), Injected: true,
		Checkpoint:   &RecoveryCheckpoint{ID: "cmp_cur", Summary: "short", ThroughEntryID: "index:3", ConfirmedSeq: 2},
		ConfirmedSeq: 3,
	}
	first, err := p.Takeover(in)
	if err != nil {
		t.Fatalf("Takeover: %v", err)
	}
	second, err := p.Takeover(in)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatalf("Takeover is not deterministic: %v", err)
	}
	// The result itself must satisfy the shared frame contract.
	frame, _ := json.Marshal(map[string]any{
		"type": agentprotocol.TypeSnapshotResult, "protocol": agentprotocol.Protocol,
		"snapshot": json.RawMessage(first),
	})
	if err := agentprotocol.Validate(frame); err != nil {
		t.Fatalf("takeover snapshot violates agentprotocol: %v\n%s", err, first)
	}
	var base, doc takeoverDoc
	if err := json.Unmarshal(stored, &base); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(first, &doc); err != nil {
		t.Fatal(err)
	}
	// Everything frozen is carried over unchanged from the stored snapshot.
	if doc.RunID != base.RunID || doc.SessionID != base.SessionID || doc.DefinitionID != base.DefinitionID ||
		doc.DefinitionVersion != base.DefinitionVersion || doc.OwnerUserID != base.OwnerUserID ||
		doc.Status != base.Status || doc.Scope != base.Scope || doc.Model != base.Model ||
		doc.Budget != base.Budget || doc.CancelRequested != base.CancelRequested ||
		len(doc.Tools) != len(base.Tools) || len(doc.History) != 0 || doc.Input.Text != base.Input.Text ||
		len(doc.Input.Selections) != len(base.Input.Selections) {
		t.Fatalf("frozen fields drifted:\n stored=%+v\n view=%+v", base, doc)
	}
	for i := range doc.Tools {
		if doc.Tools[i] != base.Tools[i] {
			t.Fatalf("frozen tool %d drifted: %+v vs %+v", i, doc.Tools[i], base.Tools[i])
		}
	}
	rec := doc.Recovery
	if rec.Format != agentprotocol.RecoveryFormat || len(rec.Entries) != 5 {
		t.Fatalf("recovery = %+v", rec)
	}
	wantRoles := []string{"user", "user", "assistant", "tool", "assistant"}
	for i, want := range wantRoles {
		if rec.Entries[i].Role != want {
			t.Fatalf("entry %d role = %q want %q", i, rec.Entries[i].Role, want)
		}
	}
	if rec.Entries[0].ID != "e_1" || rec.Entries[1].ID != "e_2" || rec.Entries[2].ID != "e_3" ||
		rec.Entries[3].ID != "e_4" || rec.Entries[4].ID != "e_5" {
		t.Fatalf("entry ids are not appended in order: %+v", rec.Entries)
	}
	if rec.Entries[1].ParentID == nil || *rec.Entries[1].ParentID != "e_1" ||
		rec.Entries[2].ParentID == nil || *rec.Entries[2].ParentID != "e_2" ||
		rec.Entries[3].ParentID == nil || *rec.Entries[3].ParentID != "e_3" ||
		rec.Entries[4].ParentID == nil || *rec.Entries[4].ParentID != "e_4" {
		t.Fatalf("parent chain broken: %+v", rec.Entries)
	}
	if rec.LeafID == nil || *rec.LeafID != "e_5" {
		t.Fatalf("leaf_id = %v", rec.LeafID)
	}
	if len(rec.InjectedMessageIDs) != 2 || rec.InjectedMessageIDs[0] != "msg_prev" || rec.InjectedMessageIDs[1] != "msg_cur" {
		t.Fatalf("injected_message_ids = %v", rec.InjectedMessageIDs)
	}
	if rec.ConfirmedSeq != 3 {
		t.Fatalf("confirmed_seq = %d want 3", rec.ConfirmedSeq)
	}
	call := rec.Entries[2].ToolCalls
	if len(call) != 1 || call[0].CallID != "call_1" || call[0].Name != "critique.report.read" ||
		call[0].ReceiptID != "op_receipt_1" || string(call[0].Args) != `{"report_id":"r1"}` {
		t.Fatalf("tool calls = %+v", call)
	}
	tool := rec.Entries[3]
	if tool.ToolCallID != "call_1" || tool.Name != "critique.report.read" || tool.IsError || tool.ReceiptID != "op_receipt_1" ||
		len(tool.Content) != 2 {
		t.Fatalf("tool entry = %+v", tool)
	}
	if tool.Content[0].Type != "text" || tool.Content[0].Text != `{"ok":true}` {
		t.Fatalf("tool text content = %+v", tool.Content[0])
	}
	asset := tool.Content[1]
	if asset.Type != "asset" || asset.Ref != "asset_01" || asset.Version != "v3" || asset.Kind != "image" ||
		asset.MimeType != "image/png" || asset.Alt != "cover" {
		t.Fatalf("asset content = %+v", asset)
	}
	if rec.Checkpoint == nil || rec.Checkpoint.ID != "cmp_cur" || rec.Checkpoint.Summary != "short" ||
		rec.Checkpoint.ThroughEntryID != "e_4" || rec.Checkpoint.ConfirmedSeq != 2 {
		t.Fatalf("checkpoint = %+v", rec.Checkpoint)
	}
	if rec.Entries[4].Content[0].Text != "done" || len(rec.Entries[4].ToolCalls) != 0 {
		t.Fatalf("final assistant entry = %+v", rec.Entries[4])
	}
}

func TestTakeoverRejectsInconsistentProgressAndCheckpoints(t *testing.T) {
	p := snapshotTestProjector(t)
	stored, err := p.Build(takeoverStoredInput())
	if err != nil {
		t.Fatal(err)
	}
	base := TakeoverInput{
		Stored: stored, RunID: "run_cur", SessionID: "sess_snap_01", OwnerUserID: "alice",
		MessageID: "msg_cur", Progress: takeoverProgress(), Injected: true,
		Checkpoint:   &RecoveryCheckpoint{ID: "cmp_cur", Summary: "short", ThroughEntryID: "index:3", ConfirmedSeq: 2},
		ConfirmedSeq: 3,
	}
	cases := []struct {
		name string
		edit func(*TakeoverInput)
	}{
		{"progress from another run", func(in *TakeoverInput) { in.Progress[0].RunID = "run_other" }},
		{"progress without injected input", func(in *TakeoverInput) { in.Injected = false }},
		{"negative watermark", func(in *TakeoverInput) { in.ConfirmedSeq = -1 }},
		{"checkpoint index out of range", func(in *TakeoverInput) { in.Checkpoint.ThroughEntryID = "index:99" }},
		{"checkpoint through off branch", func(in *TakeoverInput) { in.Checkpoint.ThroughEntryID = "e_99" }},
		{"checkpoint ahead of watermark", func(in *TakeoverInput) { in.Checkpoint.ConfirmedSeq = 5 }},
		{"checkpoint missing id", func(in *TakeoverInput) { in.Checkpoint.ID = "" }},
		{"asset without pinned version", func(in *TakeoverInput) { in.Progress[1].Content[1].Version = "" }},
		{"asset with invalid kind", func(in *TakeoverInput) { in.Progress[1].Content[1].Kind = "binary" }},
		{"tool entry missing call id", func(in *TakeoverInput) { in.Progress[1].ToolCallID = "" }},
		{"progress entry missing run", func(in *TakeoverInput) { in.Progress[2].RunID = "" }},
		{"message id does not match stored leaf", func(in *TakeoverInput) { in.MessageID = "msg_other" }},
		{"run id does not match stored snapshot", func(in *TakeoverInput) { in.RunID = "run_other" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			casesProgress := make([]RecoveryEntry, len(base.Progress))
			for i, e := range base.Progress {
				copied := e
				copied.Content = append([]RecoveryPart(nil), e.Content...)
				copied.ToolCalls = append([]RecoveryToolCall(nil), e.ToolCalls...)
				casesProgress[i] = copied
			}
			in.Progress = casesProgress
			cp := *base.Checkpoint
			in.Checkpoint = &cp
			tc.edit(&in)
			if body, err := p.Takeover(in); err == nil {
				t.Fatalf("Takeover accepted invalid input: %s", body)
			}
		})
	}
	// A stored snapshot without a recovery ledger cannot be projected forward.
	noRecovery, err := p.Build(func() Input {
		in := takeoverStoredInput()
		in.Recovery = nil
		return in
	}())
	if err != nil {
		t.Fatal(err)
	}
	var noRecoveryObj map[string]json.RawMessage
	if err := json.Unmarshal(noRecovery, &noRecoveryObj); err != nil {
		t.Fatal(err)
	}
	delete(noRecoveryObj, "recovery")
	noRecovery, err = json.Marshal(noRecoveryObj)
	if err != nil {
		t.Fatal(err)
	}
	in := base
	in.Stored = noRecovery
	if _, err := p.Takeover(in); err == nil || !strings.Contains(err.Error(), "recovery") {
		t.Fatalf("takeover without stored recovery: %v", err)
	}
	// A watermark below the stored snapshot's own confirmed position cannot move backwards.
	consistent, err := p.Build(func() Input {
		in := takeoverStoredInput()
		in.Recovery.ConfirmedSeq = 2
		return in
	}())
	if err != nil {
		t.Fatal(err)
	}
	in = base
	in.Stored = consistent
	in.ConfirmedSeq = 1
	in.Checkpoint = nil
	if _, err := p.Takeover(in); err == nil || !strings.Contains(err.Error(), "backwards") {
		t.Fatalf("takeover watermark regression: %v", err)
	}
}

func TestBuildRoundTripsAssetRecoveryPartsAndRejectsIncompleteAssets(t *testing.T) {
	p := snapshotTestProjector(t)
	in := snapshotTestInput()
	in.Recovery = &RecoveryInput{
		Entries: []RecoveryEntry{
			{ID: "e_1", RunID: "run_prev", Role: "user", MessageID: "msg_prev",
				Content: []RecoveryPart{{Type: "text", Text: "look"}}},
			{ID: "e_2", ParentID: strPtr("e_1"), RunID: "run_prev", Role: "assistant",
				ToolCalls: []RecoveryToolCall{{CallID: "call_1", Name: "critique.report.read", Args: json.RawMessage(`{}`)}}},
			{ID: "e_3", ParentID: strPtr("e_2"), RunID: "run_prev", Role: "tool",
				ToolCallID: "call_1", Name: "critique.report.read",
				Content: []RecoveryPart{
					{Type: "text", Text: "caption"},
					{Type: "asset", Ref: "asset_09", Version: "7", Kind: "video", MimeType: "video/mp4"},
				}},
		},
		InjectedMessageIDs: []string{"msg_prev"},
		ConfirmedSeq:       0,
	}
	body, err := p.Build(in)
	if err != nil {
		t.Fatalf("Build with asset parts: %v", err)
	}
	var doc takeoverDoc
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	tool := doc.Recovery.Entries[2]
	if len(tool.Content) != 2 || tool.Content[1].Type != "asset" || tool.Content[1].Ref != "asset_09" ||
		tool.Content[1].Version != "7" || tool.Content[1].Kind != "video" || tool.Content[1].MimeType != "video/mp4" {
		t.Fatalf("asset part was not preserved: %+v", tool.Content)
	}
	broken := in
	broken.Recovery = &RecoveryInput{
		Entries: []RecoveryEntry{
			{ID: "e_1", RunID: "run_prev", Role: "user", MessageID: "msg_prev",
				Content: []RecoveryPart{{Type: "text", Text: "look"}}},
			{ID: "e_2", ParentID: strPtr("e_1"), RunID: "run_prev", Role: "assistant",
				ToolCalls: []RecoveryToolCall{{CallID: "call_1", Name: "critique.report.read", Args: json.RawMessage(`{}`)}}},
			{ID: "e_3", ParentID: strPtr("e_2"), RunID: "run_prev", Role: "tool",
				ToolCallID: "call_1", Name: "critique.report.read",
				Content: []RecoveryPart{{Type: "asset", Ref: "asset_09", Kind: "video"}}},
		},
		InjectedMessageIDs: []string{"msg_prev"},
	}
	if body, err := p.Build(broken); err == nil {
		t.Fatalf("incomplete asset part accepted: %s", body)
	}
}

func TestTakeoverCarriesStoredContinuationCheckpointAndInjectedHistory(t *testing.T) {
	p := snapshotTestProjector(t)
	// A continuation snapshot whose prior branch already carries a checkpoint
	// and an injected prior message.
	contIn := takeoverStoredInput()
	contIn.Recovery = &RecoveryInput{
		Entries: []RecoveryEntry{
			{ID: "e_1", RunID: "run_prev", Role: "user", MessageID: "msg_prev",
				Content: []RecoveryPart{{Type: "text", Text: "earlier question"}}},
			{ID: "e_2", ParentID: strPtr("e_1"), RunID: "run_prev", Role: "assistant",
				Content: []RecoveryPart{{Type: "text", Text: "earlier answer"}}},
		},
		InjectedMessageIDs: []string{"msg_prev"},
		Checkpoint:         &RecoveryCheckpoint{ID: "cmp_prev", Summary: "earlier summary", ThroughEntryID: "e_1", ConfirmedSeq: 0},
		ConfirmedSeq:       0,
	}
	stored, err := p.Build(contIn)
	if err != nil {
		t.Fatalf("Build continuation: %v", err)
	}
	// Same-Run takeover with new progress and no new checkpoint: the stored
	// continuation checkpoint and prior injected marker are preserved, while
	// the current input becomes injected too.
	view, err := p.Takeover(TakeoverInput{
		Stored: stored, RunID: "run_cur", SessionID: "sess_snap_01", OwnerUserID: "alice",
		MessageID: "msg_cur", Injected: true, ConfirmedSeq: 2,
		Progress: []RecoveryEntry{
			{RunID: "run_cur", Role: "assistant", Content: []RecoveryPart{{Type: "text", Text: "working"}}},
		},
	})
	if err != nil {
		t.Fatalf("Takeover: %v", err)
	}
	var doc takeoverDoc
	if err := json.Unmarshal(view, &doc); err != nil {
		t.Fatal(err)
	}
	rec := doc.Recovery
	if len(rec.Entries) != 4 || rec.Entries[3].ID != "e_4" || rec.Entries[3].Role != "assistant" {
		t.Fatalf("takeover ledger = %+v", rec.Entries)
	}
	if rec.LeafID == nil || *rec.LeafID != "e_4" {
		t.Fatalf("leaf = %v", rec.LeafID)
	}
	if len(rec.InjectedMessageIDs) != 2 || rec.InjectedMessageIDs[0] != "msg_prev" || rec.InjectedMessageIDs[1] != "msg_cur" {
		t.Fatalf("injected ids = %v", rec.InjectedMessageIDs)
	}
	if rec.ConfirmedSeq != 2 {
		t.Fatalf("confirmed seq = %d", rec.ConfirmedSeq)
	}
	if rec.Checkpoint == nil || rec.Checkpoint.ID != "cmp_prev" || rec.Checkpoint.ThroughEntryID != "e_1" ||
		rec.Checkpoint.ConfirmedSeq != 0 || rec.Checkpoint.Summary != "earlier summary" {
		t.Fatalf("stored continuation checkpoint not carried: %+v", rec.Checkpoint)
	}
	// A stored checkpoint that is ahead of the takeover watermark cannot pass.
	if _, err := p.Takeover(TakeoverInput{
		Stored: stored, RunID: "run_cur", SessionID: "sess_snap_01", OwnerUserID: "alice",
		MessageID: "msg_cur", Injected: true, ConfirmedSeq: 0, Progress: nil,
		Checkpoint: &RecoveryCheckpoint{ID: "cmp_new", Summary: "x", ThroughEntryID: "e_2", ConfirmedSeq: 1},
	}); err == nil {
		t.Fatal("checkpoint confirmed_seq ahead of the snapshot watermark was accepted")
	}
}

func strPtr(s string) *string { return &s }
