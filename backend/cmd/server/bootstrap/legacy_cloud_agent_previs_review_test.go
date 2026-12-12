package bootstrap

import (
	"strings"
	"testing"

	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
)

func TestCloudAgentPrevisApplyPatchReturnsReview(t *testing.T) {
	s, canvas := previsMutationFixture(t)
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	_, _, doc, err := s.repo.CanvasDocumentMap("user", canvas.ID)
	if err != nil {
		t.Fatal(err)
	}
	created, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, previsMutationCall(t, "create", "previs_scene_create", map[string]any{"canvasSnapshotHash": cloudAgentCanvasHash(doc), "sceneId": "s", "title": "走廊", "templateId": "monologue"}), policy)
	if err != nil {
		t.Fatal(err)
	}
	patch := previsMutationCall(t, "patch", "previs_apply_patch", map[string]any{
		"snapshotHash": previsResultString(t, created, "snapshotHash"),
		"sceneId":      "s",
		"operations":   []map[string]any{{"type": "camera_move", "id": "s-camera-1", "technique": "push_in"}},
	})
	result, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, patch, policy)
	if err != nil {
		t.Fatal(err)
	}
	payload := result.(map[string]any)
	reviews, _ := payload["review"].([]map[string]any)
	if len(reviews) == 0 || !strings.Contains(stringValue(payload["reviewGuide"]), "references/shots.md") {
		t.Fatalf("apply result must carry review and guide: %#v", payload)
	}

	recipe := previsMutationCall(t, "recipe", "previs_apply_patch", map[string]any{
		"snapshotHash": previsResultString(t, result, "snapshotHash"),
		"sceneId":      "s",
		"operations": []map[string]any{
			{"type": "camera_move_remove", "id": "s-camera-1"},
			{"type": "camera_move", "id": "s-camera-1", "recipe": "ots_to_closeup", "subjectId": "s-actor-1"},
		},
	})
	if _, err := applyCloudAgentPrevisMutation(s.repo, "user", canvas.ID, recipe, policy); err != nil {
		t.Fatalf("recipe must decode through the strict apply path: %v", err)
	}
}

// 生产路径走单一 director：apply_patch 成功回执和随后 read 都返回同一份 review。
func TestCloudAgentDirectorApplyPatchReturnsReview(t *testing.T) {
	payload := directorSceneDocument(t)
	doc := mustCreationDocument(t, payload)
	scene, ok := previsagent.FindScene(creationMaps(doc["previsScenes"]), "scene")
	if !ok {
		t.Fatal("director scene fixture missing")
	}
	storedHash := creationHash(scene)
	call := directorTestCall("director-review", map[string]any{
		"action":            "apply_patch",
		"sceneId":           "scene",
		"expectedSceneHash": storedHash,
		"patch": map[string]any{"operations": []map[string]any{
			{"type": "camera_move", "id": "scene-camera-1", "technique": "push_in"},
		}},
	})
	s, run, _ := directorFixture(t, "auto", payload, call)
	policy, err := s.Platform().RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	if _, result, err := applyCloudAgentDirectorMutation(s.repo, run.UserID, run.CanvasID, run.ID, call, policy, nil, s); err != nil {
		t.Fatal(err)
	} else {
		// director 结果与模型看到的一致：经 canvasRuleResult 的 JSON 往返，
		// 嵌套集合是 []any，不是 Go 侧的具体切片类型。
		fields := result.(map[string]any)
		if reviewCount(fields["review"]) == 0 || !strings.Contains(stringValue(fields["reviewGuide"]), "references/shots.md") {
			t.Fatalf("director apply result must carry review and Skill guide: %#v", fields)
		}
	}
	read := previsMutationCall(t, "director-review-read", "previs_scene_read", map[string]any{"sceneId": "scene"})
	result, err := cloudAgentPrevisAdapter.SceneRead(s.repo, run.UserID, run.CanvasID, previsagent.Call{ID: read.ID, Arguments: read.Function.Arguments})
	if err != nil {
		t.Fatal(err)
	}
	fields := result.(map[string]any)
	// apply 走 canvasRuleResult 的 JSON 往返，read 直接返回 Go 值：两条路径的
	// review 分别是 []any 与 []map[string]any，断言只关心它非空。
	if reviewCount(fields["review"]) == 0 {
		t.Fatalf("director read must carry the same review after apply: %#v", fields)
	}
}

func reviewCount(value any) int {
	switch reviews := value.(type) {
	case []any:
		return len(reviews)
	case []map[string]any:
		return len(reviews)
	default:
		return 0
	}
}

// 跟拍交接留了空档（前一段在后一段过渡完之前结束，人物继续走远）要指出；追兵、路人这类背景里移动的人，
// 只要镜头跟着某个移动的人物就不提示。
