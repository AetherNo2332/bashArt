package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

func TestShortplayAdmissionRawRestoresOriginalNumericTypes(t *testing.T) {
	svc, db := newShortplayControlFixture(t)
	seedShortplayControlOwner(t, db, "user-a", "sp-raw")
	calls := 0
	svc.SetShortplayTaskHook(func(userID string, req CreateTaskRequest) (*model.Task, error) {
		calls++
		metadata := req.Input["metadata"].(map[string]any)
		options := req.Input["textOptions"].(map[string]any)
		references := req.Input["referenceImages"].([]any)
		reference := references[0].(map[string]any)
		if value, ok := metadata["assetId"].(int); !ok || value != 7 {
			t.Fatalf("assetId = %T(%v)", metadata["assetId"], metadata["assetId"])
		}
		if value, ok := options["maxOutputTokens"].(int); !ok || value != 8192 {
			t.Fatalf("maxOutputTokens = %T(%v)", options["maxOutputTokens"], options["maxOutputTokens"])
		}
		if value, ok := reference["bytes"].(int64); !ok || value != int64(9007199254740993) {
			t.Fatalf("bytes = %T(%v)", reference["bytes"], reference["bytes"])
		}
		if value, ok := reference["width"].(int); !ok || value != 0 {
			t.Fatalf("width = %T(%v)", reference["width"], reference["width"])
		}
		if reference["height"] != nil || references[1] != nil {
			t.Fatalf("null changed: %#v", references)
		}
		if req.Input["config"].(map[string]any)["count"] != "1" {
			t.Fatalf("count changed: %#v", req.Input)
		}
		encoded, err := json.Marshal(req.Input)
		if err != nil || !bytes.Contains(encoded, []byte(`"bytes":9007199254740993`)) {
			t.Fatalf("input = %s, %v", encoded, err)
		}
		row := &model.Task{ID: "task-raw", UserID: userID, Type: req.Type, InputJSON: string(encoded)}
		return row, db.Create(row).Error
	})
	effects := 0
	_, err := (shortplayTestRuntime{service: svc}).Submit("user-a", "sp-raw", shortplay.TaskRequest{Type: "canvas_image", Input: json.RawMessage(`{"metadata":{"assetId":7},"textOptions":{"maxOutputTokens":8192},"referenceImages":[{"bytes":9007199254740993,"width":0,"height":null},null],"config":{"count":"1"}}`)}, func(tx shortplay.SubmissionTx, row *model.Task) error {
		if tx == nil || row == nil {
			t.Fatal("missing creation transaction")
		}
		effects++
		return nil
	})
	if err != nil || calls != 1 || effects != 1 {
		t.Fatalf("submit = %v, calls=%d effects=%d", err, calls, effects)
	}
	if _, err := svc.repo.TaskControlBindingForTask("task-raw"); err != nil {
		t.Fatalf("binding = %v", err)
	}
}

func TestShortplayRawInvalidNumericFailsBeforeAdmission(t *testing.T) {
	svc, _ := newShortplayControlFixture(t)
	calls := 0
	svc.SetShortplayTaskHook(func(string, CreateTaskRequest) (*model.Task, error) { calls++; return nil, nil })
	for _, raw := range []string{
		`{"input":{"metadata":{"assetId":1.5}}}`,
		`{"input":{"referenceImages":[{"bytes":9223372036854775808}]}}`,
	} {
		_, err := svc.CreateTaskWithCommit("user-a", json.RawMessage(raw), func(shortplayadapter.CreationTxPort, *model.Task) error {
			t.Fatal("invalid input reached effect")
			return nil
		})
		if err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	if calls != 0 {
		t.Fatalf("invalid input reached admission %d times", calls)
	}
}

func TestShortplayAgentCheckpointRollsBackAssetAndCanvas(t *testing.T) {
	svc, db := newShortplayWorkflowService(t)
	seedShortplay(t, db, "owner", "p-rollback", "sp-rollback")
	seedShortplayCanvas(t, db, "owner", "p-rollback", "sp-rollback-c1", []map[string]any{storyInputNode()})
	before := canvasPayload(t, db, "sp-rollback-c1")
	call := cloudAgentCall{ID: "create-rollback"}
	call.Function.Name = "shortplay_asset"
	call.Function.Arguments = `{"action":"create","kind":"character","name":"回滚角色"}`
	rollback := errors.New("checkpoint rejected")
	err := svc.repo.Transaction(func(tx *repository.Repository) error {
		port, err := agentBusinessRead(svc, tx)
		if err != nil {
			return err
		}
		if _, err := applyCloudAgentShortplayAsset(port, "owner", "sp-rollback-c1", call); err != nil {
			return err
		}
		_, _, doc, err := tx.CanvasDocumentMap("owner", "sp-rollback-c1")
		if err != nil {
			return err
		}
		cards := 0
		for _, node := range creationMaps(doc["nodes"]) {
			if stringValue(node["type"]) == shortplay.AssetNodeType {
				cards++
			}
		}
		if cards != 1 {
			t.Fatalf("scoped canvas did not receive asset: %+v", doc)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatalf("checkpoint = %v", err)
	}
	var count int64
	if err := db.Model(&model.ShortplayAsset{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("assets=%d, %v", count, err)
	}
	if after := canvasPayload(t, db, "sp-rollback-c1"); after != before {
		t.Fatal("canvas escaped checkpoint rollback")
	}
}

func TestShortplayRawRestoreKeepsNullAbsentAndEmptyCollections(t *testing.T) {
	for _, raw := range []string{
		`{"input":null}`,
		`{"input":{}}`,
		`{"input":{"metadata":null,"textOptions":null,"referenceImages":null}}`,
		`{"input":{"metadata":{"assetId":null},"textOptions":{"maxOutputTokens":null},"referenceImages":[null,{}, {"bytes":null,"width":0,"height":0}]}}`,
		`{"input":{"referenceImages":[],"config":{"count":"1"}}}`,
	} {
		var req CreateTaskRequest
		if err := json.Unmarshal([]byte(raw), &req); err != nil {
			t.Fatal(err)
		}
		before, err := json.Marshal(req.Input)
		if err != nil {
			t.Fatal(err)
		}
		if err := restoreShortplayTaskInput(json.RawMessage(raw), req.Input); err != nil {
			t.Fatalf("restore %s = %v", raw, err)
		}
		after, err := json.Marshal(req.Input)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatalf("shape changed for %s: %s -> %s, %v", raw, before, after, err)
		}
	}
}

func TestShortplayRawMissingCreationDependenciesFailsClosed(t *testing.T) {
	svc, _ := newShortplayControlFixture(t)
	calls := 0
	svc.SetShortplayTaskHook(func(string, CreateTaskRequest) (*model.Task, error) { calls++; return nil, nil })
	for _, host := range []*Host{nil, {}, svc} {
		if _, err := host.CreateTaskWithCommit("user-a", json.RawMessage(`{"input":{}}`), nil); err == nil {
			t.Fatal("missing creation dependency accepted")
		}
	}
	if calls != 0 {
		t.Fatalf("missing effect reached admission %d times", calls)
	}
}
