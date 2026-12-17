package assembly

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// agentWorkerCanonicalJSON sorts object keys recursively, preserves array
// order and emits compact JSON. Both Node and Go use the resulting bytes for
// args digests and approval bindings.
func agentWorkerCanonicalJSON(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, err
	}
	var normalized any
	switch v := value.(type) {
	case map[string]any:
		normalized = agentWorkerNormalizeMap(v)
	case []any:
		normalized = agentWorkerNormalizeArray(v)
	default:
		normalized = v
	}
	return json.Marshal(normalized)
}

func agentWorkerNormalizeMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		switch typed := v.(type) {
		case map[string]any:
			out[k] = agentWorkerNormalizeMap(typed)
		case []any:
			out[k] = agentWorkerNormalizeArray(typed)
		default:
			out[k] = typed
		}
	}
	return out
}

func agentWorkerNormalizeArray(in []any) []any {
	out := make([]any, len(in))
	for i, v := range in {
		switch typed := v.(type) {
		case map[string]any:
			out[i] = agentWorkerNormalizeMap(typed)
		case []any:
			out[i] = agentWorkerNormalizeArray(typed)
		default:
			out[i] = typed
		}
	}
	return out
}

func agentWorkerArgsDigest(raw json.RawMessage) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage("{}")
	}
	canonical, err := agentWorkerCanonicalJSON(raw)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:]), nil
}
