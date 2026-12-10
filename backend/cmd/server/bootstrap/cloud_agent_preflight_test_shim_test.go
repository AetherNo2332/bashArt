package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/agentadapter/mediaflow"
	"yingce/backend/internal/canvas/agentadapter/runops"
	"yingce/backend/internal/canvas/capability"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/repository"
)

// Test-only compatibility shims for symbols that moved out of the deleted
// cloud_agent_preflight.go. Production code references the owner packages.
type cloudAgentNodeCapability = capability.Descriptor

var canvasCapabilityRegistry = capability.BuiltinRegistry()

func cloudAgentNodeCapabilityForType(nodeType string) (cloudAgentNodeCapability, bool) {
	return canvasCapabilityRegistry.Resolve(nodeType)
}
func cloudAgentNodeCapabilityForGenerationMode(mode string) (cloudAgentNodeCapability, bool) {
	return canvasCapabilityRegistry.ResolveGenerationMode(mode)
}

var cloudAgentGenerationModeNames = canvasruntime.GenerationModeNames
var cloudAgentGenerationModeSupported = canvasruntime.GenerationModeSupported
var cloudAgentCapabilitySetHash = canvasruntime.CapabilitySetHash
var CloudAgentCapabilitySetInfo = canvasruntime.CapabilitySetInfo

const cloudAgentCapabilitySetVersion = canvasruntime.CapabilitySetVersion

var cloudAgentApprovalCallHash = canvasruntime.ApprovalCallHash
var cloudAgentSnapshotConflictError = canvasruntime.SnapshotConflictError
var cloudAgentSnapshotConflict = canvasruntime.SnapshotConflict
var cloudAgentMutationRecorderForRun = canvasruntime.MutationRecorderForRun
var cloudAgentWriteCall = canvasruntime.WriteCall
var cloudAgentWrite = canvasruntime.WriteTool
var cloudAgentCanvasWriteTool = canvasruntime.CanvasWriteTool
var cloudAgentStrings = canvasruntime.CloudAgentStrings

type agentCanvasArgs = canvasruntime.CanvasArgs
type agentCanvasOp = canvasruntime.CanvasOp
type cloudAgentMutationInput = canvasruntime.Mutation
type cloudAgentMutationRecorder = canvasruntime.MutationRecorder
type cloudAgentApprovalPreview = agentadapter.MutationPreview
type cloudAgentApprovalPreviewItem = agentadapter.MutationPreviewItem
type canvasNodeFieldProjection = canvasruntime.NodeFieldProjection
type cloudAgentNodeModels = canvasruntime.NodeModels

var applyCloudAgentNodePatch = canvasruntime.ApplyCloudAgentNodePatch

type canvasVideoNodeCapability = canvasruntime.VideoNodeCapability

var acceptedSemanticRatio = canvasruntime.AcceptedSemanticRatio

type CloudAgentUndoResult = runops.UndoResult

func creationObjects(value any) (map[string]map[string]any, error) {
	return cpapp.DecodeObjects(value)
}

func creationDocument(raw string) (map[string]any, error) {
	return cpapp.DecodeDocument(raw)
}

func creationAddedNode(op cpapp.CreationCanvasOp) map[string]any {
	node, err := cpapp.DecodeAddedNode(op)
	if err != nil {
		panic(err)
	}
	return node
}

func newCloudAgentNodeModels(s *Host, tx *repository.Repository, userID string) *cloudAgentNodeModels {
	var source runops.NodeHostsSource
	if s != nil && s.AgentCanvasNodeHosts != nil {
		source = func() (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
			return s.AgentCanvasNodeHosts(tx, userID)
		}
	}
	return runops.NodeModelsFrom(source)
}

func newCloudAgentNodeProjectionHost(tx *repository.Repository, userID string, services ...*Host) canvasruntime.NodeProjectionHost {
	s := firstService(services...)
	var source runops.NodeHostsSource
	if s != nil && s.AgentCanvasNodeHosts != nil {
		source = func() (canvasruntime.NodeModelHost, canvasruntime.NodeProjectionHost, error) {
			return s.AgentCanvasNodeHosts(tx, userID)
		}
	}
	return runops.NodeProjectionFrom(source)
}

func newCanvasNodeFieldProjection(tx *repository.Repository, userID string, services ...*Host) *canvasNodeFieldProjection {
	return canvasruntime.NewNodeFieldProjection(nil, newCloudAgentNodeProjectionHost(tx, userID, services...))
}

func canvasVideoCapabilityFromSpec(spec generation.CapabilitySpec, defaults map[string]any, profile *generation.VideoCapabilityConfig) canvasVideoNodeCapability {
	return runops.TypedVideoCapability(spec, defaults, profile)
}

func cloudAgentHandleCanvasPreflight(repo *repository.Repository, userID string, state *cloudAgentRuntime, call cloudAgentCall, services ...*Host) (any, error) {
	s := firstService(services...)
	if s == nil || s.AgentMedia == nil || state == nil {
		return nil, kernel.BadAuthRequest("体检服务不可用")
	}
	run, err := repo.CloudAgent(userID, state.RuntimeRunID)
	if err != nil {
		return nil, err
	}
	checkpoint, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return canvasRuleLegacyPreflightResult(mediaflow.PreflightExecution(run, s.AgentMedia, state.Request.CanvasID, checkpoint, call))
}
