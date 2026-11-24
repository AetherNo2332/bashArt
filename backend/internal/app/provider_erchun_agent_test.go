package app

import (
	"testing"

	"yingce/backend/internal/protocol"
)

func TestNormalizeErchunAgentParameters(t *testing.T) {
	for _, tc := range []struct {
		name    string
		baseURL string
		wire    string
		limit   any
		want    any
		strip   bool
	}{
		{"canonical", "https://ec.tk66.cn/v1", protocol.TextWireChatCompletion, 16384, 8192, true},
		{"legacy JSON", "https://EC.TK66.CN/v1", protocol.TextWireChatCompletion, float64(16384), 8192, true},
		{"smaller limit", "https://ec.tk66.cn", protocol.TextWireChatCompletion, 4096, 4096, true},
		{"no limit", "https://ec.tk66.cn", protocol.TextWireChatCompletion, nil, nil, true},
		{"other host", "https://ec.tk66.cn.example.com", protocol.TextWireChatCompletion, 16384, 16384, false},
		{"another protocol", "https://ec.tk66.cn", protocol.TextWireResponses, 16384, 16384, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{
				"model": "DeepSeek V4 Pro", "messages": []any{}, "tools": []any{},
				"prompt_cache_key": "test-session", "parallel_tool_calls": true,
			}
			if tc.limit != nil {
				body["max_tokens"] = tc.limit
			}
			normalizeErchunAgentParameters(body, tc.baseURL, tc.wire)
			for _, key := range []string{"prompt_cache_key", "parallel_tool_calls"} {
				if _, sent := body[key]; sent == tc.strip {
					t.Errorf("unexpected presence of %s: %t", key, sent)
				}
			}
			if limit := body["max_tokens"]; limit != tc.want {
				t.Errorf("max_tokens = %v, want %v", limit, tc.want)
			}
			for _, key := range []string{"model", "messages", "tools"} {
				if _, sent := body[key]; !sent {
					t.Errorf("removed required field %s", key)
				}
			}
		})
	}
}
