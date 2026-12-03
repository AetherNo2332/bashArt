package app

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestCloudAgentNodeModelDiscoveryContract(t *testing.T) {
	for _, item := range cloudAgentNodeTypes()["nodes"].([]map[string]any) {
		fields, _ := item["updateFields"].(map[string]any)
		if raw := fields["model"]; raw != nil {
			field := raw.(map[string]any)
			if field["type"] != "string" || field["label"] == nil || !strings.Contains(stringValue(field["description"]), "selectionId") {
				t.Fatalf("%s 的模型合同与写入协议不一致: %+v", item["type"], field)
			}
		}
		if raw := fields["generationSpec"]; raw != nil {
			field := raw.(map[string]any)
			properties, _ := field["properties"].(map[string]any)
			if properties["modelSelection"] != nil || !strings.Contains(stringValue(field["description"]), "同级 model") {
				t.Fatalf("%s 仍披露内部模型写入合同: %+v", item["type"], field)
			}
		}
	}
}

func TestCloudAgentNodeModelUnavailableReadCannotClear(t *testing.T) {
	for _, status := range []string{"logical", "unavailable", "unset"} {
		t.Run(status, func(t *testing.T) {
			s, db, _, doc := agentNodeModelFixture(t)
			node := creationMaps(doc["nodes"])[0]
			meta := cloudAgentNodeMetadata(node)
			spec := meta["generationSpec"].(map[string]any)
			switch status {
			case "logical":
				spec["modelSelection"] = map[string]any{"kind": "logical", "logicalModelId": "logical-keep"}
			case "unavailable":
				if err := db.Model(&model.ChannelModel{}).Where("id = ?", "video-cm").Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			case "unset":
				delete(spec, "modelSelection")
				delete(meta, "model")
			}
			models := &cloudAgentNodeModels{service: s, repo: s.repo, userID: "user"}
			fs, err := newCanvasCommandModelFS("agent-canvas", doc, 1, models)
			if err != nil {
				t.Fatal(err)
			}
			entry, _, err := fs.resolveFieldPath("./video-1/model.txt")
			if err != nil {
				t.Fatal(err)
			}
			info, _ := canvasCommandFieldValue(entry, "modelInfo")
			if info.(map[string]any)["status"] != status {
				t.Fatalf("状态不一致: %+v", info)
			}
			if err := canvasCommandWriteField(entry, "modelInfo", `{}`); err == nil {
				t.Fatal("模型状态文件允许写入")
			}
			text, err := canvasCommandCat(fs, []string{"./video-1/model.txt"}, false)
			if err != nil {
				t.Fatal(err)
			}
			before, _ := json.Marshal(node)
			err = canvasCommandWriteField(entry, "model", text)
			if status == "unset" {
				if text != "" || err != nil {
					t.Fatalf("未选择状态不能显式写空: %q %v", text, err)
				}
			} else {
				if text == "" || err == nil {
					t.Fatalf("不可回写的状态被清空: %q %v", text, err)
				}
				after, _ := json.Marshal(node)
				if string(after) != string(before) {
					t.Fatal("诊断文字写回改变了模型配置")
				}
			}
		})
	}
}

func TestCloudAgentNodeModelPostgresTransaction(t *testing.T) {
	dsn := os.Getenv("CANVAS_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("CANVAS_TEST_POSTGRES_DSN is not configured")
	}
	s, db, _, _ := creationTestServiceOnDatabase(t, platformPostgresDB(t, dsn))
	if err := s.EnsureDefaultUserGroup(); err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChannelModel{ID: "pg-video", ChannelID: "channel", ModelKey: "pg-video", Capability: "video", Enabled: true}).Error; err != nil {
		t.Fatal(err)
	}
	token, err := s.issueCloudAgentSelectionID("user", cloudAgentSelection{ChannelModelID: "pg-video"})
	if err != nil {
		t.Fatal(err)
	}
	// One connection exposes accidental reads through Service.repo while the
	// checkpoint already owns the transaction connection.
	sqlDB, _ := db.DB()
	sqlDB.SetMaxOpenConns(1)
	rollback := errors.New("rollback admission probe")
	for _, change := range []string{"none", "disable", "revoke"} {
		t.Run(change, func(t *testing.T) {
			err := db.Transaction(func(tx *gorm.DB) error {
				switch change {
				case "disable":
					if err := tx.Model(&model.ChannelModel{}).Where("id = ?", "pg-video").Update("enabled", false).Error; err != nil {
						return err
					}
				case "revoke":
					if err := tx.Model(&model.UserGroup{}).Where("code = ?", model.DefaultUserGroupCode).Update("all_channels", false).Error; err != nil {
						return err
					}
				}
				models := &cloudAgentNodeModels{service: s, repo: repository.New(tx), userID: "user"}
				d, _ := cloudAgentNodeCapabilityForType("video")
				node := map[string]any{"id": "pg-node", "type": "video", "metadata": d.Metadata("draft")}
				before, _ := json.Marshal(node)
				err := applyCloudAgentNodePatch(node, d, map[string]any{"model": token}, models)
				if change == "none" {
					if err != nil {
						t.Fatal(err)
					}
					projected, err := models.project(node)
					if err != nil || cloudAgentNodeMetadata(projected)["model"] != token {
						t.Fatalf("PG 事务中不能回读模型: %+v %v", projected, err)
					}
				} else {
					if err == nil {
						t.Fatal("事务内模型状态变化仍被接受")
					}
					after, _ := json.Marshal(node)
					if string(after) != string(before) {
						t.Fatal("事务准入失败修改了节点")
					}
				}
				return rollback
			})
			if !errors.Is(err, rollback) {
				t.Fatal(err)
			}
		})
	}
}
