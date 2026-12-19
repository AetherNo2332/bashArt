# policy-runtime lane · 实施报告（2026-12-19-admin-settings-gap）

> Worktree：`F:\Trae projects\bashArt-greenfield-wt-policy-runtime`；分支 `feat/admin-policy-runtime`；基线 `742cee216`。
> 范围：侦察报告 08 中非 agent/skill 的 P0 —— policysettings 键目录 + 校验器 + 公开读轴（`runtime_policy` / `feature_availability` / `drawing_engine` / `response_interception` / `libtv`），以及对应 admin 配置表单接线。

## 1. 状态与一句话结论

**状态：完成。** 五个非 agent 运行时策略复合键已接入既有 `system_settings` KV 底座（目录 + 校验器 + fail-closed 读取器 + 公开投影端点），admin 注册表/适配器/表单完成真实接线；后端窄测、arch 守卫、前端 typecheck/lint/i18n/窄测/build 全部通过；未做项与遗留债务见 §7。

## 2. 改动文件清单

### 后端（`backend/`）

| 文件 | 类型 | 说明 |
| --- | --- | --- |
| `capability/policysettings/api/contract.go` | 修改 | 新增五个键常量：`KeyRuntimePolicy`、`KeyFeatureAvailability`、`KeyDrawingEngine`、`KeyResponseInterception`、`KeyLibTV`。 |
| `capability/policysettings/module.go` | 修改 | 构造 policy facade；内置目录规格表补四个播种默认键 + `runtime_policy`（无默认）；新增 `Module.FeatureAvailability(ctx)` fail-closed 读取器（缺行 `ErrMissingKey`、坏行 `ErrInvalidValue`，不返回全零结构体）。 |
| `capability/policysettings/policy/policy.go` | 新增 | 纯值子包门面：五组复合值类型、引擎/拦截边界常量、校验器、种子默认、`DecodeFeatureAvailability`、`Project` 公开投影。 |
| `capability/policysettings/policy/internal/logic.go` | 新增 | 内脏：严格解码（`DisallowUnknownFields`）+ rune 长度辅助；无 IO/端口/缓存。 |
| `capability/policysettings/policy/policy_test.go` | 新增 | 五复合键正反校验、默认值自校验、投影测试。 |
| `capability/policysettings/surface/http/features.go` | 新增 | 公开 `GET /features` handler：无 admin 门禁，只投影公开安全布尔开关；其余动词 405。 |
| `capability/policysettings/surface/http/features_test.go` | 新增 | 缺省投影默认/已配置投影/坏行 fail-closed/405/端口拒绝测试。 |
| `capability/policysettings/module_test.go` | 修改 | 种子计数 5→9、8→12；`FeatureAvailability` 读取器缺行/坏行 fail-closed 测试。 |
| `capability/policysettings/store/module_sqlite_test.go` | 修改 | SQLite 实库种子计数 5→9；新键存在性断言；`runtime_policy` 不播种断言；注释同步。 |
| `assembly/slice1.go` | 修改 | 构造 policy facade 与 `FeaturesHandler`，挂载公开 `/features` 路由（无鉴权闭包）。 |

### 前端（`web/`）

| 文件 | 类型 | 说明 |
| --- | --- | --- |
| `src/features/admin/model/configs/registry.ts` | 修改 | 五组占位条目补全字段/`policyKey`/动作：`drawing-engine`、`runtime-policy`、`features`、`response-interception`、`third-party`（`libtv`）；未接项保持 `disabled` 不动。 |
| `src/app/adapters/admin-capability-ports.ts` | 修改 | 按 `policyKey` 分映射器：passthrough（扁平布尔/字符串同名搬运，剥 revision）、storage（既有）、`response_interception`（开关 + 规则 JSON 文本互转）、`runtime_policy`（整对象 JSON 文本互转）。 |
| `src/features/admin/messages/zh-CN.ts` | 修改 | 新增字段/引擎/占位符文案；移除孤立旧键。 |
| `src/features/admin/messages/en-US.ts` | 修改 | 同上，英文文案。 |
| `src/i18n/generated/registry.ts` | 生成物 | i18n gen 重生成（2249 keys × 2 locales）；随分支提交，集成阶段由集成者重生成。 |
| `src/app/adapters/adapters.test.ts` | 修改 | 新增扁平搬运、interception、runtime_policy 映射窄测。 |

**未改动**：`web/src/capabilities/policysettings/` 既有 contracts/ports/adapter/index（通用 KV 协议翻译复用，未改）；`web/src/features/admin/api/unavailable-ports.ts`；agent/access/email/appearance/ark-private-assets/system-update/system-performance 占位条目保持未接。

## 3. 后端落点清单

### 3.1 capability / 子包

