package app

import (
	"encoding/json"
	"fmt"
	agentreceiptcontract "yingce/backend/internal/agent/receipt"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	storyboardagent "yingce/backend/internal/canvas/agentadapter/storyboard"
	"yingce/backend/internal/model"
)

type cloudAgentSchemaHost struct{}
type cloudAgentToolPolicy struct{}

var _ canvasruntime.SchemaHost = cloudAgentSchemaHost{}
var _ canvasruntime.ToolPolicy = cloudAgentToolPolicy{}

func cloudAgentToolRequest(req CloudAgentRequest) canvasruntime.ToolRequest {
	return canvasruntime.ToolRequest{
		Environment: &canvasruntime.ToolEnvironment{
			Schemas: cloudAgentSchemaHost{},
			Policy:  cloudAgentToolPolicy{},
		},
		ContextScope:      append([]string(nil), req.ContextScope...),
		MemoryMode:        req.MemoryMode,
		VisionEnabled:     req.VisionEnabled,
		WebSearchEnabled:  req.WebSearchEnabled,
		ReadOnlyProfile:   req.readOnlyProfile,
		PermissionMode:    req.PermissionMode,
		BusinessScopeType: agentBusinessScope(req).Type,
	}
}

func compileCloudAgentTools(req CloudAgentRequest) []map[string]any {
	return canvasruntime.CompileCloudAgentTools(cloudAgentToolRequest(req))
}

func cloudAgentSchemaJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(fmt.Errorf("encode registered agent schema: %w", err))
	}
	return raw
}

func (cloudAgentSchemaHost) DirectorToolSchema(readOnly bool) json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentDirectorToolSchema(readOnly))
}

func (cloudAgentSchemaHost) DirectorContracts(schema json.RawMessage) json.RawMessage {
	var parameters map[string]any
	if err := json.Unmarshal(schema, &parameters); err != nil {
		panic(fmt.Errorf("decode registered director schema: %w", err))
	}
	if parameters == nil {
		panic("registered director schema must contain a JSON object")
	}
	cloudAgentDirectorContracts(parameters)
	return cloudAgentSchemaJSON(parameters)
}

func (cloudAgentSchemaHost) ModelListDescription() string {
	return cloudAgentModelListDescription()
}

func (cloudAgentSchemaHost) ModelListSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentModelListSchema())
}

func (cloudAgentSchemaHost) ShortplayAssetSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentShortplayAssetSchema())
}

func (cloudAgentSchemaHost) CharacterCreateSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentCharacterCreateSchema())
}

func (cloudAgentSchemaHost) BatchTablePatchSchema() json.RawMessage {
	return cloudAgentSchemaJSON(cloudAgentBatchTablePatchSchema())
}

func (cloudAgentSchemaHost) PatchSchema() json.RawMessage {
	return cloudAgentSchemaJSON(canvasruntime.CloudAgentPatchSchema())
}

func (cloudAgentSchemaHost) BatchProductionTools() json.RawMessage {
	c := &cloudAgentToolCompiler{tools: []map[string]any{}}
	c.addBatchProductionTools()
	return cloudAgentSchemaJSON(c.tools)
}

func (cloudAgentToolPolicy) Allowed(req canvasruntime.ToolRequest, name string) bool {
	for _, tool := range canvasruntime.CompileCloudAgentTools(req) {
		if tool["function"].(map[string]any)["name"] == name {
			return true
		}
	}
	return false
}

func (cloudAgentToolPolicy) SupportedToolNames() []string {
	return CloudAgentSupportedToolNames()
}

func (cloudAgentToolPolicy) WriteCall(call canvasruntime.Call) bool {
	return cloudAgentWriteCall(cloudAgentPolicyCall(call))
}

func (cloudAgentToolPolicy) ReadCall(call canvasruntime.Call) bool {
	return cloudAgentReadCall(cloudAgentPolicyCall(call))
}

func (cloudAgentToolPolicy) ReadOnlyTool(name string) bool {
	return cloudAgentReadToolReadOnly(name)
}

func (cloudAgentToolPolicy) CanvasWriteTool(name string) bool {
	return cloudAgentCanvasWriteTool(name)
}

