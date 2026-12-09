package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

const SDKContractVersion = "agent-sdk/v1"

type BusinessScope struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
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
