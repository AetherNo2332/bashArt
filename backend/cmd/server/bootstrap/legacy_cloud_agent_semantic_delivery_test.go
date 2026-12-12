package bootstrap

import (
	"encoding/json"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
)

func TestReplaySizeFieldWriteKeepsCanonicalGenerationContract(t *testing.T) {
	s, _, _, _ := agentNodeModelFixture(t)
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	if _, err := cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, "cat ./video-1/size.txt", ""), s); err != nil {
		t.Fatal(err)
	}
	models := newCloudAgentNodeModels(s, s.repo, "user")
	plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", canvasCommandCall(t, "edit ./video-1/size.txt 9:16", ""), &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true, Models: models})
	if err != nil {
		t.Fatal(err)
	}
	meta := cloudAgentNodeMetadata(creationMaps(plan.Document["nodes"])[0])
	spec := meta["generationSettings"].(map[string]any)
	options := spec["options"].(map[string]any)
	// 编辑地址仍是扁平键，但它只把值送进合同；节点不再持久化这份镜像。
	if _, flat := meta["size"]; flat {
		t.Fatalf("size must not come back as a flat node field: %+v", meta)
	}
	if options["size"] != "9:16" || options["ratio"] != nil {
		t.Fatalf("size option diverged: %+v", spec)
	}
}

func TestReplayParamsReadWritePreservesHiddenValues(t *testing.T) {
	for _, channel := range []string{"command", "ops", "clear-command", "clear-ops", "stale-hidden-command", "stale-hidden-ops"} {
		t.Run(channel, func(t *testing.T) {
			s, db, _, _ := agentNodeModelFixture(t)
			profile := DefaultModelCapabilityConfigForModel("openai-image", "image-test")
			profile.Image.TransparentBackground.Supported = true
			if err := db.Create(&model.ChannelModel{ID: "image-semantic", ChannelID: "channel", ModelKey: "image-semantic", Capability: "image", Protocol: "openai-image", Enabled: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}).Error; err != nil {
				t.Fatal(err)
			}
			doc, _ := canvasCommandReload(t, s)
			node := creationMaps(doc["nodes"])[0]
			node["type"] = "image"
			meta := cloudAgentNodeMetadata(node)
			meta["model"] = "channel::image-semantic"
			meta["imageParameters"] = `{"transparentBackground":false,"outputFormat":"png"}`
			spec := meta["generationSettings"].(map[string]any)
			spec["mode"] = "image"
			spec["modelSelection"] = map[string]any{"kind": "channel", "channelId": "channel", "modelKey": "image-semantic"}
			spec["options"] = map[string]any{"imageParameters": meta["imageParameters"]}
			canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
				t.Fatal(err)
			}
			state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
			read, err := cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, "cat ./video-1/params.json", ""), s)
			if err != nil {
				t.Fatal(err)
			}
			visible, _ := json.Marshal(read)
			if strings.Contains(string(visible), "outputFormat") || !strings.Contains(string(visible), "transparentBackground") {
				t.Fatalf("unsafe or empty params projection: %s", visible)
			}
			stale := strings.HasPrefix(channel, "stale-hidden")
			clear := strings.HasPrefix(channel, "clear")
			if stale {
				// The visible field stays identical while a service-owned value
				// changes. Replacement must detect that full stored dependency.
				spec["options"].(map[string]any)["imageParameters"] = `{"transparentBackground":false,"outputFormat":"webp"}`
				if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
					t.Fatal(err)
				}
			}
			models := newCloudAgentNodeModels(s, s.repo, "user")
			context := &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true, Models: models}
			var planned map[string]any
			value := `{"transparentBackground":true}`
			if clear {
				value = `{}`
			}
			if strings.HasSuffix(channel, "command") {
				plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", canvasCommandCall(t, `edit ./video-1/params.json '`+value+`'`, ""), context)
				if stale {
					if err == nil {
						t.Fatal("concurrent hidden parameter change was ignored")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				planned = plan.Document
			} else {
				plan, err := prepareCloudAgentCanvasMutation(s.repo, "user", "agent-canvas", piAgentTestCall("params", "canvas_apply_ops", `{"ops":[{"type":"update_node","id":"video-1","patch":{"params":`+value+`}}]}`), context)
				if stale {
					if err == nil {
						t.Fatal("concurrent hidden parameter change was ignored")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				planned = plan.Document
			}
			parameters, _ := canvasruntime.ReadCanvasNodeRawImageParameters(creationMaps(planned["nodes"])[0])
			wantVisible := any(true)
			if clear {
				wantVisible = nil
			}
			if parameters["outputFormat"] != "png" || parameters["transparentBackground"] != wantVisible {
				t.Fatalf("params lost hidden values or did not replace visible values: %+v", parameters)
			}
		})
	}
}