// Policy checks consume only the wire call. Mutation identity remains with the
// authenticated execution path that constructs the original app call.
func cloudAgentPolicyCall(call canvasruntime.Call) cloudAgentCall {
	return cloudAgentCall{
		ID: call.ID, Type: call.Type, ThoughtSignature: call.ThoughtSignature,
		Function: call.Function,
	}
}

// The app compiler builds only the remaining batch group. The runtime compiler
// owns the complete ordered catalog and shared parameter contracts.
type cloudAgentToolCompiler struct {
	tools []map[string]any
}

func (c *cloudAgentToolCompiler) add(name, description string, properties map[string]any, required ...string) {
	if required == nil {
		required = []string{}
	}
	parameters := map[string]any{
		"type": "object", "properties": properties,
		"required": required, "additionalProperties": false,
	}
	canvasruntime.CloudAgentToolParameterContracts(cloudAgentSchemaHost{}, name, parameters)
	c.tools = append(c.tools, map[string]any{"type": "function", "function": map[string]any{
		"name": name, "description": description, "parameters": parameters,
	}})
}

func (c *cloudAgentToolCompiler) addBatchProductionTools() {
	str := cloudAgentToolStringSchema
	batchProperties := func() map[string]any {
		return map[string]any{
			"mode":        map[string]any{"type": "string", "enum": cloudAgentGenerationModeNames()},
			"selectionId": str("model_list 返回的系统模型选择句柄；显式选择时必填"),
			"size":        str("同 generate_media"), "quality": str("同 generate_media"), "imageResolution": str("同 generate_media"),
			"durationSeconds":            map[string]any{"type": "integer", "minimum": 0},
			"videoGenerateAudio":         map[string]any{"type": "boolean"},
			"imageParameters":            str("自定义图片参数 JSON 字符串，与 generate_media 相同口径"),
			"videoWatermark":             map[string]any{"type": "boolean"},
			"videoArkPrivateAssetUpload": map[string]any{"type": "boolean"},
			"items": map[string]any{"type": "array", "minItems": 1, "maxItems": cloudAgentMediaBatchMaxItems, "items": map[string]any{
				"type": "object", "properties": map[string]any{
					"nodeId": str("空闲占位节点ID"), "prompt": str("可选：覆盖节点提示词"), "durationSeconds": map[string]any{"type": "integer", "minimum": 0},
				}, "required": []string{"nodeId"}, "additionalProperties": false,
			}},
		}
	}
	// 批量生成不再有独立工具：模型面只留 canvas 的 run 子命令（含 new --run）。
	// media_batch_control 保留为画布外控制面（canary 放行、重试、取消、进度）。
	c.add("media_batch_control", cloudAgentToolText("media_batch_control"), map[string]any{
		"action": map[string]any{"type": "string", "enum": []string{"continue", "retry", "cancel", "status"}},
		"items": map[string]any{"type": "array", "maxItems": cloudAgentMediaBatchMaxItems, "items": map[string]any{
			"type": "object", "properties": map[string]any{
				"index": map[string]any{"type": "integer", "minimum": 0}, "nodeId": str("条目节点ID"), "prompt": str("可选：新提示词"),
			}, "additionalProperties": false,
		}},
	}, "action")
	c.add("canvas_build_board", cloudAgentToolText("canvas_build_board"), map[string]any{
		"storyboardNodeId": str("分镜脚本节点ID"),
		"overview":         str("可选：总控 Markdown"),
		"assets": map[string]any{"type": "array", "maxItems": cloudAgentBoardMaxAssets, "items": map[string]any{
			"type": "object", "properties": map[string]any{
				"id": str("新节点ID"), "category": map[string]any{"type": "string", "enum": []string{"character", "environment", "prop"}},
				"title": str("资产名"), "prompt": str("资产图提示词"),
				"rowIds": map[string]any{"type": "array", "maxItems": storyboardagent.MaxRows, "items": str("用到它的 rowId")},
			}, "required": []string{"id", "category", "title", "prompt"}, "additionalProperties": false,
		}},
		"keyframes": map[string]any{"type": "boolean", "description": "默认 true"},
		"videos":    map[string]any{"type": "boolean", "description": "默认 true"},
		"acts": map[string]any{"type": "array", "maxItems": cloudAgentBoardMaxActs, "items": map[string]any{
			"type": "object", "properties": map[string]any{
				"label":  str("幕名"),
				"rowIds": map[string]any{"type": "array", "minItems": 1, "maxItems": storyboardagent.MaxRows, "items": str("rowId")},
			}, "required": []string{"label", "rowIds"}, "additionalProperties": false,
		}},
	}, "storyboardNodeId")
	c.add("canvas_preflight", cloudAgentToolText("canvas_preflight"), batchProperties(), "mode", "items")
}

