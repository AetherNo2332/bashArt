package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand/execute"
)

func TestCanvasFieldLedgerUsesDeliveredSnapshot(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas", PermissionMode: "auto"}}
	adapter := &canvasCommandAdapter{service: s, repo: s.repo, state: state, userID: "user", canvasID: "agent-canvas", services: []*Host{s}}
	call := toFacadeCall(canvasCommandCall(t, "cat ./submap-1/text-1/content.txt", ""))
	result, err := adapter.Read(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	// Another writer commits after the text is rendered but before accounting.
	doc, _ := canvasCommandReload(t, s)
	canvasCommandTestNode(doc, "submap-1__text-1")["metadata"].(map[string]any)["content"] = "并发的新正文"
	canvasRow, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvasRow, doc); err != nil {
		t.Fatal(err)
	}
	footprints := adapter.Footprint(context.Background(), call, execute.Text(result))
	if len(footprints) != 1 {
		t.Fatalf("没有记录真实交付的旧字段: %#v", footprints)
	}
	if err := adapter.RecordFields(context.Background(), "user", "agent-canvas", 2, footprints); err != nil {
		t.Fatal(err)
	}
	write := canvasCommandCall(t, "edit ./submap-1/text-1/content.txt 不得覆盖并发值", "")
	if _, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", write,
		&cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true}); err == nil {
		t.Fatal("账本把未交付的并发新值记成已读，允许了覆盖")
	}
}

func TestCanvasFieldWriteIgnoresUnrelatedFieldChange(t *testing.T) {
	s, db := canvasCommandFixture(t)
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	if _, err := cloudAgentReadCanvasCommand(s.repo, "user", state,
		canvasCommandCall(t, "cat ./submap-1/text-1/content.txt", ""), s); err != nil {
		t.Fatal(err)
	}
	if state.CanvasRead == nil || !state.CanvasRead.Partial {
		t.Fatal("字段读取没有建立局部账本")
	}
	doc, _ := canvasCommandReload(t, s)
	canvasCommandTestNode(doc, "submap-1__text-1")["title"] = "其他会话改标题"
	canvasRow, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvasRow, doc); err != nil {
		t.Fatal(err)
	}
	_ = db
	write := canvasCommandCall(t, "edit ./submap-1/text-1/content.txt 新正文", "")
	plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", write,
		&cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true})
	if err != nil {
		t.Fatalf("无关字段变化使正文写入被误拒绝: %v", err)
	}
	node := canvasCommandTestNode(plan.Document, "submap-1__text-1")
	if node["title"] != "其他会话改标题" {
		t.Fatal("字段写入覆盖了其他会话的标题")
	}
}

func TestReplayCanvasSanitizedFieldDoesNotAuthorizeReplacement(t *testing.T) {
	s, db := canvasCommandFixture(t)
	doc, _ := canvasCommandReload(t, s)
	node := map[string]any{"id": "panorama", "type": "panorama", "title": "全景", "metadata": map[string]any{
		"panoramaConfig": map[string]any{"projection": "spherical", "sourceMode": "image", "smartBase": true, "directImageUrl": "private-sentinel"},
	}}
	doc["nodes"] = append(creationMaps(doc["nodes"]), node)
	canvasRow, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvasRow, doc); err != nil {
		t.Fatal(err)
	}
	_ = db
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	result, err := cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, "cat ./panorama/panoramaConfig.json", ""), s)
	if err != nil {
		t.Fatal(err)
	}
	visible, _ := json.Marshal(result)
	if strings.Contains(string(visible), "private-sentinel") {
		t.Fatal("sanitized field leaked private content")
	}
	if state.CanvasRead != nil && state.CanvasRead.TargetFields["panorama"]["panoramaConfig"] != "" {
		t.Fatal("sanitized field granted a stored-value read")
	}
	write := piAgentTestCall("replace", "canvas_apply_ops", `{"ops":[{"type":"update_node","id":"panorama","patch":{"panoramaConfig":{"projection":"spherical","sourceMode":"image","smartBase":false}}}]}`)
	if _, err := prepareCloudAgentCanvasMutation(s.repo, "user", "agent-canvas", write,
		&cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true}); err == nil {
		t.Fatal("sanitized read authorized replacement of undisclosed content")
	}
}

func TestCanvasFilteredReadDoesNotAuthorizeWholeFieldWrite(t *testing.T) {
	for _, command := range []string{"cat ./submap-1/text-1/content.txt | head -n 1", "cat -n ./submap-1/text-1/content.txt", "grep ./submap-1/text-1/content.txt 猫"} {
		t.Run(command, func(t *testing.T) {
			s, _ := canvasCommandFixture(t)
			state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
			if _, err := cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, command, ""), s); err != nil {
				t.Fatal(err)
			}
			write := canvasCommandCall(t, "edit ./submap-1/text-1/content.txt 不应写入", "")
			_, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", write,
				&cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true})
			if err == nil || !strings.Contains(err.Error(), "读") {
				t.Fatalf("片段/带行号读取被当作完整字段授权: %v", err)
			}
		})
	}
}

func TestCanvasStateReadAccountsOnlyDeliveredFields(t *testing.T) {
	for _, tc := range []struct {
		name, args, target string
		long               bool
	}{
		{"catalog", `{"view":"catalog"}`, "submap-1__text-1", false},
		{"omitted node", `{"view":"edit","nodeIds":["submap-1__text-1"]}`, "submap-1__text-2", false},
		{"truncated field", `{"view":"edit","nodeIds":["submap-1__text-1"]}`, "submap-1__text-1", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db := canvasCommandFixture(t)
			if tc.long {
				doc, _ := canvasCommandReload(t, s)
				canvasCommandTestNode(doc, tc.target)["metadata"].(map[string]any)["content"] = strings.Repeat("x", canvasruntime.CloudAgentDetailTextLimit+50)
				canvasRow, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
				if err != nil {
					t.Fatal(err)
				}
				if err := s.repo.UpsertCanvasDocument(canvasRow, doc); err != nil {
					t.Fatal(err)
				}
				_ = db
			}
			currentCanvas, _ := s.repo.CanvasProjectForUser("user", "agent-canvas")
			state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
			read := piAgentTestCall("read", "canvas_get_state", tc.args)
			result, err := cloudAgentReadCanvasState(s.repo, "user", state, read, s)
			if err != nil {
				t.Fatal(err)
			}
			if result.(map[string]any)["canvasRevision"] != currentCanvas.Revision {
				t.Fatalf("读取版本不对应快照: %#v", result)
			}
			write := piAgentTestCall("write", "canvas_apply_ops", `{"ops":[{"type":"update_node","id":"`+tc.target+`","patch":{"content":"不能覆盖"}}]}`)
			if _, err := prepareCloudAgentCanvasMutation(s.repo, "user", "agent-canvas", write,
				&cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true}); err == nil {
				t.Fatal("未交付/截断的字段被记成完整已读")
			}
		})
	}
}
