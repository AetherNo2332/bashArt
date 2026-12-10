package geminicache

import (
	"testing"
	"time"
	"yingce/backend/internal/model"
)

func TestGeminiCacheUsableRejectsInvalidResourceName(t *testing.T) {
	future := time.Now().Add(time.Minute)
	for _, tc := range []struct {
		name     string
		resource string
		want     bool
	}{
		{name: "valid", resource: "cachedContents/cache-1", want: true},
		{name: "missing prefix", resource: "cache-1", want: false},
		{name: "path traversal", resource: "cachedContents/../cache-1", want: false},
		{name: "query", resource: "cachedContents/cache-1?x=1", want: false},
		{name: "empty", resource: "", want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := geminiCacheUsable(&model.CloudAgentGeminiCache{ResourceName: tc.resource, ExpireTime: future})
			if got != tc.want {
				t.Fatalf("geminiCacheUsable(%q) = %v, want %v", tc.resource, got, tc.want)
			}
		})
	}
}
