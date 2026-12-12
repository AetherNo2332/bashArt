package plugincenter

import "encoding/json"

// DecodePluginViews decodes a serialized plugin list into runtime views. It is
// the pure wire helper composition callers share; callers keep error handling.
func DecodePluginViews(raw json.RawMessage) ([]PluginView, error) {
	var items []PluginView
	err := json.Unmarshal(raw, &items)
	return items, err
}