type (
	cloudAgentCanvasReadLedger    = canvasruntime.CanvasReadLedger
	cloudAgentCanvasWriteContext  = canvasruntime.WriteContext
	cloudAgentCallAdmission       = canvasruntime.CloudAgentCallAdmission
	cloudAgentEnvironmentConflict = canvasruntime.CloudAgentEnvironmentConflict
	cloudAgentToolRepair          = canvasruntime.CloudAgentToolRepair
	canvasShellStep               = canvasruntime.CanvasShellStep
	cloudAgentArgumentError       = canvasruntime.ArgumentError
	cloudAgentFieldArgumentError  = canvasruntime.FieldArgumentError
	cloudAgentCallAdmissionError  = canvasruntime.CallAdmissionError
	cloudAgentImageInspection     = canvasruntime.ImageInspection
	cloudAgentMediaVersionError   = canvasruntime.MediaVersionError
	cloudAgentMediaAdmissionError = canvasruntime.MediaAdmissionError
)

var (
	cloudAgentToolText            = canvasruntime.CloudAgentToolText
	decodeCloudAgentCanvasArgs    = canvasruntime.DecodeCloudAgentCanvasArgs
	cloudAgentCanvasComposePrompt = canvasruntime.CloudAgentCanvasComposePrompt
)

type (
	cloudAgentProjectionMode    = canvasruntime.CloudAgentProjectionMode
	cloudAgentCanvasReadOptions = canvasruntime.CanvasReadOptions
	cloudAgentReadSetSpec       = canvasruntime.ReadSetSpec
)

const (
	cloudAgentReadPageBytes               = canvasruntime.CloudAgentReadPageBytes
	cloudAgentRelatedNodeLimit            = canvasruntime.CloudAgentRelatedNodeLimit
	cloudAgentProjectionIndex             = canvasruntime.CloudAgentProjectionIndex
	cloudAgentProjectionPage              = canvasruntime.CloudAgentProjectionPage
	cloudAgentProjectionDetail            = canvasruntime.CloudAgentProjectionDetail
	cloudAgentPageRows                    = canvasruntime.CloudAgentPageRows
	cloudAgentDetailStoryboardRows        = canvasruntime.CloudAgentDetailStoryboardRows
	cloudAgentDetailBatchRows             = canvasruntime.CloudAgentDetailBatchRows
	cloudAgentMaxReadRows                 = canvasruntime.CloudAgentMaxReadRows
	cloudAgentMultiRowTextLimit           = canvasruntime.CloudAgentMultiRowTextLimit
	cloudAgentPageTextLimit               = canvasruntime.CloudAgentPageTextLimit
	cloudAgentDetailTextLimit             = canvasruntime.CloudAgentDetailTextLimit
	cloudAgentCanvasSummaryBudgetBytes    = canvasruntime.CloudAgentCanvasSummaryBudgetBytes
	cloudAgentCanvasSummaryMaxNodes       = canvasruntime.CloudAgentCanvasSummaryMaxNodes
	cloudAgentAdmissionBatchCancel        = canvasruntime.CloudAgentAdmissionBatchCancel
	cloudAgentAdmissionInvalidOutput      = canvasruntime.CloudAgentAdmissionInvalidOutput
	cloudAgentAdmissionPermission         = canvasruntime.CloudAgentAdmissionPermission
	cloudAgentAdmissionSingleWrite        = canvasruntime.CloudAgentAdmissionSingleWrite
	cloudAgentEnvironmentConflictLimit    = canvasruntime.CloudAgentEnvironmentConflictLimit
	cloudAgentReadFreshnessVersion        = canvasruntime.CloudAgentReadFreshnessVersion
	cloudAgentReadSetEdgeIncident         = canvasruntime.CloudAgentReadSetEdgeIncident
	cloudAgentReadSetEdgeNone             = canvasruntime.CloudAgentReadSetEdgeNone
	cloudAgentReadSetGlobalIDUniqueness   = canvasruntime.CloudAgentReadSetGlobalIDUniqueness
	cloudAgentReadSetGlobalLayoutAll      = canvasruntime.CloudAgentReadSetGlobalLayoutAll
	cloudAgentToolAttemptLimit            = canvasruntime.CloudAgentToolAttemptLimit
	cloudAgentToolDisclosureVersion       = canvasruntime.CloudAgentToolDisclosureVersion
	cloudAgentToolErrorCallSkipped        = canvasruntime.CloudAgentToolErrorCallSkipped
	cloudAgentToolErrorInvalidModelOutput = canvasruntime.CloudAgentToolErrorInvalidModelOutput
	cloudAgentToolErrorPermission         = canvasruntime.CloudAgentToolErrorPermission
	cloudAgentToolErrorSchemaError        = canvasruntime.CloudAgentToolErrorSchemaError
	cloudAgentToolErrorStateConflict      = canvasruntime.CloudAgentToolErrorStateConflict
	cloudAgentToolErrorUnknown            = canvasruntime.CloudAgentToolErrorUnknown
	cloudAgentToolErrorUpstream           = canvasruntime.CloudAgentToolErrorUpstream
)

