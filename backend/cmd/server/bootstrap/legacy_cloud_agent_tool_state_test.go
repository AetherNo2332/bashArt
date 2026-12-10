package bootstrap

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	agentcapability "yingce/backend/internal/agent/capability"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
)

func TestCloudAgentToolStateWritebackOnError(t *testing.T) {
	state := &cloudAgentRuntime{}
	wantErr := errors.New("operation failed after changing state")
	var changed *canvasruntime.ToolState
	err := func() error {
		view, writeback := cloudAgentToolState(state)
		changed = view
		defer writeback()
		view.Canonical.Messages = []map[string]any{{"role": "tool", "content": "receipt"}}
		view.Canonical.Tools = []map[string]any{{"name": "tool"}}
		view.Canonical.SystemPrompt = "operation prompt"
		view.Canonical.ToolChoice = "auto"
		view.Capabilities = &canvasruntime.ToolCapabilities{DirectoryVersion: 2, Tools: map[string]int{"read": 1}}
		view.ActivatedToolCategories = []string{"canvas"}
		view.ActiveTaskID = "active"
		view.AdvertisedToolNames = []string{"read"}
		view.CallAdmissions = []canvasruntime.CloudAgentCallAdmission{{CallID: "call", Allowed: false, Issue: "schema_error"}}
		view.CallIndex = 1
		view.Calls = []canvasruntime.Call{{ID: "call"}}
		view.DisclosureVersion = 2
		view.EnvironmentConflicts = map[string]canvasruntime.CloudAgentEnvironmentConflict{"read": {Attempt: 2, Reread: true}}
		view.PiToolBatchTaskID = "batch"
		view.SelectedToolCategory = "canvas"
		view.ServerSnapshotHashes = map[string]string{"canvas": "snapshot"}
		view.ToolReadResults = map[string]canvasruntime.CachedToolResult{"read": {Error: "cached failure", ReplayCount: 2}}
		view.ToolReadReplays = map[string]int{"read": 2}
		view.ToolRepairs = map[string]canvasruntime.CloudAgentToolRepair{"read": {GroupID: "group", Attempt: 2}}
		view.ToolScope = []string{"read"}
		view.VisionRequestTail = true
		return wantErr
	}()
	if !errors.Is(err, wantErr) {
		t.Fatalf("operation error = %v", err)
	}
	if state.CallIndex != 1 || len(state.Canonical.Messages) != 1 || state.ToolRepairs["read"].Attempt != 2 {
		t.Fatalf("error path lost state: cursor=%d messages=%v repairs=%v", state.CallIndex, state.Canonical.Messages, state.ToolRepairs)
	}
	// Verify every shared field, including replacement map/slice headers, against
	// the persisted runtime rather than a second hand-maintained mapping list.
	assertCloudAgentToolStateMatchesRuntime(t, state, changed)
	refreshed, _ := cloudAgentToolState(state)
	assertCloudAgentToolStateMatchesRuntime(t, state, refreshed)
	if state.Capabilities == nil || state.Capabilities.Tools["read"] != 1 || state.Capabilities.DirectoryVersion != 2 {
		t.Fatalf("capability projection not written back: %#v", state.Capabilities)
	}
}

func TestCloudAgentToolStateRefreshAndClearHeaders(t *testing.T) {
	state := &cloudAgentRuntime{}
	view, writeback := cloudAgentToolState(state)
	view.CallAdmissions = []canvasruntime.CloudAgentCallAdmission{{CallID: "old"}}
	view.Calls = []canvasruntime.Call{{ID: "old"}}
	view.ActivatedToolCategories = []string{"old"}
	view.AdvertisedToolNames = []string{"old"}
	view.ToolScope = []string{"old"}
	view.EnvironmentConflicts = map[string]canvasruntime.CloudAgentEnvironmentConflict{"old": {Attempt: 1}}
	view.ServerSnapshotHashes = map[string]string{"old": "snapshot"}
	view.ToolReadResults = map[string]canvasruntime.CachedToolResult{"old": {ReplayCount: 1}}
	view.ToolReadReplays = map[string]int{"old": 1}
	view.ToolRepairs = map[string]canvasruntime.CloudAgentToolRepair{"old": {Attempt: 1}}
	writeback()
	view, writeback = cloudAgentToolState(state)
	assertCloudAgentToolStateMatchesRuntime(t, state, view)
	// Existing storage is borrowed, so mutation through the view is immediately
	// visible. Replacing or clearing the header still requires final writeback.
	view.ToolReadReplays["shared"] = 3
	if state.ToolReadReplays["shared"] != 3 {
		t.Fatal("read replay map was copied instead of borrowed")
	}
	view.CallAdmissions = nil
	view.Calls = nil
	view.ActivatedToolCategories = nil
	view.AdvertisedToolNames = nil
	view.ToolScope = nil
	view.EnvironmentConflicts = nil
	view.ServerSnapshotHashes = nil
	view.ToolReadResults = nil
	view.ToolReadReplays = nil
	view.ToolRepairs = nil
	writeback()
	assertCloudAgentToolStateMatchesRuntime(t, state, view)
}

