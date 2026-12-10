package mediaflow

import "encoding/json"

func StoryboardMediaCallArguments(a Args) ([]byte, error) {
	raw, err := cloudAgentMediaCallArguments(a)
	if err != nil || a.StoryboardNodeID == "" {
		return raw, err
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(raw, &fields); err != nil {
		return nil, err
	}
	for _, key := range []string{"prompt", "sourceNodeId", "referenceNodeIds", "referenceTransientIds", "durationSeconds"} {
		delete(fields, key)
	}
	return json.Marshal(fields)
}
