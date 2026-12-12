package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCloudAgentNodeModelRoundTrip(t *testing.T) {
	s, _, _ := agentMediaFixture(t)
	result, err := s.cloudAgentQueryModels("user", "agent-canvas", `{"mode":"video"}`)
	if err != nil {
		t.Fatal(err)
	}
	catalog := result.(*cloudAgentModelQueryResult)
	if len(catalog.Models) != 1 {
		t.Fatalf("查询没有返回可用视频模型: %+v", catalog)
	}
	token := catalog.Models[0].SelectionID
	doc := map[string]any{
		"id": "agent-canvas", "referenceFieldsVersion": 1,
		"nodes": []any{map[string]any{
			"id": "video-1", "type": "video", "title": "镜头",
			"metadata": map[string]any{"composerContent": "窗边的猫"},
		}}, "connections": []any{},
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
		t.Fatal(err)
	}
	args, _ := json.Marshal(map[string]any{
		"ops": []any{map[string]any{"type": "update_node", "id": "video-1", "patch": map[string]any{"model": token}}},
	})
	call := cloudAgentCall{ID: "select-node-model"}
	call.Function.Name, call.Function.Arguments = "canvas_apply_ops", string(args)
	models := newCloudAgentNodeModels(s, s.repo, "user")
	plan, err := prepareCloudAgentCanvasMutation(s.repo, "user", "agent-canvas", call, &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Models: models})
	if err != nil {
		t.Fatal(err)
	}
	node := creationMaps(plan.Document["nodes"])[0]
	meta, _ := node["metadata"].(map[string]any)
	if meta["model"] != "channel::seedance-test" {
		t.Fatalf("句柄没有转换成持久化模型选择: %+v", meta)
	}
	encoded, _ := json.Marshal(plan.Document)
	if strings.Contains(string(encoded), token) {
		t.Fatal("用户绑定句柄不应进入共享文档")
	}
	fs, err := canvasruntime.NewCanvasCommandModelFS("agent-canvas", plan.Document, 1, models)
	if err != nil {
		t.Fatal(err)
	}
	value, err := canvasruntime.CanvasCommandCat(fs, []string{"./video-1/model.txt"}, false)
	if err != nil || value != token {
		t.Fatalf("回读值不是可写回的 selectionId: %q %v", value, err)
	}
	entry, _, _ := fs.ResolveFieldPath("./video-1/model.txt")
	if err := canvasruntime.CanvasCommandWriteField(entry, "model", value); err != nil {
		t.Fatalf("读回的模型不能原样写回: %v", err)
	}
}

func agentNodeModelFixture(t *testing.T) (*Host, *gorm.DB, string, map[string]any) {
	t.Helper()
	s, db, _ := agentMediaFixture(t)
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "video-cm"})
	if err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"id": "agent-canvas", "referenceFieldsVersion": 1,
		"nodes": []any{map[string]any{
			"id": "video-1", "type": "video", "title": "镜头",
			"metadata": map[string]any{
				"composerContent": "窗边的猫", "model": "channel::seedance-test",
				"generationSettings": map[string]any{
					"version": 1, "mode": "video", "prompt": "窗边的猫",
					"modelSelection": map[string]any{"kind": "channel", "channelId": "channel", "modelKey": "seedance-test"},
					"options":        map[string]any{}, "referenceBindings": []any{}, "textInputMode": "prompt-only",
				},
			},
		}}, "connections": []any{},
	}
	canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
		t.Fatal(err)
	}
	return s, db, token, doc
}

func TestCloudAgentNodeModelCommandWritesAndClear(t *testing.T) {
	for _, command := range []string{
		"edit ./video-1/model.txt %s",
		"cat > ./video-1/model.txt <<'EOF'\n%s\nEOF",
		"sed -i 's/%old/%s/' ./video-1/model.txt",
	} {
		t.Run(command, func(t *testing.T) {
			s, db, oldToken, doc := agentNodeModelFixture(t)
			record, err := s.repo.ChannelModel("video-cm")
			if err != nil {
				t.Fatal(err)
			}
			record.ID, record.ModelKey = "video-cm-next", "seedance-next"
			if err := db.Create(record).Error; err != nil {
				t.Fatal(err)
			}
			token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: record.ID})
			if err != nil {
				t.Fatal(err)
			}
			models := newCloudAgentNodeModels(s, s.repo, "user")
			text := strings.ReplaceAll(strings.ReplaceAll(command, "%old", oldToken), "%s", token)
			call := canvasCommandCall(t, text, canvasruntime.CloudAgentCanvasHash(doc))
			before := canvasPayloadJSON(t, s)
			plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", call, &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Models: models})
			if err != nil {
				t.Fatal(err)
			}
			if canvasPayloadJSON(t, s) != before {
				t.Fatal("预览写入了画布")
			}
			meta := cloudAgentNodeMetadata(creationMaps(plan.Document["nodes"])[0])
			if meta["model"] != "channel::seedance-next" {
				t.Fatalf("命令没有切换到新的模型: %+v", meta)
			}
			clear := canvasCommandCall(t, "edit ./video-1/model.txt", canvasruntime.CloudAgentCanvasHash(doc))
			cleared, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(s.repo, "user", "agent-canvas", clear, &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Models: models})
			if err != nil {
				t.Fatal(err)
			}
			meta = cloudAgentNodeMetadata(creationMaps(cleared.Document["nodes"])[0])
			spec, _ := meta["generationSettings"].(map[string]any)
			if meta["model"] != nil || spec["modelSelection"] != nil {
				t.Fatalf("显式清空被镜像恢复: %+v", meta)
			}
		})
	}
}