func TestCloudAgentToolStatePreservesCapabilityMetadata(t *testing.T) {
	snapshot := &agentcapability.Snapshot{
		DefinitionID: "definition", DefinitionVersion: 7, BusinessType: "canvas",
		ReadOnly: true, SkillRead: true, DirectoryHash: "directory", WriteTools: []string{"write"},
		DirectoryVersion: 1, Tools: map[string]int{"old": 1},
	}
	state := &cloudAgentRuntime{Capabilities: snapshot}
	want := *snapshot
	want.DirectoryVersion, want.Tools = 2, map[string]int{"new": 3}
	view, writeback := cloudAgentToolState(state)
	view.Capabilities = &canvasruntime.ToolCapabilities{DirectoryVersion: 2, Tools: map[string]int{"new": 3}}
	writeback()
	if state.Capabilities != snapshot || snapshot.DefinitionID != "definition" || snapshot.DefinitionVersion != 7 ||
		!snapshot.ReadOnly || !snapshot.SkillRead || snapshot.DirectoryHash != "directory" ||
		!reflect.DeepEqual(snapshot.WriteTools, []string{"write"}) || !reflect.DeepEqual(*state.Capabilities, want) {
		t.Fatalf("capability metadata changed: %#v", state.Capabilities)
	}
	view.Capabilities = nil
	writeback()
	if state.Capabilities != nil {
		t.Fatal("nil capability header was not written back")
	}
}

func TestCloudAgentToolStateClearApproval(t *testing.T) {
	state := &cloudAgentRuntime{Approval: &cloudAgentApproval{ID: "approval"}}
	view, writeback := cloudAgentToolState(state)
	writeback()
	if state.Approval == nil {
		t.Fatal("approval cleared without ClearApproval")
	}
	view.ClearApproval = true
	writeback()
	if state.Approval != nil {
		t.Fatal("ClearApproval was not written back")
	}
}

