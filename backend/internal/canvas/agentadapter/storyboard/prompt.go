package storyboard

import (
	"fmt"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/contract"
	"yingce/backend/internal/canvas/references"
)

func (a *Adapter) ProviderPrompt(prompt string, bindings []contract.ReferenceBinding, refs map[string]any) (string, error) {
	slots := map[string]string{}
	for _, kind := range []struct{ field, label string }{{"referenceImages", "图片"}, {"referenceVideos", "视频"}, {"referenceAudios", "音频"}} {
		for i, ref := range mapsOf(refs[kind.field]) {
			id := kernel.StringValue(ref["id"])
			if slots[id] == "" {
				slots[id] = fmt.Sprintf("@%s%d", kind.label, i+1)
			}
		}
	}
	resolved, err := references.ResolvePromptHandles(prompt, bindings, slots)
	if err != nil {
		return "", a.ReferenceError(err)
	}
	return resolved, nil
}
