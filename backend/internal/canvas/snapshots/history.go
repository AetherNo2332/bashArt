package snapshots

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"strings"
	"time"

	"log/slog"
	"strconv"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

const (
	CanvasHistoryLimit    = 20
	CanvasHistoryInterval = 5 * time.Minute
)

// ForceCapture reports reasons representing auditable preimages that must bypass throttling.
func ForceCapture(reason string) bool {
	switch reason {
	case "before_restore", "before_resource_repair", "before_shot_migration":
		return true
	default:
		return false
	}
}

// MergeRowMetadata overlays authoritative row metadata columns onto a document map.
func MergeRowMetadata(project model.CanvasProject, doc map[string]any) (json.RawMessage, error) {
	if doc == nil {
		return nil, kernel.BadAuthRequest("画布数据格式错误")
	}
	merged := maps.Clone(doc)
	merged["id"] = project.ID
	merged["title"] = project.Title
	merged["projectId"] = project.ProjectID
	merged["revision"] = project.Revision
	merged["createdAt"] = project.CreatedAt
	merged["updatedAt"] = project.UpdatedAt
	return json.Marshal(merged)
}

// MergeRawRowMetadata overlays authoritative row metadata columns onto a raw JSON object string.
func MergeRawRowMetadata(project model.CanvasProject, rawJSON string) (json.RawMessage, error) {
	metadata := []struct {
		key   string
		value any
	}{
		{key: "id", value: project.ID},
		{key: "title", value: project.Title},
		{key: "projectId", value: project.ProjectID},
		{key: "revision", value: project.Revision},
		{key: "createdAt", value: project.CreatedAt},
		{key: "updatedAt", value: project.UpdatedAt},
	}
	replacements := make(map[string]json.RawMessage, len(metadata))
	for _, item := range metadata {
		encoded, err := json.Marshal(item.value)
		if err != nil {
			return nil, err
		}
		replacements[item.key] = encoded
	}
	decoder := json.NewDecoder(strings.NewReader(rawJSON))
	opening, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if opening != json.Delim('{') {
		return nil, kernel.BadAuthRequest("画布数据格式错误")
	}
	result := make([]byte, 0, len(rawJSON)+128)
	result = append(result, '{')
	written := make(map[string]struct{}, len(replacements))
	first := true
	appendField := func(key string, value json.RawMessage) error {
		if !first {
			result = append(result, ',')
		}
		first = false
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return err
		}
		result = append(result, encodedKey...)
		result = append(result, ':')
		result = append(result, value...)
		return nil
	}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		key, ok := token.(string)
		if !ok {
			return nil, kernel.BadAuthRequest("画布数据格式错误")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		if replacement, exists := replacements[key]; exists {
			if _, duplicate := written[key]; duplicate {
				continue
			}
			value = replacement
			written[key] = struct{}{}
		}
		if err := appendField(key, value); err != nil {
			return nil, err
		}
	}
	closing, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if closing != json.Delim('}') {
		return nil, kernel.BadAuthRequest("画布数据格式错误")
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, kernel.BadAuthRequest("画布数据格式错误")
		}
		return nil, err
	}
	for _, item := range metadata {
		if _, exists := written[item.key]; exists {
			continue
		}
		if err := appendField(item.key, replacements[item.key]); err != nil {
			return nil, err
		}
	}
	result = append(result, '}')
	return json.RawMessage(result), nil
}

func historyContent(project model.CanvasProject, doc map[string]any) ([]byte, error) {
	raw, err := MergeRowMetadata(project, doc)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}
	for _, key := range []string{"revision", "updatedAt", "createdAt", "viewport", "remoteContentHash"} {
		delete(payload, key)
	}
	return json.Marshal(payload)
}

// RetainReadyResources keeps only ready resources owned by userID from resourceIDs.
func RetainReadyResources(repo *repository.Repository, userID string, resourceIDs []string) ([]string, error) {
	if len(resourceIDs) == 0 {
		return nil, nil
	}
	resources, err := repo.ResourcesForUserIDs(userID, resourceIDs)
	if err != nil {
		return nil, err
	}
	ready := make(map[string]struct{}, len(resources))
	for _, resource := range resources {
		if resource.Status == model.ResourceStatusReady {
			ready[resource.ID] = struct{}{}
		}
	}
	retained := resourceIDs[:0]
	for _, id := range resourceIDs {
		if _, exists := ready[id]; exists {
			retained = append(retained, id)
		}
	}
	return retained, nil
}

// CanvasSnapshotBaseline is the explicit field-row projection captured with a
// history snapshot. It is a projection anchor, not a second business truth:
// history reads assemble it and replay the append-only action log on top.
type CanvasSnapshotBaseline struct {
	Revision int64                `json:"revision"`
	EventSeq int64                `json:"eventSeq,omitempty"`
	Entities []model.CanvasEntity `json:"entities,omitempty"`
	Fields   []model.CanvasField  `json:"fields,omitempty"`
}