func TestCloudAgentToolStateRealImageBatch(t *testing.T) {
	// Three messages fill the smaller backing array before the real image flush.
	for _, capacity := range []int{3, 8} {
		for _, ending := range []string{"image", "read"} {
			for _, tail := range []bool{false, true} {
				t.Run(fmtToolStateCase(capacity, ending, tail), func(t *testing.T) {
					first := cloudAgentPairingCall("first", "canvas_inspect_image", `{"nodeId":"first"}`)
					last := cloudAgentPairingCall("last", "canvas_inspect_image", `{"nodeId":"last"}`)
					if ending == "read" {
						last.Function.Name = "canvas_get_state"
					}
					state := cloudAgentPairingState(first, last)
					state.Canonical.Messages = append(make([]map[string]any, 0, capacity), state.Canonical.Messages...)
					state.Approval = &cloudAgentApproval{ID: "first-approval"}
					state.PiToolBatchTaskID, state.VisionRequestTail = "batch", tail
					state.VisionBatchBudget = cloudAgentVisionBatchBudget{MaxImages: 8, MaxCost: 100000}
					state.ReadToolCalls = 4
					if cloudAgentToolResult("run", state, first, cloudAgentPairingInspection("first", "resource:first"), nil) {
						t.Fatal("successful first inspection exhausted repair")
					}
					if state.CallIndex != 1 || len(state.Canonical.Messages) != 2 || len(state.PendingImageInspections) != 1 || state.Approval != nil {
						t.Fatal("first inspection flushed early, lost pending image, or retained approval")
					}
					approval := &cloudAgentApproval{ID: "last-approval"}
					state.Approval = approval
					view, writeback := cloudAgentToolState(state)
					flushed := false
					view.Host = cloudAgentToolStateFlushProbe{ToolHost: view.Host, afterFlush: func() {
						flushed = true
						expectedCursor := 1
						if ending == "read" {
							expectedCursor = 2
						}
						if state.CallIndex != expectedCursor || state.Approval != approval || len(state.Canonical.Messages) < 3 || state.Canonical.Messages[2]["tool_call_id"] != "last" {
							t.Fatal("real flush saw wrong cursor, approval or transcript")
						}
					}}
					var result any = cloudAgentPairingInspection("last", "resource:last")
					if ending == "read" {
						result = map[string]any{"nodes": []any{}}
					}
					canvasruntime.CloudAgentToolResult("run", view, last, result, nil)
					writeback()
					if !flushed || state.CallIndex != 2 || state.Approval != nil || len(state.PendingImageInspections) != 0 || len(state.Events) != 2 {
						t.Fatal("completed batch lost host state or approval/cursor writeback")
					}
					wantImages := 2
					if ending == "read" {
						wantImages = 1
						var receipt map[string]any
						if err := json.Unmarshal([]byte(state.Canonical.Messages[2]["content"].(string)), &receipt); err != nil || receipt["readCallsUsed"] != float64(4) {
							t.Fatalf("read budget missing from canonical receipt: %v %v", receipt, err)
						}
					} else {
						var receipt map[string]any
						if err := json.Unmarshal([]byte(state.Canonical.Messages[2]["content"].(string)), &receipt); err != nil {
							t.Fatal(err)
						}
						if tail {
							if receipt["imagePending"] != true || receipt["imageAttached"] != false {
								t.Fatal("tail receipt did not describe deferred delivery")
							}
						} else if batch, ok := receipt["batchImages"].([]any); !ok || len(batch) != 2 {
							t.Fatal("batch description was not serialized before tool receipt")
						}
					}
					assertCloudAgentToolCallPairing(t, state.Canonical.Messages)
					if tail {
						if len(state.Canonical.Messages) != 3 || len(state.VisionQueue) != wantImages || state.VisionQueuedBatchID != "batch" {
							t.Fatal("tail images were lost or appended to canonical prematurely")
						}
						view.Host.(cloudAgentToolStateFlushProbe).ToolHost.FlushPendingImages()
						writeback()
						if len(state.VisionQueue) != wantImages {
							t.Fatal("repeated tail flush duplicated queued images")
						}
					} else if len(state.Canonical.Messages) != 4 || cloudAgentMessageImagePartCount(state.Canonical.Messages[3]) != wantImages {
						t.Fatal("legacy flush lost images or inserted them between tool receipts")
					} else if ending == "image" {
						parts := state.Canonical.Messages[3]["content"].([]any)
						caption := parts[len(parts)-2].(map[string]any)["text"].(string)
						if !strings.Contains(caption, `"batchImages"`) || !strings.Contains(caption, `"batchNote"`) {
							t.Fatal("serialized port lost batch description in staged image caption")
						}
					}
				})
			}
		}
	}
}

type cloudAgentToolStateFlushProbe struct {
	canvasruntime.ToolHost
	afterFlush func()
}

func (probe cloudAgentToolStateFlushProbe) FlushPendingImages() {
	probe.ToolHost.FlushPendingImages()
	probe.afterFlush()
}

func fmtToolStateCase(capacity int, ending string, tail bool) string {
	allocation := map[int]string{3: "reallocate", 8: "reuse"}[capacity]
	mode := "legacy"
	if tail {
		mode = "tail"
	}
	return allocation + "/" + ending + "/" + mode
}

