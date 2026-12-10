package bootstrap

import (
	"encoding/json"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestCloudAgentModelQueryRevocationMatrix(t *testing.T) {
	for _, change := range []string{"model_disabled", "channel_disabled", "group_revoked"} {
		t.Run(change, func(t *testing.T) {
			for _, permission := range []string{"auto", "request_approval"} {
				t.Run(permission, func(t *testing.T) {
					testCloudAgentModelQueryRevocation(t, change, permission)
				})
			}
		})
	}
}

func testCloudAgentModelQueryRevocation(t *testing.T, change, permission string) {
	t.Helper()
	s, db, args := agentMediaFixture(t)
	revoke := cloudAgentSelectionRevoker(t, s, db, change)
	query := `{"mode":"video","referenceNodeIds":["hero","cat"],"size":"9:16","durationSeconds":5,"videoGenerateAudio":false}`
	out, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	catalog, ok := out.(*cloudAgentModelQueryResult)
	if !ok || len(catalog.Models) != 1 {
		t.Fatalf("initial query: %#v", out)
	}
	candidate := catalog.Models[0]
	selection, err := s.resolveCloudAgentSelectionID("user", candidate.SelectionID)
	if err != nil || selection.ChannelModelID != "video-cm" {
		t.Fatalf("initial selection does not identify the target record: %+v %v", selection, err)
	}
	wire, err := json.Marshal(candidate.EffectiveSpecs)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(wire, &args); err != nil {
		t.Fatal(err)
	}
	args.SelectionID, args.ChannelID, args.ChannelModelKey = candidate.SelectionID, "", ""
	run, state := agentMediaRun(t, s, args, permission)
	if len(state.Calls) != 1 || state.Calls[0].ID == "" {
		t.Fatalf("expected one public media call: %+v", state.Calls)
	}
	callID := state.Calls[0].ID
	if permission == "request_approval" {
		if err := s.executeCloudAgentToolCall(run, &state); err != nil {
			t.Fatal(err)
		}
		run, state = agentMediaBatchState(t, s, run.ID)
		requireCloudAgentPreparedRecord(t, &state, "video-cm")
		if run.Status != "waiting_approval" || state.MediaTaskID != "" {
			t.Fatalf("preparation submitted a task or did not wait: status=%s task=%s", run.Status, state.MediaTaskID)
		}
	}
	before := cloudAgentRevocationCounts(t, db)
	canvasBefore, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON := mustAppCanvasJSON(t, s.repo, canvasBefore)
	revoke()
	againOut, err := s.cloudAgentQueryModels("user", "agent-canvas", query)
	if err != nil {
		t.Fatal(err)
	}
	again, ok := againOut.(*cloudAgentModelQueryResult)
	if !ok {
		t.Fatalf("unexpected refreshed query: %#v", againOut)
	}
	for _, item := range again.Models {
		if item.SelectionID == candidate.SelectionID {
			t.Fatalf("revoked selection still queryable: %+v", item)
		}
	}
	canvasAfter, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if mustAppCanvasJSON(t, s.repo, canvasAfter) != beforeJSON {
		t.Fatal("canvas changed during revocation query")
	}
	if got := cloudAgentRevocationCounts(t, db); got != before {
		t.Fatalf("revocation query changed tasks, billing or balance: before=%+v after=%+v", before, got)
	}
	if permission == "request_approval" {
		approvalID := state.Approval.ID
		if err := s.DecideCloudAgentApproval("user", run.ID, approvalID, "approve", ""); err != nil {
			t.Fatal(err)
		}
		run, state = agentMediaBatchState(t, s, run.ID)
		requireCloudAgentPreparedRecord(t, &state, "video-cm")
		if state.Decisions[approvalID] != "approve" || state.Approval.Decision != "approve" {
			t.Fatal("approval decision was not durably restored")
		}
	}
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatal(err)
	}
	_, state = agentMediaBatchState(t, s, run.ID)
	if state.MediaTaskID != "" {
		t.Fatalf("revoked selection created a task: %s", state.MediaTaskID)
	}
	requireCloudAgentSelectionRejection(t, &state, callID)
	if got := cloudAgentRevocationCounts(t, db); got != before {
		t.Fatalf("revoked submission changed tasks, billing or balance: before=%+v after=%+v", before, got)
	}
}

