package mediaflow

import (
	"encoding/json"
	"yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

var cloudAgentFieldError = canvasruntime.CloudAgentFieldError
var cloudAgentJSONArgumentError = canvasruntime.CloudAgentJSONArgumentError
var cloudAgentSafeToolError = canvasruntime.CloudAgentSafeToolError
var validateCloudAgentID = runtime.ValidateIdentifier

type cloudAgentArgumentError = canvasruntime.ArgumentError
type cloudAgentFieldArgumentError = canvasruntime.FieldArgumentError
type cloudAgentMediaAdmissionError = canvasruntime.MediaAdmissionError

func cloudAgentGenerationModeSupported(mode string) bool {
	return mode == "image" || mode == "video" || mode == "audio"
}
func mediaDecode[T any](raw json.RawMessage, err error) (T, error) {
	var value T
	if err != nil {
		return value, err
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, err
	}
	return value, nil
}

var mediaJSON = rawJSON
var stringValue = text
var creationMaps = objects