- 复用既有 capability `policysettings`，**未新建 capability、未新建表、未新增迁移**。
- 新增不变量子包 `policysettings/policy/`（门面 `policy.go` + 内脏 `internal/logic.go` + `policy_test.go`），形态对齐既有 `snapshot/` 子包；门面零兄弟具名类型持有，`internal/` 只依赖标准库 + 本域 `api/`。
- 键目录为构造期冻结的单一真源：内置规格在 `module.go` 声明，`Set` 对未注册键返回 `ErrUnknownKey`；不做运行时注册、不写第二份镜像目录。

### 3.2 键与形状

| 键 | 形状 | 播种默认 | 校验要点 |
| --- | --- | --- | --- |
| `runtime_policy` | `{resource, storage, task, request}` 四组对象，值为松散 map | 否（无定型消费方） | 四组必须存在；数值叶子非负；未知顶层字段拒绝。 |
| `feature_availability` | 15 个可用性布尔（welcome/shortDrama/shortplay/taskCenter/credits/customChannels/frontendModels/pluginCenter/systemPluginsVisible/inspirationSources/timelineTranscription/imageWorkbench/videoWorkbench/ecommerce/ecommerceVideo） | 是 | 逐字段布尔；未知字段拒绝；无密钥成员。 |
| `drawing_engine` | `{defaultEngine: "excalidraw" \| "tldraw"}` | 是 | 枚举二选一；未知字段拒绝（tldraw license key 不属本形状）。 |
| `response_interception` | `{enabled, rules:[{contains, replace}]}` | 是 | 规则 ≤100；`contains` ≤200 rune、`replace` ≤500 rune；两端非空；未知字段拒绝。 |
| `libtv` | `{enabled}` | 是 | 开关；`token` 等凭证字段被严格解码拒绝，避免明文落库。 |

### 3.3 HTTP 端点

- **既有通用管理面复用**：`GET /admin/settings?key=` / `PUT /admin/settings/{key}?expected_revision=`（admin 门禁、CAS revision、同事务审计沿用既有口径），五个新键经注册目录后即被该面覆盖，未新增管理端点。
- **新增公开端点**：`GET /features`（`FeaturesRoute() = "/features"`），wire 形状 `{configured: bool, features: PublicFeatures}`。无 admin 门禁；缺行时投影种子默认并标 `configured=false`；坏行 fail-closed（400）；非 GET 405 并回 `Allow: GET`。只投影公开安全布尔，不带 actor/时间戳/密钥。

### 3.4 迁移 / ownership / dag 边

- 迁移号段：**未使用任何迁移**（复用 `system_settings` 表）；其他 lane 号段 00051–00067 未触碰。
- `migrations/ownership.txt` 无变更。
- `backend/scripts/arch/dag.txt` **未新增边**：`policy/internal` 仅依赖本域 `api/`，无同域跨子包门面边，无需白名单登记。

## 4. 前端接线

- **注册表**：五组条目字段模型对齐后端形状；`policyKey` 与后端键名一致；save 动作接通（其余占位 `disabled` 保持）。控件走既有 shadcn 组件（switch / select / json 文本），未造 key→文案映射表。
- **适配器**：`admin-capability-ports.ts` 按 `policyKey` 选映射器；get 行↔wire 翻译、save 草稿↔wire 翻译；写回执保持分类结果（`ok/kind/message`），不返回 boolean/null 含糊态。
- **能力包**：`web/src/capabilities/policysettings/` 既有 get/set 适配器直接复用，未扩端口/适配器；通用 KV 协议翻译不重复实现。
- **i18n**：文案落 `messages/zh-CN.ts` + `en-US.ts`，先 `bun run i18n:gen` 再 `i18n:check`；生成物 `generated/registry.ts` 随分支提交。
- **未接项保持**：agent 调度/Worker/联网搜索/默认技能、prompt 偏好/模板、access 协议、email、appearance、ark-private-assets、system-update、system-performance 等占位维持原状，不做假接线。

## 5. 待裁决点的保守选择与理由

| 点 | 保守选择 | 理由 |
| --- | --- | --- |
| 复合键校验器落点 | 新不变量子包 `policy/`，门面只暴露读取/校验/投影 | 对齐 AGENTS.md §4 子包纪律与既有 `snapshot/` 形态；规则纯函数化，便于 fail-closed 单测。 |
| `runtime_policy` 默认值 | 不播种 | 当前仓无定型消费方；播种一个可能被误读为"已配置"的默认预算风险高于缺省 fail-closed。 |
| 公开投影范围 | 仅 15 个可用性布尔；不投影 actor/时间戳/密钥 | 公开面最小暴露面；"公开安全字段"子集仍待产品评审复核（见 §7 债务 D4）。 |
| `runtime_policy` 前端编辑形态 | 整份 JSON 文本编辑 | 后端无类型消费方，先透传结构；待消费方落地后再拆分区表单与边界。 |
| 凭证类值（tldraw key / LibTV token） | 本轮不入库，校验器显式拒绝未知字段 | 基础仓暂无加密端口；先杜绝明文落库，凭证录入待加密端口就位（§7 D2）。 |
| 键目录是否经 `Deps.Keys` 注入 | 内置目录在 `module.go` 冻结 | 五键属本域内置策略键；与既有退款/白名单等内置键同列，构造期一次性校验。 |