func TestCloudAgentNodeModelRejectsInvalidSelectionAtomically(t *testing.T) {
	s, _, token, doc := agentNodeModelFixture(t)
	node := creationMaps(doc["nodes"])[0]
	d, _ := cloudAgentNodeCapabilityForNode(node)
	before, _ := json.Marshal(node)
	for name, value := range map[string]any{
		"invalid": "not-a-token", "legacy": "channel::seedance-test",
		"forged": token + "x", "null": nil, "whitespace": " ",
	} {
		t.Run(name, func(t *testing.T) {
			models := newCloudAgentNodeModels(s, s.repo, "user")
			if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"title": "不得保留", "model": value}, models); err == nil {
				t.Fatal("非法模型被接受")
			}
			after, _ := json.Marshal(node)
			if string(before) != string(after) {
				t.Fatal("拒绝写入后节点被修改")
			}
		})
	}
	other := newCloudAgentNodeModels(s, s.repo, "other")
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"model": token}, other); err == nil {
		t.Fatal("跨用户句柄被接受")
	}
	image, _ := cloudAgentNodeCapabilityForType("image")
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, image, map[string]any{"model": token}, newCloudAgentNodeModels(s, s.repo, "user")); err == nil {
		t.Fatal("视频模型被写到图片节点")
	}
}

func TestCloudAgentNodeModelGenerationSettingsBoundary(t *testing.T) {
	s, _, token, doc := agentNodeModelFixture(t)
	models := newCloudAgentNodeModels(s, s.repo, "user")
	node := creationMaps(doc["nodes"])[0]
	d, _ := cloudAgentNodeCapabilityForNode(node)
	meta := cloudAgentNodeMetadata(node)
	stored := meta["generationSettings"].(map[string]any)
	stored["modelSelection"] = map[string]any{"kind": "logical", "logicalModelId": "keep-logical"}
	delete(meta, "model")
	meta["logicalModelId"] = "keep-logical"
	projected, err := models.Project(node)
	if err != nil {
		t.Fatal(err)
	}
	view := cloudAgentNodeMetadata(projected)
	if view["modelInfo"].(map[string]any)["status"] != "logical" || view["model"] != nil {
		t.Fatalf("逻辑模型被静默转换: %+v", view)
	}
	spec := view["generationSettings"].(map[string]any)
	if spec["modelSelection"] != nil {
		t.Fatal("读取泄露了内部模型身份")
	}
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"generationSettings": spec}, models); err != nil {
		t.Fatal(err)
	}
	preserved := cloudAgentNodeMetadata(node)["generationSettings"].(map[string]any)["modelSelection"].(map[string]any)
	if preserved["logicalModelId"] != "keep-logical" {
		t.Fatal("参数编辑改变了逻辑模型")
	}
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"generationSettings": stored}, models); err == nil {
		t.Fatal("嵌套模型身份绕过了句柄准入")
	}
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"generationSettings": spec, "model": token}, models); err != nil {
		t.Fatal(err)
	}
	if cloudAgentNodeMetadata(node)["model"] != "channel::seedance-test" || cloudAgentNodeMetadata(node)["logicalModelId"] != nil {
		t.Fatal("显式换模未替换旧逻辑模型")
	}
}

