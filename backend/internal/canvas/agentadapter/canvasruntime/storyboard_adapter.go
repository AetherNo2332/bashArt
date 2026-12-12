package canvasruntime

import (
	"encoding/json"
	"errors"
	"reflect"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
)

var ErrStoryboardHostUnavailable = errors.New("Agent storyboard host is not configured")

type StoryboardAdapterHost interface {
	ReferenceAvailabilityHost
	SaveStoryboardDocument(*repository.Repository, *model.CanvasProject, json.RawMessage) (json.RawMessage, error)
	StoryboardCharacterVersion(*repository.Repository, string, json.RawMessage) (json.RawMessage, error)
}

func storyboardHostMissing(host StoryboardAdapterHost) bool {
	if host == nil {
		return true
	}
	v := reflect.ValueOf(host)
	switch v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Interface, reflect.Chan:
		return v.IsNil()
	}
	return false
}
func NewStoryboardAdapter(host StoryboardAdapterHost) (*storyboardagent.Adapter, error) {
	if storyboardHostMissing(host) {
		return nil, ErrStoryboardHostUnavailable
	}
	adapter, err := storyboardagent.New(storyboardagent.Host{
		CanvasHash: cloudAgentCanvasHash, CanvasContent: cloudAgentCanvasContent,
		FieldError: cloudAgentFieldError, JSONArgumentError: cloudAgentJSONArgumentError,
		ArgumentError:              func(err error) error { return NewArgumentError(err) },
		SnapshotConflict:           cloudAgentSnapshotConflictError,
		ValidateReferenceMigration: validateCloudAgentReferenceMigration,
		SaveDocument: func(tx *repository.Repository, canvas *model.CanvasProject, document map[string]any, _ platform.RuntimePolicySetting) error {
			raw, err := json.Marshal(document)
			if err != nil {
				return err
			}
			saved, err := host.SaveStoryboardDocument(tx, canvas, raw)
			if err != nil {
				return err
			}
			var next map[string]any
			if err = json.Unmarshal(saved, &next); err != nil {
				return err
			}
			clear(document)
			for key, value := range next {
				document[key] = value
			}
			return nil
		}, CreateNode: createStoryboardAdapterNode,
		ReferenceResolver: func(repo *repository.Repository, userID, canvasID string, doc map[string]any) func(references.Scope) map[string]any {
			reader := newCloudAgentReferenceReader(repo, userID, canvasID, doc, host)
			return reader.resolve
		},
		CharacterVersion: func(repo *repository.Repository, userID string, node map[string]any) (map[string]any, error) {
			raw, err := json.Marshal(node)
			if err != nil {
				return nil, err
			}
			raw, err = host.StoryboardCharacterVersion(repo, userID, raw)
			if err != nil {
				return nil, err
			}
			var value map[string]any
			err = json.Unmarshal(raw, &value)
			return value, err
		},
		FullState: func(board map[string]any, count int) map[string]any {
			return cloudAgentStoryboardState(board, 0, cloudAgentProjectionDetail, count)
		},
		ComposeVideo: cloudAgentConnectionComposer,
	})
	return adapter, err
}

func createStoryboardAdapterNode(doc map[string]any, args storyboardagent.CreateArgs, rows []any) map[string]any {
	position, _ := cloudAgentArrangeAddNodePosition(doc, nil, agentCanvasOp{ID: args.NodeID, NodeType: "script", X: args.X, Y: args.Y}, nil)
	if args.X != nil {
		position.X, position.Y = *args.X, *args.Y
	}
	return creationAddedNode(canvasRuleCreateNode{
		Type: "add_node", ID: args.NodeID, NodeType: "script", Title: args.Title, X: &position.X, Y: &position.Y,
		Metadata: map[string]any{"storyboard": map[string]any{
			"rows": rows, "visibleColumns": capability.StoryboardDefaultColumnValues(), "referenceNodeIds": []any{},
		}},
	})
}
