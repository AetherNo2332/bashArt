package sessionevent

import (
	"encoding/json"
	"strings"
	"yingce/backend/internal/kernel"
)

func BoundPayload(raw json.RawMessage, limit int) (json.RawMessage, error) {
	if len(raw) <= limit {
		return raw, nil
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	bounded := map[string]any{"requiresRefresh": true, "payloadSlimmedBytes": len(raw)}
	for _, key := range []string{"canvasId", "operation", "callId", "text"} {
		var value string
		if json.Unmarshal(payload[key], &value) == nil && strings.TrimSpace(value) != "" {
			bounded[key] = kernel.TruncateRunes(value, 400)
		}
	}
	if _, ok := bounded["text"]; !ok {
		bounded["text"] = "这一步的事件载荷过大，明细已省略；画布内容以服务端为准"
	}
	return json.Marshal(bounded)
}
