package sessionconversation

import (
	"strings"

	"yingce/backend/internal/kernel"
)

// FocusCandidate is one node title match from the business search port.
type FocusCandidate struct{ ID, Name string }

// FocusLookup searches one title inside the conversation's business scope.
type FocusLookup interface {
	Lookup(title string) ([]FocusCandidate, error)
}

// ResolveFocusTitles maps requested canvas titles to unique node IDs. Missing
// and ambiguous titles fail closed with the candidate names/IDs that exist.
func ResolveFocusTitles(lookup FocusLookup, titles []string) ([]string, error) {
	if lookup == nil {
		return nil, ErrUnavailable
	}
	resolved := make([]string, 0, len(titles))
	for _, title := range titles {
		candidates, err := lookup.Lookup(title)
		if err != nil {
			return nil, err
		}
		ids := make([]string, 0, 1)
		names := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			names = append(names, candidate.Name)
			if candidate.Name == title {
				ids = append(ids, candidate.ID)
			}
		}
		if len(ids) == 0 {
			return nil, kernel.BadAuthRequest("找不到标题为「" + title + "」的节点；候选：" + strings.Join(names, "、"))
		}
		if len(ids) > 1 {
			return nil, kernel.BadAuthRequest("标题「" + title + "」有歧义，请写完整后再试；候选 ID：" + strings.Join(ids, "、"))
		}
		resolved = append(resolved, ids[0])
	}
	return resolved, nil
}
