package previs

import (
	"fmt"
	"math"
	"strings"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/previs"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
)

// Previs Agent tools deliberately expose a projection rather than the raw
// PrevisScene payload. The browser owns model URLs and storage references;
// the Agent only needs semantic shot/layout data to plan a preview.
func (a *Adapter) sceneRead(repo *repository.Repository, userID, canvasID string, call Call) (any, error) {
	var args struct {
		SceneID           string   `json:"sceneId"`
		ShotID            string   `json:"shotId"`
		ObjectIDs         []string `json:"objectIds"`
		IncludeTransforms bool     `json:"includeTransforms"` // Return exact position/rotation/fov for spatial planning
	}
	if err := agenttool.DecodeJSONObject(call.Arguments, &args); err != nil {
		return nil, &ArgumentError{Cause: err}
	}
	if args.SceneID != "" {
		if err := validateCloudAgentID(args.SceneID, "导演场景 ID", 80); err != nil {
			return nil, err
		}
	}
	if args.ShotID != "" {
		if err := validateCloudAgentID(args.ShotID, "导演镜头 ID", 80); err != nil {
			return nil, err
		}
		if args.SceneID == "" {
			return nil, argumentFieldError("shotId", "requires_scene", "指定 shotId 时必须同时提供 sceneId")
		}
	}
	if len(args.ObjectIDs) > 16 {
		return nil, kernel.BadAuthRequest("导演对象读取最多包含16个对象 ID")
	}
	for _, id := range args.ObjectIDs {
		if err := validateCloudAgentID(id, "导演对象 ID", 80); err != nil {
			return nil, err
		}
	}

	canvas, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	rawScenes := creationMaps(doc["previsScenes"])
	if args.SceneID == "" {
		items := make([]map[string]any, 0, len(rawScenes))
		for _, scene := range rawScenes {
			items = append(items, map[string]any{
				"id":           stringValue(scene["id"]),
				"title":        kernel.TruncateRunes(stringValue(scene["title"]), 160),
				"activeShotId": stringValue(scene["activeShotId"]),
				"shotCount":    len(creationMaps(scene["shots"])),
				"objectCount":  len(creationMaps(scene["objects"])),
			})
		}
		return map[string]any{
			"canvasId":           canvasID,
			"canvasSnapshotHash": a.host.CanvasHash(doc),
			"scenes":             items,
			"count":              len(items),
			"guidance":           "先用返回的 sceneId 读取一个场景，再使用 shotId 进行布局或预演；新建场景用 director create_scene。路径、运镜和编辑规则按需用本轮原生 read 读取已启用 Skill 的主题文件。",
		}, nil
	}

	scene, ok := FindScene(rawScenes, args.SceneID)
	if !ok {
		return nil, kernel.BadAuthRequest("导演场景不存在或不属于当前画布")
	}
	if args.ShotID != "" {
		if _, ok := FindShot(scene, args.ShotID); !ok {
			return nil, kernel.BadAuthRequest("导演镜头不存在或不属于指定场景")
		}
	}
	objectIDs := make(map[string]bool, len(args.ObjectIDs))
	for _, id := range args.ObjectIDs {
		objectIDs[id] = true
	}
	projection := ProjectScene(scene, args.ShotID, objectIDs)
	if args.IncludeTransforms {
		// Augment with full spatial data for layout planning: object positions, camera transforms, FOV
		projection["spatialLayout"] = cloudAgentPrevisSpatialLayout(scene)
		projection["coordinateGuide"] = "坐标系: Y轴向上，单位为米，地面Y=0。人物高约1.8m。position=[X,Y,Z]，rotation=[绕X,绕Y,绕Z弧度]。演员原点在脚底，Y=脚底离地高度：站上桌面/台阶/屋顶时设为台面高度，低于0会被拉回地面；box/sphere/cylinder原点在中心。target是摄影机焦点坐标。路径点与参考轨迹的 Y 是离地高度。"
	}
	result := map[string]any{
		"canvasId":           canvasID,
		"scene":              projection,
		"snapshotHash":       SceneHash(scene),
		"canvasSnapshotHash": a.host.CanvasHash(doc),
		"revision":           canvas.Revision,
		"catalog":            CatalogGuide(),
		"guidance":           "安全摘要。修改用 director apply_patch；预演用 director preview；布局规划读取已包含精确坐标。snapshotHash 只代表该场景。路径、运镜和编辑规则按需用本轮原生 read 读取已启用 Skill 的主题文件。",
	}
	if reviews := ShotReviews(scene); len(reviews) > 0 {
		result["review"] = reviews
		result["reviewGuide"] = ReviewGuide
	}
	return result, nil
}

