package generation

import (
	"encoding/json"
	"strings"
)

func ResolveAgentResourcePlaceholders(input Input, hydrate bool) (Input, error) {
	if input.AgentRequests == nil {
		return input, nil
	}
	raw, err := json.Marshal(input.AgentRequests)
	if err != nil {
		return input, err
	}
	if hydrate && !strings.Contains(string(raw), `"resource:`) {
		return input, nil
	}
	refs := make([]ResourcePlaceholderReference, 0, len(input.ReferenceImages))
	for _, media := range input.ReferenceImages {
		refs = append(refs, ResourcePlaceholderReference{StorageKey: media.StorageKey, DataURL: media.DataURL, URL: media.URL})
	}
	raw, err = ResolveResourcePlaceholders(raw, refs, hydrate)
	if err != nil {
		return input, err
	}
	var requests AgentToolRequests
	if err := json.Unmarshal(raw, &requests); err != nil {
		return input, err
	}
	if requests.Canonical != nil && input.AgentRequests.Canonical != nil {
		requests.Canonical.PassReasoning = input.AgentRequests.Canonical.PassReasoning
	}
	input.AgentRequests = &requests
	return input, nil
}
