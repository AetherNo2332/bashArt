package sessiontools

import (
	"strings"
	"sync"
)

func StrictKey(channelID, modelKey string) string {
	return strings.TrimSpace(channelID) + "|" + strings.TrimSpace(modelKey)
}
func StrictRejected(cache *sync.Map, channelID, modelKey string) bool {
	if cache == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(modelKey) == "" {
		return false
	}
	_, found := cache.Load(StrictKey(channelID, modelKey))
	return found
}
func RememberStrictRejected(cache *sync.Map, channelID, modelKey string) {
	if cache == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(modelKey) == "" {
		return
	}
	cache.Store(StrictKey(channelID, modelKey), true)
}
func StrictCompatibility(messages ...string) bool {
	message := strings.ToLower(strings.Join(messages, " "))
	if !strings.Contains(message, "strict") {
		return false
	}
	for _, marker := range []string{"unknown", "unrecognized", "unexpected", "not supported", "unsupported", "invalid", "extra"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}
