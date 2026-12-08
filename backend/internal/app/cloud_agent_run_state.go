package app

import agentruntime "yingce/backend/internal/agent/runtime"

// firstStepRuntime 首个模型步之前的运行状态（P1.5）。它与旧运行的差别只有三处，且都显式记账：
//   - 合同版本与阶段：只有这个阶段允许 TaskIDs 为空，也只有它必须带快照与占位任务；
//   - 不可变快照：服务端策略身份 + 工具 schema 身份在这里定型；
//   - 占位任务：承载本轮报价预留，worker 永不领取。
//
// 版本/阶段/占位任务的合法组合由 internal/agent/runtime 定义，避免新运行与恢复路径
// 各写一套"首步是否成立"的判断。
func (draft *cloudAgentRunDraft) firstStepRuntime(stepLimits cloudAgentStepLimits) cloudAgentRuntime {
	req := draft.req
	var workspace *WorkspaceSnapshot
	if agentBusinessScope(req).Type == "canvas" {
		workspace = &draft.workspace
	}
	contract := agentruntime.NewFirstStepContract(draft.id)
	return cloudAgentRuntime{
		Context:           &draft.contextSnapshot,
		Capabilities:      &draft.capabilities,
		ToolSchemaVersion: cloudAgentToolSchemaVersion,

		Workspace:    workspace,
		RunContext:   cloudAgentRunContextForDraft(draft),
		Rules:        draft.state.Rules,
		RuntimeRunID: draft.id, RuntimeTraceID: draft.ids.TraceID, RuntimeRequestID: draft.ids.RequestID,
		Request: req, Policy: draft.policy, ParentID: draft.linkedParentID, Fingerprint: draft.fingerprint,
		SkillRuntimeMode: cloudAgentSkillRuntimeNative, CreativeAnchor: draft.creativeAnchor, TextHistory: draft.history, Skills: draft.skillSnapshots,
		Canonical: draft.canonical, Decisions: map[string]string{}, Events: []CloudAgentEvent{},
		ToolReadResults: draft.prewarmCache, CanvasRead: draft.prewarmLedger, ResolvedFingerprint: draft.resolvedFingerprint,
		ServerSnapshotHashes: draft.prewarmSnapshotHashes,
		Plan:                 draft.inheritedPlan, StepLimits: stepLimits, CallLimits: stepLimits.CallLimits,
		VisionRequestTail:   draft.canvas != nil,
		TokenAnchor:         draft.inheritedUsage,
		DisclosureVersion:   cloudAgentToolDisclosureVersion,
		AdvertisedToolNames: draft.advertisedNames,
		ContractVersion:     contract.ContractVersion, Phase: contract.Phase,
		Snapshot: cloudAgentContractSnapshotFor(draft.canonical.SystemPrompt, draft.canonical.Tools), PlaceholderTaskID: contract.PlaceholderTaskID,
	}
}