// previsMapSafe safely casts a value to map[string]any, returning an empty map on failure.
func previsMapSafe(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return map[string]any{}
}

// cloudAgentPrevisSpatialLayout returns precise spatial data for Agent layout planning.
// It never returns model URLs, storage keys, or any other sensitive references.
func cloudAgentPrevisSpatialLayout(scene map[string]any) map[string]any {
	objects := creationMaps(scene["objects"])
	cameras := creationMaps(scene["cameras"])
	shots := creationMaps(scene["shots"])

	objLayouts := make([]map[string]any, 0, len(objects))
	for _, obj := range objects {
		if !previs.BoolValue(obj["visible"], true) {
			continue
		}
		transform := previsMapSafe(obj["transform"])
		entry := map[string]any{
			"id":            stringValue(obj["id"]),
			"name":          stringValue(obj["name"]),
			"kind":          stringValue(obj["kind"]),
			"archetype":     stringValue(obj["archetype"]),
			"pose":          stringValue(obj["pose"]),
			"color":         stringValue(obj["color"]),
			"position":      transform["position"],
			"rotation":      transform["rotation"],
			"scale":         transform["scale"],
			"keyframeCount": len(creationMaps(obj["keyframes"])),
			"hasMotionPath": obj["motionPath"] != nil,
		}
		cloudAgentPrevisProjectCatalogFields(entry, obj)
		if motions := creationMaps(obj["motions"]); len(motions) > 0 {
			projected := make([]map[string]any, 0, len(motions))
			for _, motion := range motions {
				projected = append(projected, map[string]any{"id": stringValue(motion["id"]), "motion": stringValue(motion["motion"]), "start": motion["start"], "duration": motion["duration"]})
			}
			entry["motions"] = projected
		}
		if binding, ok := obj["characterBinding"].(map[string]any); ok {
			entry["characterBinding"] = map[string]any{
				"characterAssetId":   stringValue(binding["characterAssetId"]),
				"characterVersionId": stringValue(binding["characterVersionId"]),
				"referenceNodeId":    stringValue(binding["referenceNodeId"]),
				"characterName":      kernel.TruncateRunes(stringValue(binding["characterName"]), 160),
			}
		}
		objLayouts = append(objLayouts, entry)
	}

	camLayouts := make([]map[string]any, 0, len(cameras))
	for _, cam := range cameras {
		transform := previsMapSafe(cam["transform"])
		camLayouts = append(camLayouts, map[string]any{
			"id":          stringValue(cam["id"]),
			"name":        stringValue(cam["name"]),
			"position":    transform["position"],
			"target":      cam["target"],
			"focalLength": cam["focalLength"],
			"fov":         cam["fov"],
		})
	}

	shotLayouts := make([]map[string]any, 0, len(shots))
	for _, shot := range shots {
		shotLayouts = append(shotLayouts, map[string]any{
			"id":          stringValue(shot["id"]),
			"name":        stringValue(shot["name"]),
			"cameraId":    stringValue(shot["cameraId"]),
			"shotSize":    stringValue(shot["shotSize"]),
			"aspectRatio": ShotAspectRatio(shot),
			"cameraMove":  stringValue(shot["cameraMove"]),
			"duration":    shot["duration"],
		})
	}

	return map[string]any{
		"objects": objLayouts,
		"cameras": camLayouts,
		"shots":   shotLayouts,
	}
}