func TestReplayHiddenExtensionDoesNotAuthorizeWholeNodeOperation(t *testing.T) {
	s, _ := canvasCommandFixture(t)
	doc, _ := canvasCommandReload(t, s)
	node := canvasCommandTestNode(doc, "submap-1__text-1")
	cloudAgentNodeMetadata(node)["unseenExtension"] = "private-author-data"
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
		t.Fatal(err)
	}
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	if _, err := cloudAgentReadCanvasState(s.repo, "user", state, piAgentTestCall("read", "canvas_get_state", `{"view":"edit","nodeIds":["submap-1__text-1"],"connections":"incident"}`), s); err != nil {
		t.Fatal(err)
	}
	if state.CanvasRead.Targets["submap-1__text-1"] != "" {
		t.Fatal("unseen extension authorized whole-node operation")
	}
	_, err = canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", canvasCommandCall(t, "rm ./submap-1/text-1/", ""), &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true})
	if err == nil {
		t.Fatal("whole-node delete accepted unseen extension")
	}
}

func TestReplaySizeReadRejectsCanonicalChanges(t *testing.T) {
	for _, change := range []string{"size", "modelSelection", "imageResolution"} {
		t.Run(change, func(t *testing.T) {
			s, _, _, doc := agentNodeModelFixture(t)
			state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
			if _, err := cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, "cat ./video-1/size.txt", ""), s); err != nil {
				t.Fatal(err)
			}
			spec := cloudAgentNodeMetadata(creationMaps(doc["nodes"])[0])["generationSettings"].(map[string]any)
			if change == "modelSelection" {
				spec["modelSelection"].(map[string]any)["modelKey"] = "concurrent-model"
			} else {
				spec["options"].(map[string]any)[change] = "16:9"
			}
			canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
				t.Fatal(err)
			}
			models := newCloudAgentNodeModels(s, s.repo, "user")
			_, err = canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", canvasCommandCall(t, "edit ./video-1/size.txt 9:16", ""), &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true, Models: models})
			if err == nil {
				t.Fatal("canonical value changed after read but replacement was allowed")
			}
		})
	}
}

func TestReplayUnknownPixelsDoNotAuthorizeEmptySizeRead(t *testing.T) {
	for _, reader := range []string{"command", "state"} {
		t.Run(reader, func(t *testing.T) {
			s, _, _, doc := agentNodeModelFixture(t)
			node := creationMaps(doc["nodes"])[0]
			node["type"] = "image"
			meta := cloudAgentNodeMetadata(node)
			delete(meta, "size")
			spec := meta["generationSettings"].(map[string]any)
			spec["mode"] = "image"
			spec["options"].(map[string]any)["size"] = "1234x5678"
			canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
				t.Fatal(err)
			}
			state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
			if reader == "command" {
				_, err = cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, "cat ./video-1/size.txt", ""), s)
			} else {
				_, err = cloudAgentReadCanvasState(s.repo, "user", state, piAgentTestCall("read", "canvas_get_state", `{"view":"edit","nodeIds":["video-1"]}`), s)
			}
			if err != nil {
				t.Fatal(err)
			}
			if state.CanvasRead != nil && state.CanvasRead.TargetFields["video-1"]["size"] != "" {
				t.Fatal("unresolved canonical pixels were accounted as delivered empty intent")
			}
		})
	}
}

func TestReplayMalformedSizeDoesNotAuthorizeEmptyRead(t *testing.T) {
	for _, reader := range []string{"command", "state"} {
		for _, size := range []any{1234, nil, map[string]any{"width": 1234}} {
			t.Run(reader+"/"+string(mustJSON(size)), func(t *testing.T) {
				s, _, _, doc := agentNodeModelFixture(t)
				node := creationMaps(doc["nodes"])[0]
				meta := cloudAgentNodeMetadata(node)
				delete(meta, "size")
				spec := meta["generationSettings"].(map[string]any)
				spec["options"].(map[string]any)["size"] = size
				canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
				if err != nil {
					t.Fatal(err)
				}
				if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
					t.Fatal(err)
				}
				state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
				if reader == "command" {
					_, err = cloudAgentReadCanvasCommand(s.repo, "user", state, canvasCommandCall(t, "cat ./video-1/size.txt", ""), s)
				} else {
					_, err = cloudAgentReadCanvasState(s.repo, "user", state, piAgentTestCall("read", "canvas_get_state", `{"view":"edit","nodeIds":["video-1"]}`), s)
				}
				if err != nil {
					t.Fatal(err)
				}
				if state.CanvasRead != nil && state.CanvasRead.TargetFields["video-1"]["size"] != "" {
					t.Fatal("malformed stored size granted a read of empty intent")
				}
			})
		}
	}
}