func TestCloudAgentNodeModelReadProjectionAndLivePermission(t *testing.T) {
	s, db, token, doc := agentNodeModelFixture(t)
	state := &cloudAgentRuntime{Request: CloudAgentRequest{CanvasID: "agent-canvas"}}
	call := cloudAgentCall{ID: "read-node-model"}
	call.Function.Name, call.Function.Arguments = "canvas_get_state", `{"view":"edit","nodeIds":["video-1"]}`
	result, err := cloudAgentReadToolCached(s.repo, "user", state, call, s)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(result)
	if !strings.Contains(string(raw), token) || strings.Contains(string(raw), "seedance-test") || strings.Contains(string(raw), `"modelSelection"`) {
		t.Fatalf("模型投影没有统一身份: %s", raw)
	}
	if result.(map[string]any)["snapshotHash"] != canvasruntime.CloudAgentCanvasHash(doc) {
		t.Fatal("用户态模型投影改变了快照")
	}
	if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	result, err = cloudAgentReadToolCached(s.repo, "user", state, call, s)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(result)
	if strings.Contains(string(raw), token) || !strings.Contains(string(raw), "unavailable") {
		t.Fatalf("停用后复用了旧模型读取缓存: %s", raw)
	}
}

func TestCloudAgentNodeModelTransactionAdmission(t *testing.T) {
	s, db, token, doc := agentNodeModelFixture(t)
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
			return err
		}
		repo := repository.New(tx)
		models := newCloudAgentNodeModels(s, repo, "user")
		node := creationMaps(doc["nodes"])[0]
		d, _ := cloudAgentNodeCapabilityForNode(node)
		if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"model": token}, models); err == nil {
			t.Fatal("准入未读取事务内停用状态")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCloudAgentNodeModelApprovalRecovery(t *testing.T) {
	for _, command := range []bool{false, true} {
		for _, change := range []string{"none", "disable", "revoke", "recreate"} {
			name := change
			if command {
				name += "/command"
			} else {
				name += "/ops"
			}
			t.Run(name, func(t *testing.T) {
				s, db, token, doc := agentNodeModelFixture(t)
				// Start with no explicit selection so a successful execution
				// necessarily changes the document.
				meta := cloudAgentNodeMetadata(creationMaps(doc["nodes"])[0])
				delete(meta, "model")
				delete(meta["generationSettings"].(map[string]any), "modelSelection")
				canvas, err := s.repo.CanvasProjectForUser("user", "agent-canvas")
				if err != nil {
					t.Fatal(err)
				}
				if err := s.repo.UpsertCanvasDocument(canvas, doc); err != nil {
					t.Fatal(err)
				}
				call := canvasCommandCall(t, "edit ./video-1/model.txt "+token, canvasruntime.CloudAgentCanvasHash(doc))
				if !command {
					call.Function.Name = "canvas_apply_ops"
					args, _ := json.Marshal(map[string]any{
						"ops": []any{map[string]any{"type": "update_node", "id": "video-1", "patch": map[string]any{"model": token}}},
					})
					call.Function.Arguments = string(args)
				}
				req := agentTestRequest()
				req.PermissionMode = "request_approval"
				root, err := s.CreateCloudAgentRun(context.Background(), "user", req, "")
				if err != nil {
					t.Fatal(err)
				}
				run, state := agentStagePiOutputForTest(t, s, db, root.ID, "", []cloudAgentCall{call})
				read := cloudAgentCall{ID: "read-model-before-approval"}
				read.Function.Name, read.Function.Arguments = "canvas_get_state", `{"nodeIds":["video-1"],"view":"edit"}`
				if _, err := cloudAgentReadTool(s.repo, "user", &state, read, s); err != nil {
					t.Fatal(err)
				}
				counts := cloudAgentRevocationCounts(t, db)
				before := canvasPayloadJSON(t, s)
				if err := s.executeCloudAgentToolCall(run, &state); err != nil {
					t.Fatal(err)
				}
				run, state = agentMediaBatchState(t, s, run.ID)
				if state.Approval == nil || run.Status != "waiting_approval" {
					t.Logf("审批前工具回执: %s", cloudAgentToolMessageForTest(t, state, call.ID))
					t.Fatalf("没有进入模型配置审批: %s %+v", run.Status, state.Approval)
				}
				if !strings.Contains(state.Approval.Call.Function.Arguments, token) {
					t.Fatal("审批调用丢失原始签名句柄")
				}
				preview, _ := json.Marshal(state.Approval.Preview)
				if !strings.Contains(string(preview), "视频测试") {
					t.Fatalf("审批没有说明选择的模型: %s", preview)
				}
				if command {
					if err := s.DecideCloudAgentOpApproval("user", run.ID, state.Approval.ID, "op-1", "approve", ""); err != nil {
						t.Fatal(err)
					}
				}
				if err := s.DecideCloudAgentApproval("user", run.ID, state.Approval.ID, "approve", "", nil); err != nil {
					t.Fatal(err)
				}
				switch change {
				case "disable":
					if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
						t.Fatal(err)
					}
				case "revoke":
					if err := db.Model(&model.UserGroup{}).Where("code = ?", model.DefaultUserGroupCode).Update("all_channels", false).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Where("1 = 1").Delete(&model.UserGroupChannel{}).Error; err != nil {
						t.Fatal(err)
					}
				case "recreate":
					record, err := s.repo.ChannelModel("video-cm")
					if err != nil {
						t.Fatal(err)
					}
					if err := db.Delete(record).Error; err != nil {
						t.Fatal(err)
					}
					record.ID = "video-cm-recreated"
					record.DeletedAt = gorm.DeletedAt{}
					if err := db.Create(record).Error; err != nil {
						t.Fatal(err)
					}
				}
				restarted := New(s.repo, s.dataDir)
				prepareAgentTestHost(t, restarted)
				restarted.mediaBatchClosed = true
				run, state = agentMediaBatchState(t, restarted, run.ID)
				if err := restarted.executeCloudAgentToolCall(run, &state); err != nil {
					t.Fatal(err)
				}
				after := canvasPayloadJSON(t, restarted)
				if change == "none" {
					if after == before || !strings.Contains(after, "seedance-test") || strings.Contains(after, token) {
						t.Fatalf("审批恢复未保存内部模型合同: %s", after)
					}
				} else if after != before {
					t.Fatalf("模型准入失效后画布仍被写入: %s", after)
				}
				if actual := cloudAgentRevocationCounts(t, db); actual != counts {
					t.Fatalf("节点配置审批创建了任务或费用: before=%+v after=%+v", counts, actual)
				}
			})
		}
	}
}