func cloudAgentSelectionRevoker(t *testing.T, s *Host, db *gorm.DB, change string) func() {
	t.Helper()
	if change == "group_revoked" {
		admin := &model.User{ID: "revocation-admin", Role: model.UserRoleAdmin}
		request := UserGroupRequest{
			Code: "revocation", Name: "Revocation", BadgeStyle: model.UserGroupBadgeNone,
			RatioBasisPoints: 10_000, PointsPerUSD: 7 * CreditScale, PointsPerCNY: CreditScale,
			ChannelIDs: []string{"channel"},
		}
		group, err := s.CreateUserGroup(admin, request)
		if err != nil {
			t.Fatal(err)
		}
		injectAdminAccountsTestRuntime(t, s)
		if _, err := s.UpdateUser(admin, "user", UpdateUserRequest{UserGroup: &request.Code}); err != nil {
			t.Fatal(err)
		}
		return func() {
			request.ChannelIDs = []string{}
			if _, err := s.UpdateUserGroup(admin, group.ID, request); err != nil {
				t.Fatal(err)
			}
		}
	}
	return func() {
		var result *gorm.DB
		switch change {
		case "model_disabled":
			result = db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false)
		case "channel_disabled":
			result = db.Model(&model.ModelChannel{}).Where("id = ?", "channel").Update("enabled", false)
		default:
			t.Fatalf("unknown revocation: %s", change)
		}
		if result.Error != nil || result.RowsAffected != 1 {
			t.Fatalf("revocation did not update exactly one record: rows=%d err=%v", result.RowsAffected, result.Error)
		}
	}
}

func requireCloudAgentPreparedRecord(t *testing.T, state *cloudAgentRuntime, recordID string) {
	t.Helper()
	if state.Approval == nil || state.Approval.Prepared == nil || state.Approval.Prepared.Selection == nil {
		t.Fatalf("missing durable prepared selection: events=%+v", state.Events)
	}
	if selection := state.Approval.Prepared.Selection; selection.ChannelModelID != recordID || selection.LogicalModelID != "" {
		t.Fatalf("prepared record identity changed: %+v", selection)
	}
}

type cloudAgentRevocationSnapshot struct {
	tasks, orders, available, reserved int64
}

func cloudAgentRevocationCounts(t *testing.T, db *gorm.DB) cloudAgentRevocationSnapshot {
	t.Helper()
	var result cloudAgentRevocationSnapshot
	if err := db.Model(&model.Task{}).Count(&result.tasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.BillingOrder{}).Count(&result.orders).Error; err != nil {
		t.Fatal(err)
	}
	var account model.CreditAccount
	if err := db.First(&account, "user_id = ?", "user").Error; err != nil {
		t.Fatal(err)
	}
	result.available, result.reserved = account.AvailableMicrocredits, account.ReservedMicrocredits
	return result
}

func requireCloudAgentSelectionRejection(t *testing.T, state *cloudAgentRuntime, callID string) {
	t.Helper()
	foundEvent := false
	for _, event := range state.Events {
		if event.Type == "tool_failed" && event.Payload["callId"] == callID {
			result, ok := event.Payload["result"].(map[string]any)
			if !ok {
				t.Fatalf("missing structured rejection: %+v", event.Payload)
			}
			requireCloudAgentQueryRequiredReceipt(t, result)
			foundEvent = true
		}
	}
	if !foundEvent {
		t.Fatalf("no rejection for call %s: %+v", callID, state.Events)
	}
	for _, message := range state.Canonical.Messages {
		if message["role"] != "tool" || message["tool_call_id"] != callID {
			continue
		}
		content, ok := message["content"].(string)
		if !ok {
			t.Fatal("tool receipt is not text")
		}
		var receipt map[string]any
		if err := json.Unmarshal([]byte(content), &receipt); err != nil {
			t.Fatal(err)
		}
		requireCloudAgentQueryRequiredReceipt(t, receipt)
		return
	}
	t.Fatalf("no canonical tool receipt for call %s", callID)
}

func requireCloudAgentQueryRequiredReceipt(t *testing.T, receipt map[string]any) {
	t.Helper()
	if receipt["reason"] != "invalid_tool_arguments" || receipt["field"] != "selectionId" || receipt["issue"] != "model_query_required" {
		t.Fatalf("expected selectionId/model_query_required: %+v", receipt)
	}
}