## 6. 测试证据

### 后端（工作目录 `backend/`）

- `go test -race -count=1 ./capability/policysettings/...` —— 全绿：

  ```
  ok  bashart/backend/capability/policysettings
  ok  bashart/backend/capability/policysettings/api
  ok  bashart/backend/capability/policysettings/policy
  ok  bashart/backend/capability/policysettings/snapshot
  ok  bashart/backend/capability/policysettings/snapshot/internal
  ok  bashart/backend/capability/policysettings/store        （SQLite 实库）
  ok  bashart/backend/capability/policysettings/surface/http
  ```

  关键窄测：`TestValidateFeatureAvailability` / `TestValidateDrawingEngine` / `TestValidateInterception` / `TestValidateLibTV` / `TestValidateRuntimePolicy` / `TestDefaultsPassTheirOwnValidator` / `TestProjectMapsPublicFeatures`（policy 包）；`TestFeatureAvailability_FailsClosedOnMissingAndCorruptRows`（module 读取器）；`TestFeatures_MissingRowProjectsDefaults` / `TestFeatures_ConfiguredRowIsProjected` / `TestFeatures_CorruptRowFailsClosed` / `TestFeatures_MethodNotAllowed` / `TestFeaturesNew_RejectsPorts`（http）；`TestSeedDefaults_SeedsOnlyCatalogDefaults`（SQLite 实库，种子 9 行、`runtime_policy` 不播种、二次播种 0 行、无审计行）。

- `go build ./capability/policysettings/...` —— BUILD OK。
- `go run ./scripts/arch --quiet` —— `arch: OK (0 findings, no baseline, no exemptions)`。输出中 `policysettings/policy` 子包导出计数为 advisory（评审触发，非准入门槛），与既有 `billing/pricing`、`assets/quota` 等子包同类提示。
- `go vet -tags pg_live ./capability/policysettings/...` —— 退出 0，pg_live 标记测试编译通过。
- **PG 状态**：本机 `BASHART_TEST_PG_DSN` 未设置，未跑 PG 实库；本 lane 无 SQL/迁移变更，store 行为由 SQLite 实库测试覆盖（详见 §7 D1）。

### 前端（工作目录 `web/`）

- `bun run typecheck` —— `tsc --noEmit --pretty false` 零诊断，退出 0。
- `bun run i18n:gen` → `bun run i18n:check` —— `注册表一致（2249 keys × 2 locales）`，退出 0。
- `bun run lint` —— `[guard] 通过（822 文件）`，退出 0（输出中 G24/G22a 提示均位于既有 `features/skills`、`features/tasks` 文件，非本 diff 触碰）。
- `bun test --isolate src/app/adapters` —— **19 pass / 0 fail**（64 expect）；含扁平复合键搬运、interception 开关+规则互转、runtime_policy 整对象互转。
- `bun test --isolate src/capabilities/policysettings` —— **6 pass / 0 fail**（18 expect）。
- `bun run build` —— `✓ built in 3.37s`，退出 0（`web/dist/` 为构建产物，未提交）。

### 基线既有失败（非本 lane 引入，已核实）

- `./cmd/export-agent-tool-schema`：`TestCommittedToolSchemaIsCurrent` —— `agent/harness/TOOL_SCHEMA.json` stale。
- `./modules/canvas/node`：`TestDeclarationArtifactCurrent` —— node 声明生成物过期。

两处均为提交生成物 stale，本 diff 未触碰对应源码/生成物；`git status` 改动清单可证。

## 7. 遗留债务与未做项

### D1 · PG 实库未验证
- **证据**：`BASHART_TEST_PG_DSN` 未设置；`go vet -tags pg_live` 编译通过，未跑 PG live 用例。
- **根因/归属**：本机环境未提供 PG DSN；本 lane 无 SQL/迁移变更。
- **影响**：store 双目标方言行为仅 SQLite 实库验证。
- **临时方案**：SQLite 实库 round-trip/幂等/回滚测试覆盖既有 store 口径；pg_live 用例保持可编译。
- **退出条件**：集成阶段在带 PG DSN 的环境跑 `pg_live` 用例并登记结果。

