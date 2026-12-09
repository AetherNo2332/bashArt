package canvasruntime

import (
	"encoding/json"
	"errors"
	"time"

	"yingce/backend/internal/canvas/agentadapter"
	previsagent "yingce/backend/internal/canvas/agentadapter/previs"
	"yingce/backend/internal/repository"
)

type DirectorRules struct{ adapter *previsagent.Adapter }

func NewDirectorRules(host DirectorCharacterHost) (*DirectorRules, error) {
	if host == nil {
		return nil, errors.New("director requires character version host")
	}
	adapter, err := previsagent.New(previsagent.Host{
		CanvasHash: cloudAgentCanvasHash, AdaptError: cloudAgentPrevisError,
		ResolveCharacterVersion: func(repo *repository.Repository, userID string, node map[string]any) (string, error) {
			return host.CharacterVersion(repo, userID, canvasRuleJSON(node))
		},
	})
	if err != nil {
		return nil, err
	}
	return &DirectorRules{adapter: adapter}, nil
}

type DirectorArgs = cloudAgentDirectorArgs
type DirectorPreview = cloudAgentDirectorPreview
type DirectorPlanSnapshot struct {
	Args                    DirectorArgs
	NodeID, SceneID, ShotID string
	Preview                 agentadapter.MutationPreview
}

func directorPlanSnapshot(plan *cloudAgentDirectorPlan) *DirectorPlanSnapshot {
	return &DirectorPlanSnapshot{Args: plan.Args, NodeID: plan.NodeID, SceneID: plan.SceneID, ShotID: plan.ShotID, Preview: cloudAgentDirectorApprovalPreview(plan)}
}

func (rules *DirectorRules) PrepareMutation(repo *repository.Repository, userID, canvasID, runID string, call Call) (*DirectorPlanSnapshot, error) {
	plan, err := rules.prepareCloudAgentDirectorMutation(repo, userID, canvasID, runID, call)
	if err != nil {
		return nil, err
	}
	return directorPlanSnapshot(plan), nil
}

func (rules *DirectorRules) ApplyMutation(repo *repository.Repository, userID, canvasID, runID string, call Call, writer DocumentWriter, recorder MutationRecorder) (*DirectorPlanSnapshot, json.RawMessage, error) {
	plan, result, err := rules.applyCloudAgentDirectorMutation(repo, userID, canvasID, runID, call, writer, recorder)
	if err != nil {
		return nil, nil, err
	}
	return directorPlanSnapshot(plan), canvasRuleJSON(result), nil
}

func (rules *DirectorRules) Read(repo *repository.Repository, userID, canvasID string, call Call) (json.RawMessage, error) {
	result, err := rules.cloudAgentDirectorRead(repo, userID, canvasID, call)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

// Preview reads the existing adapter result. Browser waiting and checkpoints
// remain in the app execution host.
func (rules *DirectorRules) Preview(repo *repository.Repository, userID, canvasID string, call Call) (json.RawMessage, error) {
	result, err := rules.adapter.Preview(repo, userID, canvasID, previsagent.Call{ID: call.ID, Arguments: call.Function.Arguments})
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func DirectorResolveScene(document json.RawMessage, args DirectorArgs) (json.RawMessage, string, error) {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return nil, "", err
	}
	scene, nodeID, err := cloudAgentDirectorResolveScene(doc, args)
	if err != nil {
		return nil, "", err
	}
	return canvasRuleJSON(scene), nodeID, nil
}

func DirectorToolSchema(readOnly bool) json.RawMessage {
	return canvasRuleJSON(cloudAgentDirectorToolSchema(readOnly))
}
func DirectorContracts(raw json.RawMessage) (json.RawMessage, error) {
	schema, err := canvasRuleObject(raw)
	if err != nil {
		return nil, err
	}
	cloudAgentDirectorContracts(schema)
	return canvasRuleJSON(schema), nil
}

var DirectorDecode = cloudAgentDirectorDecode
var DirectorPreviewTimeout = cloudAgentDirectorPreviewTimeout
var DirectorRepairError = cloudAgentDirectorRepairError
var DirectorApprovalPreview = func(plan *DirectorPlanSnapshot) agentadapter.MutationPreview { return plan.Preview }

func DirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID string) json.RawMessage {
	return canvasRuleJSON(cloudAgentDirectorOpenPayload(canvasID, nodeID, sceneID, shotID, action, requestID))
}

const (
	DirectorTool                           = cloudAgentDirectorTool
	DirectorPreviewDefault   time.Duration = cloudAgentDirectorPreviewDefault
	DirectorPreviewMax       time.Duration = cloudAgentDirectorPreviewMax
	DirectorViewportReason                 = cloudAgentDirectorViewportReason
	DirectorPreviewNotFound                = cloudAgentDirectorPreviewNotFound
	DirectorPreviewErrorMax                = cloudAgentDirectorPreviewErrorMax
	DirectorPreviewWaitKind                = cloudAgentDirectorPreviewWaitKind
	DirectorPreviewWaitLabel               = cloudAgentDirectorPreviewWaitLabel
)