var (
	canvasShellError                       = canvasruntime.CanvasShellError
	canvasCommandCompatError               = canvasruntime.CanvasCommandCompatError
	cloudAgentCanvasCommandHasWrites       = canvasruntime.CloudAgentCanvasCommandHasWrites
	cloudAgentCanvasCommandDestructive     = canvasruntime.CloudAgentCanvasCommandDestructive
	cloudAgentCanvasCommandReadOnlyError   = canvasruntime.CloudAgentCanvasCommandReadOnlyError
	prepareCloudAgentCanvasCommandPlan     = canvasruntime.PrepareCloudAgentCanvasCommandPlan
	resolveCloudAgentCanvasCommandApproval = canvasruntime.ResolveCloudAgentCanvasCommandApproval
	applyCloudAgentCanvasCommandWithLedger = canvasruntime.ApplyCloudAgentCanvasCommandWithLedger

	canvasCommandWriteField                  = canvasruntime.CanvasCommandWriteField
	cloudAgentCanvasStatePageSelected        = canvasReadAdapter().PageSelected
	canvasCommandFieldValue                  = canvasruntime.CanvasCommandFieldValue
	canvasCommandCloneDocument               = canvasruntime.CanvasCommandCloneDocument
	cloudAgentCanvasMediaInputIDs            = canvasruntime.CloudAgentCanvasMediaInputIDs
	cloudAgentCanvasTextInputIDs             = canvasruntime.CloudAgentCanvasTextInputIDs
	cloudAgentCanvasHash                     = canvasruntime.CloudAgentCanvasHash
	cloudAgentCanvasContent                  = canvasruntime.CloudAgentCanvasContent
	cloudAgentMediaContentHash               = canvasruntime.CloudAgentMediaContentHash
	cloudAgentCanvasState                    = canvasReadAdapter().State
	cloudAgentCanvasStateWithRelated         = canvasReadAdapter().WithRelated
	cloudAgentSafeNumber                     = canvasruntime.CloudAgentSafeNumber
	cloudAgentProjectNodeFields              = canvasruntime.CloudAgentProjectNodeFields
	cloudAgentCanvasSummaryForRepo           = canvasruntime.CloudAgentCanvasSummaryForRepo
	cloudAgentCanvasSummaryFromRaw           = canvasruntime.CloudAgentCanvasSummaryFromRaw
	cloudAgentCanvasUIKeys                   = canvasruntime.CloudAgentCanvasUIKeys
	canvasCommandCat                         = canvasruntime.CanvasCommandCat
	ResolveCreatedNode                       = canvasruntime.ResolveCreatedNode
	canvasNodeGenerationMode                 = canvasruntime.CanvasNodeGenerationMode
	cloudAgentActionBranch                   = canvasruntime.CloudAgentActionBranch
	cloudAgentActiveTaskLimitError           = canvasruntime.CloudAgentActiveTaskLimitError
	cloudAgentAdmissionError                 = canvasruntime.CloudAgentAdmissionError
	cloudAgentAppendActivatedCategory        = canvasruntime.CloudAgentAppendActivatedCategory
	cloudAgentArgumentExampleForFields       = canvasruntime.CloudAgentArgumentExampleForFields
	cloudAgentCanvasReadView                 = canvasruntime.CloudAgentCanvasReadView
	cloudAgentCategoryChildren               = canvasruntime.CloudAgentCategoryChildren
	cloudAgentFieldError                     = canvasruntime.CloudAgentFieldError
	cloudAgentForbiddenFields                = canvasruntime.CloudAgentForbiddenFields
	cloudAgentIsToolCategory                 = canvasruntime.CloudAgentIsToolCategory
	cloudAgentJSONArgumentError              = canvasruntime.CloudAgentJSONArgumentError
	cloudAgentLegacyStoryboardTool           = canvasruntime.CloudAgentLegacyStoryboardTool
	cloudAgentMissingRequiredArguments       = canvasruntime.CloudAgentMissingRequiredArguments
	cloudAgentModelFailure                   = canvasruntime.CloudAgentModelFailure
	cloudAgentModelToolResult                = canvasruntime.CloudAgentModelToolResult
	cloudAgentReadLedgerRecordEdges          = canvasruntime.CloudAgentReadLedgerRecordEdges
	cloudAgentReadLedgerRecordFields         = canvasruntime.CloudAgentReadLedgerRecordFields
	cloudAgentReadLedgerRecordNode           = canvasruntime.CloudAgentReadLedgerRecordNode
	cloudAgentReadLedgerVerifyCanvasOps      = canvasruntime.CloudAgentReadLedgerVerifyCanvasOps
	cloudAgentReadSetGlobalHash              = canvasruntime.CloudAgentReadSetGlobalHash
	cloudAgentReadSetHash                    = canvasruntime.CloudAgentReadSetHash
	cloudAgentReceiptForAgent                = canvasruntime.CloudAgentReceiptForAgent
	cloudAgentRecordDeliveredRevisions       = canvasruntime.CloudAgentRecordDeliveredRevisions
	cloudAgentReferenceMigrationBlocked      = canvasruntime.CloudAgentReferenceMigrationBlocked
	cloudAgentReferenceMigrationRequired     = canvasruntime.CloudAgentReferenceMigrationRequired
	cloudAgentSafeMediaTaskError             = canvasruntime.CloudAgentSafeMediaTaskError
	cloudAgentSafeToolError                  = canvasruntime.CloudAgentSafeToolError
	cloudAgentSafeUserMessage                = canvasruntime.CloudAgentSafeUserMessage
	cloudAgentSchemaNumber                   = canvasruntime.CloudAgentSchemaNumber
	cloudAgentSchemaStrings                  = canvasruntime.CloudAgentSchemaStrings
	cloudAgentScopedTools                    = canvasruntime.CloudAgentScopedTools
	cloudAgentSelectAdvertisedTools          = canvasruntime.CloudAgentSelectAdvertisedTools
	cloudAgentStaleReadError                 = canvasruntime.CloudAgentStaleReadError
	cloudAgentStoryboardEditWritesReferences = canvasruntime.CloudAgentStoryboardEditWritesReferences
	cloudAgentStoryboardRowsWriteReferences  = canvasruntime.CloudAgentStoryboardRowsWriteReferences
	cloudAgentStrictArgumentObjectError      = canvasruntime.CloudAgentStrictArgumentObjectError
	cloudAgentToolCategory                   = canvasruntime.CloudAgentToolCategory
	cloudAgentToolErrorIsBusiness            = canvasruntime.CloudAgentToolErrorIsBusiness
	cloudAgentToolErrorLabel                 = canvasruntime.CloudAgentToolErrorLabel
	cloudAgentToolNames                      = canvasruntime.CloudAgentToolNames
	cloudAgentToolStringSchema               = canvasruntime.CloudAgentToolStringSchema
	cloudAgentToolsNamed                     = canvasruntime.CloudAgentToolsNamed
	cloudAgentVisibleTools                   = canvasruntime.CloudAgentVisibleTools
	cloudAgentVisibleToolsForCategories      = canvasruntime.CloudAgentVisibleToolsForCategories
	cloudAgentVisionSummarySchema            = canvasruntime.CloudAgentVisionSummarySchema
	newCanvasCommandModelFS                  = canvasruntime.NewCanvasCommandModelFS
	normalizedAspectRatio                    = canvasruntime.NormalizedAspectRatio
	parseAspectRatio                         = canvasruntime.ParseAspectRatio
	ratioEquivalent                          = canvasruntime.RatioEquivalent
	validateCloudAgentReferenceMigration     = canvasruntime.ValidateCloudAgentReferenceMigration
	validateCloudAgentToolArguments          = canvasruntime.ValidateCloudAgentToolArguments
)

