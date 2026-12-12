package bootstrap

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func TestCanvasProgramExecutionFailureRollsBackCommittedSteps(t *testing.T) {
	s, db := canvasCommandFixture(t)
	before, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	beforeJSON := mustAppCanvasJSON(t, s.repo, before)
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas", PermissionMode: "auto"},
		CanvasPlanState: &plan.PlanState{PlanID: "canvas-command-call"}}
	stateBefore, _ := json.Marshal(state)
	updates, recorded := 0, false
	// This failure happens only in execution, after the first real database
	// write and mutation record. Dry-run planning cannot trigger it.
	callback := "replay_fail_second_canvas_update"
	if err := db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table != "canvas_projects" {
			return
		}
		fields, ok := tx.Statement.Dest.(map[string]any)
		if _, isRevisionBump := fields["revision"].(int64); !ok || !isRevisionBump || fields["updated_at"] == nil {
			return
		}
		updates++
		if updates != 2 {
			return
		}
		var count int64
		if err := tx.Session(&gorm.Session{NewDB: true}).Model(&model.CloudAgentCanvasMutation{}).Where("run_id = ?", "rollback-run").Count(&count).Error; err != nil {
			tx.AddError(err)
			return
		}
		recorded = count == 1
		tx.AddError(errors.New("injected second write failure"))
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Callback().Update().Remove(callback) })
	_, cursor, err := s.runCanvasCommandFacade(&model.CloudAgentExecution{ID: "rollback-run", UserID: "user"}, state,
		canvasCommandCall(t, "new text 第一条; new text 第二条", ""), s.repo, platform.DefaultRuntimePolicy())
	if err == nil || !strings.Contains(err.Error(), "injected second write failure") {
		t.Fatalf("执行期失败未传播: %v", err)
	}
	if updates != 2 || !recorded {
		t.Fatalf("未经过真实第一步写入和记录: updates=%d recorded=%v", updates, recorded)
	}
	after, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if mustAppCanvasJSON(t, s.repo, after) != beforeJSON || after.Revision != before.Revision {
		t.Fatal("部分画布写入未回滚")
	}
	var count int64
	if err := db.Model(&model.CloudAgentCanvasMutation{}).Where("run_id = ?", "rollback-run").Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 0 || cursor != nil {
		t.Fatalf("变更记录或游标泄漏: %d %#v", count, cursor)
	}
	stateAfter, _ := json.Marshal(state)
	if string(stateBefore) != string(stateAfter) {
		t.Fatalf("事件/账本/游标被失败程序修改: %s", stateAfter)
	}
}

func seedReplayPresetVersion(t *testing.T, db *gorm.DB, id, suffix, tool string, main bool) {
	t.Helper()
	contents := map[string][]byte{
		"SKILL.md":     []byte("---\nname: " + id + "\ndescription: 配方回归\n---\n冻结正文"),
		"presets.json": []byte(fmt.Sprintf(`{"version":1,"presets":[{"name":"edit","mainSession":%t,"tools":[%q,"canvas"],"prewarm":[{"tool":"canvas","arguments":"{\"command\":\"ls\"}"}]}]}`, main, tool)),
	}
	hash, total := selectionContentHash(contents)
	versionID := id + "-" + suffix
	key := id + "/" + versionID + ".zip"
	version := model.SkillVersion{ID: versionID, SkillID: id, VersionLabel: suffix, ContentHash: hash, EntryPath: "SKILL.md", PackageKey: key, FileCount: len(contents), TotalBytes: total}
	if err := db.Create(&version).Error; err != nil {
		t.Fatal(err)
	}
	for path, content := range contents {
		digest := sha256.Sum256(content)
		row := model.SkillFile{ID: versionID + path, SkillVersionID: versionID, Path: path, Kind: "text", MimeType: "text/plain", SHA256: hex.EncodeToString(digest[:]), Size: int64(len(content))}
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := writeSelectionPackageZip(t, key, contents); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Skill{}).Where("id = ?", id).Updates(map[string]any{"current_version_id": versionID, "content_hash": hash, "file_count": len(contents), "total_bytes": total}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.UserSkillState{}).Where("skill_id = ?", id).Update("installed_version_id", versionID).Error; err != nil {
		t.Fatal(err)
	}
}

