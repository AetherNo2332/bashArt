package bootstrap

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"yingce/backend/internal/agent/sessionprincipal"
	sessionprincipalstore "yingce/backend/internal/agent/sessionprincipal/store"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/canvas/mediaversions"
	"yingce/backend/internal/canvas/storyboard"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type step17StoryboardTasks struct {
	repo *repository.Repository
	svc  *Host
}

func step17StoryboardText(value any) string {
	text, _ := value.(string)
	return text
}

func newStep17StoryboardTasks(svc *Host) func(*repository.Repository) (mediaflow.StoryboardTaskHost, error) {
	return func(repo *repository.Repository) (mediaflow.StoryboardTaskHost, error) {
		if svc == nil || repo == nil || svc.AgentCanvasCommandsForStore == nil || svc.AgentMediaForStore == nil {
			return nil, mediaflow.ErrUnavailable
		}
		return &step17StoryboardTasks{repo, svc}, nil
	}
}
func step17StoryboardObjects(value any) []map[string]any {
	result := []map[string]any{}
	switch rows := value.(type) {
	case []any:
		for _, row := range rows {
			if item, ok := row.(map[string]any); ok {
				result = append(result, item)
			}
		}
	case []map[string]any:
		return rows
	}
	return result
}
func step17StoryboardFindNode(doc commands.Document, id string) map[string]any {
	for _, node := range step17StoryboardObjects(doc["nodes"]) {
		if step17StoryboardText(node["id"]) == id {
			return node
		}
	}
	return nil
}
func (h *step17StoryboardTasks) PrepareInput(ctx context.Context, p identity.Principal, doc, request json.RawMessage) (json.RawMessage, error) {
	if h == nil || h.repo == nil || h.svc == nil {
		return nil, mediaflow.ErrUnavailable
	}
	var scope struct {
		Command struct {
			CanvasID string `json:"canvasId"`
		} `json:"command"`
	}
	if err := json.Unmarshal(request, &scope); err != nil {
		return nil, err
	}
	return mediaflow.PrepareStoryboardInput(h, p.OwnerID, scope.Command.CanvasID, doc, request)
}