func cloudAgentActivatedCategories(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentActivatedCategories(view)
}

func cloudAgentAdmissionFor(state *cloudAgentRuntime, index int) (canvasruntime.CloudAgentCallAdmission, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdmissionFor(view, index)
}

func cloudAgentAdvertisedTool(state *cloudAgentRuntime, name string) (map[string]any, bool) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentAdvertisedTool(view, name)
}

func cloudAgentAdvertisedToolNames(req CloudAgentRequest) []string {
	return canvasruntime.CloudAgentAdvertisedToolNames(cloudAgentToolRequest(req))
}

func cloudAgentArgumentFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentArgumentFeedback(view, call, detail)
}

func cloudAgentCallPermitted(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentCallPermitted(view, call)
}

func cloudAgentInvalidateReadCache(state *cloudAgentRuntime) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentInvalidateReadCache(view)
}

func cloudAgentNextAdvertisedToolNames(state *cloudAgentRuntime) []string {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentNextAdvertisedToolNames(view)
}

func cloudAgentPlatformToolNames() map[string]bool {
	return canvasruntime.CloudAgentPlatformToolNames(cloudAgentToolRequest(CloudAgentRequest{}).Environment)
}

func cloudAgentPreflightBatch(state *cloudAgentRuntime, calls []cloudAgentCall) []canvasruntime.CloudAgentCallAdmission {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentPreflightBatch(view, calls)
}