func TestReplayPresetUsesFrozenVersionAndDoesNotPrewarmContinuation(t *testing.T) {
	t.Run("conversation-tool-admission-and-queue", replayConversationPresetAdmission)
	s, db := newRunSkillSelectionService(t)
	seedSelectionSkillFor(t, s, db, "user", "recipe", 1024, false, 1)
	seedReplayPresetVersion(t, db, "recipe", "old", "canvas_get_state", false)
	frozen, err := s.resolveRunSkills("user", "recipe-conv", []string{"recipe"}, true)
	if err != nil {
		t.Fatal(err)
	}
	seedReplayPresetVersion(t, db, "recipe", "new", "canvas_get_sttae", false)
	for _, first := range []bool{true, false} {
		req := agentTestRequest()
		req.TaskProfile = "edit"
		if err := s.cloudAgentApplyPreset("user", &req, frozen, first); err != nil {
			t.Fatalf("used live recipe instead of frozen version: %v", err)
		}
		if !cloudAgentPresetContains(req.PresetTools, "canvas_get_state") || cloudAgentPresetContains(req.PresetTools, "canvas_get_sttae") {
			t.Fatalf("wrong recipe: %+v", req.PresetTools)
		}
		if (req.Prewarm != "") != first {
			t.Fatalf("prewarm first=%v program=%q", first, req.Prewarm)
		}
	}
	draft := &cloudAgentRunDraft{userID: "user", conversationID: "child", req: agentTestRequest(), scope: &cloudAgentRunScope{PresetLookupSnapshots: frozen}}
	draft.req.TaskProfile = "edit"
	snapshots, tools, err := s.cloudAgentPresetFreeze(cloudAgentPresetFreezeFacts{
		userID: draft.userID, parentID: draft.parentID, request: draft.req,
		skillSnapshots: draft.skillSnapshots, scopeSnapshots: draft.scope.PresetLookupSnapshots,
		businessTools: draft.definition.BusinessTools,
	})
	if err != nil {
		t.Fatal(err)
	}
	draft.skillSnapshots = snapshots
	draft.definition.BusinessTools = tools
	if len(draft.skillSnapshots) != 1 || draft.skillSnapshots[0].VersionID != frozen[0].VersionID {
		t.Fatal("recipe source snapshot drifted")
	}
	native, err := s.piNativeSkillSnapshots("user", draft.skillSnapshots)
	if err != nil || len(native) != 1 || !strings.Contains(native[0].EntryContent, "冻结正文") {
		t.Fatalf("native read lost frozen source: %v", err)
	}
}