### D2 · 凭证类值暂不落库（LibTV token / tldraw license key）
- **证据**：`libtv` 形状仅 `{enabled}`；`ValidateLibTV` 经严格解码拒绝 `token` 字段；`drawing_engine` 拒绝 license key 字段。
- **根因/归属**：基础仓尚无加密端口/密钥保管；属平台底座能力缺口。
- **影响**：LibTV 连通测试/导入画布、tldraw 许可证接入本轮不可用；后端不存明文凭证。
- **临时方案**：开关可配；凭证不入 `system_settings`。
- **退出条件**：加密端口就位后补凭证录入、`hasToken` 类回显与连接测试端点，再扩对应键形状。

### D3 · `runtime_policy` 旧仓 30+ 限额字段与 per-field 上下限未迁移
- **证据**：当前校验仅四组对象存在性 + 数值叶子非负；无类型读取器。
- **根因/归属**：当前仓无对应消费方（task/Agent 预算模型未落地）；P1 范围。
- **影响**：资源配额/存储 TTL/任务与 Agent 步/轮/会话预算暂无结构化边界。
- **临时方案**：整份 JSON 透传 + 结构/非负校验。
- **退出条件**：task/Agent 消费方落地后补类型读取器、字段上下限与分区表单。

### D4 · 公开投影"公开安全字段"子集待产品评审复核
- **证据**：`/features` 当前投影全部 15 个可用性布尔；无 actor/时间戳/密钥。
- **根因/归属**：公开面暴露口径需产品/安全复核。
- **影响**：个别开关是否应匿名可见可能需要收敛。
- **临时方案**：最小化投影，仅布尔开关。
- **退出条件**：产品/安全确认投影清单后调整 `Project` 与 `PublicFeatures`。

### D5 · 基线既有失败（继承，不在本 lane 收口）
- `TOOL_SCHEMA.json` stale、node 声明生成物过期（见 §6）；由对应 owner 在集成阶段重新生成。

### 本轮明确未做（范围排除）

- Agent 相关：调度配置、Worker 状态、联网搜索（Tavily/`agent_web_search`）、默认技能、Agent 记忆；09 全部；prompt 偏好/模板。
- 消费业务：workbench/ecommerce/drama 消费业务包重做、ecommerce 后台配置页。
- 运维面：system-update（hostupdate 集成，P3）、system-performance（observability 快照/缓存清理，P2）、RunningHub 协议与拉取、提示词模板/偏好包。
- 响应拦截消费路径（错误投影逐条替换）归 P1 任务/Agent 错误出口域；本轮仅完成设置键与写入侧校验。
- `agent_web_search` 键未注册（属 agent 排除项）。

## 8. 共享文件改动清单与冲突风险

| 共享文件 | 本 lane 改动 | 冲突风险与建议 |
| --- | --- | --- |
| `backend/assembly/slice1.go` | policy facade 构造、`FeaturesHandler` 构造、`/features` 挂载 | 其他 lane 也可能在此加端点/装配；集成时按路由挂载点合并，注意公开路由不挂 admin 鉴权闭包。 |
| `backend/capability/policysettings/api/contract.go` | 五个新键常量 | identity-access lane 可能也向 policysettings 注册访问协议/Linux.do 等键；各自分支自洽，集成时合并常量与目录，注意键名不撞、custom key 不得覆盖 built-in。 |
| `backend/capability/policysettings/module.go` | 内置规格表、`FeatureAvailability` 读取器 | 同上；目录表合并时保持构造期冻结校验口径一致。 |
| `web/src/features/admin/model/configs/registry.ts` | 五组条目字段/`policyKey`/动作 | 多 lane 共改注册表；集成时按条目 id 合并，未接项 `disabled` 标记不要被误开。 |
| `web/src/app/adapters/admin-capability-ports.ts` | policyKey 映射器 | 映射器按 scope 隔离；合并时勿覆盖既有 storage/assets/affiliate 分支。 |
| `web/src/features/admin/messages/{zh-CN,en-US}.ts` | 新文案键、移除孤立旧键 | 集成阶段以源文件为准重生成 `generated/registry.ts`。 |
| `web/src/i18n/generated/registry.ts` | 生成物重生成 | 集成阶段统一重生成，避免手工合并冲突。 |
| `docs/API.md` | 未改（共享文档） | 待集成者补记：公开 `GET /features` 形状与新播种键（`feature_availability`/`drawing_engine`/`response_interception`/`libtv`；`runtime_policy` 不播种）。 |

## 9. 提交哈希列表

分支 `feat/admin-policy-runtime`，基线 `742cee216`：

- `c6800169b` — feat(policysettings)：五复合键目录/校验器/读取器/公开 `/features` 端点（后端）。
- `6ae6c35cb` — feat(admin)：五组配置表单注册表/适配器/i18n 接线（前端）。
- 本报告文档：随分支的 docs 提交（见 `git log --oneline`）。