func TestCloudAgentToolStateRealHostEffects(t *testing.T) {
	approval := &cloudAgentApproval{ID: "approval"}
	state := &cloudAgentRuntime{
		Approval: approval,
		Capabilities: &agentcapability.Snapshot{
			DirectoryVersion: 2, ReadOnly: true, WriteTools: []string{"write"},
			Tools: map[string]int{"read": 1, "write": 1},
		},
		PendingInterjections: []cloudAgentInterjection{{ID: "pending", Text: "message"}},
		ReadToolCalls:        3,
	}
	view, writeback := cloudAgentToolState(state)
	view.Canonical.Messages = []map[string]any{{"role": "tool", "content": "latest"}}
	view.ServerSnapshotHashes = map[string]string{"existing": "keep"}
	view.Host.RecordDirectorRead(canvasruntime.ToolDirectorRead{SceneID: "scene", SceneHash: "snapshot"})
	if view.ServerSnapshotHashes["director:scene"] != "snapshot" || view.ServerSnapshotHashes["existing"] != "keep" {
		t.Fatal("director host did not preserve and refresh snapshot map")
	}
	if !view.Host.RunReadOnly() || !view.Host.RunAllowsTool("read") || view.Host.RunAllowsTool("write") {
		t.Fatal("host lost full snapshot's read-only authorization metadata")
	}
	budgeted := view.Host.WithReadBudget()
	if budgeted.ReadCallsUsed != 3 {
		t.Fatal("host read budget failed")
	}
	view.Host.Event("run", "before_drop", json.RawMessage(`{"text":"event"}`))
	if !view.Host.DropInterjections("run", "finished") || view.Host.DropInterjections("run", "finished") {
		t.Fatal("interjection host did not drain exactly once")
	}
	writeback()
	if state.Approval != approval || len(state.Canonical.Messages) != 1 || state.Canonical.Messages[0]["content"] != "latest" ||
		len(state.Events) != 2 || state.Events[0].Seq+1 != state.Events[1].Seq || len(state.PendingInterjections) != 0 ||
		!reflect.DeepEqual(state.InterjectionIDs, []string{"pending"}) {
		t.Fatal("host effects changed canonical/approval or lost events/interjection state")
	}
}

func TestCloudAgentToolStateRealRepairExhaustion(t *testing.T) {
	state := &cloudAgentRuntime{}
	run := &model.CloudAgentExecution{ID: "run", Status: "running"}
	call := cloudAgentPairingCall("call", "canvas_apply_ops", `{}`)
	err := canvasruntime.NewArgumentError(errors.New("invalid arguments"))
	for attempt := 1; attempt <= cloudAgentToolAttemptLimit; attempt++ {
		state.Approval = &cloudAgentApproval{ID: "approval"}
		if attempt == cloudAgentToolAttemptLimit {
			state.PendingInterjections = []cloudAgentInterjection{{ID: "pending", Text: "message"}}
		}
		cloudAgentRecordToolResult(run, state, call, nil, err)
		if state.Approval != nil || state.CallIndex != attempt || len(state.Canonical.Messages) != attempt {
			t.Fatal("failed tool receipt did not clear approval or persist cursor/messages")
		}
	}
	if run.Status != "failed" || len(state.PendingInterjections) != 0 || state.Events[len(state.Events)-1].Type != "run_failed" ||
		state.ToolRepairs[call.Function.Name].Attempt != cloudAgentToolAttemptLimit {
		t.Fatal("repair exhaustion lost drop/event/repair state across host calls")
	}
}

func TestCloudAgentToolHostCanonicalEffects(t *testing.T) {
	for _, capacity := range []int{1, 8} {
		for _, mode := range []string{"append", "replace", "truncate"} {
			t.Run(mode+"/"+map[int]string{1: "reallocate", 8: "reuse"}[capacity], func(t *testing.T) {
				state := &cloudAgentRuntime{}
				state.Canonical.Messages = make([]map[string]any, 1, capacity)
				state.Canonical.Messages[0] = map[string]any{"role": "assistant"}
				view, writeback := cloudAgentToolState(state)
				host := view.Host.(*cloudAgentToolHost)
				view.Canonical.Messages = append(view.Canonical.Messages, map[string]any{"role": "tool"})
				view.Canonical.Tools = []map[string]any{{"name": "latest"}}
				view.ToolScope = []string{"latest"}
				view.CallIndex = 2
				func() {
					defer host.beforeEffect()()
					if len(state.Canonical.Messages) != 2 || state.CallIndex != 2 || len(state.ToolScope) != 1 {
						t.Fatal("host effect saw stale messages, cursor or scope")
					}
					switch mode {
					case "append":
						state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "user", "content": "images"})
					case "replace":
						state.Canonical.Messages = []map[string]any{{"role": "user", "content": "compacted"}}
					case "truncate":
						state.Canonical.Messages = nil
					}
					state.Canonical.SystemPrompt = "host prompt"
					state.Canonical.ToolChoice = "host choice"
					state.Canonical.Tools = []map[string]any{{"name": "host"}}
					state.ToolReadReplays = map[string]int{"host": 1}
				}()
				wantCanonical := state.Canonical
				if !reflect.DeepEqual(view.Canonical, wantCanonical) || view.ToolReadReplays["host"] != 1 {
					t.Fatal("view did not observe host replacements")
				}
				view.CallIndex++
				writeback()
				if !reflect.DeepEqual(state.Canonical, wantCanonical) || state.CallIndex != 3 {
					t.Fatalf("final writeback clobbered host effect: %#v", state.Canonical)
				}
			})
		}
	}
}

