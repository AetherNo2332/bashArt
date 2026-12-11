package canvasruntime

import (
	"encoding/json"
	"fmt"

	"yingce/backend/internal/agent/vision"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/logicalmodel"
)

func visionRaw(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Errorf("encode vision value: %w", err))
	}
	return raw
}

func visionValue[T any](raw json.RawMessage, err error) T {
	if err != nil {
		panic(fmt.Errorf("vision projection: %w", err))
	}
	var value T
	if err = logicalmodel.DecodeStateJSON(raw, &value); err != nil {
		panic(fmt.Errorf("decode vision projection: %w", err))
	}
	return value
}

// VisionTranscriptHost keeps concrete message values intact while vision owns
// only the positional projection rules.
func VisionTranscriptHost() vision.TranscriptHost[map[string]any] {
	return vision.TranscriptHost[map[string]any]{
		Clone: func(message map[string]any) map[string]any {
			clone := make(map[string]any, len(message))
			for key, value := range message {
				clone[key] = value
			}
			if parts, ok := message["content"].([]any); ok {
				clone["content"] = append([]any(nil), parts...)
			}
			return clone
		},
		PartCount: func(message map[string]any) int {
			parts, _ := message["content"].([]any)
			return len(parts)
		},
		ReplacePart: func(message map[string]any, index int, content json.RawMessage) (map[string]any, error) {
			parts, ok := message["content"].([]any)
			if !ok || index < 0 || index >= len(parts) {
				return nil, fmt.Errorf("vision part index %d is not a content part", index)
			}
			var part map[string]any
			if err := logicalmodel.DecodeStateJSON(content, &part); err != nil {
				return nil, err
			}
			parts[index] = part
			return message, nil
		},
		DecodeMessage: func(raw json.RawMessage) (map[string]any, error) {
			var message map[string]any
			err := logicalmodel.DecodeStateJSON(raw, &message)
			return message, err
		},
	}
}

// ApplyVisionProjection decodes only newly generated values and retains the
// concrete types of the source transcript. Existing callers treat a projection
// failure as a programming error, so the panic contract is preserved.
func ApplyVisionProjection(messages []map[string]any, projection vision.MessageProjection, err error) []map[string]any {
	if err != nil {
		panic(err)
	}
	next, err := vision.ApplyProjection(messages, projection, VisionTranscriptHost())
	if err != nil {
		panic(err)
	}
	return next
}

// ProjectVisionRequest applies the image budget to the canonical messages and
// returns the decoded inspection plan for the run.
func ProjectVisionRequest(canonical generation.CanonicalAgentRequest, maxImages, maxCost int, delivered ...map[string]string) (generation.CanonicalAgentRequest, []ImageInspection) {
	projection, err := vision.ProjectMessages(visionRaw(canonical.Messages), vision.Budget{MaxImages: maxImages, MaxCost: maxCost}, delivered...)
	images := visionValue[[]ImageInspection](projection.Inspections, err)
	canonical.Messages = ApplyVisionProjection(canonical.Messages, projection, nil)
	return canonical, images
}

// ProjectHistoricalImages redacts unbound historical images without changing
// the canonical message order.
func ProjectHistoricalImages(canonical generation.CanonicalAgentRequest, historical map[vision.HistoricalImage]bool, authorized map[string]bool) (generation.CanonicalAgentRequest, error) {
	projected, err := vision.ProjectHistoricalMessages(visionRaw(canonical.Messages), historical, authorized)
	if err != nil {
		return canonical, err
	}
	canonical.Messages, err = vision.ApplyProjection(canonical.Messages, projected, VisionTranscriptHost())
	return canonical, err
}

// VisionNodesFromDoc indexes the delivered canvas nodes by id for tail
// revalidation. The node objects stay the caller's concrete values.
func VisionNodesFromDoc(doc map[string]any) map[string]map[string]any {
	nodes := map[string]map[string]any{}
	for _, node := range creationMaps(doc["nodes"]) {
		nodes[stringField(node, "id")] = node
	}
	return nodes
}

func DeliveredImageSHA256(messages []map[string]any) map[string]string {
	result, err := vision.DeliveredImageSHA256(visionRaw(messages))
	if err != nil {
		panic(err)
	}
	return result
}

func VisionContentParts(inspections ...ImageInspection) []any {
	raw, err := vision.ContentParts(visionRaw(inspections))
	return visionValue[[]any](raw, err)
}
