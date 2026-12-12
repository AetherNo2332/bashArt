package canvasruntime

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// CanvasPlanSnapshot is a review projection. Execution always prepares again
// inside the existing CanvasAtomicWrite transaction.
type CanvasPlanSnapshot struct {
	Canvas                         *model.CanvasProject
	Document, Args                 json.RawMessage
	BeforeJSON, BeforeSnapshotHash string
	Preview                        agentadapter.MutationPreview
}

func canvasPlanSnapshot(plan *cloudAgentCanvasMutationPlan, err error) (*CanvasPlanSnapshot, error) {
	if err != nil {
		return nil, err
	}
	return &CanvasPlanSnapshot{Canvas: plan.Canvas, Document: canvasRuleJSON(plan.Document), Args: canvasRuleJSON(plan.Args), BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}

func PrepareCanvasMutation(repo *repository.Repository, userID, canvasID string, call Call, contexts ...*WriteContext) (*CanvasPlanSnapshot, error) {
	return canvasPlanSnapshot(prepareCloudAgentCanvasMutation(repo, userID, canvasID, call, contexts...))
}

func PrepareDrawing(repo *repository.Repository, userID, canvasID string, call Call) (*CanvasPlanSnapshot, error) {
	return canvasPlanSnapshot(prepareCloudAgentDrawing(repo, userID, canvasID, call))
}

func PrepareBatchTableEdit(repo *repository.Repository, userID, canvasID string, call Call) (*CanvasPlanSnapshot, error) {
	plan, err := prepareCloudAgentBatchTableEdit(repo, userID, canvasID, call)
	if err != nil {
		return nil, err
	}
	return &CanvasPlanSnapshot{Canvas: plan.Canvas, Document: canvasRuleJSON(plan.Document), BeforeJSON: plan.BeforeJSON, BeforeSnapshotHash: plan.BeforeSnapshotHash, Preview: plan.Preview}, nil
}

func PrepareArrangeNodes(repo *repository.Repository, userID, canvasID string, call Call) (*CanvasPlanSnapshot, error) {
	plan, err := prepareCloudAgentArrangeNodes(repo, userID, canvasID, call)
	if err != nil {
		return nil, err
	}
	return &CanvasPlanSnapshot{Canvas: plan.Canvas, Document: canvasRuleJSON(plan.Document), Args: canvasRuleJSON(plan.Args), BeforeSnapshotHash: plan.BeforeHash, Preview: plan.Preview}, nil
}

func ApplyCanvasWithContext(repo *repository.Repository, userID, canvasID string, call Call, writer DocumentWriter, writeCtx *WriteContext, recorder ...MutationRecorder) (json.RawMessage, error) {
	result, err := applyCloudAgentCanvasWithContext(repo, userID, canvasID, call, writer, writeCtx, recorder...)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func ApplyBatchTableMutation(repo *repository.Repository, userID, canvasID string, call Call, writer DocumentWriter, recorder ...MutationRecorder) (json.RawMessage, error) {
	result, err := applyCloudAgentBatchTableMutation(repo, userID, canvasID, call, writer, recorder...)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func ApplyArrangeNodes(repo *repository.Repository, userID, canvasID string, call Call, writer DocumentWriter, recorder ...MutationRecorder) (json.RawMessage, error) {
	result, err := applyCloudAgentArrangeNodes(repo, userID, canvasID, call, writer, recorder...)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func ApplyBuildBoard(repo *repository.Repository, userID, canvasID string, call Call, writer DocumentWriter, recorder ...MutationRecorder) (json.RawMessage, error) {
	result, err := applyCloudAgentBuildBoard(repo, userID, canvasID, call, writer, recorder...)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func PreviewBuildBoard(repo *repository.Repository, userID, canvasID string, call Call) (agentadapter.MutationPreview, error) {
	return cloudAgentPreviewBuildBoard(repo, userID, canvasID, call)
}

func GenerationSettings(input GenerationSettingsInput, references, resolvedConfig json.RawMessage) (json.RawMessage, error) {
	var refs, config map[string]any
	if len(references) > 0 {
		if err := json.Unmarshal(references, &refs); err != nil {
			return nil, err
		}
	}
	if len(resolvedConfig) > 0 {
		if err := json.Unmarshal(resolvedConfig, &config); err != nil {
			return nil, err
		}
	}
	spec, err := cloudAgentGenerationSettings(input, refs, config)
	if err != nil {
		return nil, err
	}
	return json.Marshal(spec)
}

func ContentRead(repo *repository.Repository, userID, canvasID string, call Call, host ReferenceAvailabilityHost) (json.RawMessage, error) {
	result, err := cloudAgentContentRead(repo, userID, canvasID, call, host)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func NodeReferenceView(repo *repository.Repository, userID, canvasID string, document, node json.RawMessage, host ReferenceAvailabilityHost) (json.RawMessage, error) {
	doc, err := canvasRuleObject(document)
	if err != nil {
		return nil, err
	}
	value, err := canvasRuleObject(node)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(cloudAgentNodeReferenceView(repo, userID, canvasID, doc, value, host)), nil
}

type CreativeAnchor = cloudAgentCreativeAnchor
type ReferenceAnchor = cloudAgentReferenceAnchor

func CreativeAnchorForCanvas(repo *repository.Repository, userID string, canvas *model.CanvasProject, prompt string, inherited *CreativeAnchor, host AnchorObservationHost) (CreativeAnchor, error) {
	return cloudAgentCreativeAnchorForCanvas(repo, userID, canvas, prompt, inherited, host)
}

var MutationRecorderForRun = cloudAgentMutationRecorderForRun
var RecordCanvasMutation = recordCloudAgentCanvasMutation
var CanvasWriteTool = cloudAgentCanvasWriteTool
var WriteCall = cloudAgentWriteCall
var WriteTool = cloudAgentWrite
var PlanApprovalPreview = cloudAgentPlanApprovalPreview
var PendingPlanItems = cloudAgentPendingPlanItems

func AskUser(call Call) (json.RawMessage, error) {
	result, err := cloudAgentAskUser(call)
	if err != nil {
		return nil, err
	}
	return canvasRuleJSON(result), nil
}

func BatchTablePatchSchema() json.RawMessage {
	return canvasRuleJSON(cloudAgentBatchTablePatchSchema())
}
func NodeTypes() json.RawMessage { return canvasRuleJSON(cloudAgentNodeTypes()) }

type CapabilitySet struct {
	Version, Hash string
	Nodes         []string
}

// CapabilitySetVersion is the canonical capability registry version shared by
// policy headers and tool contracts.
const CapabilitySetVersion = capability.SetVersion

func CapabilitySetInfo() CapabilitySet {
	return CapabilitySet{Version: capability.SetVersion, Hash: canvasCapabilityRegistry.Hash(), Nodes: cloudAgentNodeTypeNames()}
}
