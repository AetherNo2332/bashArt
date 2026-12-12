package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/commands"
	previs "yingce/backend/internal/canvas/previs"
	"yingce/backend/internal/model"
	"yingce/backend/internal/prompts"
)

func agentCanvasPatchForOperation(t *testing.T, state cloudAgentRuntime, operation string) map[string]any {
	t.Helper()
	var found map[string]any
	for _, event := range state.Events {
		if event.Type == "canvas_updated" && event.Payload["operation"] == operation {
			if found != nil {
				t.Fatalf("duplicate canvas event for %s", operation)
			}
			found = event.Payload
		}
	}
	if found == nil {
		t.Fatalf("missing persisted canvas event for %s", operation)
	}
	return found
}

func agentCanvasEventChangeSet(t *testing.T, payload map[string]any) commands.ChangeSet {
	t.Helper()
	raw, err := json.Marshal(payload["changes"])
	if err != nil {
		t.Fatal(err)
	}
	var cs commands.ChangeSet
	if err := json.Unmarshal(raw, &cs); err != nil {
		t.Fatal(err)
	}
	return cs
}

func agentChangeSetEntity(cs commands.ChangeSet, key string) (commands.EntityChange, bool) {
	for _, entry := range cs.Entities {
		if entry.Key == key {
			return entry, true
		}
	}
	return commands.EntityChange{}, false
}

