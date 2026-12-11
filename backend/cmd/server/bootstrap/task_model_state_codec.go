package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/logicalmodel"
)

// decodeTaskWire delegates to the shared exact JSON state codec so task bodies
// keep UseNumber precision and reject trailing tokens.
func decodeTaskWire(raw json.RawMessage, target any) error {
	return logicalmodel.DecodeStateJSON(raw, target)
}
