// axis: channeladmin.protocol | root: T

// Package protocol holds the closed set of protocol identifiers accepted when
// an admin batch-updates channel models. The default set is derived from the
// installed protocol registry: the built-in provider adapter metadata IDs for
// surface admin.system-channel plus the generated protocol manifests. An
// explicit construction-time allowlist overrides it; unknown strings are never
// admitted.
package protocol

import "strings"

// defaultProtocolIDs mirrors the installed protocol registry declarations
// (capability/provider/module.go and capability/protocol/manifests/generated.go).
// It is a closed fail-closed set, not a free-form protocol parameter.
func defaultProtocolIDs() []string {
	return []string{
		// Built-in provider adapters (admin.system-channel scope).
		"chat-completion",
		"openai-response",
		"claude-api",
		"image.openai",
		"image.gemini",
		"image.ark",
		"image.grok",
		"image.jimeng",
		"video.ark",
		"video.veo",
		"video.minimax",
		"video.newapi",
		"audio.openai",
		"audio.async",
		"audio.doubao-tts",
		// Generated protocol manifest declarations.
		"deepseek-chat",
		"newapi-chat",
		"newapi-video-channel-1",
		"newapi-video-channel-2",
		"newapi-video-sora",
		"openai-image",
		"seedance-videos-compatible",
	}
}

// Deps is the construction input. IDs optionally overrides the built-in
// registry-derived allowlist with the live protocol registry's id set.
type Deps struct {
	IDs []string
}

// T is a frozen, immutable protocol allowlist.
type T struct {
	allowed map[string]bool
}

// New validates and freezes the accepted protocol identifiers.
func New(deps Deps) (*T, error) {
	source := defaultProtocolIDs()
	if len(deps.IDs) > 0 {
		source = deps.IDs
	}
	allowed := make(map[string]bool, len(source))
	for _, raw := range source {
		id := strings.TrimSpace(raw)
		if id != "" {
			allowed[id] = true
		}
	}
	return &T{allowed: allowed}, nil
}

// IsSupported reports whether id is in the frozen allowlist.
func (t *T) IsSupported(id string) bool {
	if t == nil {
		return false
	}
	return t.allowed[strings.TrimSpace(id)]
}
