package application

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"yingce/backend/internal/kernel"
)

// DomainObjectsRaw validates a serialized node/edge array and indexes its objects.
func DomainObjectsRaw(raw json.RawMessage) (json.RawMessage, error) {
	var value any
	if err := decodeCanvasRaw(raw, &value); err != nil {
		return nil, err
	}
	indexed, err := creationObjects(value)
	if err != nil {
		return nil, err
	}
	return json.Marshal(indexed)
}
func DocumentRaw(raw json.RawMessage) (json.RawMessage, error) {
	var doc map[string]any
	if err := decodeCanvasRaw(raw, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, kernel.BadAuthRequest("画布文档格式无效")
	}
	return json.Marshal(doc)
}
func AddedNodeRaw(raw json.RawMessage) (json.RawMessage, error) {
	var op creationCanvasOp
	if err := decodeCanvasRaw(raw, &op); err != nil {
		return nil, err
	}
	return json.Marshal(creationAddedNode(op))
}

func decodeCanvasRaw(raw json.RawMessage, dst any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("unexpected trailing canvas JSON value")
	}
	return nil
}
