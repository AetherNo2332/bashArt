package app

import (
	"context"
	"testing"

	"yingce/backend/internal/model"
)

func TestCloudAgentModelSelectionReadOnlyFrozenDispatch(t *testing.T) {
	s, db, _ := agentMediaFixture(t)
	request := agentTestRequest()
	request.PermissionMode = "request_approval"
	definition, err := s.ResolveAgentDefinition("canvas", "")
	if err != nil {
		t.Fatal(err)
	}
	definition.ReadOnly = true
	var readTools []string
	for _, name := range definition.BusinessTools {
		if definition.toolRegistrations()[name].appliesToDefinition(definition) {
			readTools = append(readTools, name)
		}
	}
	definition.BusinessTools = readTools
	registry, err := newAgentDefinitionRegistry([]AgentDefinition{definition})
	if err != nil {
		t.Fatal(err)
	}
	s.agentDefinitions = registry
	run, err := s.CreateCloudAgentRun("user", request, "")
	if err != nil {
		t.Fatal(err)
	}
	_, state := agentMediaBatchState(t, s, run.ID)
	if state.Capabilities.Tools["model_list"] != 2 {
		t.Fatal("real read-only frozen directory lost model_list")
	}
	for _, name := range []string{"generate_media", "generate_media_batch", "canvas_apply_ops"} {
		if state.Capabilities.Tools[name] != 0 {
			t.Fatalf("read-only frozen directory exposed %s", name)
		}
	}
	beforeTasks, beforeOrders := selectionRecoveryMediaCounts(t, db)
	_, state = agentSettleToolStep(t, s, db, run.ID, "readonly-models", "model_list", `{"mode":"video","size":"9:16","durationSeconds":5,"referenceNodeIds":["hero","cat"]}`)
	selectionQueryReceipt(t, &state, "readonly-models")
	if state.ReadToolCalls != 1 {
		t.Fatalf("read-only query was not budgeted: %d", state.ReadToolCalls)
	}
	if tasks, orders := selectionRecoveryMediaCounts(t, db); tasks != beforeTasks || orders != beforeOrders {
		t.Fatal("read-only query created media or orders")
	}
}

func TestCloudAgentModelSelectionLegacyActiveBatch(t *testing.T) {
	for _, advance := range []bool{false, true} {
		t.Run(map[bool]string{false: "runner", true: "worker_advance"}[advance], func(t *testing.T) {
			s, db := agentMediaBatchFixture(t)
			run, state := agentMediaBatchRun(t, s, agentMediaBatchArgs("v1", "v2"), 4)
			if err := s.executeCloudAgentToolCall(run, &state); err != nil {
				t.Fatal(err)
			}
			run, state = agentMediaBatchState(t, s, run.ID)
			if err := s.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", ""); err != nil {
				t.Fatal(err)
			}
			run, state = agentMediaBatchState(t, s, run.ID)
			if _, err := s.PiToolAdvance("user", run.ID, run.LeaseOwner, state.PiToolBatchTaskID, state.Calls[0].ID); err != nil {
				t.Fatal(err)
			}
			if _, err := s.stepCloudAgentMediaBatch(context.Background(), "user", run.ID); err != nil {
				t.Fatal(err)
			}
			run, state = agentMediaBatchState(t, s, run.ID)
			submitted := state.MediaBatch.Items[0].taskID()
			if submitted == "" || state.MediaBatch.Items[1].taskID() != "" || !state.MediaBatch.active() {
				t.Fatal("fixture must have one submitted and one pending item")
			}
			freezeLegacyModelSelectionTools(t, &state)
			run = saveCloudAgentCompactionState(t, s, run, &state)
			beforeTasks, beforeOrders := selectionRecoveryMediaCounts(t, db)
			restarted := New(s.repo, s.dataDir)
			restarted.mediaBatchClosed = true
			if advance {
				_, err := restarted.PiToolAdvance("user", run.ID, run.LeaseOwner, state.PiToolBatchTaskID, state.Calls[0].ID)
				if err == nil {
					t.Fatal("legacy active batch bypassed directory check through Worker polling")
				}
				requireDirectoryUnavailable(t, err)
			} else {
				_, err := restarted.stepCloudAgentMediaBatch(context.Background(), "user", run.ID)
				if err == nil {
					t.Fatal("legacy active batch submitted through backend runner")
				}
				requireDirectoryUnavailable(t, err)
			}
			if tasks, orders := selectionRecoveryMediaCounts(t, db); tasks != beforeTasks || orders != beforeOrders {
				t.Fatal("old batch created another media task/order")
			}
			if err := db.Model(&model.Task{}).Where("id = ?", submitted).Updates(map[string]any{"status": model.TaskStatusFailed, "error": "deterministic terminal result"}).Error; err != nil {
				t.Fatal(err)
			}
			for range 4 {
				if _, err := restarted.stepCloudAgentMediaBatch(context.Background(), "user", run.ID); err != nil {
					t.Fatal(err)
				}
			}
			terminal, restored := agentMediaBatchState(t, restarted, run.ID)
			if terminal.Status != "failed" || restored.MediaBatch.Items[0].Status != cloudAgentMediaBatchItemFailed || restored.MediaBatch.Items[1].Status != cloudAgentMediaBatchItemCancelled {
				t.Fatalf("old submitted work did not settle safely: %s %+v", terminal.Status, restored.MediaBatch.Items)
			}
			if tasks, orders := selectionRecoveryMediaCounts(t, db); tasks != beforeTasks || orders != beforeOrders {
				t.Fatal("settling old work duplicated media/orders")
			}
		})
	}
}
