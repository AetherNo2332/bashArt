package bootstrap

import (
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvas/capability"
)

// Test-only names delegate to migrated owners; no legacy rule bodies or
// production compatibility exports are introduced.
var canvasCommandCat = canvasruntime.CanvasCommandCat
var canvasCommandCloneDocument = canvasruntime.CanvasCommandCloneDocument
var canvasCommandFieldValue = canvasruntime.CanvasCommandFieldValue
var canvasCommandWriteField = canvasruntime.CanvasCommandWriteField
var cloudAgentActionBranch = canvasruntime.CloudAgentActionBranch
var cloudAgentActiveTaskLimitError = canvasruntime.CloudAgentActiveTaskLimitError
var cloudAgentArgumentExampleForFields = canvasruntime.CloudAgentArgumentExampleForFields

const cloudAgentCanvasSummaryBudgetBytes = canvasruntime.CloudAgentCanvasSummaryBudgetBytes
const cloudAgentCanvasSummaryMaxNodes = canvasruntime.CloudAgentCanvasSummaryMaxNodes
const cloudAgentDetailStoryboardRows = canvasruntime.CloudAgentDetailStoryboardRows
const cloudAgentDetailTextLimit = canvasruntime.CloudAgentDetailTextLimit
const cloudAgentEnvironmentConflictLimit = canvasruntime.CloudAgentEnvironmentConflictLimit

var cloudAgentForbiddenFields = canvasruntime.CloudAgentForbiddenFields
var cloudAgentModelToolResult = canvasruntime.CloudAgentModelToolResult

const cloudAgentMultiRowTextLimit = canvasruntime.CloudAgentMultiRowTextLimit
const cloudAgentPageRows = canvasruntime.CloudAgentPageRows
const cloudAgentReadPageBytes = canvasruntime.CloudAgentReadPageBytes

var cloudAgentReferenceMigrationBlocked = canvasruntime.CloudAgentReferenceMigrationBlocked

const cloudAgentRelatedNodeLimit = canvasruntime.CloudAgentRelatedNodeLimit

var cloudAgentSafeNumber = canvasruntime.CloudAgentSafeNumber
var cloudAgentSchemaNumber = agenttool.SchemaNumber
var cloudAgentSchemaStrings = agenttool.SchemaStrings
var cloudAgentStoryboardEditWritesReferences = canvasruntime.CloudAgentStoryboardEditWritesReferences
var cloudAgentStoryboardRowsWriteReferences = canvasruntime.CloudAgentStoryboardRowsWriteReferences
var decodeCloudAgentCanvasArgs = canvasruntime.DecodeCloudAgentCanvasArgs
var newCanvasCommandModelFS = canvasruntime.NewCanvasCommandModelFS

func cloudAgentNodeCapabilityForNode(node map[string]any) (capability.Descriptor, bool) {
	metadata, _ := node["metadata"].(map[string]any)
	return capability.BuiltinRegistry().ResolveNode(stringValue(node["type"]), stringValue(metadata["workflowKind"]))
}