func cloudAgentReadOnlyDirectorWrite(state *cloudAgentRuntime, call cloudAgentCall) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadOnlyDirectorWrite(view, call)
}

func cloudAgentReadResultInContext(state *cloudAgentRuntime, result json.RawMessage) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReadResultInContext(view, result)
}

func cloudAgentReceiptForAgentWithState(state *cloudAgentRuntime, toolName string, result any, err error) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentReceiptForAgentWithState(view, toolName, result, err)
}

func cloudAgentRecordToolResult(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentRecordToolResult(run, view, call, result, err)
}

func cloudAgentScrubModelToolResult(state *cloudAgentRuntime, toolName string, result any) any {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentScrubModelToolResult(view, toolName, result)
}

func cloudAgentSnapshotFeedback(state *cloudAgentRuntime, call cloudAgentCall, detail map[string]any) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	canvasruntime.CloudAgentSnapshotFeedback(view, call, detail)
}

func cloudAgentToolAdvertisedForRun(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolAdvertisedForRun(view, name)
}

func cloudAgentToolErrorClass(req CloudAgentRequest, call cloudAgentCall, err error, allowed bool) (string, bool, string) {
	return canvasruntime.CloudAgentToolErrorClass(cloudAgentToolRequest(req), call, err, allowed)
}

func cloudAgentToolInScope(state *cloudAgentRuntime, name string) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolInScope(view, name)
}

func cloudAgentToolParameterContracts(name string, schema map[string]any) {
	canvasruntime.CloudAgentToolParameterContracts(cloudAgentSchemaHost{}, name, schema)
}

func cloudAgentToolResult(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentToolResult(runID, view, call, result, err)
}

func cloudAgentTrackToolRepair(runID string, state *cloudAgentRuntime, call cloudAgentCall, result any, err error, payload map[string]any) bool {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentTrackToolRepair(runID, view, call, result, err, payload)
}

func cloudAgentUnadvertisedToolAdmission(state *cloudAgentRuntime, name string) (string, string) {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.CloudAgentUnadvertisedToolAdmission(view, name)
}

func validateCloudAgentRuntimeEnvironmentConflicts(state *cloudAgentRuntime) error {
	view, writeback := cloudAgentToolState(state)
	defer writeback()
	return canvasruntime.ValidateCloudAgentRuntimeEnvironmentConflicts(view)
}

const cloudAgentRereadTargetMessage = canvasruntime.CloudAgentRereadTargetMessage

var cloudAgentTokenKeyName = agentreceiptcontract.TokenKeyName
var cloudAgentIsModelTokenKey = agentreceiptcontract.IsModelTokenKey
var cloudAgentScrubModelValue = agentreceiptcontract.ScrubModelValue[any]
