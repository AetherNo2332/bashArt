# `internal/agentprofiles`

Business Agent Profile (`agent-profile/v1`) 的独立声明与嵌入式加载包。

> **状态说明（P1/P2 并行准备阶段）**：在 P3 接线前，本包**不被任何生产代码引用**，也不依赖 `internal/app`、`internal/prompts` 或数据库层。

## 目录结构

- `types.go`：Profile v1 强类型结构体定义（不含运行期 `consent` 状态）。
- `loader.go`：`//go:embed` 加载 `profiles/*.yaml` 与 `fragments/*.md`，严格解析并计算稳定的 `ProfileHash` / `FragmentsHash`。
- `validate.go`：fail-closed 校验（身份、每业务唯一默认、工具名合同、片段非空、权限/预算边界、面板枚举）。
- `profiles/`：三份业务初始配置（均标注 `# P3 接线前核对`）。
- `fragments/`：四份基础提示词片段（通用运行策略、画布媒体策略、短剧边界、平台边界）。
- `agentprofiles_test.go`：加载、校验失败、哈希稳定性与三业务解析单测。

## P3 接线前待办

1. 在 `backend/internal/architecture/package_roles.go` 登记 `agentprofiles` 包角色；
2. 核对三份 `profiles/*.yaml` 与现有 `AgentDefinition` / `prompts` 的最终差异；
3. 在 `internal/app` 接入后补齐 `readOnly` 与 `agentToolRegistry` 中 `writeOnly` 工具的交叉校验（见 `validate.go` 中 `TODO(P3)`）。