func TestCloudAgentCanvasPatchesPersistDraftSubmissionAndAllTerminalStates(t *testing.T) {
	for _, status := range []model.TaskStatus{model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled} {
		t.Run(string(status), func(t *testing.T) {
			s, db, args := agentMediaFixture(t)
			run, _ := agentMediaPiRun(t, s, db, args, "request_approval")
			if err := agentPiExecuteCallForTest(t, s, run.ID, "media-call"); err != nil {
				t.Fatal(err)
			}
			approveAgentMediaDraft(t, s, run.ID)
			run, _ = s.repo.CloudAgent("user", run.ID)
			state, _ := cloudAgentDecode(run)
			taskID := state.MediaTaskID
			if taskID == "" {
				t.Fatalf("approved task missing: %+v", state.Events[max(0, len(state.Events)-3):])
			}
			if status == model.TaskStatusCancelled {
				// 取消运行不再取消生成；这里模拟生成本身被取消（例如用户在节点上取消）。
				if err := s.CancelCloudAgent(context.Background(), "user", run.ID); err != nil {
					t.Fatal(err)
				}
				if err := db.Model(&model.Task{}).Where("id = ?", taskID).Updates(map[string]any{"status": status, "error": "已取消"}).Error; err != nil {
					t.Fatal(err)
				}
				if _, err := s.SettlePendingCloudAgentGenerations(); err != nil {
					t.Fatal(err)
				}
			} else {
				result := "{}"
				if status == model.TaskStatusSucceeded {
					if err := db.Create(&model.Resource{ID: "patch-output", UserID: "user", Kind: "video", Status: "ready", MimeType: "video/mp4"}).Error; err != nil {
						t.Fatal(err)
					}
					result = `{"mode":"video","video":{"storageKey":"resource:patch-output"}}`
				}
				if err := db.Model(&model.Task{}).Where("id = ?", taskID).Updates(map[string]any{"status": status, "result_json": result, "error": "上游拒绝"}).Error; err != nil {
					t.Fatal(err)
				}
				if _, err := s.SettlePendingCloudAgentGenerations(); err != nil {
					t.Fatal(err)
				}
			}
			run, _ = s.repo.CloudAgent("user", run.ID)
			state, _ = cloudAgentDecode(run)
			draft := agentCanvasPatchForOperation(t, state, "generate_media_draft")
			draftChanges := agentCanvasEventChangeSet(t, draft)
			draftNodes, draftEdges := 0, 0
			for _, entity := range draftChanges.Entities {
				if strings.HasPrefix(entity.Key, "node:") {
					draftNodes++
				} else if strings.HasPrefix(entity.Key, "connection:") {
					draftEdges++
				}
			}
			if draft["canvasId"] != "agent-canvas" || draftNodes != 1 || draftEdges != 3 {
				t.Fatalf("draft is not a bounded node/edge changeset: %+v", draft)
			}
			referenceTitles := map[string]bool{}
			for _, action := range creationMaps(draft["actions"]) {
				if action["action"] == "referenced" {
					referenceTitles[stringValue(action["title"])] = true
				}
			}
			if !referenceTitles["叮当猫在飞"] || !referenceTitles["古风奥特曼"] {
				t.Fatalf("persisted trace lost referenced node titles: %+v", draft["actions"])
			}
			submission := agentCanvasPatchForOperation(t, state, "generate_media_submit")
			subChanges := agentCanvasEventChangeSet(t, submission)
			subNode, ok := agentChangeSetEntity(subChanges, "node:"+args.NodeID)
			if !ok {
				t.Fatalf("submission missing target node change: %+v", subChanges)
			}
			submitted := cloudAgentNodeMetadata(subNode.Value)
			if submitted["status"] != "loading" || submitted["taskId"] != taskID {
				t.Fatalf("submission failed to lock the existing draft: %+v", submitted)
			}
			completion := agentCanvasPatchForOperation(t, state, "generate_media_complete")
			compChanges := agentCanvasEventChangeSet(t, completion)
			draftRev := int64(previs.NumberValue(draft["revision"], 0))
			subRev := int64(previs.NumberValue(submission["revision"], 0))
			compRev := int64(previs.NumberValue(completion["revision"], 0))
			if draftRev < 1 || subRev != draftRev+1 || compRev != subRev+1 {
				t.Fatalf("discontinuous Agent revision: draft=%v submit=%v complete=%v", draft["revision"], submission["revision"], completion["revision"])
			}
			history, err := s.CanvasService.CanvasHistory("user", "agent-canvas")
			if err != nil || len(history.Snapshots) == 0 || history.CurrentRevision != compRev {
				t.Fatalf("Agent save did not retain history/revision: %+v %v", history, err)
			}
			compNodes := 0
			for _, entity := range compChanges.Entities {
				if strings.HasPrefix(entity.Key, "connection:") {
					t.Fatalf("completion includes unrelated edge data: %+v", compChanges)
				}
				if strings.HasPrefix(entity.Key, "node:") {
					compNodes++
				}
			}
			compNode, hasCompNode := agentChangeSetEntity(compChanges, "node:"+args.NodeID)
			if compNodes != 1 || !hasCompNode {
				t.Fatalf("completion includes unrelated canvas data: %+v", compChanges)
			}
			after := cloudAgentNodeMetadata(compNode.Value)
			want := "error"
			if status == model.TaskStatusSucceeded {
				want = "success"
			}
			if after["status"] != want || after["taskStatus"] != string(status) || after["taskId"] != taskID {
				t.Fatalf("terminal changeset lost task identity/state: %+v", compNode)
			}
			// Replaying a checkpoint must not create another charged task or delta.
			if err := advancePiAgentForTest(t, s, run.ID); err != nil {
				t.Fatal(err)
			}
			var count int64
			db.Model(&model.Task{}).Where("type = ?", "canvas_video").Count(&count)
			if count != 1 {
				t.Fatal("terminal handling resubmitted a charged task")
			}
		})
	}
}

func TestCloudAgentMediaImageSourceHasActionableCorrection(t *testing.T) {
	s, _, args := agentMediaFixture(t)
	run, state := agentMediaRun(t, s, args, "request_approval")
	args.SourceNodeID = "cat"
	if _, _, err := mediaTaskForCall(s.AgentMedia, run, &state, agentMediaPublicCall(t, s, args)); err == nil || !strings.Contains(err.Error(), "referenceNodeIds") {
		t.Fatalf("image source must point to the correct field: %v", err)
	}
	args.ReferenceNodeIDs = []string{"hero"}
	if _, _, err := mediaTaskForCall(s.AgentMedia, run, &state, agentMediaPublicCall(t, s, args)); err == nil || !strings.Contains(err.Error(), "sourceNodeId 仅接受可作为文本输入") {
		t.Fatalf("nonduplicate image source must also be rejected: %v", err)
	}
	args.SourceNodeID = ""
	if _, _, err := mediaTaskForCall(s.AgentMedia, run, &state, agentMediaPublicCall(t, s, args)); err != nil {
		t.Fatalf("reference-only image-to-video should be valid: %v", err)
	}
}

