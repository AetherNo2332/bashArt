# `internal/agent/profiles`

Business Agent Profile (`agent-profile/v1`) 的独立声明、加载与纯规则包。

> **状态**：`internal/agentprofiles` 是指向本包的兼容门面，`internal/app` 仍经它消费能力视图、提示词片段条件和版本化 Definition 注册表；本包不 import `internal/app`、`internal/handler`、`internal/service`、`internal/repository`，运行期工具目录与对象授权器仍由 app 持有。

## 目录结构

- `types.go`：Profile v1 强类型结构体定义（不含运行期 `consent` 状态）。
- `loader.go`：`//go:embed` 加载 `profiles/*.yaml` 与 `fragments/*.md`，严格解析并计算稳定的 `ProfileHash` / `FragmentsHash`。
- `validate.go`：fail-closed 校验（身份、每业务唯一默认、工具名合同、片段非空、权限/预算边界、面板枚举）。
- `registry.go`：纯数据 `Definition` 与 `DefinitionRegistry[V]` 版本化注册表：defaults/latest/versions 索引、重复/冲突/缺默认拒绝、按 `businessType + definitionID` 解析、按冻结版本解析。工具目录与对象授权器不进入本包，由调用方注入 `meta` / `clone` 投影隔离。
- `capabilities.go`：panel/features/budgets 视图 DTO、Profile 到视图的纯投影、片段条件求值、账户共享偏好提示词、上下文快照版本/作用域 fail-closed 规则。
- `profiles/`：三份业务初始配置（均标注 `# P3 接线前核对`）。
- `fragments/`：四份基础提示词片段（通用运行策略、画布媒体策略、短剧边界、平台边界）。
- `agentprofiles_test.go`：加载、校验失败、哈希稳定性与三业务解析单测。
- `registry_test.go` / `capabilities_test.go`：注册表重复/冲突/缺默认拒绝、版本与冻结解析、片段条件、上下文版本不匹配单测。

## 边界与迁移债务

- app 仍持有 `authorize` / `tools` 等运行期绑定，`AgentDefinition` 作为注册表 payload 留在 `internal/app`；版本索引与校验规则由本包 `DefinitionRegistry` 承担。
- 债务：`backend/internal/app/agent_tool_registry.go` 直接读取注册表的 payload 字段，等该文件迁移后才能把 payload 收进本包并删除 app 侧镜像访问器。
- 债务：`validate.go` 的 `when.featureEnabled` 允许 `visionFromModel` / `shortplayFromCanvas`，片段条件求值现在覆盖这些名称，但三份默认配置尚未使用 `when`，需要接线后补集成验收。

## P3 接线前待办

1. 在 `internal/app` 接入后补齐 `readOnly` 与 `agentToolRegistry` 中 `writeOnly` 工具的交叉校验（见 `validate.go` 中 `TODO(P3)`）。