func TestCloudAgentToolHostRefreshOnPanic(t *testing.T) {
	state := &cloudAgentRuntime{}
	view, writeback := cloudAgentToolState(state)
	host := view.Host.(*cloudAgentToolHost)
	func() {
		defer func() {
			if recover() != "effect interrupted" {
				t.Fatal("host panic was swallowed or changed")
			}
		}()
		defer host.beforeEffect()()
		state.Canonical.Messages = []map[string]any{{"role": "user", "content": "host"}}
		panic("effect interrupted")
	}()
	writeback()
	if len(state.Canonical.Messages) != 1 || state.Canonical.Messages[0]["content"] != "host" {
		t.Fatal("panic path lost host messages")
	}
}

func TestCloudAgentToolStateRepairAndEnvironmentTransitions(t *testing.T) {
	state := &cloudAgentRuntime{}
	call := canvasruntime.Call{ID: "call"}
	call.Function.Name, call.Function.Arguments = "canvas_apply_ops", `{}`
	argumentErr := canvasruntime.NewArgumentError(errors.New("invalid arguments"))
	for attempt := 1; attempt <= 2; attempt++ {
		view, writeback := cloudAgentToolState(state)
		exhausted := canvasruntime.CloudAgentTrackToolRepair("run", view, call, map[string]any{}, argumentErr, map[string]any{})
		writeback()
		if exhausted || state.ToolRepairs[call.Function.Name].Attempt != attempt {
			t.Fatalf("repair attempt %d was lost: %v", attempt, state.ToolRepairs)
		}
	}
	if len(state.ToolScope) == 0 {
		t.Fatal("second repair attempt did not persist restricted scope")
	}
	view, writeback := cloudAgentToolState(state)
	canvasruntime.CloudAgentTrackToolRepair("run", view, call, nil, nil, map[string]any{})
	writeback()
	if len(state.ToolRepairs) != 0 || state.ToolScope != nil {
		t.Fatalf("recovery did not clear repair/scope: %v %v", state.ToolRepairs, state.ToolScope)
	}
	view, writeback = cloudAgentToolState(state)
	canvasruntime.CloudAgentTrackToolRepair("run", view, call, map[string]any{}, canvasruntime.CloudAgentSnapshotConflictError("changed"), map[string]any{})
	writeback()
	if state.EnvironmentConflicts[call.Function.Name].Attempt != 1 {
		t.Fatal("new environment conflict map did not survive writeback")
	}
	read := canvasruntime.Call{ID: "read"}
	read.Function.Name = "canvas_get_state"
	view, writeback = cloudAgentToolState(state)
	canvasruntime.CloudAgentTrackToolRepair("run", view, read, nil, nil, map[string]any{})
	writeback()
	if !state.EnvironmentConflicts[call.Function.Name].Reread {
		t.Fatal("successful reread did not mark outstanding environment conflict")
	}
}

func TestCloudAgentToolStateNil(t *testing.T) {
	view, writeback := cloudAgentToolState(nil)
	if view != nil || writeback == nil {
		t.Fatal("nil runtime must return nil view and callable writeback")
	}
	writeback()
}

func assertCloudAgentToolStateMatchesRuntime(t *testing.T, state *cloudAgentRuntime, view *canvasruntime.ToolState) {
	t.Helper()
	runtimeValue, viewValue := reflect.ValueOf(state).Elem(), reflect.ValueOf(view).Elem()
	for index := 0; index < viewValue.NumField(); index++ {
		name := viewValue.Type().Field(index).Name
		switch name {
		case "Request", "Capabilities", "ClearApproval", "Host":
			continue
		}
		actual := runtimeValue.FieldByName(name)
		if !actual.IsValid() || !reflect.DeepEqual(actual.Interface(), viewValue.Field(index).Interface()) {
			t.Errorf("ToolState.%s differs from staged runtime", name)
		}
	}
}
