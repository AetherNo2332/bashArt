// Agent 工具目录与能力快照的纯编译规则。
//
// 本文件不持有工具注册表：工具 Schema、执行器版本与业务配置由调用方以参数
// 注入（Lookup / Policy），规则包只负责顺序、去重、冻结和错误语义。

package tools

import (
	"strings"

	"yingce/backend/internal/kernel"
)

// AgentToolSchemaArtifact is the exported catalog used by offline documentation
// and parameter-contract fixtures. It does not participate in worker admission.
type AgentToolSchemaArtifact struct {
	SchemaVersion string           `json:"schemaVersion"`
	Tools         []map[string]any `json:"tools"`
}

// CompileAgentToolSchemaArtifact 编译离线工具目录：先按首次出现顺序对每个代表
// 请求的工具表取并集，再追加平台共同工具。
func CompileAgentToolSchemaArtifact(schemaVersion string, requestTools [][]map[string]any, shared ...map[string]any) AgentToolSchemaArtifact {
	artifact := AgentToolSchemaArtifact{SchemaVersion: schemaVersion, Tools: UnionAgentToolSchemas(requestTools)}
	artifact.Tools = append(artifact.Tools, shared...)
	return artifact
}

// UnionAgentToolSchemas 按工具名去重；没有函数名的 Schema 不能进入目录。
func UnionAgentToolSchemas(lists [][]map[string]any) []map[string]any {
	union := []map[string]any{}
	seen := map[string]bool{}
	for _, list := range lists {
		for _, schema := range list {
			name := AgentToolSchemaName(schema)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			union = append(union, schema)
		}
	}
	return union
}

// AgentToolSchemaName 读取工具 Schema 的函数名；缺失时返回空串。
func AgentToolSchemaName(schema map[string]any) string {
	function, _ := schema["function"].(map[string]any)
	if function == nil {
		function = schema
	}
	name, _ := function["name"].(string)
	return strings.TrimSpace(name)
}

// AgentCapabilityAdmission 是本轮运行被准入时的能力事实。
type AgentCapabilityAdmission struct {
	VisionEnabled bool
	HasSkills     bool
}

// AgentCapabilitySnapshot 冻结本轮可执行的工具及版本。
type AgentCapabilitySnapshot struct {
	DefinitionID      string         `json:"definitionId"`
	DefinitionVersion int            `json:"definitionVersion"`
	BusinessType      string         `json:"businessType"`
	Tools             map[string]int `json:"tools"`
	SkillRead         bool           `json:"skillRead,omitempty"`
	ReadOnly          bool           `json:"readOnly,omitempty"`
	DirectoryVersion  int            `json:"directoryVersion,omitempty"`
	DirectoryHash     string         `json:"directoryHash,omitempty"`
	WriteTools        []string       `json:"writeTools,omitempty"`
}

// AgentCapabilityPolicy 是编译冻结目录需要的 Agent 配置事实；由调用方从自己的
// Definition 结构投影，规则包不依赖该结构。
type AgentCapabilityPolicy struct {
	DefinitionID      string
	DefinitionVersion int
	BusinessType      string
	BusinessTools     []string
	ReadOnly          bool
	InteractionPolicy string
	MemoryPolicy      string
}

// AgentToolVersionLookup 返回已注册执行器的版本；ok=false 表示执行器不可用。
type AgentToolVersionLookup func(name string) (version int, ok bool)

// AgentCapabilityToolNames 按固定顺序给出冻结目录的工具名：业务工具在前，平台
// 控制工具随后，Skill 读取工具只在准入带 Skill 时出现。
func AgentCapabilityToolNames(policy AgentCapabilityPolicy, admission AgentCapabilityAdmission) []string {
	names := make([]string, 0, len(policy.BusinessTools)+4)
	names = append(names, policy.BusinessTools...)
	names = append(names, "plan_update", "finish_run")
	if policy.InteractionPolicy == "ask_user" {
		names = append(names, "ask_user")
	}
	if policy.MemoryPolicy == "scope" && !policy.ReadOnly {
		names = append(names, "memory_update")
	}
	if admission.HasSkills {
		names = append(names, "read")
	}
	return names
}

// CompileAgentCapabilities freezes the tool versions a run may execute. The
// generic read tool exists only when this run was admitted with enabled Skills;
// business content belongs to each business's own named tools.
func CompileAgentCapabilities(policy AgentCapabilityPolicy, admission AgentCapabilityAdmission, lookup AgentToolVersionLookup) (AgentCapabilitySnapshot, error) {
	snapshot := AgentCapabilitySnapshot{
		DefinitionID: policy.DefinitionID, DefinitionVersion: policy.DefinitionVersion, BusinessType: policy.BusinessType,
		Tools: make(map[string]int), ReadOnly: policy.ReadOnly, SkillRead: admission.HasSkills,
	}
	for _, name := range AgentCapabilityToolNames(policy, admission) {
		version, ok := 0, false
		if lookup != nil {
			version, ok = lookup(name)
		}
		if !ok || version <= 0 {
			return AgentCapabilitySnapshot{}, NewAgentCapabilityConfigurationError("工具执行器不可用", name)
		}
		snapshot.Tools[name] = version
	}
	return snapshot, nil
}

// NewAgentCapabilityConfigurationError 是能力目录配置错误的唯一构造点。
func NewAgentCapabilityConfigurationError(message, tool string) error {
	err := kernel.NewAppError(422, message)
	err.Reason = "agent_capability_configuration_invalid"
	err.Details = map[string]any{"tool": tool}
	return err
}
