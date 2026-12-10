package assets

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

// AssetDocumentRepair describes the fields maintained when an existing media
// asset is registered again. An empty MatchStorageKey does not restrict repair.
type AssetDocumentRepair struct {
	Width, Height   int
	MatchStorageKey string
	Project         *AssetProjectRepair
}

type AssetProjectRepair struct {
	ID, Name string
}

// RepairAssetDocumentPayload preserves unknown JSON values, including integers
// beyond float64 precision. Malformed legacy documents remain untouched.
func RepairAssetDocumentPayload(raw json.RawMessage, repair AssetDocumentRepair, now time.Time) (json.RawMessage, bool, error) {
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return raw, false, nil
	}
	var data map[string]json.RawMessage
	_ = json.Unmarshal(payload["data"], &data)
	if repair.MatchStorageKey != "" && strings.TrimSpace(documentRepairString(data["storageKey"])) != repair.MatchStorageKey {
		return raw, false, nil
	}
	changed := repairDocumentDimensions(data, repair.Width, repair.Height)
	if changed {
		encoded, err := json.Marshal(data)
		if err != nil {
			return nil, false, err
		}
		payload["data"] = encoded
	}
	if repair.Project != nil {
		projectChanged, err := repairDocumentProject(payload, *repair.Project)
		if err != nil {
			return nil, false, err
		}
		changed = changed || projectChanged
	}
	if !changed {
		return raw, false, nil
	}
	stamp, err := json.Marshal(now.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return nil, false, err
	}
	payload["updatedAt"] = stamp
	encoded, err := json.Marshal(payload)
	return encoded, err == nil, err
}

func repairDocumentDimensions(data map[string]json.RawMessage, width, height int) bool {
	if data == nil || width <= 0 || height <= 0 {
		return false
	}
	if documentRepairDimension(data["width"]) > 1 && documentRepairDimension(data["height"]) > 1 {
		return false
	}
	data["width"] = json.RawMessage(strconv.Itoa(width))
	data["height"] = json.RawMessage(strconv.Itoa(height))
	return true
}

func documentRepairDimension(raw json.RawMessage) float64 {
	var number float64
	if err := json.Unmarshal(raw, &number); err == nil {
		return number
	}
	value, _ := strconv.ParseFloat(strings.TrimSpace(documentRepairString(raw)), 64)
	return value
}

func documentRepairString(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

func repairDocumentProject(payload map[string]json.RawMessage, project AssetProjectRepair) (bool, error) {
	var metadata map[string]json.RawMessage
	_ = json.Unmarshal(payload["metadata"], &metadata)
	if metadata == nil {
		metadata = make(map[string]json.RawMessage)
	}
	var values []json.RawMessage
	_ = json.Unmarshal(metadata["projectIds"], &values)
	ids := make([]string, 0, len(values))
	for _, value := range values {
		if id := documentRepairString(value); strings.TrimSpace(id) != "" {
			ids = append(ids, id)
		}
	}
	changed := false
	if !slices.Contains(ids, project.ID) {
		encoded, err := json.Marshal(append(ids, project.ID))
		if err != nil {
			return false, err
		}
		metadata["projectIds"] = encoded
		changed = true
	}
	if strings.TrimSpace(documentRepairString(metadata["projectName"])) == "" && strings.TrimSpace(project.Name) != "" {
		encoded, err := json.Marshal(project.Name)
		if err != nil {
			return false, err
		}
		metadata["projectName"] = encoded
		changed = true
	}
	if !changed {
		return false, nil
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return false, err
	}
	payload["metadata"] = encoded
	return true, nil
}
