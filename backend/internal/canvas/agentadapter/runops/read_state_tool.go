package runops

import (
	"encoding/json"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/mediaversions"
)

// CanvasStateReadToolPorts binds the two read authorities a canvas state read
// may need. Factories run after argument validation and report ErrUnavailable
// when the corresponding service is not composed.
type CanvasStateReadToolPorts struct {
	State func() (CanvasStatePort, error)
	Media func() (BusinessReadPort, error)
}

type CanvasStateReadToolFacts struct {
	UserID, CanvasID, RunID string
	Ledger                  json.RawMessage
}

type CanvasStateReadToolResult struct {
	Body   any
	Ledger *canvasruntime.CanvasReadLedger
}

// ReadCanvasStateTool owns canvas_get_state argument validation, the
// media_versions branch and the read-ledger/revision wire merge.
func ReadCanvasStateTool(ports CanvasStateReadToolPorts, facts CanvasStateReadToolFacts, call canvasruntime.Call) (CanvasStateReadToolResult, error) {
	var args CanvasStateReadArgs
	if err := agenttool.DecodeJSONObject(call.Function.Arguments, &args); err != nil {
		return CanvasStateReadToolResult{}, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	if args.View == "media_versions" {
		body, err := ReadMediaVersionsTool(ports.Media, facts, args)
		return CanvasStateReadToolResult{Body: body}, err
	}
	if ports.State == nil {
		return CanvasStateReadToolResult{}, ErrUnavailable
	}
	port, err := ports.State()
	if err != nil {
		return CanvasStateReadToolResult{}, err
	}
	if missing(port) {
		return CanvasStateReadToolResult{}, ErrUnavailable
	}
	result, err := ReadCanvasState(port, facts.UserID, facts.CanvasID, args, facts.Ledger)
	if err != nil {
		return CanvasStateReadToolResult{}, err
	}
	var next *canvasruntime.CanvasReadLedger
	if err = json.Unmarshal(result.Ledger, &next); err != nil {
		return CanvasStateReadToolResult{}, err
	}
	body, err := decodeCanvasStateResult(result.Body)
	if err != nil {
		return CanvasStateReadToolResult{}, err
	}
	return CanvasStateReadToolResult{Body: body, Ledger: next}, nil
}

func decodeCanvasStateResult(raw json.RawMessage) (any, error) {
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		return nil, err
	}
	var wire struct {
		Revision *int64 `json:"canvasRevision"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil {
		return nil, err
	}
	if wire.Revision == nil {
		return body, nil
	}
	value, ok := body.(map[string]any)
	if !ok || value == nil {
		return nil, ErrUnavailable
	}
	value["canvasRevision"] = *wire.Revision
	return value, nil
}

// ReadMediaVersionsTool validates the single-node version read before using
// the caller's run identity and returns the stable wire shape.
func ReadMediaVersionsTool(factory func() (BusinessReadPort, error), facts CanvasStateReadToolFacts, args CanvasStateReadArgs) (any, error) {
	if err := ValidateMediaVersionRead(args); err != nil {
		return nil, err
	}
	if factory == nil {
		return nil, ErrUnavailable
	}
	port, err := factory()
	if err != nil {
		return nil, err
	}
	if missing(port) {
		return nil, ErrUnavailable
	}
	raw, err := port.ReadMediaVersions(facts.UserID, facts.RunID, facts.CanvasID, args)
	if err != nil {
		return nil, err
	}
	var result struct {
		NodeID        string             `json:"nodeId"`
		MediaVersions mediaversions.Page `json:"mediaVersions"`
	}
	if err = json.Unmarshal(raw, &result); err != nil {
		return nil, err
	}
	return map[string]any{"nodeId": result.NodeID, "mediaVersions": result.MediaVersions}, nil
}
