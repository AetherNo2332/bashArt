package bootstrap

import (
	"testing"

	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	"yingce/backend/internal/canvas/previs"
)

func TestCloudAgentPrevisCameraMoveThroughApplyPatch(t *testing.T) {
	s, canvas := previsMutationFixture(t)
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	_, _, doc, err := s.repo.CanvasDocumentMap("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	created, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, previsMutationCall(t, "create", "previs_scene_create", map[string]any{"canvasSnapshotHash": cloudAgentCanvasHash(doc), "sceneId": "s", "title": "御剑", "templateId": "monologue"}), policy)
	if err != nil {
		t.Fatal(err)
	}
	patch := previsMutationCall(t, "patch", "previs_apply_patch", map[string]any{
		"snapshotHash": previsResultString(t, created, "snapshotHash"),
		"sceneId":      "s",
		"operations": []map[string]any{
			{"type": "actor_travel", "id": "s-actor-1", "travelStyle": "sword_fly", "pathPoints": [][]float64{{0, 0, 0}, {20, 0, -10}}, "time": 0.5, "duration": 4},
			{"type": "camera_move", "id": "s-camera-1", "technique": "follow", "subjectId": "s-actor-1", "params": map[string]any{"side": "behind", "distance": 6}},
			{"type": "camera_move", "id": "s-camera-1", "technique": "orbit_left", "subjectId": "s-actor-1", "time": 2.5, "duration": 2.5, "params": map[string]any{"angle": 120}},
		},
	})
	if _, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, patch, policy); err != nil {
		t.Fatal(err)
	}
	_, _, storedDoc, err := s.repo.CanvasDocumentMap("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	scene, ok := previsagent.FindScene(creationMaps(storedDoc["previsScenes"]), "s")
	if !ok {
		t.Fatal("scene missing after patch")
	}
	moves := creationMaps(previsagent.FindByID(creationMaps(scene["cameras"]), "s-camera-1")["moves"])
	if len(moves) != 2 || stringValue(moves[0]["technique"]) != "follow" || stringValue(moves[1]["technique"]) != "orbit_left" || previs.NumberValue(moves[1]["start"], 0) != 2.5 {
		t.Fatalf("stored camera moves wrong: %#v", moves)
	}
	if err := previsagent.ValidateScene(scene); err != nil {
		t.Fatal(err)
	}
}
