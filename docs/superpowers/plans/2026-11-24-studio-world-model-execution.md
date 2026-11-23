# Studio world-model Implementation Plan — 执行补充

> For agentic workers: 使用 executing-plans 分阶段执行。本次没有子代理授权，不自行委派。用户已指定由其他会话接手实现。

**Goal:** 按主计划 P0–P7 交付保留真实 Studio 数据的统一产品。

**Architecture:** world-model 基座；Studio 差异按域迁入；新增独立、可预检和重入的数据转换工具。

**Tech Stack:** 目标 Go/Bun/Node 工具链及锁文件，运行时版本以接手时源码约束为准。

**Spec:** `D:/DevProjects/ChatGPT/openai canvas/docs/superpowers/specs/2026-11-24-studio-world-model-design.md`。

## Global Constraints

- 与同目录 `2026-11-24-studio-world-model-port.md` 配合使用，本文件补充执行约定，不替代其中的功能矩阵、证据与验收要求。
- 真实数据保留必须交付；不自动开启关闭功能；不修改历史迁移记录以绕过检查。
- 所有实现进入独立工作区，遵循当前目标 AGENTS.md；不操作有其他工作中的 world-model 原工作区。
- 文件清单中的新增路径是实施约定；修改路径必须先确认当前 owning source，不能复制未经阅读的旧代码。
- 不擅自进行生产切换、真实付费调用、支付/短信外发、推送、PR 合并或清理其他工作区。

## Review Focus

- 同号不同迁移及部分迁移库：任务 2 的拒绝与无写入测试。
- 多端和晚到结果：任务 3 的冲突和幂等集成测试。
- 计价与回调精度：任务 4 的重复回调和账务测试。
- 资源隔离及跨用户访问：任务 4/5 的越权测试。
- 构建可用但运行依赖缺失：任务 1/5/6 的资源和运行 smoke。

## 任务 1：P0 基线和可执行追踪表

创建于实施仓库：

- `docs/migrations/studio-world-model/source-baseline.md`
- `docs/migrations/studio-world-model/feature-matrix.csv`
- `docs/migrations/studio-world-model/api-data-map.md`
- `docs/migrations/studio-world-model/validation-log.md`

- [ ] 读取目标规则、Git 状态与远端 refs，创建独立工作区，固定目标 SHA，记录来源 ZIP、原始附件路径和完整素材提取位置。
- [ ] 将主计划第 3 节及原差异清单每个功能登记为一行。列固定为 `id,feature,source_paths,target_paths,api,data,config,dependencies,state,checks,evidence`；状态仅使用 `pending,in_progress,passed,retained_disabled,blocked_external,failed`。
- [ ] 定位每个接口的请求、响应、鉴权、错误和调用方；登记全部新增表/字段、配置及插件冲突。审查主计划提到的双方版本差异，不依赖附件统计。
- [ ] 按目标脚本运行现有基线，记录失败；截图与日志写入本次工作区 `.local/studio-world-model-evidence/`，提交文档仅包含无敏感信息的索引。

输出给后续任务：固定 SHA、逐功能路径、API/模型差异和基线失败。若目标已变化，记录与调查 SHA 的差异后再推进，不自动换目标分支。

## 任务 2：P1/P6 数据转换核心，先完成测试和空库链路

新增约定：

- `backend/cmd/migrate-studio/main.go`：参数解析及脱敏错误退出，不放转换业务。
- `backend/internal/studiomigration/inspect.go`：来源识别与结构检查。
- `backend/internal/studiomigration/plan.go`：只读迁移计划。
- `backend/internal/studiomigration/import.go`：批次编排与恢复。
- `backend/internal/studiomigration/verify.go`：核验报告。
- `backend/internal/studiomigration/types.go`：强类型请求、报告和批次状态。
- 对应 `*_test.go`；资源与各业务转换器在该域按职责拆分，遵循架构上限，不堆积单文件。
- 修改目标 `backend/internal/database/`、`backend/internal/model/`、持久化仓储及架构角色注册；迁移编号在任务 1 后分配。

CLI 合同固定为 `migrate-studio inspect|plan|import|verify --source-config <path> --target-config <path> --report-dir <path>`。配置文件提供连接与资源根目录，凭据不放在命令行或报告。`inspect`、`plan`、`verify` 对源库只读，`import` 也不得写源库；`import` 默认拒绝非空目标业务库，仅允许匹配同一导入记录的恢复。报告使用 JSON，至少包含 `sourceKind,sourceSchema,targetSchema,phase,status,counts,referenceErrors,financialErrors,unsupportedItems`。

- [ ] 先写来源账本识别测试：两种 schema 110、独立素材账本、未知账本和缺字段。未知或不完整来源必须返回失败且没有写入。
- [ ] 实现探测和 plan，确认源连接强制只读；目标迁移使用目标标准迁移入口。
- [ ] 为每类数据定义字段映射和幂等键，再实现批次导入。测试中断恢复、重复导入、错来源恢复拒绝、ID 冲突及未知 JSON 字段保留。
- [ ] 测试余额/币种/精度及资源归属错误出报告并失败，错误后不得留下“迁移完成”标记。SQLite 和 PostgreSQL 按项目支持路径验证。
- [ ] 运行新增包和迁移测试；真实数据尚不可访问时使用符合已知 schema 的测试 fixture，清楚标记不是真实副本验收。

