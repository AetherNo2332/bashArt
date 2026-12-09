package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"yingce/backend/internal/agent/scope"
)

const SDKContractVersion = "agent-sdk/v1"

type BusinessScope = scope.BusinessScope
type RuleSnapshot struct {
	Source   string `json:"source"`
	Revision int64  `json:"revision"`
	Text     string `json:"text"`
}

func ExecutionID(userID, key string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + key))
	return "ag" + hex.EncodeToString(sum[:16])
}

// RequestFingerprint hashes the owner's original request/parent envelope bytes.
func RequestFingerprint(envelope json.RawMessage) string {
	sum := sha256.Sum256(envelope)
	return hex.EncodeToString(sum[:])
}