func (h *step17StoryboardTasks) StoryboardProject(userID, canvasID string) (string, error) {
	canvas, err := h.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return "", err
	}
	return canvas.ProjectID, nil
}
func (h *step17StoryboardTasks) Reference(userID, projectID string, node json.RawMessage) (json.RawMessage, string, error) {
	return (&step17MediaReferences{h.repo}).Reference(userID, projectID, node)
}
func (h *step17StoryboardTasks) Materialize(task *model.Task) error {
	if h == nil || h.repo == nil || h.svc == nil || task == nil {
		return mediaflow.ErrUnavailable
	}
	return (&step17MediaStoryboard{repo: h.repo, svc: h.svc}).Materialize(task)
}
func (h *step17StoryboardTasks) project(tx *repository.Repository, userID, canvasID string, doc commands.Document, refs map[string]any, plan mediaflow.Plan, task *model.Task) error {
	runtime, err := h.svc.AgentMediaForStore(tx)
	if err != nil {
		return err
	}
	if runtime == nil {
		return mediaflow.ErrUnavailable
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	references, err := json.Marshal(refs)
	if err != nil {
		return err
	}
	raw, err = runtime.ProjectBoundDocument(userID, canvasID, raw, references, plan, task)
	if err != nil {
		return err
	}
	var next map[string]any
	if err = json.Unmarshal(raw, &next); err != nil {
		return err
	}
	clear(doc)
	for key, value := range next {
		doc[key] = value
	}
	return nil
}
func (h *step17StoryboardTasks) Register(run *model.CloudAgentExecution, canvasID string, plan mediaflow.Plan, task *model.Task) error {
	if h == nil || h.repo == nil || h.svc == nil || run == nil || task == nil || !h.repo.InTransaction() {
		return mediaflow.ErrUnavailable
	}
	repo := h.repo
	epoch, err := repo.CommandEpoch(run.UserID, canvasID)
	if err != nil {
		return err
	}
	target := plan.Args.NodeID
	consumerValue := storyboard.ConsumerRef{}
	if plan.Args.StoryboardNodeID != "" {
		target = plan.Args.StoryboardNodeID
		consumerValue = storyboard.ConsumerRef{Kind: string(storyboard.Consumer), RowID: plan.Args.StoryboardRowID, Field: plan.Args.Mode + "NodeId", OutputNodeID: plan.Args.NodeID}
	}
	binding, err := storyboard.NewCanvasTaskBindingForTask(task, run.UserID, storyboard.CanvasBinding{
		CanvasID: canvasID, Epoch: epoch.Epoch, ActorID: run.UserID, ClientID: "agent:" + run.ID, OperationID: plan.CallID,
		TargetNodeID: target, Mode: plan.Args.Mode, Consumer: consumerValue, CreatedAt: time.Now(),
	})
	if err != nil {
		return err
	}
	if err = repo.InsertCanvasTaskBinding(binding); err != nil {
		return err
	}
	var input map[string]any
	if err = json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return err
	}
	for _, field := range []string{"referenceImages", "referenceVideos", "referenceAudios"} {
		for _, ref := range step17StoryboardObjects(input[field]) {
			if id := strings.TrimPrefix(step17StoryboardText(ref["storageKey"]), "resource:"); id != "" {
				if err = repo.SaveCanvasTaskResource(task.ID, run.UserID, id); err != nil {
					return err
				}
			}
		}
	}
	p, err := sessionprincipal.ForRun(sessionprincipalstore.New(repo), run, identity.CapabilityRead, identity.CapabilityWrite)
	if err != nil {
		return err
	}
	cs, err := h.svc.AgentCanvasCommandsForStore(repo)
	if err != nil {
		return err
	}
	if cs == nil {
		return mediaflow.ErrUnavailable
	}
	snap, err := cs.ReadSnapshot(context.Background(), p, canvasID)
	if err != nil {
		return err
	}
	req := commands.Command{Protocol: 1, CanvasID: canvasID, DocumentEpoch: epoch.Epoch, ClientID: p.ClientID, OperationID: "media-version:" + task.ID, BaseRevision: snap.Revision}
	_, _, err = cs.ExecuteHostPolicy(context.Background(), p, req, commands.HostPolicy{RequireNormalizedReferences: true, CheckCommandVersions: true}, "task_submit", map[string]any{"taskId": task.ID, "intent": plan.Args.Intent}, false, func(tx *repository.Repository, doc commands.Document) (commands.Document, map[string]bool, error) {
		if err = h.project(tx, run.UserID, canvasID, doc, input, plan, task); err != nil {
			return nil, nil, err
		}
		node := step17StoryboardFindNode(doc, plan.Args.NodeID)
		scope, err := mediaversions.ScopeForNode(tx, run.UserID, canvasID, plan.Args.NodeID)
		if err != nil {
			return nil, nil, err
		}
		if err = mediaversions.CheckAdmission(tx, scope, node, plan.Args.Intent, task.ID); err != nil {
			return nil, nil, kernel.BadAuthRequest(err.Error())
		}
		base, err := mediaversions.Begin(node, *task, step17StoryboardObjects(doc["nodes"]))
		if err != nil {
			return nil, nil, kernel.BadAuthRequest(err.Error())
		}
		// 提交时冻结当前版本：写回时若用户期间手动换过版本，新结果只进入历史（决定 3）。
		if err = tx.UpdateCanvasTaskBindingMediaVersion(task.ID, run.UserID, base.Encode()); err != nil {
			return nil, nil, err
		}
		if plan.Args.StoryboardNodeID != "" {
			_, _, rows, err := storyboardagent.NodeFromDocument(doc, plan.Args.StoryboardNodeID)
			if err != nil {
				return nil, nil, err
			}
			for _, row := range rows {
				if step17StoryboardText(row["id"]) == plan.Args.StoryboardRowID {
					row["taskId"], row["taskStatus"], row["status"] = task.ID, string(task.Status), "loading"
				}
			}
		}
		return doc, map[string]bool{"node:" + plan.Args.NodeID: true, "node:" + target: true}, nil
	})
	return err
}