func TestReplaySkillRemovalPersistsAndDoesNotReturn(t *testing.T) {
	s, db := agentRunFixture(t)
	selectionDataDir = s.dataDir
	t.Cleanup(func() { selectionDataDir = "" })
	seedSelectionSkillFor(t, s, db, "user", "remove-me", 1024, false, 1)
	req := agentTestRequest()
	req.SkillIDs = []string{"remove-me"}
	first, err := s.CreateCloudAgentRun(context.Background(), "user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	completePiRunWithAssistantForTest(t, s, first.ID, "完成")
	req.IdempotencyKey = "remove-turn"
	req.SkillIDs = nil
	req.SkillMountChange = &CloudAgentSkillMountChange{Removed: []string{"remove-me"}}
	second, err := s.CreateCloudAgentRun(context.Background(), "user", req, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Skills) != 0 || len(conversationRows(t, db, first.ConversationID)) != 0 {
		t.Fatal("removed Skill remains in snapshot or conversation baseline")
	}
	old, err := s.CloudAgentRun("user", first.ID)
	if err != nil || len(old.Skills) != 1 {
		t.Fatal("historical Skill snapshot changed")
	}
	completePiRunWithAssistantForTest(t, s, second.ID, "完成")
	req.IdempotencyKey, req.SkillMountChange = "after-remove", nil
	third, err := s.CreateCloudAgentRun(context.Background(), "user", req, second.ID)
	if err != nil || len(third.Skills) != 0 {
		t.Fatalf("removed Skill returned: %v", err)
	}
}

func TestReplayCannotRemoveRequiredDefaultSkill(t *testing.T) {
	s, db := newRunSkillSelectionService(t)
	seedSelectionSkill(t, s, db, "required", 1024, false, 1)
	seedDefault(t, db, "required", 0)
	snapshots, err := s.resolveRunSkills("user", "required-conv", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.SaveAgentConversationSkills(cloudAgentConversationSkillRows("required-conv", snapshots)); err != nil {
		t.Fatal(err)
	}
	draft := &cloudAgentRunDraft{userID: "user", parentID: "previous", conversationID: "required-conv", definition: AgentDefinition{DefaultSkillScopes: []string{"global"}}, req: CloudAgentRequest{SkillMountChange: &CloudAgentSkillMountChange{Removed: []string{"required"}}}}
	if _, err := s.isolatedAgentSkillSelection(draft); err == nil {
		t.Fatal("required default was removable")
	}
}

func TestReplayQueuedSkillRemovalUsesObservedTurn(t *testing.T) {
	s, db := agentRunFixture(t)
	selectionDataDir = s.dataDir
	t.Cleanup(func() { selectionDataDir = "" })
	seedSelectionSkillFor(t, s, db, "user", "remove-queued", 1024, false, 1)
	req := agentTestRequest()
	req.SkillIDs = []string{"remove-queued"}
	root, err := s.CreateCloudAgentRun(context.Background(), "user", req, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = startPiAgentFirstStep(t, s, root.ID)
	for _, key := range []string{"remove-queued-one", "remove-queued-two"} {
		input := queueTestInput(root.ID, key, "queue")
		input.Request.SkillMountChange = &CloudAgentSkillMountChange{Removed: []string{"remove-queued"}}
		receipt, err := s.SendAgentConversationMessage("user", root.ID, input)
		if err != nil || receipt.Delivery != "queued" {
			t.Fatalf("enqueue: %+v %v", receipt, err)
		}
		row, err := s.repo.AgentQueuedMessage("user", root.ID, receipt.MessageID)
		if err != nil {
			t.Fatal(err)
		}
		prompt := "edited queued message"
		if _, err := s.UpdateAgentQueuedMessage("user", root.ID, receipt.MessageID, AgentQueuedMessageUpdate{Revision: row.Revision, Prompt: &prompt}); err != nil {
			t.Fatal(err)
		}
		row, err = s.repo.AgentQueuedMessage("user", root.ID, receipt.MessageID)
		if err != nil || row.Prompt != prompt {
			t.Fatalf("queue edit: %+v %v", row, err)
		}
		var stored agentMessageStoredRequest
		if err := json.Unmarshal([]byte(row.RequestJSON), &stored); err != nil {
			t.Fatal(err)
		}
		if stored.SkillMountParentID != root.ID {
			t.Fatal("observed turn was not persisted")
		}
	}
	parent := root.ID
	for range 2 {
		completePiRunWithAssistantForTest(t, s, parent, "完成")
		if n, err := s.DispatchAgentMessages(10); err != nil || n != 1 {
			t.Fatalf("dispatch=%d %v", n, err)
		}
		view, err := s.AgentMessageQueue("user", root.ID)
		if err != nil {
			t.Fatal(err)
		}
		parent = view.LatestRunID
		run, err := s.CloudAgentRun("user", parent)
		if err != nil || len(run.Skills) != 0 {
			t.Fatalf("removed skill returned: %+v %v", run, err)
		}
	}
	if len(conversationRows(t, db, root.ID)) != 0 {
		t.Fatal("removed skill remains in baseline")
	}
	old, err := s.CloudAgentRun("user", root.ID)
	if err != nil || len(old.Skills) != 1 {
		t.Fatal("historical snapshot was changed")
	}
}

func TestReplayQueueRejectsUnobservedSkillRemoval(t *testing.T) {
	s, _, root := reliableAgentRoot(t)
	input := queueTestInput(root.ID, "invalid-remove", "queue")
	input.Request.SkillMountChange = &CloudAgentSkillMountChange{Removed: []string{"never-mounted"}}
	if _, err := s.SendAgentConversationMessage("user", root.ID, input); err == nil {
		t.Fatal("invalid removal was queued")
	}
	view, err := s.AgentMessageQueue("user", root.ID)
	if err != nil || len(view.Items) != 0 {
		t.Fatalf("rejected removal persisted: %+v %v", view, err)
	}
}

func TestReplayOwnMediaDeltaAdvancesOnlyMatchingRead(t *testing.T) {
	before := map[string]any{"nodes": []any{}, "connections": []any{}}
	after := map[string]any{"nodes": []any{map[string]any{"id": "new", "type": "text", "metadata": map[string]any{"content": "draft"}}}, "connections": []any{}}
	for _, initial := range []string{"", "external-edit", cloudAgentMediaContentHash(before)} {
		state := &cloudAgentRuntime{ServerSnapshotHashes: map[string]string{"mediasnapshothash": initial}}
		if err := emitCloudAgentCanvasDocuments("run", state, cloudAgentMutationInput{CanvasID: "canvas"}, before, after, 2); err != nil {
			t.Fatal(err)
		}
		expected := initial
		if initial == cloudAgentMediaContentHash(before) {
			expected = cloudAgentMediaContentHash(after)
		}
		if state.ServerSnapshotHashes["mediasnapshothash"] != expected {
			t.Fatal("own delta acknowledged unread or concurrent content")
		}
	}
}

func TestReplayReadRecordsOnlyDeliveredValuesAndDerivedEdges(t *testing.T) {
	s, db := canvasCommandFixture(t)
	doc := map[string]any{"nodes": []any{
		map[string]any{"id": "p", "type": "panorama", "title": "全景", "metadata": map[string]any{"panoramaConfig": map[string]any{"projection": "spherical", "sourceMode": "image", "smartBase": true, "directImageUrl": "private"}}},
		map[string]any{"id": "up", "type": "image", "title": "上游", "metadata": map[string]any{}},
		map[string]any{"id": "down", "type": "video", "title": "下游", "metadata": map[string]any{"referenceNodeIds": []any{"up"}}},
	}, "connections": []any{}}
	raw, _ := json.Marshal(doc)
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	updateAppCanvasDoc(t, db, canvas, string(raw))
	state := &cloudAgentRuntime{Request: agentTestRequest()}
	call := piAgentTestCall("read", "canvas_get_state", `{"view":"edit","nodeIds":["p"]}`)
	result, err := cloudAgentReadCanvasState(s.repo, "user", state, call)
	if err != nil {
		t.Fatal(err)
	}
	visible, _ := json.Marshal(result)
	if strings.Contains(string(visible), "private") {
		t.Fatal("private value leaked")
	}
	if state.CanvasRead.TargetFields["p"]["panoramaConfig"] != "" || state.CanvasRead.Targets["p"] != "" {
		t.Fatal("sanitized value authorized full field/node replacement")
	}
	if state.CanvasRead.TargetFields["p"]["title"] == "" {
		t.Fatal("complete title was not recorded")
	}
	state.CanvasRead = nil
	call = piAgentTestCall("related", "canvas_get_state", `{"view":"edit","focusNodeIds":["down"],"connections":"incident"}`)
	result, err = cloudAgentReadCanvasState(s.repo, "user", state, call)
	if err != nil {
		t.Fatal(err)
	}
	body := result.(map[string]any)
	if len(body["nodes"].([]any)) != 2 || len(body["connections"].([]any)) != 1 {
		t.Fatalf("derived relation missing from subgraph: %#v", body)
	}
	projected := creationMaps(body["connections"])
	if creationHash(projected) != creationHash(state.CanvasRead.Edges) {
		t.Fatalf("display and ledger edges differ: %v %v", projected, state.CanvasRead.Edges)
	}
}

func TestReplayCLITokenFailureUsesCanonicalReceipt(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	result, err := s.ExecuteCanvasCommand("user", "agent-canvas", "", `tool canvas_bind_asset {"nodeId":"image-9","assetId":"missing"}`)
	if err != nil || result.Status != "error" {
		t.Fatalf("missing read was not rejected: %+v %v", result, err)
	}
	run, err := s.repo.CloudAgent("user", result.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, message := range state.Canonical.Messages {
		if stringField(message, "role") == "tool" && stringField(message, "content") == result.Receipt {
			found = true
		}
	}
	if !found || run.Status != "completed" {
		t.Fatalf("failure receipt was not persisted canonically: %s", result.Receipt)
	}
}

func TestReplayPresetUnknownToolsAreRejected(t *testing.T) {
	for _, narrow := range []bool{false, true} {
		req := CloudAgentRequest{PresetTools: []string{"canvas_get_sttae"}}
		var err error
		if narrow {
			err = (&Host{}).cloudAgentNarrowMainSessionTools(&req)
		} else {
			_, err = validateCloudAgentDeclaredTools(&req)
		}
		if err == nil || !strings.Contains(err.Error(), "canvas_get_sttae") {
			t.Fatalf("拼写错误被静默删除: narrow=%v err=%v", narrow, err)
		}
	}
	active, retired := cloudAgentPresetDropRetiredTools([]string{"spawn_subagent", "skill_read_file", "canvas_get_state", "typo"})
	if !reflect.DeepEqual(active, []string{"canvas_get_state", "typo"}) || len(retired) != 2 {
		t.Fatalf("退役与未知混淆: %v %v", active, retired)
	}
}

func TestReplayPrewarmUsesModelReceiptAndSeedsServerTokens(t *testing.T) {
	t.Run("budget-only-authorizes-delivered-items", func(t *testing.T) {
		s, db := canvasCommandFixture(t)
		nodes := []any{}
		items := []CloudAgentPrewarmTool{}
		for index := range 8 {
			id := fmt.Sprintf("budget-%d", index)
			nodes = append(nodes, map[string]any{"id": id, "type": "text", "title": id,
				"metadata": map[string]any{"content": strings.Repeat("画", 16000)}})
			items = append(items, CloudAgentPrewarmTool{Tool: "canvas_get_state",
				Arguments: fmt.Sprintf(`{"view":"edit","nodeIds":[%q]}`, id)})
		}
		raw, _ := json.Marshal(map[string]any{"nodes": nodes, "connections": []any{}})
		canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
		if err != nil {
			t.Fatal(err)
		}
		updateAppCanvasDoc(t, db, canvas, string(raw))
		req := CloudAgentRequest{CanvasID: "agent-canvas"}
		records, _, ledger, err := s.cloudAgentPrewarmExecute("user", req, "", items, true, nil)
		if err != nil || ledger == nil || len(records) != len(items) {
			t.Fatalf("prewarm failed: records=%d ledger=%v err=%v", len(records), ledger, err)
		}
		total, admitted, skipped := 0, 0, 0
		for index, record := range records {
			id := fmt.Sprintf("budget-%d", index)
			if result, ok := record["result"].(json.RawMessage); ok {
				total += len(result)
				admitted++
				if ledger.TargetFields[id]["content"] == "" {
					t.Fatal("delivered complete content lost its read authority")
				}
			} else {
				skipped++
				if !strings.Contains(stringField(record, "error"), "总字节预算") {
					t.Fatalf("unexpected skipped item: %#v", record)
				}
				if ledger.TargetFields[id]["content"] != "" || ledger.Targets[id] != "" {
					t.Fatal("over-budget content granted write authority")
				}
			}
		}
		if admitted == 0 || skipped == 0 || total > cloudAgentPrewarmResultBudgetSize {
			t.Fatalf("budget boundary was not exercised: admitted=%d skipped=%d bytes=%d", admitted, skipped, total)
		}
		records, cache, ledger, err := s.cloudAgentPrewarmExecute("user", req,
			"cat ./budget-0/content.txt; cat ./missing/content.txt", nil, true, nil)
		if err == nil || records != nil || cache != nil || ledger != nil {
			t.Fatalf("failed explicit program retained results or authorization: records=%v cache=%v ledger=%v err=%v", records, cache, ledger, err)
		}
		records, _, ledger, err = s.cloudAgentPrewarmExecute("user", req, "cat ./budget-0/content.txt", nil, true, nil)
		if err != nil || len(records) != 1 || ledger == nil || ledger.TargetFields["budget-0"]["content"] == "" {
			t.Fatalf("retry could not establish a fresh delivered read: %v", err)
		}
	})
	state := &cloudAgentRuntime{}
	records, err := cloudAgentCanonicalPrewarmRecords(state, []map[string]any{{"tool": "canvas_get_state", "arguments": map[string]any{},
		"result": json.RawMessage(`{"canvasRevision":12,"snapshotHash":"server-only","nodes":[]}`)}}, "")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(records)
	if strings.Contains(string(raw), "server-only") || strings.Contains(string(raw), "snapshotHash") {
		t.Fatalf("服务端令牌回流模型: %s", raw)
	}
	if state.ServerSnapshotHashes["snapshothash"] != "server-only" {
		t.Fatalf("预读令牌未记账: %#v", state.ServerSnapshotHashes)
	}
	draft := &cloudAgentRunDraft{prewarmSnapshotHashes: state.ServerSnapshotHashes}
	runtime := draft.firstStepRuntime(cloudAgentStepLimits{})
	if runtime.ServerSnapshotHashes["snapshothash"] != "server-only" {
		t.Fatal("首步丢失预读令牌")
	}
}
