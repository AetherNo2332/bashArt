package runops

import (
	"context"
	"encoding/json"

	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/agent/sessionprincipal"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	taskmod "yingce/backend/internal/task"
)

// BusinessRead is the persistence adapter behind BusinessReadPort. It is bound
// to one transaction store by the composition root and never retains Host.
type BusinessRead struct {
	repo       *repository.Repository
	principal  sessionprincipal.Store
	commands   *commands.Service
	shortplay  *shortplay.Service
	projection canvasruntime.ReadProjection
}

func NewBusinessRead(repo *repository.Repository, principal sessionprincipal.Store, commandService *commands.Service, shortplayService *shortplay.Service, projection canvasruntime.ReadProjection) (*BusinessRead, error) {
	if missing(repo) || missing(principal) || missing(commandService) || missing(shortplayService) {
		return nil, ErrUnavailable
	}
	return &BusinessRead{repo: repo, principal: principal, commands: commandService, shortplay: shortplayService, projection: projection}, nil
}

func (h *BusinessRead) ReadTask(req ScopedTaskRead, scope func(*model.CloudAgentExecution) (Scope, error)) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	var resolve func(string) (string, string, error)
	if scope != nil {
		resolve = func(id string) (string, string, error) {
			row, err := h.repo.CloudAgent(req.UserID, id)
			if err != nil {
				return "", "", err
			}
			if row == nil {
				return "", "", ErrUnavailable
			}
			s, err := scope(row)
			return s.Type, s.ID, err
		}
	}
	return taskmod.ReadAgentDiagnostic(h, req.UserID, req.Call.Function.Arguments, taskmod.AgentReadScope{Type: req.ScopeType, ID: req.ScopeID, Isolated: req.Isolated}, resolve)
}

func (h *BusinessRead) ReadBatchTable(userID, canvasID, arguments string) (json.RawMessage, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	var args struct {
		NodeID string `json:"nodeId"`
		Offset int    `json:"offset"`
	}
	if err := agenttool.DecodeJSONObject(arguments, &args); err != nil {
		return nil, canvasruntime.CloudAgentJSONArgumentError(err)
	}
	if err := agentruntime.ValidateIdentifier(args.NodeID, "批量创作表节点ID", 80); err != nil || args.Offset < 0 {
		return nil, kernel.BadAuthRequest("批量创作表节点ID或分页参数无效")
	}
	row, _, doc, err := h.repo.CanvasDocumentMap(userID, canvasID)
	if err != nil {
		return nil, err
	}
	if row == nil || doc == nil {
		return nil, ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if _, err = canvasruntime.BatchTableNode(raw, args.NodeID); err != nil {
		return nil, err
	}
	view, err := (canvasruntime.ReadAdapter{Host: h.projection}).State(h.repo, userID, canvasID, doc, 0, []string{args.NodeID}, args.Offset)
	if err != nil {
		return nil, err
	}
	body, err := json.Marshal(view)
	if err != nil {
		return nil, err
	}
	return canvasruntime.BatchTableReadResult(body, args.NodeID)
}

func (h *BusinessRead) ReadAgentTask(userID, id string) (*model.Task, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	row, err := taskmod.New(h.repo).Query(context.Background(), userID, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, ErrUnavailable
	}
	return row, nil
}

func (h *BusinessRead) ReadAgentDiagnostic(task *model.Task) (json.RawMessage, error) {
	if h == nil || h.repo == nil || task == nil {
		return nil, ErrUnavailable
	}
	return json.Marshal(taskmod.Diagnostic(h.repo, task))
}

func (h *BusinessRead) AgentTaskCanvas(id string) (string, string, error) {
	if h == nil || h.repo == nil {
		return "", "", ErrUnavailable
	}
	row, err := h.repo.CanvasTaskBinding(id)
	if err != nil {
		return "", "", err
	}
	if row == nil {
		return "", "", ErrUnavailable
	}
	return row.OwnerID, row.CanvasID, nil
}

func (h *BusinessRead) ReadMediaVersions(userID, runID, canvasID string, args CanvasStateReadArgs) (json.RawMessage, error) {
	if err := ValidateMediaVersionRead(args); err != nil {
		return nil, err
	}
	if h == nil || h.repo == nil || missing(h.principal) || h.commands == nil {
		return nil, sessionprincipal.ErrUnavailable
	}
	principal, err := sessionprincipal.ForState(h.principal, userID, runID, identity.CapabilityRead)
	if err != nil {
		return nil, err
	}
	page, err := h.commands.ReadMediaVersions(context.Background(), principal, canvasID, args.NodeIDs[0])
	if err != nil {
		return nil, kernel.WrapAppError(400, err.Error(), err)
	}
	return json.Marshal(struct {
		NodeID        string             `json:"nodeId"`
		MediaVersions mediaversions.Page `json:"mediaVersions"`
	}{args.NodeIDs[0], page})
}

func (h *BusinessRead) shortplayRead() (*shortplay.Service, error) {
	if h == nil || h.repo == nil {
		return nil, ErrUnavailable
	}
	return shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: h.repo}})
}

func (h *BusinessRead) ListShortplayAssets(userID, canvasID, arguments string) (json.RawMessage, error) {
	s, err := h.shortplayRead()
	if err != nil {
		return nil, err
	}
	return s.ListAgentAssetsRaw(userID, canvasID, arguments)
}

func (h *BusinessRead) PlanShortplayAsset(userID, canvasID, arguments string) (agentadapter.MutationPreview, error) {
	s, err := h.shortplayRead()
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	plan, err := s.PrepareAgentAsset(userID, canvasID, arguments)
	if err != nil {
		return agentadapter.MutationPreview{}, shortplayError(err)
	}
	if plan == nil {
		return agentadapter.MutationPreview{}, ErrUnavailable
	}
	raw, err := json.Marshal(plan.Preview)
	if err != nil {
		return agentadapter.MutationPreview{}, err
	}
	var preview agentadapter.MutationPreview
	err = json.Unmarshal(raw, &preview)
	return preview, err
}

func (h *BusinessRead) ApplyShortplayAsset(userID, canvasID, arguments string) (json.RawMessage, error) {
	if h == nil || h.repo == nil || !h.repo.InTransaction() || h.shortplay == nil || h.commands == nil {
		return nil, ErrUnavailable
	}
	s, err := h.shortplay.WithStore(shortplaypersist.Store{Repository: h.repo}, shortplaypersist.Canvas{Commands: h.commands, Repository: h.repo})
	if err != nil {
		return nil, err
	}
	if s == nil {
		return nil, ErrUnavailable
	}
	raw, err := s.ApplyAgentAssetRaw(userID, canvasID, arguments)
	return raw, shortplayError(err)
}

// shortplayError projects a business validation error into the stable tool
// argument error; other errors stay unchanged.
func shortplayError(err error) error {
	if err == nil {
		return nil
	}
	message, other := shortplay.AgentError(err)
	if message != "" {
		return canvasruntime.NewArgumentError(kernel.BadAuthRequest(message))
	}
	return other
}

var _ BusinessReadPort = (*BusinessRead)(nil)
var _ taskmod.AgentReadPort = (*BusinessRead)(nil)
