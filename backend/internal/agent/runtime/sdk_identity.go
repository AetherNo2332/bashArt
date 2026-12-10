package runtime

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"yingce/backend/internal/agent/promptcontract"
	"yingce/backend/internal/agent/scope"
)

const SDKContractVersion = "agent-sdk/v1"

type BusinessScope = scope.BusinessScope
type RuleSnapshot = promptcontract.RuleSnapshot

func ExecutionID(userID, key string) string {
	sum := sha256.Sum256([]byte(userID + "\x00" + key))
	return "ag" + hex.EncodeToString(sum[:16])
}

// RequestFingerprint hashes the owner's original request/parent envelope bytes.
func RequestFingerprint(envelope json.RawMessage) string {
	sum := sha256.Sum256(envelope)
	return hex.EncodeToString(sum[:])
}
