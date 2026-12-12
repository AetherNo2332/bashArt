# Wave B 收口记录（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史施工快照，保留当时的批次、数字与证据，不再作为现状依据。
> 「`internal/app` 是迁移债务容器 / 待清零 / 现有 624 个生产文件」已被 step 18（提交 `9aada8da2`）推翻：`backend/internal/app` 目录已删除，`app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，语义是「不得再出现该目录的生产文件」。
> 「service 是 app 的别名层」同样失效：`internal/service` 现直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件）。
> 角色划分改由 `backend/internal/architecture/package_roles.go` 登记：foundation 13 包 / 115 文件、capability 43 / 700、business_domain 11 / 730、agent 5 / 247；未登记的新顶层包直接失败。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 仓库：`AetherNo2332/bashArt`
> PR：`#4`
> Wave A 基线：`5c76059f501d729e9618c19631ccd773793d05e0`
> Wave B 代码基线：`0ae95267f7b63cf696956fccb60bf431ec027410`（`<WAVEB_HEAD>`）
> 集成分支：`codex/wave0-baseline`
> 状态：S4 资源生命周期与 S6 Agent 运行时/工具门面已落地；默认不 push，消费者迁移与全量验收未宣称完成。

## 1. 交付结果

| 子波次 | 分支 | 提交 | 扩包 | `app` 收窄 |
| --- | --- | --- | --- | --- |
| B2a | `codex/wave-b2a-agentprofiles` | `06ce76f17` | `internal/agentprofiles` 新增 `registry.go`、`capabilities.go` | `agent_capabilities_view.go`、`agent_context_policy.go`、`agent_definition_registry.go` |
| B2b | `codex/wave-b2b-tools` | `69dee5c74` | `internal/tools` 新增 `catalog.go`；`internal/tools/workflow` 新增过滤/校验/插件/运行器 7 文件 | `agent_tool_catalog.go`、`agent_tool_registry.go`、`workflow_*.go`（5） |
| B1 | `codex/wave-b1-assets-storage` | `fcd4fbde5` | `internal/assets` 新增 `delivery.go`、`lifecycle.go`、`store.go`、`library.go`、`eagle/`；`internal/storage` 新增 `quota.go`、`location.go`、`migration.go` | `resource*.go`（9）、`storage_*.go`（4）、`asset_library.go`、`eagle*.go`（2） |

- 合并顺序：B2a → B2b → B1；三路均以 `5c76059f5` 为起点，写域零重叠。
- 合并后再由负责人提交 `0ae95267f`：修正 `AgentToolSchemaArtifact` 别名落点、下调基线。
- `internal/app` 生产文件数保持 **624**（2026-12-07 历史值；该目录已于 step 18 删除），未新增/删除文件；Wave B 相关 `app` 变更合计 **21 文件，+475 / -2872 行**。
- 四个目标包合计新增 **34 文件，+5589 行**（含单测）。
- 未触碰 `admin_storage_delete.go`、`provider_resource_helpers.go`、`task_media_*.go`、`media_*.go`、`video_*.go`、`admin_agent_skill_defaults.go`、其余 `agent_*.go` 与 Wave D/E 文件。

## 2. 包边界

### B2a `internal/agentprofiles`

- 新增 `Definition`/`DefinitionMeta`/`DefinitionKey` 与泛型 `DefinitionRegistry[V]`，承载 defaults/latest/versions、重复/冲突/默认规则、Resolve/Frozen/All。
- 工具绑定与对象授权器通过注入的元数据/克隆函数隔离，新包 **0 内部依赖**（仅标准库与既有 YAML 依赖）。
- `capabilities.go` 承载 panel/features/budgets DTO、Profile 投影、片段条件、共享偏好提示词与上下文合同版本；app 专属 memory 策略与错误映射仍留 app。

### B2b `internal/tools`

- 根包 `catalog.go` 承载 `AgentToolSchemaArtifact`、能力编译与准入快照，仅依赖 `kernel`/`model`。
- 工作流子包 `internal/tools/workflow` 承载字段解析、严格校验、提示词回退、插件前置校验与 RunningHub 提交/产物组装；HTTP 轮询与账单写回仍留 app（见债务）。
- **落点偏差**：工作流放子包而非根包，原因是根包 import `generation` 会形成 `tools → generation → platform → repository → tools` 导入环；子包继承 `tools` 的 domain 角色，`package_roles.go` 无需新增。

### B1 `internal/assets` + `internal/storage`

- `assets`：投递 DTO/预处理、引用生命周期仲裁、生成媒体落盘策略、素材库归一化、Eagle 私有子包。
- `storage`：配额/写权限 DTO 与纯判定、OSS 位置与适配器校验、迁移计划；`QuotaStore`、`ActiveTaskUsageProbe`、`ReferenceLifecycleStore` 仅立契约。
- 依赖方向：`assets` 可 import `storage`；`storage` 不 import `assets`/`task`；两者 0 `app`/`handler`/`service`/`repository`。

## 3. 共享文件变更

- `package_roles.go`：无变更（`assets`、`storage`、`agentprofiles`、`tools` 均已在册；子包继承）。
- `baseline.json`：
  - 删除 8 条已解决额度：`agent_tool_catalog.go:signature:AgentToolSchemaArtifact.Tools`、`workflow_provider.go`（1）、`workflow_provider_outputs.go`（2）、`workflow_provider_values.go`（4）。
  - 下调 4 条：`resource_delete.go:deleteUserAssetsWithResources` complexity 55→31 / lines 188→127；`resource_generated.go:persistGeneratedMediaValueMode` 24→21；`storage_migration.go:MigrateLegacyStorage` lines 152→151。
  - 新增 0 条；`baseline-moves.json` 无变更。
