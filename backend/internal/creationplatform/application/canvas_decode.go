package application

import "encoding/json"

// DecodeObjects validates a serialized node/edge array and returns the original
// object maps so callers keep pointer identity for writeback.
func DecodeObjects(value any) (map[string]map[string]any, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	if _, err = DomainObjectsRaw(raw); err != nil {
		return nil, err
	}
	return creationObjects(value)
}

// DecodeDocument validates a canvas document before decoding it into the
// generic object shape used by the creation platform.
func DecodeDocument(raw string) (map[string]any, error) {
	encoded, err := DocumentRaw(json.RawMessage(raw))
	if err != nil {
		return nil, err
	}
	var value map[string]any
	if err = decodeCanvasRaw(encoded, &value); err != nil {
		return nil, err
	}
	return value, nil
}

// DecodeAddedNode applies the creation node defaults to one canvas op and
// returns the resulting node object.
func DecodeAddedNode(op CreationCanvasOp) (map[string]any, error) {
	raw, err := json.Marshal(op)
	if err != nil {
		return nil, err
	}
	encoded, err := AddedNodeRaw(raw)
	if err != nil {
		return nil, err
	}
	var node map[string]any
	if err = decodeCanvasRaw(encoded, &node); err != nil {
		return nil, err
	}
	return node, nil
}
