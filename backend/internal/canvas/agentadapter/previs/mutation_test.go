package previs

import "testing"

func TestCloudAgentPrevisNormalizesLegacyCSSColorsBeforeValidation(t *testing.T) {
	scene := map[string]any{
		"id": "scene", "version": 1, "title": "场景", "background": "rgb(255, 70, 74)", "environmentIntensity": 0.7,
		"objects":      []any{map[string]any{"id": "object", "name": "球体", "kind": "primitive", "primitive": "sphere", "color": "rgb(255,70,74)", "transform": map[string]any{"position": []any{0, 0, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}}},
		"cameras":      []any{map[string]any{"id": "camera", "name": "摄影机", "focalLength": 35, "target": []any{0, 1, 0}, "transform": map[string]any{"position": []any{0, 1, 3}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}}},
		"lights":       []any{map[string]any{"id": "light", "name": "主光", "type": "point", "color": "rgba(255, 255, 255, 0.5)", "intensity": 1, "transform": map[string]any{"position": []any{0, 2, 0}, "rotation": []any{0, 0, 0}, "scale": []any{1, 1, 1}}}},
		"shots":        []any{map[string]any{"id": "shot", "name": "镜头 1", "cameraId": "camera", "duration": 5, "fps": 24, "shotSize": "medium", "cameraMove": "static", "prompt": ""}},
		"activeShotId": "shot",
	}
	if err := ValidateScene(scene); err != nil {
		t.Fatal(err)
	}
	if got := scene["background"]; got != "#ff464a" {
		t.Fatalf("background = %#v, want #ff464a", got)
	}
	object := creationMaps(scene["objects"])[0]
	if got := object["color"]; got != "#ff464a" {
		t.Fatalf("object color = %#v, want #ff464a", got)
	}
	light := creationMaps(scene["lights"])[0]
	if got := light["color"]; got != "#ffffff80" {
		t.Fatalf("light color = %#v, want #ffffff80", got)
	}
}

func TestCloudAgentPrevisColorSchemaRejectsNonHexInput(t *testing.T) {
	if err := ValidateColor("rgb(255,70,74)", "对象颜色"); err == nil {
		t.Fatal("non-hex agent color was accepted")
	}
	if err := ValidateColor("#ff464a", "对象颜色"); err != nil {
		t.Fatalf("valid hex agent color rejected: %v", err)
	}
}

func TestCloudAgentPrevisAnimationOperationsRespectShotDurationAndRemoval(t *testing.T) {
	scene, err := SceneCreateTemplate(SceneCreateArgs{SceneID: "animation-scene", Title: "动画边界", TemplateID: "monologue"})
	if err != nil {
		t.Fatal(err)
	}
	actor := FindByID(creationMaps(scene["objects"]), "animation-scene-actor-1")
	camera := FindByID(creationMaps(scene["cameras"]), "animation-scene-camera-1")
	if actor == nil || camera == nil {
		t.Fatal("animation fixture is missing actor or camera")
	}

	if _, err := ApplyPatchOperation(scene, PatchOperation{
		Type: "object_keyframe_upsert", ID: actor["id"].(string), Time: float64Ptr(5), Position: vec3Ptr([]float64{1, 0, 0}),
	}, 0); err != nil {
		t.Fatalf("object keyframe at shot end rejected: %v", err)
	}
	if _, err := ApplyPatchOperation(scene, PatchOperation{
		Type: "camera_keyframe_upsert", ID: camera["id"].(string), Time: float64Ptr(5), Position: vec3Ptr([]float64{2, 1, 4}),
	}, 1); err != nil {
		t.Fatalf("camera keyframe at shot end rejected: %v", err)
	}
	if _, err := ApplyPatchOperation(scene, PatchOperation{
		Type: "object_motion_path_set", ID: actor["id"].(string), PathPoints: [][]float64{{0, 0, 0}, {1, 0, 0}}, StartDelay: float64Ptr(5),
	}, 2); err != nil {
		t.Fatalf("motion path at shot end rejected: %v", err)
	}

	if _, err := ApplyPatchOperation(scene, PatchOperation{
		Type: "object_keyframe_upsert", ID: actor["id"].(string), Time: float64Ptr(5.01), Position: vec3Ptr([]float64{2, 0, 0}),
	}, 3); err == nil {
		t.Fatal("object keyframe beyond active shot duration was accepted")
	}
	if _, err := ApplyPatchOperation(scene, PatchOperation{
		Type: "camera_keyframe_upsert", ID: camera["id"].(string), Time: float64Ptr(5.01), Position: vec3Ptr([]float64{3, 1, 4}),
	}, 4); err == nil {
		t.Fatal("camera keyframe beyond active shot duration was accepted")
	}
	if _, err := ApplyPatchOperation(scene, PatchOperation{
		Type: "object_motion_path_set", ID: actor["id"].(string), PathPoints: [][]float64{{0, 0, 0}, {1, 0, 0}}, StartDelay: float64Ptr(5.01),
	}, 5); err == nil {
		t.Fatal("motion path beyond active shot duration was accepted")
	}

	objectKeyframeID := stringValue(creationMaps(actor["keyframes"])[0]["id"])
	cameraKeyframeID := stringValue(creationMaps(camera["keyframes"])[0]["id"])
	if _, err := ApplyPatchOperation(scene, PatchOperation{Type: "object_keyframe_remove", ID: actor["id"].(string), KeyframeID: previsStringPtr(objectKeyframeID)}, 6); err != nil {
		t.Fatalf("object keyframe removal failed: %v", err)
	}
	if _, err := ApplyPatchOperation(scene, PatchOperation{Type: "camera_keyframe_remove", ID: camera["id"].(string), KeyframeID: previsStringPtr(cameraKeyframeID)}, 7); err != nil {
		t.Fatalf("camera keyframe removal failed: %v", err)
	}
	if _, err := ApplyPatchOperation(scene, PatchOperation{Type: "object_motion_path_clear", ID: actor["id"].(string)}, 8); err != nil {
		t.Fatalf("motion path clear failed: %v", err)
	}
	if len(creationMaps(actor["keyframes"])) != 0 || len(creationMaps(camera["keyframes"])) != 0 || actor["motionPath"] != nil {
		t.Fatalf("animation removal did not clear state: actor=%#v camera=%#v", actor, camera)
	}
}
