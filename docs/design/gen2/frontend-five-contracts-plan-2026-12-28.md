# 前端五包契约调查与派工方案 · 2026-12-28

先固化 `protocol` 默认目录实测，再消除公开 HTTP 形状的手写副本。`generation` 沿逻辑模型的实际读写面追踪，`provider` 分开处理内部类型与出站策略。`agentgateway` 和 `eventbus` 保持内部边界。验收看消费链与契约证据，不按同名目录是否齐全判定。

执行状态与排除范围只查 [交接台账](admin-handoff-2026-12-24.md) 第 157 行及 H-EXCL-02、H-EXCL-10。三包生成豁免见 [声明台账](declaration-ledger.md) 第 51 行，第 38、40 行分别记录事件与协议声明。派工前核实专项写域是否已释放。

## 1. P0 · protocol 目录与可写范围

**独立实测**。临时 `TestDefaultCatalog` 用真实 provider、protocol 和 HTTP handler，进程内 `httptest` 配授权替身，结果 PASS。无过滤 `GET /admin/protocols` 返回 HTTP 200，共 15 条。仅 `chat-completion`、`openai-response` 带 `capabilities`，其余 13 条全部省略该字段，涵盖全部图片、视频、音频和 `claude-api`。16 份声明均可按 ID 查到规格，其中 14 个 ID 未进入默认注册表。空身份返回 403。探针已删除，未测真实鉴权、浏览器或上游执行，缺规格不能据此推断适配器不可执行。

| 要回答的问题 | 证据与边界 |
| --- | --- |
| 哪些适配器已注册、可列出 | `backend/capability/provider/module.go:39` 构造内置适配器。`backend/assembly/workbench.go:283` 只注入这些适配器，`:398` 将同一模块接到目录和规格查询端口。目录按 surface、capability 过滤。 |
| 哪些 ID 有声明 | `backend/capability/protocol/manifests/generated.go:1` 来自 JSON，`backend/capability/protocol/manifests/generated_test.go:14` 比对字节。`backend/capability/protocol/module.go:62` 读取声明，`:82` 存入规格表，`:113` 精确查 ID。`backend/capability/protocol/surface/http/handler.go:40` 和 `:74` 决定未命中时省略字段。 |
| 哪些 ID 允许写入渠道 | `backend/capability/channeladmin/protocol/protocol.go:16` 默认列 22 个 ID，`:59` 可由注入集合覆盖。须追实际构造与写入校验，默认表不能证明每个 ID 都可写或可执行。 |

**先派只读核查和回归**。protocol 面控输出按 ID 对照的注册、声明、可见、可写及例外理由。`backend/capability/provider/image/internal/image.go:36` 构造 `image.openai`，`backend/capability/protocol/manifests/openai-image.json:3` 声明 `openai-image`。禁止按名字猜映射、强制三集合相等或把每次未命中都判错。

集成 owner 在 `backend/assembly/` 独占新增目录窄测，沿上述装配用真实模块复现命中、缺省、过滤、空身份拒绝。`backend/capability/protocol/surface/http/handler_test.go:133` 已用 fake 覆盖缺省，保留该端口测试。集合断言注明「锁的是数据事实而非行为」，核对 ID 与字段，不能只锁条数。若调整注册、必带规格的范围或渠道准入，先报受影响 ID、用户行为与方案，获裁决后由 channel 专项独占 `backend/capability/channeladmin/protocol/`，装配仍归集成。

## 2. P1 · protocol 公开契约

依赖 P0 的目录语义。保持现有 wire 可先做。区分三层，JSON → Go 生成负责各协议的声明内容，运行时目录负责已安装数据和动态候选，TS 生成只负责公开形状与闭合词表。

1. protocol owner 独占 `backend/capability/protocol/api/`、`surface/http/` 和同包 `manifest/internal/capabilities.go`。以 `backend/capability/protocol/api/contract.go:162`、`:182`、`:196` 为基础，补齐实际行投影与查询声明，对照 handler 第 38、69 行。保留 `capabilities` 可缺省、现有 `maxOutputs` 拼写和 `json:"-"` 隔离。`backend/capability/protocol/manifest/internal/capabilities.go:13`、`:23` 的 control、kind 由一份声明同时供校验和生成使用。
2. 集成按第 5 节先固化生成与守卫，再交 Web owner 独占 `web/src/capabilities/protocol/` 非生成文件。替换 `web/src/capabilities/protocol/contracts.ts:13`、`:39`、`:54`、`:69` 的目录行、字段、规格和查询手写定义。错误分类留在适配器，禁止把协议 ID、分辨率、声音等运行时取值编进前端。
3. 验收覆盖过滤参数传递、嵌套映射、缺规格仍可展示、非法 control/kind 声明被拒、未授权不读目录、内部字段不出 JSON。`web/src/features/admin/ui/channels/protocol-picker.tsx:112` 只取字段数作概要，不能据此认定已驱动表单。

## 3. P1 · generation 的嵌套规格

引擎匹配与冻结属内部能力，不整包导出。`backend/capability/logicalmodel/api/contract.go:158` 用 `json.RawMessage`，`web/src/capabilities/logicalmodel/generated/contracts.ts:52`、`:215` 的读写 `capability_spec` 均为 `unknown`。`web/src/features/admin/model/logical-model-form.ts:13` 起手写约束与规格。`backend/assembly/workbench_preflight.go:126` 解析为 `generationapi.CapabilitySpec`，校验能力后于 `:149` 冻结。它描述模型可用操作和约束，不能直接套用协议控件 DTO。