输出给后续任务：新增目标业务模型、可读写目标结构、转换报告合同。资源、账务与对话的转换规则随任务 4/5 的真实模型落定继续补齐；本任务不提前宣称 P6 完成。

## 任务 3：P2 最小完整流程

修改：目标 `web/src/router.tsx`、`web/src/pages/create/`、`web/src/pages/canvas/project.tsx`、Studio 面板实际引用的 hooks/API/store；后端 `canvas/commands`、`canvas/tasks` 仅在确有能力缺口时扩展。

消费：目标 `commands.Service.Execute(ctx, principal, Command)` 和 `tasks.Service.Submit(ctx, principal, SubmitRequest)` 现有入口，精确类型先读源码，不另造平行服务。

- [ ] 先写任务结果、重复请求和跨用户拒绝的现有服务集成测试；运行确认新场景的失败原因。
- [ ] 接 Studio 页面壳与目标任务/Agent 事件，保留目标世界入口。新增 API 进入 OpenAPI，前端统一经 `http`。
- [ ] 验证两端编辑与迟到结果不覆盖新版本；手动保存、Agent 命令和任务回写引用同一画布版本事实。
- [ ] 运行受影响测试、类型检查和真实页面流程：创建→生成→回写→刷新→作品查看；世界场景保存及短预演导出。

阶段门禁：确定性跨进程链路可运行后再大规模迁入特色模块。

## 任务 4：P3 商业与安全闭环

写范围为主计划 P3 所列业务域、handler/repository、认证与支付入口、对应后台页面及转换器。任务 1 追踪表确定每个路径，不整文件覆盖目标 auth/payment/provider。

- [ ] 为邀请次数/撤销、特邀按次/秒/token 向上三位精度、重复支付回调、退款重试先写测试并确认缺口。
- [ ] 迁入业务规则，沿用目标授权、错误和账单语义；保留服务端裁决。验证相同输入的报价与结算一致。
- [ ] 迁入审核并覆盖新引用入口；对普通用户、Agent、插件分别验证越权/隔离拒绝。
- [ ] 补齐转换器对应数据集，保留订单、流水和审核记录关联；运行只读 plan 和 import/verify 重入测试。
- [ ] 执行相关集成测试与真实后台页面验证。支付/短信实发另行确认，草稿和关闭状态保持。

## 任务 5：P4/P5 特色能力和世界界面融合

依次处理主计划功能矩阵中的图片超分→视频增强→抖音拆条→插件/技能→卡桌/素材→全站 UI→世界预演主题。每一项单独更新追踪表和相邻测试，不以一个“前端迁完”状态代替逐项证据。

- [ ] 每个任务工具先验证无依赖、失败、取消、重复提交和刷新恢复，再接目标任务与媒体版本。
- [ ] 插件核对名称/协议与依赖；工具变化同步导出 Schema/harness，不照搬 Studio v12 制品。
- [ ] 完整素材从原 ZIP 提取，按实际引用验证；缺资源、socket 或引擎时展示真实失败。
- [ ] 以目标世界数据和预演行为为准融合 Studio 主题，运行预演相关测试与 E2E，覆盖多镜头、帧率和时间线刷新保存。
- [ ] 更新目标 Compose、nginx 和运行依赖；按项目提供的 compose smoke 路径验证。不得启动任何名称或端口不明的现有生产容器。

输出：功能表所有代码项均有结果，缺外部依赖项明确列出；世界能力、Studio 特色和统一底座同时工作。

## 任务 6：P6 真实副本演练与 P7 交付

创建 `docs/migrations/studio-world-model/release-readiness.md` 和 `runbook.md`，报告引用脱敏证据。真实副本存放工作区之外的受控位置，不提交 Git。

- [ ] 若无副本，先读本机配置与现有交接中的相关路径；不能凭记忆猜服务器或凭据。需要用户补充时只问引擎、位置、可用副本与操作窗口等必要事实。
- [ ] 生产 SSH 或获取生产副本之前先说明读取/写入范围、负载、敏感数据和恢复风险；未获明确授权不进行生产变更。
- [ ] 完整副本执行 inspect→plan→import→verify，再演练中断恢复和失败回退；用户/画布/资源/账务/历史全部有核验结论。
- [ ] 执行主计划 P7 验证，报告测试命令、退出状态、页面证据、外部故障和剩余门禁。
- [ ] 发布手册写明维护窗口、任务排空、停写时刻、最终备份、导入核验、切换条件、失败恢复及新系统产生写入后的回退处理。若已有新账务写入，不允许简单恢复旧快照丢失交易；需停写核对增量后决策。

完成条件：实现与环境验证、真实副本演练分别给出结论。真实数据验收或外部渠道未完成时继续明确标记，不能宣称生产就绪。生产切换作为另一次具体审批和执行，不包含在本地验证成功的表述中。

## 会话续接纪律

每阶段更新 feature-matrix 和 validation-log，记录当前工作区、分支、SHA、改动路径、通过/失败项、下一步与阻塞。必要时再次使用 handoff 写临时交接文档。没有授权时不推送、不合并、不调用子代理；当前会话无需重复要求用户确认已经确定的技术方向。
