package capability

import (
	"yingce/backend/internal/kernel"
)

// Admission 是运行被准入时的能力事实。
type Admission struct {
	VisionEnabled bool
	HasSkills     bool
}

// Snapshot 冻结本轮可执行的工具及版本。
type Snapshot struct {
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

// Policy 是编译冻结目录需要的配置事实；调用方从自己的 Definition 投影。
type Policy struct {
	DefinitionID      string
	DefinitionVersion int
	BusinessType      string
	BusinessTools     []string
	ReadOnly          bool
	InteractionPolicy string
	MemoryPolicy      string
}

// ToolVersionLookup 返回已注册执行器的版本；ok=false 表示执行器不可用。
type ToolVersionLookup func(name string) (version int, ok bool)

// ToolNames 按固定顺序给出冻结目录的工具名：业务工具在前，平台控制工具随后，
// Skill 读取工具只在准入带 Skill 时出现。
func ToolNames(policy Policy, admission Admission) []string {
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

// Compile 冻结本轮可执行的工具及版本。任何声明了却没有执行器的工具都会拒绝
// 整个目录，绝不静默裁剪。
func Compile(policy Policy, admission Admission, lookup ToolVersionLookup) (Snapshot, error) {
	snapshot := Snapshot{
		DefinitionID: policy.DefinitionID, DefinitionVersion: policy.DefinitionVersion, BusinessType: policy.BusinessType,
		Tools: make(map[string]int), ReadOnly: policy.ReadOnly, SkillRead: admission.HasSkills,
	}
	for _, name := range ToolNames(policy, admission) {
		version, ok := 0, false
		if lookup != nil {
			version, ok = lookup(name)
		}
		if !ok || version <= 0 {
			return Snapshot{}, NewConfigurationError("工具执行器不可用", name)
		}
		snapshot.Tools[name] = version
	}
	return snapshot, nil
}

// NewConfigurationError 是能力目录配置错误的唯一构造点。
func NewConfigurationError(message, tool string) error {
	err := kernel.NewAppError(422, message)
	err.Reason = "agent_capability_configuration_invalid"
	err.Details = map[string]any{"tool": tool}
	return err
}