func (a *Adapter) preview(repo *repository.Repository, userID, canvasID string, call Call) (any, error) {
	var args struct {
		SceneID  string   `json:"sceneId"`
		ShotID   string   `json:"shotId"`
		Duration *float64 `json:"duration"`
		FPS      *int     `json:"fps"`
		Output   string   `json:"output"`
	}
	if err := agenttool.DecodeJSONObject(call.Arguments, &args); err != nil {
		return nil, &ArgumentError{Cause: err}
	}
	if err := validateCloudAgentID(args.SceneID, "导演场景 ID", 80); err != nil {
		return nil, err
	}
	if err := validateCloudAgentID(args.ShotID, "导演镜头 ID", 80); err != nil {
		return nil, err
	}
	if args.Output != "" && args.Output != "clay_video" {
		return nil, kernel.BadAuthRequest("导演预演 output 目前只支持 clay_video")
	}
	if args.Duration != nil && (*args.Duration < 0.1 || *args.Duration > 60) {
		return nil, kernel.BadAuthRequest("导演预演 duration 必须在0.1到60秒之间")
	}
	if args.FPS != nil && (*args.FPS < 1 || *args.FPS > 60) {
		return nil, kernel.BadAuthRequest("导演预演 fps 必须在1到60之间")
	}
	_, _, doc, err := repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	scene, ok := FindScene(creationMaps(doc["previsScenes"]), args.SceneID)
	if !ok {
		return nil, kernel.BadAuthRequest("导演场景不存在或不属于当前画布")
	}
	shot, ok := FindShot(scene, args.ShotID)
	if !ok {
		return nil, kernel.BadAuthRequest("导演镜头不存在或不属于指定场景")
	}
	duration := previs.NumberValue(shot["duration"], 5)
	if args.Duration != nil {
		duration = *args.Duration
	}
	fps := int(previs.NumberValue(shot["fps"], 24))
	if args.FPS != nil {
		fps = *args.FPS
	}
	if math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0.1 || duration > 60 || fps < 1 || fps > 60 {
		return nil, kernel.BadAuthRequest("导演镜头的时长或帧率无效，请先修正镜头")
	}
	if _, ok := FindSceneCamera(scene, stringValue(shot["cameraId"])); !ok {
		return nil, kernel.BadAuthRequest("导演镜头没有有效摄影机")
	}
	requestID := strings.TrimSpace(call.ID)
	if requestID == "" {
		requestID = fmt.Sprintf("previs-preview-%s-%s", args.SceneID, args.ShotID)
	}
	return map[string]any{
		"previewRequestId": requestID,
		"canvasId":         canvasID,
		"sceneId":          args.SceneID,
		"sceneTitle":       kernel.TruncateRunes(stringValue(scene["title"]), 160),
		"shotId":           args.ShotID,
		"shotName":         kernel.TruncateRunes(stringValue(shot["name"]), 160),
		"duration":         duration,
		"fps":              fps,
		"output":           "clay_video",
		"snapshotHash":     SceneHash(scene),
		"execution":        "browser_previs_viewport",
	}, nil
}

// ShotAspectRatio 返回镜头画幅；未设置时与前端一致按 9:16 竖屏。
func ShotAspectRatio(shot map[string]any) string {
	if aspect := stringValue(shot["aspectRatio"]); aspect != "" {
		return aspect
	}
	return "9:16"
}

func FindSceneCamera(scene map[string]any, id string) (map[string]any, bool) {
	for _, camera := range creationMaps(scene["cameras"]) {
		if stringValue(camera["id"]) == id {
			return camera, true
		}
	}
	return nil, false
}

func FindScene(scenes []map[string]any, id string) (map[string]any, bool) {
	for _, scene := range scenes {
		if stringValue(scene["id"]) == id {
			return scene, true
		}
	}
	return nil, false
}

func FindShot(scene map[string]any, id string) (map[string]any, bool) {
	for _, shot := range creationMaps(scene["shots"]) {
		if stringValue(shot["id"]) == id {
			return shot, true
		}
	}
	return nil, false
}