// EncodeCanvasSnapshotBaseline serializes the field-row baseline for storage.
func EncodeCanvasSnapshotBaseline(baseline CanvasSnapshotBaseline) (string, error) {
	raw, err := json.Marshal(baseline)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DecodeCanvasSnapshotBaseline reads a stored field-row baseline.
func DecodeCanvasSnapshotBaseline(raw string) (CanvasSnapshotBaseline, error) {
	var baseline CanvasSnapshotBaseline
	if err := json.Unmarshal([]byte(raw), &baseline); err != nil {
		return CanvasSnapshotBaseline{}, err
	}
	return baseline, nil
}

const snapshotBaselineEpoch = "snapshot-baseline"

// snapshotBaselineFromDocument decomposes an assemble-compatible document into
// entity/field rows. The original document is neither mutated nor persisted twice.
func snapshotBaselineFromDocument(raw []byte, project model.CanvasProject, eventSeq int64) (CanvasSnapshotBaseline, error) {
	var doc map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&doc); err != nil {
		return CanvasSnapshotBaseline{}, err
	}
	entities, fields, err := fieldsource.FlattenDocument(
		project.ID, snapshotBaselineEpoch, doc, project.Revision,
		"snapshot:"+project.ID+":"+strconv.FormatInt(project.Revision, 10),
		project.UpdatedAt, nil,
	)
	if err != nil {
		return CanvasSnapshotBaseline{}, err
	}
	return CanvasSnapshotBaseline{Revision: project.Revision, EventSeq: eventSeq, Entities: entities, Fields: fields}, nil
}

// BuildSnapshot constructs a CanvasSnapshot for beforeDoc -> afterDoc if content changed.
// eventSeq anchors the action log replay point; a zero value lets the reader fall
// back to a timestamp filter for snapshots captured before epochs were available.
func BuildSnapshot(before *model.CanvasProject, beforeDoc map[string]any, after model.CanvasProject, afterDoc map[string]any, reason string, eventSeq int64) (*model.CanvasSnapshot, []string, error) {
	if before == nil {
		if reason != "initial" {
			return nil, nil, nil
		}
		before = &after
		beforeDoc = afterDoc
	}
	oldContent, err := historyContent(*before, beforeDoc)
	if err != nil {
		return nil, nil, err
	}
	newContent, err := historyContent(after, afterDoc)
	if err != nil {
		return nil, nil, err
	}
	if reason != "before_restore" && reason != "initial" && bytes.Equal(oldContent, newContent) {
		return nil, nil, nil
	}
	raw, err := MergeRowMetadata(*before, beforeDoc)
	if err != nil {
		return nil, nil, err
	}
	var counts struct {
		Nodes       []json.RawMessage
		Connections []json.RawMessage
	}
	if err := json.Unmarshal(raw, &counts); err != nil {
		return nil, nil, err
	}
	resources := map[string]struct{}{}
	if err := assets.CollectOwnedDocumentReferences(string(raw), resources); err != nil {
		return nil, nil, err
	}
	baselineJSON := ""
	if baseline, err := snapshotBaselineFromDocument(raw, *before, eventSeq); err != nil {
		// A document that cannot be decomposed keeps the legacy compatibility copy;
		// history reads degrade to PayloadJSON instead of failing the write path.
		slog.Warn("canvas snapshot baseline projection failed; keeping compatibility payload", "canvasID", before.ID, "revision", before.Revision, "error", err)
	} else if encoded, err := EncodeCanvasSnapshotBaseline(baseline); err != nil {
		slog.Warn("canvas snapshot baseline encode failed; keeping compatibility payload", "canvasID", before.ID, "revision", before.Revision, "error", err)
	} else {
		baselineJSON = encoded
	}
	return &model.CanvasSnapshot{
		ID: kernel.NewID(), CanvasID: before.ID, UserID: before.UserID, Revision: before.Revision,
		Title: before.Title, NodeCount: len(counts.Nodes), ConnectionCount: len(counts.Connections),
		PayloadJSON: string(raw), BaselineJSON: baselineJSON, PayloadBytes: len(raw), Reason: reason,
		ContentUpdatedAt: before.UpdatedAt, CreatedAt: after.UpdatedAt,
	}, assets.SortedIDs(resources), nil
}

// SnapshotEventSeq returns the current action-log anchor for a canvas. A missing
// epoch is not an error: the reader falls back to the snapshot timestamp.
func SnapshotEventSeq(repo *repository.Repository, userID, canvasID string) int64 {
	epoch, err := repo.CommandEpoch(userID, canvasID)
	if err != nil || epoch == nil {
		return 0
	}
	return epoch.EventSeq
}

// CaptureDocumentHistory captures a throttled or forced historical snapshot and protects current resources.
func CaptureDocumentHistory(repo *repository.Repository, before *model.CanvasProject, beforeDoc map[string]any, after model.CanvasProject, afterDoc map[string]any, reason string) error {
	snapshot, resourceIDs, err := BuildSnapshot(before, beforeDoc, after, afterDoc, reason, SnapshotEventSeq(repo, after.UserID, after.ID))
	if err != nil {
		return err
	}
	resourceIDs, err = RetainReadyResources(repo, after.UserID, resourceIDs)
	if err != nil {
		return err
	}
	afterRaw, err := json.Marshal(afterDoc)
	if err != nil {
		return err
	}
	current := map[string]struct{}{}
	if err := assets.CollectOwnedDocumentReferences(string(afterRaw), current); err != nil {
		return err
	}
	return repo.CaptureCanvasSnapshot(&after, snapshot, resourceIDs, assets.SortedIDs(current), after.UpdatedAt.Add(-CanvasHistoryInterval), CanvasHistoryLimit, ForceCapture(reason))
}
