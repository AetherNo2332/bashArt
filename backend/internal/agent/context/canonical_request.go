package context

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"yingce/backend/internal/generation"
)

type CanonicalInput struct {
	History []generation.TextMessage
	Prompt  string
}

// CanonicalMessages builds protocol messages without interpreting business scope.
func CanonicalMessages(input CanonicalInput) []generation.TextMessage {
	messages := []generation.TextMessage{}
	for _, item := range input.History {
		if item.Role == "assistant" && strings.TrimSpace(item.Content) == "" {
			continue
		}
		messages = append(messages, item)
	}
	return append(messages, generation.TextMessage{Role: "user", Content: input.Prompt})
}

func PromptCacheKey(parts []string) string {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return fmt.Sprintf("cloud-agent:%x", digest[:24])
}

func PromptPrefixCacheKey(identity, system string, tools json.RawMessage) (string, error) {
	prefix, err := json.Marshal(struct {
		System string          `json:"system"`
		Tools  json.RawMessage `json:"tools"`
	}{system, tools})
	if err != nil {
		return "", err
	}
	prefixHash := sha256.Sum256(prefix)
	cacheHash := sha256.Sum256([]byte(identity + "\x00" + fmt.Sprintf("%x", prefixHash[:])))
	return fmt.Sprintf("cloud-agent:%x", cacheHash[:24]), nil
}