func ProjectScene(scene map[string]any, shotID string, objectIDs map[string]bool) map[string]any {
	shots := make([]map[string]any, 0)
	for _, shot := range creationMaps(scene["shots"]) {
		if shotID != "" && stringValue(shot["id"]) != shotID {
			continue
		}
		shots = append(shots, map[string]any{
			"id":          stringValue(shot["id"]),
			"name":        kernel.TruncateRunes(stringValue(shot["name"]), 160),
			"cameraId":    stringValue(shot["cameraId"]),
			"duration":    previs.NumberValue(shot["duration"], 5),
			"fps":         int(previs.NumberValue(shot["fps"], 24)),
			"shotSize":    stringValue(shot["shotSize"]),
			"aspectRatio": ShotAspectRatio(shot),
			"cameraMove":  stringValue(shot["cameraMove"]),
		})
	}
	objects := make([]map[string]any, 0)
	for _, object := range creationMaps(scene["objects"]) {
		id := stringValue(object["id"])
		if len(objectIDs) > 0 && !objectIDs[id] {
			continue
		}
		entry := map[string]any{
			"id":        id,
			"name":      kernel.TruncateRunes(stringValue(object["name"]), 160),
			"kind":      stringValue(object["kind"]),
			"primitive": stringValue(object["primitive"]),
			"color":     stringValue(object["color"]),
			"pose":      stringValue(object["pose"]),
			"visible":   previs.BoolValue(object["visible"], true),
			"transform": projectPrevisTransform(object["transform"]),
		}
		cloudAgentPrevisProjectCatalogFields(entry, object)
		objects = append(objects, entry)
	}
	cameras := make([]map[string]any, 0)
	for _, camera := range creationMaps(scene["cameras"]) {
		entry := map[string]any{
			"id":          stringValue(camera["id"]),
			"name":        kernel.TruncateRunes(stringValue(camera["name"]), 160),
			"focalLength": previs.NumberValue(camera["focalLength"], 50),
			"transform":   projectPrevisTransform(camera["transform"]),
			"target":      projectPrevisVec3(camera["target"]),
		}
		if count := len(creationMaps(camera["keyframes"])); count > 0 {
			entry["keyframeCount"] = count
		}
		if moves := cloudAgentPrevisProjectCameraMoves(camera); len(moves) > 0 {
			entry["moves"] = moves
		}
		if path := cloudAgentPrevisProjectMotionPath(camera); path != nil {
			entry["motionPath"] = path
		}
		cameras = append(cameras, entry)
	}
	projection := map[string]any{
		"id":           stringValue(scene["id"]),
		"title":        kernel.TruncateRunes(stringValue(scene["title"]), 160),
		"activeShotId": stringValue(scene["activeShotId"]),
		"shots":        shots,
		"objects":      objects,
		"cameras":      cameras,
		"lightCount":   len(creationMaps(scene["lights"])),
	}
	if markers := cloudAgentPrevisProjectMarkers(scene); len(markers) > 0 {
		projection["markers"] = markers
	}
	if paths := cloudAgentPrevisProjectSketchPaths(scene); len(paths) > 0 {
		projection["paths"] = paths
	}
	if world, ok := scene["world"].(map[string]any); ok {
		projection["world"] = map[string]any{"timeOfDay": previs.NumberValue(world["timeOfDay"], 10), "weather": stringValue(world["weather"]), "ground": stringValue(world["ground"]), "groundSize": int(previs.NumberValue(world["groundSize"], 1000)), "horizon": previs.BoolValue(world["horizon"], true)}
	}
	return projection
}

// cloudAgentPrevisProjectCatalogFields 只投影目录 ID 与布景参数，不含任何 URL。
func cloudAgentPrevisProjectCatalogFields(entry map[string]any, object map[string]any) {
	if travels := cloudAgentPrevisProjectTravels(object); len(travels) > 0 {
		entry["travels"] = travels
	}
	if path := cloudAgentPrevisProjectMotionPath(object); path != nil {
		entry["motionPath"] = path
	}
	switch stringValue(object["kind"]) {
	case "prop":
		entry["propId"] = stringValue(object["propId"])
		entry["variant"] = int(previs.NumberValue(object["variant"], 0))
	case "layout":
		if layout, ok := object["layout"].(map[string]any); ok {
			entry["layout"] = map[string]any{"template": stringValue(layout["template"]), "seed": int(previs.NumberValue(layout["seed"], 0)), "size": previs.NumberValue(layout["size"], 0), "density": previs.NumberValue(layout["density"], 0.75), "crowd": previs.BoolValue(layout["crowd"], true)}
		}
	}
}

func projectPrevisTransform(value any) map[string]any {
	transform, _ := value.(map[string]any)
	return map[string]any{
		"position": projectPrevisVec3(transform["position"]),
		"rotation": projectPrevisVec3(transform["rotation"]),
		"scale":    projectPrevisVec3(transform["scale"]),
	}
}

func projectPrevisVec3(value any) []any {
	items, ok := value.([]any)
	if !ok || len(items) != 3 {
		return []any{0, 0, 0}
	}
	result := make([]any, 3)
	for index, item := range items {
		result[index], _ = safeNumber(item)
		if result[index] == nil {
			result[index] = 0
		}
	}
	return result
}
