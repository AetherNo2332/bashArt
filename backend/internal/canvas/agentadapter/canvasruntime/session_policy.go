package canvasruntime

import (
	"os"
	"yingce/backend/internal/agent/capabilitiesview"
	agentcontext "yingce/backend/internal/agent/context"
	agentruntime "yingce/backend/internal/agent/runtime"
	"yingce/backend/internal/prompts"
)

func CompileSessionPolicies(req agentruntime.CloudAgentRequest, directoryVersion, directoryHash string, estimate func([]byte) int) (string, agentcontext.PolicySnapshot, error) {
	businessType := req.ScopeBusinessType()
	system, media, err := prompts.LoadAgentPoliciesForBusiness(businessType)
	if err != nil {
		return "", agentcontext.PolicySnapshot{}, err
	}
	// P3 兼容窗口：Profile 提示片段默认不生效，部署方逐环境开启后再切换合同哈希。
	if os.Getenv("CANVAS_AGENT_PROFILE_PROMPTS") == "1" {
		if source, ok := capabilitiesview.ProfilePromptSource(businessType, req); ok {
			system = prompts.Policy{ID: source.ID, Version: source.Version, Text: source.Text, Hash: source.Hash}
			// 结构校验要求媒体策略身份非空；片段已包含媒体规则，这里只保留身份与哈希。
			media = prompts.Policy{ID: media.ID, Version: media.Version, Hash: media.Hash}
		}
	}
	mode := agentcontext.ReasoningMode(req.ReasoningMode)
	snapshot := agentcontext.PolicySnapshot{
		SystemPolicyID: system.ID, SystemPolicyVersion: system.Version, SystemPolicyHash: system.Hash,
		MediaPolicyID: media.ID, MediaPolicyVersion: media.Version, MediaPolicyHash: media.Hash,
		CapabilitySetVersion: directoryVersion, CapabilitySetHash: directoryHash,
		ReasoningMode: mode, CompilerVersion: agentcontext.PolicyCompilerVersion,
	}
	parts := []agentcontext.PolicyPart{{Key: "policy", Label: "系统行为策略", Text: system.Text + "\n\n"}}
	if businessType == "canvas" {
		parts = append(parts, agentcontext.PolicyPart{Key: "mediaPolicy", Label: "媒体策略", Text: media.Text + "\n\n"})
		parts = append(parts, agentcontext.PolicyPart{Key: "capabilities", Label: "节点能力与选型", Text: CapabilityPolicyText(len(req.ContextScope) == 0 || req.ReadOnlyProfile)})
	}
	if agentruntime.BusinessScopeFor(req).Type == "canvas" {
		parts = append(parts, agentcontext.PolicyPart{Key: "canvasReferences", Label: "画布素材引用规则", Text: ReferencePolicyText})
	}
	return agentcontext.CompilePolicy(parts, snapshot, estimate)
}