func TestAgentParityDeletionEmitsCompleteCanvasDelta(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	canvas, _, doc, err := s.repo.CanvasDocumentMap("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	previousDoc, _, err := s.repo.CanvasDocumentForProject(canvas)
	if err != nil {
		t.Fatal(err)
	}
	previousRaw, _ := json.Marshal(previousDoc)
	nodes := creationMaps(doc["nodes"])
	doc["nodes"] = nodes[1:]
	nodes[1]["title"] = "Also updated"
	if err := saveCreationCanvasDocumentWithHistory(s.repo, canvas, previousDoc, doc); err != nil {
		t.Fatal(err)
	}
	state := cloudAgentRuntime{}
	if err := emitCloudAgentCanvasChange(s.repo, "run", &state, cloudAgentMutationInput{UserID: "user", CanvasID: canvas.ID, BeforeJSON: string(previousRaw)}); err != nil {
		t.Fatal(err)
	}
	if len(state.Events) != 1 || state.Events[0].Payload["requiresRefresh"] == true {
		t.Fatalf("complete deletion delta was replaced by a refresh: %+v", state.Events)
	}
	changes := agentCanvasEventChangeSet(t, state.Events[0].Payload)
	deleted, updated := false, false
	for _, entity := range changes.Entities {
		if entity.Delete && entity.Key == "node:"+stringValue(nodes[0]["id"]) {
			deleted = true
		} else if !entity.Delete && entity.Value["title"] == "Also updated" {
			updated = true
		}
	}
	if !deleted || !updated || len(changes.NodeOrder) != len(nodes)-1 {
		t.Fatalf("deletion/update/order changeset is incomplete: %+v", changes)
	}
}

func TestCloudAgentCanvasOperationTraceSharesToolCallID(t *testing.T) {
	s, _, args := agentMediaFixture(t)
	canvas, _, doc, err := s.repo.CanvasDocumentMap("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	// 已切换到引用字段合同的文档才会按字段派生连接；这条用例验证派生结果同样进入轨迹。
	doc["referenceFieldsVersion"] = 1
	if err = s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
		t.Fatal(err)
	}
	args.SnapshotHash = canvasruntime.CloudAgentCanvasHash(doc)
	run, state := agentMediaRun(t, s, args, "auto")
	call := cloudAgentCall{ID: "canvas-call"}
	call.Function.Name = "canvas_apply_ops"
	raw, _ := json.Marshal(map[string]any{"ops": []map[string]any{
		{"type": "update_node", "id": "cat", "patch": map[string]any{"title": "叮当猫飞行参考", "content": "下一版参考图提示词"}},
		{"type": "add_node", "id": "trace-compare", "nodeType": "compare", "title": "对比草稿"},
		{"type": "update_node", "id": "trace-compare", "patch": map[string]any{"inputBindings": []map[string]any{
			{"id": "node:cat", "nodeId": "cat", "mediaType": "image", "role": "reference", "order": float64(0), "resolution": "latest"},
		}}},
	}})
	call.Function.Arguments = string(raw)
	state.Calls = []cloudAgentCall{call}
	if err := s.executeCloudAgentToolCall(run, &state); err != nil {
		t.Fatal(err)
	}
	run, _ = s.repo.CloudAgent("user", run.ID)
	state, _ = cloudAgentDecode(run)
	if len(state.Events) == 0 || state.Events[len(state.Events)-1].Type != "tool_completed" {
		t.Fatalf("canvas batch did not complete: %+v", state.Events)
	}
	trace := agentCanvasPatchForOperation(t, state, "canvas_apply_ops")
	last := state.Events[len(state.Events)-1]
	if trace["callId"] != call.ID || last.Type != "tool_completed" || last.Payload["callId"] != call.ID {
		t.Fatalf("canvas delta and tool result cannot be deduplicated: %+v / %+v", trace, last)
	}
	actions := creationMaps(trace["actions"])
	byActionAndNode := map[string]map[string]any{}
	for _, action := range actions {
		byActionAndNode[stringValue(action["action"])+":"+stringValue(action["nodeId"])] = action
	}
	updated := byActionAndNode["updated:cat"]
	if updated == nil || updated["title"] != "叮当猫在飞" || updated["resultTitle"] != "叮当猫飞行参考" {
		t.Fatalf("canvas operation trace lost updated node identity: %+v", actions)
	}
	fieldValues := []string{}
	switch fields := updated["fields"].(type) {
	case []string:
		fieldValues = fields
	case []any:
		for _, field := range fields {
			fieldValues = append(fieldValues, stringValue(field))
		}
	}
	if len(fieldValues) != 2 || fieldValues[0] != "节点名称" || fieldValues[1] != "下一版提示词" {
		t.Fatalf("canvas operation trace lost updated fields: %+v", updated)
	}
	created := byActionAndNode["created:trace-compare"]
	if created == nil || created["title"] != "对比草稿" || created["nodeType"] != "compare" {
		t.Fatalf("canvas operation trace lost created node identity: %+v", actions)
	}
	// 字段声明派生出的连接也必须出现在轨迹里：端点身份取自派生结果，不是模型传的边。
	referenced := byActionAndNode["referenced:cat"]
	if referenced == nil || referenced["title"] != "叮当猫飞行参考" || referenced["targetNodeId"] != "trace-compare" || referenced["targetTitle"] != "对比草稿" || referenced["targetNodeType"] != "compare" {
		t.Fatalf("canvas operation trace lost derived reference endpoints: %+v", actions)
	}
}

func TestCloudAgentMissingCanvasStillCheckpointsMediaFailure(t *testing.T) {
	s, db, args := agentMediaFixture(t)
	run, _ := agentMediaPiRun(t, s, db, args, "request_approval")
	if err := agentPiExecuteCallForTest(t, s, run.ID, "media-call"); err != nil {
		t.Fatal(err)
	}
	approveAgentMediaDraft(t, s, run.ID)
	run, _ = s.repo.CloudAgent("user", run.ID)
	state, _ := cloudAgentDecode(run)
	if err := db.Model(&model.Task{}).Where("id = ?", state.MediaTaskID).Update("status", model.TaskStatusFailed).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Where("id = ?", "agent-canvas").Delete(&model.CanvasProject{}).Error; err != nil {
		t.Fatal(err)
	}
	// 画布被删：回写不到画布也不能卡住生成记录，结果以通知送达，运行保持可继续。
	if _, err := s.SettlePendingCloudAgentGenerations(); err != nil {
		t.Fatal(err)
	}
	run, _ = s.repo.CloudAgent("user", run.ID)
	state, _ = cloudAgentDecode(run)
	if len(state.PendingGenerations) != 0 || run.MediaTaskID != "" || len(state.PendingInterjections) != 1 {
		t.Fatalf("deleted canvas left the generation pending: pending=%d notices=%+v", len(state.PendingGenerations), state.PendingInterjections)
	}
	for _, event := range state.Events {
		if event.Type == "canvas_updated" && event.Payload["operation"] == "generate_media_complete" {
			t.Fatal("deleted canvas produced a phantom node update")
		}
	}
}

func TestCloudAgentMediaPolicyAllowsDefaultsWithoutBypassingApproval(t *testing.T) {
	_, media, err := prompts.LoadAgentPolicies()
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"安全默认", "不要求四项逐个确认", "一次性询问", "界面独立审批", "失败不得自动重提"} {
		if !strings.Contains(media.Text, text) {
			t.Fatalf("media policy lost %q", text)
		}
	}
	// ChangeSet remains JSON serializable when deleting an entity.
	raw, err := json.Marshal(commands.Diff(map[string]any{"nodes": []any{map[string]any{"id": "gone"}}}, map[string]any{"nodes": []any{map[string]any{"id": "new"}}}))
	if err != nil || !strings.Contains(string(raw), `"delete":true`) {
		t.Fatalf("invalid creation changeset: %s %v", raw, err)
	}
}
