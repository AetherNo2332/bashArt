package previs

// SceneLimits are the per-scene object, camera, light and shot caps. The
// adapter passes the same values it advertises in the tool schema.
type SceneLimits struct {
	Objects int
	Cameras int
	Lights  int
	Shots   int
}

// ValidateSceneLimits rejects a scene whose collections exceed the caps.
func ValidateSceneLimits(objects, cameras, lights, shots int, limits SceneLimits) error {
	if objects > limits.Objects || cameras > limits.Cameras || lights > limits.Lights || shots > limits.Shots {
		return invalid("预演台场景对象、摄影机、灯光或镜头数量超过限制")
	}
	return nil
}

// ValidateActiveShot requires at least one shot and an activeShotId that names
// one of them. A scene without an active shot cannot render or review.
func ValidateActiveShot(activeShotID string, shots map[string]map[string]any) error {
	if len(shots) == 0 || activeShotID == "" || shots[activeShotID] == nil {
		return invalid("预演台场景必须包含有效的 activeShotId")
	}
	return nil
}
