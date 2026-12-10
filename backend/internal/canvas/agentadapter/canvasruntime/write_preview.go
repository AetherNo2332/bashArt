package canvasruntime

import (
	"encoding/json"
	"errors"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/repository"
)

var ErrWritePreviewUnavailable = errors.New("canvas write preview capability is unavailable")

// WritePreviewHost binds external director/shortplay capabilities to this
// operation. Neither capability receives a Service or another domain's store.
type WritePreviewHost interface {
	Director(Call) (agentadapter.MutationPreview, error)
	Shortplay(Call) (agentadapter.MutationPreview, error)
}

type WritePreviewScope struct {
	UserID, CanvasID, RunID string
	Isolated                bool
	Ledger                  json.RawMessage
	Identity                NodeModelHost
	Projection              NodeProjectionHost
}

func PrepareWritePreview(repo *repository.Repository, scope WritePreviewScope, call Call, host WritePreviewHost) (agentadapter.MutationPreview, error) {
	if repo == nil {
		return agentadapter.MutationPreview{}, ErrWritePreviewUnavailable
	}
	context, err := writePreviewContext(scope)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	switch call.Function.Name {
	case "canvas_build_board":
		return PreviewBuildBoard(repo, scope.UserID, scope.CanvasID, call)
	case "canvas_bind_asset":
		plan, err := prepareCloudAgentAssetBinding(repo, scope.UserID, scope.CanvasID, call, scope.Isolated)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return plan.Preview, nil
	case "canvas_undo", "canvas_redo":
		plan, err := prepareCloudAgentHistory(repo, scope.UserID, scope.CanvasID, scope.RunID, call)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return plan.Preview, nil
	case "canvas_edit_batch_table":
		plan, err := prepareCloudAgentBatchTableEdit(repo, scope.UserID, scope.CanvasID, call)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return plan.Preview, nil
	case "canvas_create_character":
		return prepareCharacterWritePreview(repo, scope, call, host)
	case "director":
		if host == nil {
			return agentadapter.MutationPreview{}, ErrWritePreviewUnavailable
		}
		return host.Director(call)
	case "canvas_arrange_nodes":
		plan, err := prepareCloudAgentArrangeNodes(repo, scope.UserID, scope.CanvasID, call)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return plan.Preview, nil
	case "shortplay_asset":
		if host == nil {
			return agentadapter.MutationPreview{}, ErrWritePreviewUnavailable
		}
		return host.Shortplay(call)
	case "canvas":
		plan, err := prepareCloudAgentCanvasCommandPlan(repo, scope.UserID, scope.CanvasID, call, context)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return plan.Preview, nil
	default:
		plan, err := prepareCloudAgentCanvasMutation(repo, scope.UserID, scope.CanvasID, call, context)
		if err != nil {
			return agentadapter.MutationPreview{}, err
		}
		return plan.Preview, nil
	}
}

func prepareCharacterWritePreview(repo *repository.Repository, scope WritePreviewScope, call Call, host WritePreviewHost) (agentadapter.MutationPreview, error) {
	character, ok := host.(MediaCharacterHost)
	if !ok {
		return agentadapter.MutationPreview{}, ErrWritePreviewUnavailable
	}
	plan, err := prepareCloudAgentCharacterCreate(repo, scope.UserID, scope.CanvasID, call, character)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	return plan.Preview, nil
}

func writePreviewContext(scope WritePreviewScope) (*WriteContext, error) {
	var ledger *CanvasReadLedger
	if len(scope.Ledger) > 0 {
		if err := json.Unmarshal(scope.Ledger, &ledger); err != nil {
			return nil, err
		}
	}
	return &WriteContext{Ledger: ledger, RequireRead: true, Models: NewNodeModels(scope.Identity, scope.Projection)}, nil
}
