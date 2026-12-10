package canvasruntime

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/canvas/connection"
	"yingce/backend/internal/generation"
)

func validateCanvasConnectionCapacities(doc map[string]any, ops []agentCanvasOp, limits map[string]map[string]int) error {

	targets := map[string]bool{}

	for _, op := range ops {

		if op.Type == "connect_nodes" {

			targets[op.ToNodeID] = true

		}

	}

	if len(targets) == 0 {

		return nil

	}

	nodes := cloudAgentConnectionNodes(creationMaps(doc["nodes"]))

	edges := []connection.Edge{}

	for _, e := range creationMaps(doc["connections"]) {

		edges = append(edges, cloudAgentConnectionEdge(e))

	}

	for _, node := range nodes {

		if !targets[node.ID] {

			continue

		}

		mode := connection.Mode(node)

		maximum, ok := limits[mode]

		if !ok {

			continue

		}

		input := connection.Inputs(nodes, edges, connection.Edge{To: node.ID})

		counts := map[string]int{"image": input.Image + input.Character, "video": input.Video, "audio": input.Audio}

		for _, kind := range []string{"image", "video", "audio"} {

			if counts[kind] > maximum[kind] {

				return cloudAgentFieldError("ops", "invalid_connection", fmt.Sprintf("已配置%s模型最多支持 %d 个%s参考输入", mode, maximum[kind], kind))

			}

		}

	}

	return nil

}

func cloudAgentModelReferenceLimits(mode string, config map[string]any) (map[string]int, error) {

	raw, err := json.Marshal(config)

	if err != nil {

		return nil, err

	}

	var profile generation.ModelCapabilityConfig

	if err := json.Unmarshal(raw, &profile); err != nil {

		return nil, err

	}

	values := map[string]int{}

	if mode == "image" && profile.Image != nil {

		values["image"] = profile.Image.References.MaxImages

	}

	if mode == "video" && profile.Video != nil {

		values["image"] = profile.Video.References.MaxImages

		values["video"] = profile.Video.References.MaxVideos

		values["audio"] = profile.Video.References.MaxAudios

	}

	return values, nil

}
func ValidateConnectionCapacities(document, operations json.RawMessage, values []ModeReferenceLimit) error {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return err
	}
	var ops []CanvasOp
	if err = json.Unmarshal(operations, &ops); err != nil {
		return err
	}
	limits := map[string]map[string]int{}
	for _, value := range values {
		limits[value.Mode] = map[string]int{"image": value.Image, "video": value.Video, "audio": value.Audio}
	}
	return validateCanvasConnectionCapacities(doc, ops, limits)
}
func ModelReferenceLimit(mode string, raw json.RawMessage) (ModeReferenceLimit, error) {
	config, err := canvasRuleObject(raw)
	if err != nil {
		return ModeReferenceLimit{}, err
	}
	limits, err := cloudAgentModelReferenceLimits(mode, config)
	return ModeReferenceLimit{Mode: mode, Image: limits["image"], Video: limits["video"], Audio: limits["audio"]}, err
}
