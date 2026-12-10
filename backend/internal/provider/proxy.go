package provider

import (
	"net/http"
	"strings"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/model"
	"yingce/backend/internal/protocol"
)

type ProxyPolicy struct{ Registry func() *protocol.Registry }

func (p *ProxyPolicy) metadata(id string) (protocol.Metadata, bool) {
	if p == nil || p.Registry == nil {
		return protocol.Metadata{}, false
	}
	registry := p.Registry()
	if registry == nil {
		return protocol.Metadata{}, false
	}
	adapter, ok := registry.Resolve(id)
	if !ok {
		return protocol.Metadata{}, false
	}
	return adapter.Metadata(), true
}
func (p *ProxyPolicy) SystemProxyDeclaredPostPaths(id model.ChannelInterfaceType) []string {
	metadata, ok := p.metadata(string(id))
	if !ok || metadata.Execution != "declarative" {
		return nil
	}
	paths := make([]string, 0, 2)
	for _, summary := range []string{metadata.Create, metadata.Agent} {
		method, path, found := strings.Cut(strings.TrimSpace(summary), " ")
		if !found || !strings.EqualFold(strings.TrimSpace(method), http.MethodPost) {
			continue
		}
		if next := SystemProxyComparablePath(path); next != "" && !generation.ContainsCapabilityString(paths, next) {
			paths = append(paths, next)
		}
	}
	return paths
}
func SystemProxyComparablePath(path string) string {
	path = strings.TrimSpace(path)
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	if path == "" || !strings.HasPrefix(path, "/") {
		return ""
	}
	if prefix := RequestAPIPathPrefix(path); prefix != "" {
		path = strings.TrimPrefix(path, path[:len(prefix)])
	}
	path = "/" + strings.Trim(path, "/")
	if path == "/" {
		return ""
	}
	return path
}
func (p *ProxyPolicy) ApplySystemProxyAuth(req *http.Request, channel *model.ModelChannel, id model.ChannelInterfaceType) error {
	if req == nil || channel == nil {
		return generation.ErrExecutionUnavailable
	}
	if metadata, ok := p.metadata(string(id)); ok && metadata.Execution == "declarative" && strings.TrimSpace(metadata.Auth.Type) != "" {
		return generation.ApplyProtocolAuth(req, generation.Config{APIKey: channel.APIKey, SecretKey: channel.SecretKey, APIFormat: generation.ChannelAPIFormatForProtocol(channel.APIFormat, id)}, metadata.Auth)
	}
	ApplySystemProxyBuiltinAuth(req, channel.APIKey, id)
	return nil
}
func ApplySystemProxyBuiltinAuth(req *http.Request, key string, id model.ChannelInterfaceType) {
	switch id {
	case model.ChannelInterfaceGeminiVeo, model.ChannelInterfaceGeminiImage:
		req.Header.Set("x-goog-api-key", key)
	case model.ChannelInterfaceClaudeAPI:
		req.Header.Set("x-api-key", key)
		req.Header.Set("anthropic-version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
}
func SystemProxyChatCompletionPath(path string) bool {
	return protocol.TextWireForPath(path) == protocol.TextWireChatCompletion
}
