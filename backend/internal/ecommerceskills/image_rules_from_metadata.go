package ecommerceskills

import "encoding/json"

func ImageRulesFromMetadata(metadata map[string]any) string {
	raw, err := json.Marshal(metadata["ecommerceManagedSkills"])
	if err != nil {
		return ""
	}
	var calls []ManagedInvocation
	if json.Unmarshal(raw, &calls) != nil {
		return ""
	}
	return ImageExecutionRules(calls)
}