- `app_shrink_baseline.json`：624 条保持不变（历史值；现为 target 0 / files []）。
- `internal/service/aliases_agent_tool_catalog.go`：`AgentToolSchemaArtifact` 直接别名到 `internal/tools`，避免在 app 的 agent 作用域重新暴露 map 类型。
- `VERSION` / `CHANGELOG.md` / `docs/**`：本波不改，留 Wave C 总收口统一处理。

## 4. 验证结果

在合并后的 `codex/wave0-baseline` 工作树执行：

| 命令 | 结果 |
| --- | --- |
| `cd backend && go build -p 1 ./...` | 通过，`exit=0` |
| `cd backend && go vet ./...` | 通过，`exit=0` |
| `go test -count=1 ./internal/architecture` | `ok`，10.3s |
| `go test -count=1 ./internal/assets/... ./internal/storage/... ./internal/agentprofiles/... ./internal/tools/...` | 全部 `ok`（assets 0.7s、eagle 1.0s、storage 5.0s、agentprofiles 0.9s、tools 4.4s、workflow 1.5s） |
| `go vet`（四个目标包 + `internal/app` + `internal/service`） | 通过 |
| `go list -f`（直接 import） | `assets`/`storage`/`agentprofiles`/`tools`/`tools/workflow` 均无 `app`/`handler`/`service`/`repository`；`storage` 无 `assets`/`task` |
| 变更文件 gofmt（LF 归一临时副本，53 文件） | 全部 clean；Windows 工作树 CRLF 导致的目录级 `gofmt -l` 噪声不计 |
| `git diff --check` | 通过 |

说明：`internal/app` 全量测试未在本地完成（单测全量在本机多次超过 600s，卡在既有 SQLite `AutoMigrate` fixture，与 Wave B 改动无关）。各子波次已跑目标 `app` 用例：B1 `Asset|Folder|Eagle|Storage|OSS|Resource|Upload|Account|Persist|Migration` 通过；B2b `RunningHub|Workflow|AgentToolSchema|Capability|CompileAgent|Plugin` 通过；B2a 定向能力/上下文/注册表用例通过。不能据此宣称 `app` 全量通过。

## 5. 行为变更（需评审确认）

- `internal/tools/workflow` 修正 RunningHub 状态解析：旧逻辑把非数字状态串（如 `"failed"`）解析为 0，可能被当成“成功但无产物”；新逻辑对 `failed`/`queued`/`running` 走显式映射，未知串 fail-closed。已由 `TestRunningHubPayloadCodePrefersNestedTaskStatus` 覆盖，属于失败路径收紧，不放开任何校验。

## 6. 技术债

| ID | 内容 | 退出条件 |
| --- | --- | --- |
| `D-B1-01` | Outbox 删除计划构建仍分散在 app 与 `admin_storage_delete.go` | 管理端写域可改时统一到 `assets` 删除计划构建器 |
| `D-B1-02` | `ReferenceLifecycleStore` 无生产适配器，app 仍直连 repository | 组合根注册适配器并改调 Port |
| `D-B1-03` | 存储迁移执行器（重写 data URL、密钥保护、vacuum）仍在 app | 定义 `MigrationStore` Port 并迁出执行器 |
| `D-B1-04` | `QuotaStore` / `ActiveTaskUsageProbe` 仅契约；task 配额校验仍在 `internal/task`（刻意不复制） | 组合根接入适配器并抽出配额服务 |
| `D-B1-05` | 资源删除/配额真实 PostgreSQL/Redis 集成路径未跑 | 汇总阶段按 AGENTS §8 跑完整集成 |
| `D-B1-06` | `MigrationSupported` 仍只支持 sqlite（保持原行为） | 确认无 Postgres 旧格式后评估移除 |
| `B2a-debt-1` | `AgentDefinition` payload（tools/authorize）仍留 app，registry 只迁索引规则 | Wave E 收口 payload |
| `B2a-debt-2` | `validateAgentDefinition`（工具目录/授权器校验）仍在 `agent_tool_registry.go` | Wave E 迁入 agentprofiles 或 tools |
| `B2a-debt-3` | 片段条件新增 `visionFromModel`/`shortplayFromCanvas` 求值；默认 profile 未使用 `when` | profile 启用 `when` 后补集成验收 |
| `WORKFLOW-RUNNER-POLL-01` | RunningHub HTTP 提交/轮询节奏/账单状态写回/重试下载仍在 app | 引入 `WorkflowHost`/`Storage` 端口并补轮询契约测试 |
| `TOOLS-WORKFLOW-NODEID-ORDER-01` | 节点 ID 排序规则在 `tools/workflow` 与管理端各一份 | 管理端字段采集迁入 tools 或 generation 暴露排序 |

## 7. 收口纪律

- 所有提交均在本地分支，未 push；Wave C 四路已基于 `<WAVEB_HEAD>` 开工。
- 共享文件仅由主控在合并阶段修改；三个子 agent 未修改共享文件。
- 未修改 Wave 0 既有红灯对照，未通过放宽断言或删除测试“撞绿”。
