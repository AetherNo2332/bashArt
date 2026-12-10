package geminicache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
)

func geminiCacheUsable(cache *model.CloudAgentGeminiCache) bool {
	return cache != nil && ValidateResourceName(cache.ResourceName) == nil && cache.ExpireTime.After(time.Now().Add(30*time.Second))
}

func geminiStableAgentPrefix(body map[string]any) (map[string]any, []byte, bool, error) {
	stable := make(map[string]any, 3)
	for _, key := range []string{"systemInstruction", "tools", "toolConfig"} {
		value, exists := body[key]
		if !exists || value == nil {
			continue
		}
		stable[key] = value
	}
	if len(stable) == 0 {
		return nil, nil, false, nil
	}
	stableBytes, err := json.Marshal(stable)
	if err != nil {
		return nil, nil, false, fmt.Errorf("生成 Gemini 缓存身份失败：%w", err)
	}
	return stable, stableBytes, true, nil
}

func geminiAgentCacheKey(config Config, userID string, stable map[string]any) (string, string, error) {
	credentialHash := geminiCacheHash([]byte(config.APIKey))
	normalizedHeaders := make([]outbound.OutboundHeader, 0, len(config.Headers))
	for _, header := range config.Headers {
		normalizedHeaders = append(normalizedHeaders, outbound.OutboundHeader{Name: strings.ToLower(strings.TrimSpace(header.Name)), Value: strings.TrimSpace(header.Value)})
	}
	sort.Slice(normalizedHeaders, func(i, j int) bool {
		if normalizedHeaders[i].Name == normalizedHeaders[j].Name {
			return normalizedHeaders[i].Value < normalizedHeaders[j].Value
		}
		return normalizedHeaders[i].Name < normalizedHeaders[j].Name
	})
	identity := map[string]any{
		"formatVersion":  formatVersion,
		"userID":         userID,
		"credentialHash": credentialHash,
		"channelID":      strings.TrimSpace(config.ChannelID),
		"model":          canonicalGeminiModelName(config.Model),
		"baseURL":        strings.TrimRight(strings.TrimSpace(config.BaseURL), "/"),
		"apiFormat":      strings.TrimSpace(config.APIFormat),
		"headers":        normalizedHeaders,
		"stable":         stable,
	}
	identityBytes, err := json.Marshal(identity)
	if err != nil {
		return "", "", fmt.Errorf("生成 Gemini 缓存键失败：%w", err)
	}
	return geminiCacheHash(identityBytes), credentialHash, nil
}

func geminiAgentCacheMinimumTokens(modelName string) int {
	// Keep the gate conservative for unknown model revisions. Skipping an
	// explicit cache is safe; creating one below Google's model-specific
	// minimum makes the whole upstream request fail before generation starts.
	lower := strings.ToLower(strings.TrimSpace(modelName))
	if strings.Contains(lower, "gemini-2.5") {
		return 2048
	}
	return 4096
}

func estimateGeminiCacheTokens(data []byte) int {
	return (len(data) + 3) / 4
}

func geminiCacheHash(value []byte) string {
	digest := sha256.Sum256(value)
	return hex.EncodeToString(digest[:])
}

func ValidateResourceName(resourceName string) error {
	resourceName = strings.TrimSpace(resourceName)
	if !strings.HasPrefix(resourceName, "cachedContents/") {
		return errors.New("Gemini 官方 Prompt Cache 返回了无效资源名")
	}
	suffix := strings.TrimPrefix(resourceName, "cachedContents/")
	if suffix == "" || suffix == "." || suffix == ".." {
		return errors.New("Gemini 官方 Prompt Cache 返回了无效资源名")
	}
	for _, char := range suffix {
		if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') || (char >= '0' && char <= '9') || char == '-' || char == '_' || char == '.' {
			continue
		}
		return errors.New("Gemini 官方 Prompt Cache 返回了无效资源名")
	}
	return nil
}

func canonicalGeminiModelName(value string) string {
	return strings.TrimPrefix(strings.TrimSpace(value), "models/")
}
