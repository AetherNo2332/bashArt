package application

import (
	"encoding/json"
	"strings"
)

// canvasTaskInput is the typed subset of a canvas task input that the
// submission path reads. Everything else stays opaque JSON owned by the task
// and model layers.
type canvasTaskInput struct {
	Config canvasTaskConfig `json:"config"`
}

type canvasTaskConfig struct {
	ChannelID string
	Model     string
}

// UnmarshalJSON mirrors the previous map decode: a missing, null or
// non-object config selects nothing, and non-string fields trim to empty
// instead of failing the whole submission.
func (c *canvasTaskConfig) UnmarshalJSON(raw []byte) error {
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return nil
	}
	c.ChannelID = trimStringValue(values["channelId"])
	c.Model = trimStringValue(values["model"])
	return nil
}

func decodeCanvasTaskInput(raw string) (canvasTaskInput, error) {
	var input canvasTaskInput
	err := json.Unmarshal([]byte(raw), &input)
	return input, err
}

func trimStringValue(value any) string {
	s, _ := value.(string)
	return strings.TrimSpace(s)
}
