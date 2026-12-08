package materializer

import (
	"context"
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
	tasks "yingce/backend/internal/task/canvasbinding"
)

// TestConsumerWireContractMatchesTaskFacade keeps the local consumer copy in
// sync with the persisted CanvasTaskBinding.ConsumerJSON owner.
func TestConsumerWireContractMatchesTaskFacade(t *testing.T) {
	raw, err := json.Marshal(tasks.Consumer{Kind: "storyboard", RowID: "row", Field: "imageNodeId", OutputNodeID: "output"})
	if err != nil {
		t.Fatal(err)
	}
	var local consumer
	if err = json.Unmarshal(raw, &local); err != nil {
		t.Fatal(err)
	}
	if local.Kind != "storyboard" || local.RowID != "row" || local.Field != "imageNodeId" || local.OutputNodeID != "output" {
		t.Fatalf("consumer wire contract drifted: %+v", local)
	}
}

func TestOutputShapesKeepDirectStoryboardAndAllAudio(t *testing.T) {
	rows := `{"title":"direct","rows":[{"plotDescription":"入场"}]}`
	values, err := resultValues(rows, "text")
	if err != nil || len(values) != 1 || str(values[0]["text"]) != rows {
		t.Fatalf("direct structured text lost: %+v %v", values, err)
	}
	values, err = resultValues(`{"audios":[{"storageKey":"resource:a"},{"storageKey":"resource:b"}],"audio":{"storageKey":"resource:a"}}`, "audio")
	if err != nil || len(values) != 2 {
		t.Fatalf("audio outputs dropped: %+v %v", values, err)
	}
}

func TestVideoPreviewAndProducedModelSurviveMaterialization(t *testing.T) {
	f := newFixture(t)
	snap, err := f.commands.ReadSnapshot(context.Background(), f.principal, f.request.Command.CanvasID)
	if err != nil {
		t.Fatal(err)
	}
	n := findNode(snap.Document, "target")
	n["type"] = "video"
	m := metadata(n)
	m["workflowProvider"] = "old"
	m["runningHubWorkflowId"] = "old"
	m["workflowParameters"] = map[string]any{"old": true}
	raw, _ := json.Marshal(snap.Document)
	f.db.Model(&model.CanvasProject{}).Where("id = ?", snap.CanvasID).Update("payload_json", string(raw))
	if err = f.repo.ReplaceCanvasFieldSource(f.principal.OwnerID, snap.CanvasID, snap.Document); err != nil {
		t.Fatal(err)
	}
	f.request.Task.Mode = "video"
	h, err := f.service.Submit(context.Background(), f.principal, f.request)
	if err != nil {
		t.Fatal(err)
	}
	f.db.Create(&model.Resource{ID: "video-shape", UserID: f.principal.OwnerID, Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4", Size: 1000, Width: 1920, Height: 1080})
	f.db.Create(&model.Resource{ID: "preview-shape", UserID: f.principal.OwnerID, Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png", Size: 100, Width: 640, Height: 360})
	f.db.Model(&model.Task{}).Where("id = ?", h.TaskID).Updates(map[string]any{"model": "fixture-video", "status": model.TaskStatusSucceeded, "result_json": `{"video":{"storageKey":"resource:video-shape","preview":{"storageKey":"resource:preview-shape"}}}`})
	if err = f.repo.EnqueueCanvasMaterialization(h.TaskID); err != nil {
		t.Fatal(err)
	}
	if err = f.engine.Materialize(context.Background(), h.TaskID); err != nil {
		t.Fatal(err)
	}
	snap, _ = f.commands.ReadSnapshot(context.Background(), f.principal, snap.CanvasID)
	n = findNode(snap.Document, "target")
	m = metadata(n)
	preview, _ := m["videoPreview"].(map[string]any)
	if preview["storageKey"] != "resource:preview-shape" || preview["content"] != "/api/resources/preview-shape/file" || numeric(preview["bytes"]) != 100 {
		t.Fatalf("preview lost: %+v", m)
	}
	if m["producedModel"] != "fixture-video" || m["workflowProvider"] != nil || m["runningHubWorkflowId"] != nil || m["workflowParameters"] != nil {
		t.Fatalf("result provenance differs: %+v", m)
	}
	if numeric(n["width"]) != 720 || numeric(n["height"]) != 405 {
		t.Fatalf("video fit differs: %+v", n)
	}
}