func TestReplayCompleteIDReadAllowsCreationWithoutWholeNodeRead(t *testing.T) {
	for _, empty := range []bool{false, true} {
		t.Run(map[bool]string{true: "empty-canvas", false: "hidden-author-field"}[empty], func(t *testing.T) {
			s, _, _, doc := agentNodeModelFixture(t)
			if empty {
				doc["nodes"] = []any{}
			} else {
				cloudAgentNodeMetadata(creationMaps(doc["nodes"])[0])["privateExtension"] = "unseen"
			}
			canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
			if err != nil {
				t.Fatal(err)
			}
			if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
				t.Fatal(err)
			}
			state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
			if _, err := cloudAgentReadCanvasState(s.repo, "user", state, piAgentTestCall("read", "canvas_get_state", `{"view":"edit","connections":"incident"}`), s); err != nil {
				t.Fatal(err)
			}
			if state.CanvasRead == nil || state.CanvasRead.Globals[canvasruntime.CloudAgentReadSetGlobalIDUniqueness] == "" {
				t.Fatal("complete ID list was not accounted independently of authored content")
			}
			if !empty && state.CanvasRead.Targets["video-1"] != "" {
				t.Fatal("hidden content granted whole-node access")
			}
			call := piAgentTestCall("create", "canvas_apply_ops", `{"ops":[{"type":"add_node","id":"new-node","nodeType":"text","content":"new content"}]}`)
			if _, err := prepareCloudAgentCanvasMutation(s.repo, "user", "agent-canvas", call, &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Ledger: state.CanvasRead, RequireRead: true}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func replayImageTransitionFixture(t *testing.T) (*Host, *gorm.DB, map[string]any, string) {
	t.Helper()
	s, db, _, doc := agentNodeModelFixture(t)
	node := creationMaps(doc["nodes"])[0]
	node["type"] = "image"
	meta := cloudAgentNodeMetadata(node)
	for _, key := range []string{"old-image", "next-image"} {
		profile := DefaultModelCapabilityConfigForModel("openai-image", key)
		profile.Image.TransparentBackground.Supported = key == "old-image"
		if err := db.Create(&model.ChannelModel{ID: key, ChannelID: "channel", ModelKey: key, Capability: "image", Protocol: "openai-image", Enabled: true, CapabilityConfigJSON: mustEncodeModelCapabilityConfig(t, profile)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	meta["model"] = "channel::old-image"
	meta["imageParameters"] = `{"transparentBackground":false,"outputFormat":"png"}`
	spec := meta["generationSettings"].(map[string]any)
	spec["mode"] = "image"
	spec["modelSelection"] = map[string]any{"kind": "channel", "channelId": "channel", "modelKey": "old-image"}
	spec["options"] = map[string]any{"imageParameters": meta["imageParameters"]}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
		t.Fatal(err)
	}
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "next-image"})
	if err != nil {
		t.Fatal(err)
	}
	return s, db, doc, token
}

func TestReplayModelSwitchUsesSameParameterPolicyAcrossWriteChannels(t *testing.T) {
	for _, channel := range []string{"command", "ops"} {
		t.Run(channel, func(t *testing.T) {
			s, _, _, token := replayImageTransitionFixture(t)
			context := &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Models: newCloudAgentNodeModels(s, s.repo, "user")}
			var doc map[string]any
			if channel == "command" {
				plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", canvasCommandCall(t, "edit ./video-1/model.txt "+token, ""), context)
				if err != nil {
					t.Fatal(err)
				}
				doc = plan.Document
			} else {
				raw, _ := json.Marshal(map[string]any{"ops": []any{
					map[string]any{"type": "update_node", "id": "video-1", "patch": map[string]any{"params": map[string]any{"transparentBackground": true}}},
					map[string]any{"type": "update_node", "id": "video-1", "patch": map[string]any{"model": token}},
				}})
				plan, err := prepareCloudAgentCanvasMutation(s.repo, "user", "agent-canvas", piAgentTestCall("switch", "canvas_apply_ops", string(raw)), context)
				if err != nil {
					t.Fatal(err)
				}
				doc = plan.Document
			}
			node := creationMaps(doc["nodes"])[0]
			parameters, err := canvasruntime.ReadCanvasNodeRawImageParameters(node)
			if err != nil {
				t.Fatal(err)
			}
			if len(parameters) != 0 {
				t.Fatalf("old-model parameter layer survived switch: %+v", parameters)
			}
		})
	}
}
