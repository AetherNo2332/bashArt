package budget

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

type TokenAnchor struct {
	TaskID              string `json:"taskId"`
	Step                int    `json:"step"`
	InputTokens         int64  `json:"inputTokens"`
	CachedTokens        int64  `json:"cachedTokens"`
	OutputTokens        int64  `json:"outputTokens"`
	EstimatedTokens     int    `json:"estimatedTokens"`
	SourceBytes         int    `json:"sourceBytes"`
	Accepted            bool   `json:"accepted"`
	RejectReason        string `json:"rejectReason,omitempty"`
	Signature           string `json:"signature,omitempty"`
	Model               string `json:"model,omitempty"`
	ChannelID           string `json:"channelId,omitempty"`
	ContextWindowTokens int    `json:"contextWindowTokens,omitempty"`
}

type ModelSelection struct{ Model, ChannelID, ChannelModelKey, LogicalModelID string }

func InheritTokenAnchor(anchor *TokenAnchor, previous, next ModelSelection) *TokenAnchor {
	if anchor == nil || !anchor.Accepted || anchor.InputTokens <= 0 || previous != next {
		return nil
	}
	copy := *anchor
	copy.Step = 0
	return &copy
}
func RequestSignature(selection ModelSelection, channel, model, system string, tools []byte) string {
	raw, _ := json.Marshal(strings.Join([]string{selection.Model, selection.ChannelID, selection.ChannelModelKey, selection.LogicalModelID, channel, model, system, string(tools)}, "\x00"))
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type AnchorTransition struct{ Kind, Reason, Text string }

func ExpireTokenAnchor(anchor *TokenAnchor, model, channel string) (AnchorTransition, bool) {
	if anchor == nil || !anchor.Accepted {
		return AnchorTransition{}, false
	}
	kind := ""
	switch {
	case anchor.Model != "" && model != "" && anchor.Model != model:
		anchor.RejectReason = "模型已变化，锚点作废"
		kind = "model_changed"
	case anchor.ChannelID != "" && channel != "" && anchor.ChannelID != channel:
		anchor.RejectReason = "供应线路已变化，锚点作废"
		kind = "route_changed"
	default:
		return AnchorTransition{}, false
	}
	anchor.Accepted = false
	return AnchorTransition{kind, "anchor_signature_changed", anchor.RejectReason}, true
}
func ProjectedInputTokens(estimated int, anchor *TokenAnchor) (int, string) {
	if anchor == nil || !anchor.Accepted || anchor.InputTokens <= 0 {
		return estimated, "estimate"
	}
	return int(anchor.InputTokens), "provider"
}