func TestCloudAgentNodeModelCommandBatchRollback(t *testing.T) {
	s, _, token, doc := agentNodeModelFixture(t)
	call := canvasCommandCall(t, "edit ./video-1/title.txt 不应保存; edit ./video-1/model.txt "+token+"x", canvasruntime.CloudAgentCanvasHash(doc))
	before := canvasPayloadJSON(t, s)
	models := newCloudAgentNodeModels(s, s.repo, "user")
	policy, _ := s.Platform().RuntimePolicy()
	if _, err := canvasruntime.ApplyCloudAgentCanvasCommandWithContext(s.repo, "user", "agent-canvas", call, canvasDocumentWriter{policy: policy, service: s}, &cloudAgentCanvasWriteContext{NewFieldProjection: (&canvasCommandAdapter{service: s}).receiptProjection, Models: models}); err == nil {
		t.Fatal("批量写入接受了伪造句柄")
	}
	if canvasPayloadJSON(t, s) != before {
		t.Fatal("后续模型失败时前序命令被保存")
	}
}

func TestCloudAgentNodeModelConfigMode(t *testing.T) {
	s, _, token, _ := agentNodeModelFixture(t)
	models := newCloudAgentNodeModels(s, s.repo, "user")
	d, _ := cloudAgentNodeCapabilityForType("config")
	node := map[string]any{"id": "config-1", "type": "config", "metadata": d.Metadata("draft")}
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"generationMode": "video", "model": token}, models); err != nil {
		t.Fatal(err)
	}
	projected, err := models.Project(node)
	if err != nil || cloudAgentNodeMetadata(projected)["model"] != token {
		t.Fatalf("动态模式的配置节点没有模型读写闭环: %+v %v", projected, err)
	}
	before, _ := json.Marshal(node)
	if err := canvasruntime.ApplyCloudAgentNodePatch(node, d, map[string]any{"generationMode": "image", "model": token}, models); err == nil {
		t.Fatal("配置节点接受了与新生成模式冲突的模型")
	}
	after, _ := json.Marshal(node)
	if string(before) != string(after) {
		t.Fatal("模式与模型冲突时修改了节点")
	}
}

func TestCloudAgentNodeModelOpsBatchRollback(t *testing.T) {
	s, _, token, _ := agentNodeModelFixture(t)
	args, _ := json.Marshal(map[string]any{
		"ops": []any{
			map[string]any{"type": "update_node", "id": "video-1", "patch": map[string]any{"title": "不得保存"}},
			map[string]any{"type": "update_node", "id": "video-1", "patch": map[string]any{"model": token + "x"}},
		},
	})
	call := cloudAgentCall{ID: "model-ops-rollback"}
	call.Function.Name, call.Function.Arguments = "canvas_apply_ops", string(args)
	before := canvasPayloadJSON(t, s)
	policy, _ := s.Platform().RuntimePolicy()
	models := newCloudAgentNodeModels(s, s.repo, "user")
	if _, err := applyCloudAgentCanvasWithModels(s, s.repo, "user", "agent-canvas", call, policy, models); err == nil {
		t.Fatal("批次接受了伪造模型选择")
	}
	if canvasPayloadJSON(t, s) != before {
		t.Fatal("后续模型失败时前序操作被保存")
	}
}
