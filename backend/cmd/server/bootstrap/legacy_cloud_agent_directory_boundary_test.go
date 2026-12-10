package bootstrap

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"yingce/backend/internal/kernel"
)

func TestAgentCapabilityDirectory128KBoundary(t *testing.T) {
	const limit = 128000
	for _, actual := range []int{limit - 1, limit, limit + 1} {
		t.Run(fmt.Sprint(actual), func(t *testing.T) {
			tools := make([]map[string]any, 16)
			for i := range tools {
				tools[i] = map[string]any{"function": map[string]any{
					"name": fmt.Sprintf("boundary_%d", i), "description": strings.Repeat("x", 7800),
				}}
			}
			raw, _ := json.Marshal(tools)
			last := tools[len(tools)-1]["function"].(map[string]any)
			last["description"] = stringValue(last["description"]) + strings.Repeat("x", actual-len(raw))
			raw, _ = json.Marshal(tools)
			if len(raw) != actual {
				t.Fatalf("目录边界夹具错误: %d != %d", len(raw), actual)
			}
			tokens, err := cloudAgentToolDirectoryCost(tools, "directory-boundary")
			if actual <= limit {
				if err != nil || tokens <= 0 {
					t.Fatalf("128 KB 内的目录被拒绝: tokens=%d err=%v", tokens, err)
				}
				return
			}
			var rejected *kernel.AppError
			if !errors.As(err, &rejected) || rejected.Details["budget"] != "directory_bytes" ||
				rejected.Details["actual"] != actual || rejected.Details["limit"] != limit {
				t.Fatalf("超限目录未返回真实边界: %v", err)
			}
		})
	}
}