**先派对照**。logicalmodel 与 generation owner 核对发布、读取、预检的字段、单位、缺省与拒绝条件。`web/src/features/admin/model/channel-model-form.ts:291` 给出显式套用模板，逐项区分编辑示例与权威候选。后者需等 P0 和 P1 协议目录结论，按实际来源派生，禁止按字段名另造控件表或覆盖用户编辑。

**裁决后实现**。建议由规格语义 owner 提供唯一公开声明，logicalmodel 持有发布与读取外壳，管理端只派生编辑态。先确定是否同一事实、谁校验、是否改变 JSON 或持久化含义。由一名纵向 owner 独占 `backend/capability/{logicalmodel,generation}/api/` 中获批文件，涉及存储须连同表及全部消费者重新划域。生成后 admin owner 独占 `web/src/features/admin/model/` 下 `logical-model-form.ts`、`capability-specs.ts`、`channel-model-form.ts` 与对应窄测。验收有效规格发布、回读、冻结一致，畸形 JSON、能力错配被拒，禁止用类型断言跳过校验。

## 4. P2 · provider 与内部豁免

- **provider 内部端口**。`backend/capability/provider/api/contract.go:1` 解释镜像动机，`backend/capability/provider/contract_mirror_test.go:15` 用反射锁定 17 项。provider owner 可并行只读复核现行守卫与 X13，逐项列 owner 和调用者。同事实用 owner API 与别名，中立值才下沉，异义改语义名并仅在边界映射，子集只在消费边界窄化。若守卫冲突先交集成裁决。P1 契约固定后独占 `backend/capability/provider/api/contract.go` 和同包关联测试。保留 `backend/capability/provider/execute_protocol_test.go:93` 的字段完整性，补非法请求拒绝，防止丢字段或导出内部上下文。涉及 agent 的项遵守排除范围。
- **provider 策略**。`backend/capability/provider/surface/http/handler.go:30` 的 `/provider/admin/policy` 及重置入口独立。`web/src` 未查到直接路由引用，未确认消费需求前不建 UI。若明确接入，先定管理员权限与 revision 契约，测读取、保存、重置和越权、版本冲突。`backend/capability/providercatalog/surface/http/handler.go:36` 的 `/admin/provider-catalog` 属另一包，已有 `web/src/capabilities/providercatalog/generated/contracts.ts:1`。
- **agentgateway**。`backend/capability/agentgateway/api/contract.go:56`、`:74` 为 Go ↔ Node 内部凭证，禁止向浏览器生成 claims 或审批绑定。专项解封后由公开会话接口 owner 另核 `web/src/capabilities/agent/contracts.ts:93` 起的分页投影，验证游标原样回传、凭证不外泄。本篇不派 agent 改动。
- **eventbus**。按用户裁决保留轻量后端通知，见 `backend/capability/eventbus/api/contract.go:27`。SSE、游标归消费域，无同名浏览器生成。施工及验收只走[实时通知专题](eventbus-realtime-plan-2026-12-28.md)。

## 5. 派工与验收顺序

1. 每份任务带入五条边界。仅只读参照 `open-ai-canvas`，不复制迁移、不用 pr3。freshcut 不做兼容、双读双写或过渡开关。不做 E2E、RUM、SSR、正文预渲染。不复刻老站，只对齐本域可观察行为。金额、微积分、数量、基点统一 `int64`，checked 运算溢出即拒绝。
2. 先 `codegraph sync`，成功后用 `explore`、`node`、`callers` 核对。缺索引或同步失败先 `index` 再同步。仅图不可用或目标为文档、配置、生成物时回退文本检索并注明。只读调查、现状回归、保持外部语义的单源整理可直接派。改 wire、权限、数据模型或钱须先请用户裁决。契约变更先列字段与失败语义，面控复核后施工。
3. 每文件同一时段一名 owner。集成独占 `backend/assembly/`、`backend/scripts/{tsdeclgen,arch}/`、`web/scripts/guard.mjs`、相关生成器与生成物，按包串行。单源声明 → 连续生成两次字节一致 → 陈旧检查和禁手写守卫，均须正反夹具 → 同批切实现、消费者和测试。不得手改生成物、放宽守卫或补无消费者字段。
4. 后续按写域选窄测。在 `backend/` 可运行 `go test ./capability/protocol/surface/http -count=1`、`go test ./capability/protocol/manifests -count=1`、`go test ./capability/provider -count=1`。在 `web/` 可运行 `bun test --isolate src/capabilities/protocol/adapter.test.ts`。新回归落库后按实际测试名限跑。涉及 SQL、迁移、事务、并发或回滚，保留 SQLite 并用 `BASHART_TEST_PG_DSN` 跑真实 `pg_live`，缺环境报阻塞。
5. 仅波收口由集成统一跑 `go run ./scripts/arch --quiet`、`go run ./scripts/arch --decl` 和 Web 的 `bun run typecheck`、`bun run guard`。各 owner 完成后主动向主会话报状态、路径行号、同步结果、实际命令与结果、未完成项和风险，交账本 owner 统一落档。
