package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
)

// strict function calling 的启用与探测（handoff 工作项 B 第 2 步的第二半）。
//
// 上游支持 strict 时，由 provider 按 schema 约束采样，能从源头减少缺字段/类型错的调用；
// 但"支持 strict"必须由能力合同显式声明，不能靠猜——把不支持 strict 的上游当支持，
// 会让每一步工具调用都失败。因此：
//   - 能力合同声明 `text.strictTools=true` 才发 strict；
//   - 上游若仍然拒绝 strict，自动回退一次（不带 strict 重发），并把"这条线路不吃 strict"
//     记在进程内，后续请求不再尝试；
//   - 无论哪条路径，服务端的**本地 schema 预检**都照常执行（见 cloud_agent_tool_schema.go），
//     它是兜底而不是替代品。

// cloudAgentStrictToolRejections 记住"这条线路拒绝过 strict"：命中后不再尝试，
// 避免每一步都先失败一次。进程内缓存，重启后重新探测（代价只是每进程一次）。
var cloudAgentStrictToolRejections sync.Map

var validateCloudAgentID = agentruntime.ValidateIdentifier

func cloudAgentToolAllowed(req CloudAgentRequest, name string) bool {
	return (cloudAgentToolPolicy{}).Allowed(cloudAgentToolRequest(req), name)
}

func cloudAgentStrictToolKey(channelID, modelKey string) string {
	return strings.TrimSpace(channelID) + "|" + strings.TrimSpace(modelKey)
}

func cloudAgentStrictToolsRejected(channelID, modelKey string) bool {
	if strings.TrimSpace(channelID) == "" || strings.TrimSpace(modelKey) == "" {
		return false
	}
	_, rejected := cloudAgentStrictToolRejections.Load(cloudAgentStrictToolKey(channelID, modelKey))
	return rejected
}

func cloudAgentRememberStrictToolsRejected(channelID, modelKey string) {
	if strings.TrimSpace(channelID) == "" || strings.TrimSpace(modelKey) == "" {
		return
	}
	cloudAgentStrictToolRejections.Store(cloudAgentStrictToolKey(channelID, modelKey), true)
}

// cloudAgentStepStrictTools 解析本步是否该带 strict：能力合同声明了、且这条线路没拒绝过。
func (s *Service) cloudAgentStepStrictTools(state *cloudAgentRuntime) bool {
	if s == nil || s.repo == nil || state == nil {
		return false
	}
	if cloudAgentStrictToolsRejected(state.Request.ChannelID, state.Request.ChannelModelKey) {
		return false
	}
	channelModel, err := s.repo.ChannelModelByKey(state.Request.ChannelID, state.Request.ChannelModelKey)
	if err != nil || channelModel == nil || analytics.NormalizeCapability(channelModel.Capability) != "text" {
		return false
	}
	config, err := agentNormalizedCapability(s.ModelRuntime, channelModel)
	if err != nil || config == nil || config.Text == nil || config.Text.StrictTools == nil {
		return false
	}
	return *config.Text.StrictTools
}

// isAgentStrictToolsCompatibilityError 识别"上游不认 strict"这一类报错。
// 只在明确提到 strict 时才回退：泛化的 unknown parameter 可能指向别的问题，误判会掩盖真因。
func isAgentStrictToolsCompatibilityError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	var payloadErr providerPayloadError
	if errors.As(err, &payloadErr) {
		message += " " + strings.ToLower(payloadErr.Raw())
	}
	var httpErr providerHTTPError
	if errors.As(err, &httpErr) {
		message += " " + strings.ToLower(httpErr.Body)
	}
	if !strings.Contains(message, "strict") {
		return false
	}
	for _, marker := range []string{"unknown", "unrecognized", "unexpected", "not supported", "unsupported", "invalid", "extra"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// applyAgentStrictTools 给每个工具函数定义加 strict 标记。
// 只作用于"函数工具"形状；声明式协议的请求体由适配器负责，不走这里。
func applyAgentStrictTools(body map[string]interface{}, enabled bool) {
	if !enabled || body == nil {
		return
	}
	tools, ok := body["tools"].([]interface{})
	if !ok || len(tools) == 0 {
		return
	}
	for _, item := range tools {
		tool, _ := item.(map[string]interface{})
		function, _ := tool["function"].(map[string]interface{})
		if function == nil {
			continue
		}
		function["strict"] = true
	}
}

// stripAgentStrictTools 去掉 strict 标记（回退用）。
func stripAgentStrictTools(body map[string]interface{}) bool {
	if body == nil {
		return false
	}
	tools, ok := body["tools"].([]interface{})
	if !ok {
		return false
	}
	changed := false
	for _, item := range tools {
		tool, _ := item.(map[string]interface{})
		function, _ := tool["function"].(map[string]interface{})
		if function == nil {
			continue
		}
		if _, exists := function["strict"]; exists {
			delete(function, "strict")
			changed = true
		}
	}
	return changed
}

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
	return canvasruntime.BatchProductionTools()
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
