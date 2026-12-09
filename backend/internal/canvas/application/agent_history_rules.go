package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
)

type DocumentHistoryInput struct {
	CanvasID                 string
	Current, Before, Desired json.RawMessage
	Now                      time.Time
}

type DocumentHistoryMutation struct {
	Document         json.RawMessage
	Title, ProjectID *string
	NoOp             bool
}

// PrepareDocumentHistory excludes bookkeeping from concurrency and no-op checks.
// Unknown fields stay in the document; only persisted row attributes are trimmed.
func PrepareDocumentHistory(input DocumentHistoryInput) (DocumentHistoryMutation, error) {
	current, err := historyDocument(input.Current)
	if err != nil {
		return DocumentHistoryMutation{}, err
	}
	desired, err := historyDocument(input.Desired)
	if err != nil {
		return DocumentHistoryMutation{}, err
	}
	if len(input.Before) > 0 && strings.TrimSpace(string(input.Before)) != "null" {
		before, err := historyDocument(input.Before)
		if err != nil {
			return DocumentHistoryMutation{}, err
		}
		if !reflect.DeepEqual(historyContent(current), historyContent(before)) {
			return DocumentHistoryMutation{}, ErrDocumentConflict
		}
	}
	if reflect.DeepEqual(historyContent(desired), historyContent(current)) {
		return DocumentHistoryMutation{NoOp: true}, nil
	}
	delete(desired, "revision")
	delete(desired, "remoteContentHash")
	desired["id"], desired["updatedAt"] = input.CanvasID, input.Now.Format(time.RFC3339Nano)
	out := DocumentHistoryMutation{}
	if title, ok := desired["title"].(string); ok {
		value := strings.TrimSpace(title)
		out.Title = &value
	}
	if projectID, ok := desired["projectId"].(string); ok {
		value := strings.TrimSpace(projectID)
		out.ProjectID = &value
	}
	out.Document, err = json.Marshal(desired)
	return out, err
}

func historyDocument(raw json.RawMessage) (map[string]any, error) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		return nil, kernel.BadAuthRequest("画布数据格式无效")
	}
	return doc, nil
}

func historyContent(doc map[string]any) map[string]any {
	out := make(map[string]any, len(doc))
	for key, value := range doc {
		if key != "updatedAt" && key != "revision" && key != "remoteContentHash" {
			out[key] = value
		}
	}
	return out
}
