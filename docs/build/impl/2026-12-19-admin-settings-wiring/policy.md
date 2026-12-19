# policy lane · 实施报告（2026-12-19-admin-settings-wiring）

> Worktree：`F:\Trae projects\bashArt-greenfield-wt-wire-policy`；分支 `feat/admin-wire-policy`；基线 `439b85f17`。
> 范围：把"只存不消费"的 policysettings 键真正接到运行时消费——`drawing_engine` 公开读轴 + 画布编辑器选择；`response_interception` 在真实用户可见错误文案出口按序首命中替换；`runtime_policy` 至少一条真实运行时消费（typed reader / 默认 / 上下界 / fail-closed）；`libtv`、`allow_user_s3` 按阻断原因登记未接。

## 1. 状态与一句话结论

**状态：完成（范围内 P1 三项真实消费落地；`libtv` / `allow_user_s3` 受加密端口与消费面缺失阻断，保持未接并登记债务）。**

`drawing_engine` 已具备后端公开读轴与前端画布会话装配，缺行/坏值/请求失败 fail-closed 回退 `excalidraw`；`response_interception` 已在 W1 worker 的用户可见失败理由出口按有序、大小写不敏感、首命中整条替换，上游原始响应体、落库调用日志与审计记录均不经过拦截器；`runtime_policy` 已类型化上游请求超时（默认 300s / 10–600s 夹取）并接入 provider 传输层每上游请求超时，缺/坏/读取失败回落传输层安全默认。后端 build / arch / 域测试 / assembly / migrations 全绿，前端 typecheck / 全量 bun test / lint / i18n / build 全绿；PG 实库未验证（见 §7 D1）。

## 2. 改动文件清单

### 后端（`backend/`）

| 文件 | 类型 | 说明 |
| --- | --- | --- |
| `capability/policysettings/policy/policy.go` | 修改 | 新增 typed 投影 `RuntimePolicyView{UpstreamRequestTimeoutSeconds}`、默认/上下界常量（300/10/600 秒）、`DecodeRuntimePolicy`（夹取 + 未知字段留 loose map）、`UpstreamRequestTimeout()` 时长转换；纯函数 `ApplyInterception`（开关/空规则/空文本/无命中原样；有序、大小写不敏感包含、首命中整条替换）。 |
| `capability/policysettings/policy/policy_test.go` | 修改 | 新增 6 例：拦截 disabled/无命中/空文本原样、首命中大小写不敏感整条替换、runtime_policy 夹取与默认、坏形状 `ErrInvalidValue`。 |
| `capability/policysettings/module.go` | 修改 | 新增三个 typed reader：`DrawingEngine(ctx) (string, error)`、`Interception(ctx) (policy.InterceptionSetting, error)`、`RuntimePolicy(ctx) (policy.RuntimePolicyView, error)`；缺行/坏行 fail-closed 到安全默认，store 故障分类为 `ErrStoreUnavailable` 上报。 |
| `capability/policysettings/module_test.go` | 修改 | 新增 3 例 reader 缺行/坏行/已配置/store 故障 fail-closed 测试。 |
| `capability/policysettings/surface/http/public.go` | 修改 | 新增 `DrawingEngineReader` 端口；`PublicDeps.DrawingEngine`；`GET /public/drawing-engine` → `{default_engine: string}`；非 GET 405（`Allow: GET`）；端口缺失构造拒绝。 |
| `capability/policysettings/surface/http/public_test.go` | 新增 | 5 例：端口拒绝、缺行投影默认、已配置投影、reader 故障分类 500、405。 |
| `assembly/slice1.go` | 修改 | `PublicDeps` 注入 `DrawingEngine: policyModule`；挂载 `/public/drawing-engine` 公开路由（无 admin 鉴权闭包，跟随既有 `/public/appearance`、`/public/welcome` 口径）。 |
| `assembly/workbench.go` | 修改 | `policyInterceptionReader` 窄接口 + `policyTextInterceptor` 适配器（reader 故障/disabled/空规则透传原文）；`providerRequestTimeout` 闭包（每次 Execute 读 policy，reader 出错返回 0 交传输层兜底）；`WorkerRuntime` 注入 `interceptor`。 |
| `assembly/workbench_worker.go` | 修改 | `tasks` 由 `*task.Module` 收窄为 `taskRuntime` 窄接口；`textInterceptor` 端口与 `interceptReason` helper；`fail` / `failAfterProviderSuccess` 把拦截后的用户可见理由交给 `FailClaimed` / `FailClaimedWithEvidence`。 |
| `assembly/workbench_worker_test.go` | 修改 | 新增 5 例：可见理由被拦截替换、`failAfterProviderSuccess` 证据错误被替换、nil 拦截器/reader 错误透传、适配器 reader 故障 fail-closed、启用规则大小写不敏感命中。 |
| `assembly/platform.go` | 修改 | `newConsumerWorker` 派生画布/critique/drama 消费者 worker 时复制 `interceptor`，避免副 worker 静默丢失拦截器。 |
| `capability/provider/api/deps.go` | 修改 | `Deps.RequestTimeout func() time.Duration`（可选 resolver；nil/非正回落传输层默认）。 |
| `capability/provider/module.go` | 修改 | 构造 transport 时透传 `Timeout`。 |
| `capability/provider/transport/transport.go` | 修改 | `Deps.Timeout` 透传到 internal。 |
| `capability/provider/transport/internal/transport.go` | 修改 | `requestTimeoutDefault = 5min`；`requestTimeout()` resolver 解析，nil/非正回落默认；`Execute` 超时上下文改用解析结果。 |
| `capability/provider/transport/internal/transport_test.go` | 修改 | 新增 `TestRequestTimeout_ResolverFallsBackToDefault`（nil resolver / 非正回落 / 正值生效）。 |

### 前端（`web/`）

| 文件 | 类型 | 说明 |
| --- | --- | --- |
| `src/capabilities/policysettings/contracts.ts` | 修改 | 新增 `DRAWING_ENGINES`、`DrawingEngine`、`DEFAULT_DRAWING_ENGINE = 'excalidraw'`、`normalizeDrawingEngine` 归一化（非枚举值回退默认）。 |
| `src/capabilities/policysettings/ports.ts` | 修改 | `PolicySettingsPublicPort.drawingEngine(signal?)` 端口声明。 |
| `src/capabilities/policysettings/adapter.ts` | 修改 | `drawingEngine()` 走 `GET /public/drawing-engine`；未知值/坏值/503/网络失败均 fail-closed 回退 excalidraw。 |
| `src/capabilities/policysettings/adapter.test.ts` | 修改 | 新增 1 例：tldraw 回读、未知值/坏值/请求失败/503 回退 excalidraw，断言请求路径与 signal/credentials。 |
| `src/features/canvas/model/ports.ts` | 修改 | `CanvasDrawingEngine` 窄字面量类型；`CanvasSessionPorts.drawingEngine` 会话端口。 |
| `src/features/canvas/model/engine.ts` | 新增 | 纯函数 `resolveDrawingEditor`：`excalidraw → built-in-strokes`，`tldraw → tldraw-pending`（未打包占位，不落到未打包编辑器）。 |
| `src/features/canvas/model/engine.test.ts` | 新增 | 2 例：两引擎分支映射。 |
| `src/features/canvas/hooks/use-canvas-ports.ts` | 新增 | `CanvasPortsProvider` / `useCanvasPorts` 会话端口上下文（从装配层 `canvas-session.tsx` 迁入 hooks 层）。 |
| `src/features/canvas/index.ts` | 修改 | 导出 `CanvasDrawingEngine` 类型、`CanvasPortsProvider` / `useCanvasPorts`、`resolveDrawingEditor` 与编辑器类型。 |
| `src/features/canvas/ui/nodes/drawing-node.tsx` | 修改 | 会话端口取 `drawingEngine` → `resolveDrawingEditor`；`tldraw-pending` 分支显示待接入占位文案，否则显示既有笔画数。 |
| `src/features/canvas/ui/canvas-page.mount.test.tsx` | 修改 | stub 会话端口补 `drawingEngine: 'excalidraw'`。 |
| `src/features/canvas/messages/en-US.ts` | 修改 | 新增 `canvas.node.draw.engine.tldrawPending`。 |
| `src/features/canvas/messages/zh-CN.ts` | 修改 | 同上中文文案。 |
| `src/app/providers/canvas-session.tsx` | 修改 | 会话装配时经**动态 import** 接入 `appPolicySettingsAdapter.drawingEngine()`，异常兜底 excalidraw；注入 `drawingEngine` 端口；context 提供者改用 features 域导出。 |
| `src/app/routes/canvas-route.tsx` | 修改 | `useCanvasPorts` 导入改自 `@/features/canvas`。 |
| `src/i18n/generated/registry.ts` | 生成物 | i18n 重生成（+1 个 `canvas.node.draw.engine.tldrawPending` key），随分支提交。 |

**未改动**：admin 注册表 / 端口 / hooks / route-modules / admin 消息（其他 lane 域）；既有通用 KV 读写适配；agent/skill、workbench/ecommerce/drama 业务域。

## 3. 后端落点清单

### 3.1 capability / 子包

- 复用既有 capability `policysettings`，**未新建 capability、未新建表、未新增迁移**。
- 既有不变量子包 `policysettings/policy/` 扩展类型化投影与纯函数；子包零兄弟具名类型持有，`internal/` 不引 `database/sql` / `net/http` / 日志打印（既有纪律保持）。
- 读取经 `Module` 类型化端口，高层（assembly）不直读 store；`provider` 仅接收 resolver 函数，不持有 policy 模块引用。

### 3.2 HTTP 端点

- **新增公开端点**：`GET /public/drawing-engine`（匿名公开轴，无 admin 门禁）；wire 形状 `{default_engine: "excalidraw" | "tldraw"}`。reader 故障走既有分类错误（500）；非 GET 405。不投影 actor / 时间戳 / 密钥等敏感字段。
- 既有管理面 `GET /admin/settings?key=` / `PUT /admin/settings/{key}?expected_revision=` 沿用，本轮未改管理端点与 CAS/审计口径。

### 3.3 迁移 / ownership / DAG 边

- 迁移号段：**未使用任何迁移**（复用既有 `system_settings` 表）；其他 lane 号段未触碰。
- `migrations/ownership.txt` 无变更。
- DAG：无新登记边。`assembly` 经既有 `*policysettings.Module` 端口装配，未在 assembly 造翻译/投影/缓存层；`go run ./scripts/arch --quiet` 复核 0 findings（见 §7）。

## 4. 前端接线

- **能力包**：`web/src/capabilities/policysettings/` 扩公开端口 `drawingEngine` 与真实 HTTP 适配；契约枚举/归一化在 contracts，适配器不含 JSX。
- **feature 装配**：画布会话端口（`CanvasSessionPorts`）新增 `drawingEngine`；装配层 `canvas-session.tsx` 动态 import 策略适配器读取（避免把策略模块静态打进画布会话 chunk），异常兜底 excalidraw；`drawing-node` 经纯函数 `resolveDrawingEditor` 选编辑器分支。
- **registry / i18n**：未改 admin 配置对象注册表（保持既有 JSON 表单形态，不新增大表单）；新增 1 条画布占位文案，双语 `messages` + 生成物 `registry.ts` 经 `i18n:gen` / `i18n:check` 对齐。
- **未接项保持**：agent 调度/Worker/联网搜索/默认技能、prompt 偏好/模板、access 协议、email、appearance、ark-private-assets、system-update、system-performance 等占位维持原状，不做假接线。

## 5. 每个设置的"真实生效 / 回显 / 真回执"证据

### 5.1 `drawing_engine`

- **后端读取（fail-closed）**：`Module.DrawingEngine` 缺行 → `excalidraw`；坏行（非枚举/坏 JSON）→ `excalidraw`；store 故障 → `ErrStoreUnavailable` 上报，不静默猜引擎。测试：`TestDrawingEngine_FailsClosedOnMissingAndCorruptRows`。
- **公开回读**：`GET /public/drawing-engine` 回 `{default_engine}`；缺行投影 excalidraw、已配置回 tldraw、reader 故障分类 500、POST 405。测试：`TestPublicDrawingEngine_MissingRowProjectsDefault` / `_ConfiguredRowIsProjected` / `_ReaderFailureIsClassified` / `_MethodNotAllowed` / `TestPublicNew_RejectsPorts`。
- **前端消费**：适配器 `drawingEngine()` 读公开轴；未知值（`figma`）/坏值/503/网络异常均回退 excalidraw（`adapter.test.ts`）。会话装配注入策略引擎值；`resolveDrawingEditor` 纯函数分支：excalidraw → 自研 SVG 折线编辑器（`built-in-strokes`，与历史笔画数据兼容）；tldraw → `tldraw-pending` 占位（本轮未打包 tldraw 依赖，不改已有笔画数据）。
- **真实生效**：`drawing-node` 按解析出的编辑器分支渲染；tldraw 待接入态在节点底栏标注 `canvas.node.draw.engine.tldrawPending`。
- **回显口径**：公开轴每次回读当前配置，前端不在本地缓存猜测默认值；admin 写面仍走既有 CAS 回执（`revision` 为服务端真实版本，未改动）。
- **保留边界**：tldraw license key 仍不进本键形状（加密端口缺失，见 §8 D6）。

### 5.2 `response_interception`

- **纯函数不变量**：`ApplyInterception(setting, raw)` —— `enabled=false`、空规则、空文本、无命中 → 原样返回；规则按存储顺序、大小写不敏感包含匹配，**首命中整条替换**（命中子串不拼接回文本）。测试：`TestApplyInterception_DisabledAndNoMatchLeaveRaw`、`TestApplyInterception_FirstMatchWinsCaseInsensitiveWholeReplacement`。
- **typed reader（fail-closed）**：`Module.Interception` 缺行/坏行 → disabled + 空规则（绝不用半解码配置改写上游文本）；store 故障上报。测试：`TestInterception_FailsClosedOnMissingAndCorruptRows`。
- **真实出口**：W1 worker 生成执行适配器的失败理由聚合点——`fail`（`FailClaimed`）与 `failAfterProviderSuccess`（`FailClaimedWithEvidence`）把拦截后的**用户可见理由**写入任务聚合；拦截器只见该可见理由文本。
- **不碰原始体 / 日志 / 审计**：调用日志由 `recordCallLog` 用原始 `err` / `execErr` 经 `callLogErrorSummary` 落库（`workbench_worker.go` 日志记录点在 `fail` 之前），拦截器不接触上游原始响应体、调用日志条目；审计记录仅在设置写入事务内追加，拦截器无审计端口。测试断言：`TestWorkerFail_InterceptsVisibleReason` 中拦截器输入仅为可见理由，落库理由为替换后投影；`TestWorkerInterceptor_NilAndReaderErrorPassRaw` 证明 nil 拦截器 / reader 故障透传原文；`TestPolicyTextInterceptor_FailClosedOnReaderError` / `_AppliesEnabledRules` 覆盖适配器层 fail-closed 与启用规则命中。
- **未覆盖出口（债务）**：agentgateway 分类码错误、channeladmin 渠道错误透传、文本流出口本轮未接（见 §8 D5）。

### 5.3 `runtime_policy`

- **typed 投影与边界**：`RuntimePolicyView{UpstreamRequestTimeoutSeconds int64}`；默认 300s，下界 10s，上界 600s；`DecodeRuntimePolicy` 对越界数值夹取到安全边界，非正/越界不会把超时变成立即失败或挂死整进程；未知字段留在松散 map，不强制迁移。测试：`TestDecodeRuntimePolicy_ClampsAndDefaults`、`TestRuntimePolicy_FailsClosedOnMissingAndCorruptRows`。
- **真实消费点**：provider 传输层每上游请求超时。`providerRequestTimeout` 闭包每次 Execute 经 policy reader 读取；reader 出错返回 0，传输层 `requestTimeout()` 回落 5min 默认；resolver 为 nil 或返回非正时长同样回落默认。测试：`TestRequestTimeout_ResolverFallsBackToDefault`（nil resolver / 非正回落 / 90s 生效）。
- **生效粒度**：resolver 逐 Execute 咨询，策略变更不需要进程重启；reader 故障不影响既有 5min 兜底。
- **未迁字段债务**：见 §8 D4。

## 6. 待裁决点的保守选择与理由

| 点 | 保守选择 | 理由 |
| --- | --- | --- |
| 拦截出口落点 | W1 worker 失败理由聚合（`fail` / `failAfterProviderSuccess`） | 该出口真实存在、窄测内可覆盖、文案为用户可见自由文本；上游原始错误已在调用日志保留原始摘要，拦截只作用于可见投影，符合老仓"不动上游体/记录"语义边界。 |
| 拦截器数据边界 | 只见可见理由；不接触上游体 / 调用日志 / 审计 | 避免合规替换污染排障证据；审计与日志口径不被策略规则改写。 |
| tldraw 引擎本轮形态 | 策略值可读到并正确分支；编辑器本体占位回退，不引入未打包依赖 | 仓内当前仅打包自研 SVG 折线编辑器；先把策略选择链路接通，占位标注待接入，不改动已有笔画数据。 |
| `runtime_policy` 迁移范围 | 只类型化上游请求超时一条；其余字段留 loose map | 老仓 30+ 字段对应资源/存储/任务并发消费方在当前仓未落地；先建 typed reader / 默认 / 上下界骨架，未知字段兼容，避免一次迁完无消费方的形状。 |
| 公开投影范围 | `drawing-engine` 仅回引擎枚举字符串 | 公开面最小暴露；不投影密钥 / actor / 时间戳。 |
| 前端策略适配器接入方式 | 会话装配处动态 import | 不把策略模块静态打进画布会话 chunk，保持画布包体积与既有懒加载形态。 |
| 键名 / 校验兼容 | 未改既有键名与 registry 既有 JSON 表单；未放宽既有校验 | 遵守基线兼容口径；新 leaf 字段 `request.upstream_request_timeout_seconds` 为本 lane 引入的消费合同，未知 leaf 不报错。 |

## 7. 测试证据（实际执行命令与关键输出）

### 后端（工作目录 `backend/`）

- `go build ./...` —— 退出 0。
- `go vet ./...` —— 退出 0。
- `go vet -tags pg_live ./...` —— 退出 0（pg_live 标记编译通过；未跑 PG live 用例）。
- `go run ./scripts/arch --quiet` —— `arch: OK (0 findings, no baseline, no exemptions)`。输出中的 `observe:` 行均为既有 advisory 评审触发提示（api 导出计数 / 子包导出计数 / 能力对齐建议），非准入 findings；本 lane 未新增违规边。
- `go test -race -count=1 ./capability/policysettings/... ./capability/provider/...` —— 全绿：

  ```
  ok  bashart/backend/capability/policysettings            1.296s
  ok  bashart/backend/capability/policysettings/api          1.218s
  ok  bashart/backend/capability/policysettings/policy      1.234s
  ok  bashart/backend/capability/policysettings/snapshot    1.249s
  ok  bashart/backend/capability/policysettings/snapshot/internal 1.249s
  ok  bashart/backend/capability/policysettings/store       42.687s （SQLite 实库）
  ok  bashart/backend/capability/policysettings/surface/http 1.236s
  ok  bashart/backend/capability/provider                  1.285s
  ok  bashart/backend/capability/provider/audio             1.194s
  ok  bashart/backend/capability/provider/image             1.210s
  ok  bashart/backend/capability/provider/text              1.258s
  ok  bashart/backend/capability/provider/text/internal     1.242s
  ok  bashart/backend/capability/provider/transport         1.312s
  ok  bashart/backend/capability/provider/transport/internal 1.163s
  ok  bashart/backend/capability/provider/video             1.163s
  ```

  关键窄测：`TestDrawingEngine_FailsClosedOnMissingAndCorruptRows`、`TestInterception_FailsClosedOnMissingAndCorruptRows`、`TestRuntimePolicy_FailsClosedOnMissingAndCorruptRows`、`TestApplyInterception_DisabledAndNoMatchLeaveRaw`、`TestApplyInterception_FirstMatchWinsCaseInsensitiveWholeReplacement`、`TestDecodeRuntimePolicy_ClampsAndDefaults`、`TestPublicNew_RejectsPorts`、`TestPublicDrawingEngine_MissingRowProjectsDefault`、`TestPublicDrawingEngine_ConfiguredRowIsProjected`、`TestPublicDrawingEngine_ReaderFailureIsClassified`、`TestPublicDrawingEngine_MethodNotAllowed`、`TestRequestTimeout_ResolverFallsBackToDefault`。

- `go test -count=1 ./migrations/...` —— `ok bashart/backend/migrations 2.905s`。
- `go test -race -count=1 ./assembly/...` —— `ok bashart/backend/assembly 374.117s`；`ok bashart/backend/assembly/contracttest 1.103s`。关键窄测：`TestWorkerFail_InterceptsVisibleReason`、`TestWorkerFailAfterProviderSuccess_InterceptsVisibleReason`、`TestWorkerInterceptor_NilAndReaderErrorPassRaw`、`TestPolicyTextInterceptor_FailClosedOnReaderError`、`TestPolicyTextInterceptor_AppliesEnabledRules`。
- **PG 状态：未验证。** `BASHART_TEST_PG_DSN` 未设置，未跑 PG 实库；本 lane 无 SQL / 迁移变更，store 行为由 SQLite 实库测试覆盖（见 §8 D1）。

### 前端（工作目录 `web/`）

- `bun run typecheck` —— `tsc --noEmit --pretty false` 零诊断，退出 0。
- `bun test --isolate` —— **1080 pass / 0 fail**，183 files，10466 expect 调用。含 `capabilities/policysettings` adapter 新例与 `features/canvas/model/engine` 两例。
- `bun run lint`（guard）—— `[guard] 通过（875 文件）`，退出 0；输出中 G24/G22a 提示均位于既有 `features/skills`、`features/tasks`、`features/shortplay` 文件，非本 diff 触碰。
- `bun run i18n:gen` —— 已生成 `registry.ts`（2501 keys × 2 locales）；`bun run i18n:check` —— `注册表一致（2501 keys × 2 locales）`，退出 0。
- `bun run build` —— `✓ built in 1.52s`，退出 0；`web/dist/` 为构建产物，已加入 `.gitignore`，未提交。

### 基线既有失败（非本 lane 引入，未在本批复跑判定）

- 上一轮 gap 报告记录的 `TOOL_SCHEMA.json` stale、canvas node 声明生成物过期两项，本 lane 未触碰对应源码/生成物；以基线状态为准，由对应 owner 在集成阶段重新生成。

## 8. 遗留债务与未做项

### D1 · PG 实库未验证
- **证据**：`BASHART_TEST_PG_DSN` 未设置；未跑 pg_live 用例。
- **根因/归属**：本机环境未提供 PG DSN；本 lane 无 SQL/迁移变更。
- **影响**：store 双目标方言行为仅 SQLite 实库验证。
- **退出条件**：集成阶段在带 PG DSN 的环境跑 pg_live 用例并登记结果。

### D2 · `libtv` 未接（加密端口阻断）
- **证据**：`LibTVSetting{Enabled}` 刻意不含 token；`ValidateLibTV` 经严格解码拒绝凭证字段；无测试连接动作接线；后端不存明文凭证。
- **根因/归属**：基础仓尚无加密端口/密钥保管，属平台底座能力缺口。
- **影响**：LibTV 导入流、连接测试、hasToken 回显本轮不可用。
- **临时方案**：开关可配；凭证不入 `system_settings`。
- **退出条件**：加密端口就位后补凭证存取、`hasToken` 类回显、连接测试端点，再扩键形状并接入 LibTV 导入流。

### D3 · `allow_user_s3` 未接（消费面缺失）
- **证据**：assets/billing 无该键消费读取；用户自带 S3 配置向导范围大；registry 条目保持 disabled 口径。
- **根因/归属**：当前仓用户级 S3 位置入口/向导尚未落地。
- **影响**：用户自带 S3 存储入口未按开关 fail-closed 开放。
- **退出条件**：存储消费方/向导落地后，按 `allow_user_s3` 开关在入口处 fail-closed 放行，并补前后端窄测。

### D4 · `runtime_policy` 其余限额/超时字段未迁移
- **已接**：`request.upstream_request_timeout_seconds`（默认 300s / 10–600s 夹取，provider 传输层超时消费）。
- **未迁（老仓分组，债务）**：
  - resource：`resourceUploadMB`、`generatedFileMB`、`dailyUploadMB`、`storedFileGB`、`structuredDataMB`、`taskDataGB`、`assetCount`、`canvasCount`、`taskCount`、`apiCallLogCount`、`recycleBinRetentionDays`。
  - storage：`transferTimeoutSeconds`、`accessURLTTLSeconds`、`providerAccessURLTTLSeconds`、`nonSeekableBufferMB`、`errorBodyKB`。
  - task：`workerConcurrency`、`channelConcurrency`、`activeTaskLimit`、`imageTimeoutMinutes`、`textTimeoutMinutes`、`audioTimeoutMinutes`、`videoTimeoutMinutes`、`storyboardTimeoutMinutes`、`defaultTimeoutMinutes`、`agentStepMaxOutputTokens`、`agentStepTimeoutSeconds`。
  - request 组除上游请求超时外其余字段未迁。
- **根因/归属**：对应资源配额/存储 TTL/任务并发与超时消费方在当前仓未落地；归后续 task/storage/assets 消费方 lane。
- **退出条件**：消费方落地后逐组补 typed reader、字段上下界与分区表单；未知 loose leaf 在迁移前保持兼容不报错。

### D5 · 响应拦截未覆盖的错误出口
- **证据**：本轮仅接 W1 worker 失败理由投影；agentgateway reason 为既有分类码（`agent_unavailable` / `approval_decision_failed` 等），channeladmin 渠道错误透传链路、模型文本流出口未盘点出可测自由文本出口。
- **退出条件**：后续在网关/渠道/文本流出口确认真实用户可见文案后，按同一"只替换可见投影、不动原始体/日志/审计"边界扩展拦截端口。

### D6 · tldraw 编辑器本体未打包
- **证据**：策略读到 `tldraw` 后 `resolveDrawingEditor` 落到 `tldraw-pending` 占位；节点显示待接入文案；未引入 tldraw 依赖。
- **根因/归属**：编辑器集成依赖与 license 端口未就绪。
- **退出条件**：打包 tldraw 编辑器、license key 经加密端口存取后，把占位分支替换为真实编辑器；历史 SVG 笔画数据需兼容或迁移。

### D7 · 既有 worker 策略键（非本 lane 重复接线）
- `task.execution_timeout_seconds` / `task.max_concurrency` 既有经 `workerPolicy.Limit` 读取（worker 既有 fail-closed 口径）；本轮未重复接线、未改动。

### 本轮明确未做（范围排除）

- Agent/skill 相关键；workbench/ecommerce/drama 业务域消费重做。
- 未新增大表单（registry 既有 JSON 表单保持）；未做 E2E；未改 key 名、未破坏既有 policysettings 校验兼容。
- 未触碰 admin registry / ports / hooks / route-modules / admin 消息等其他 lane 共享文件。

## 9. 共享文件改动清单与冲突风险

| 共享文件 | 本 lane 改动 | 冲突风险与建议 |
| --- | --- | --- |
| `backend/assembly/slice1.go` | `PublicDeps` 补 `DrawingEngine` 注入；挂载 `/public/drawing-engine` | 其他 lane 也可能在此加端点/装配；集成按路由挂载点合并；注意公开路由不挂 admin 鉴权闭包。 |
| `web/src/features/canvas/index.ts` | 新导出 hook / engine 纯函数 / 编辑器类型 | 画布域导出面；集成时勿删既有导出，按名称合并。 |
| `web/src/i18n/generated/registry.ts` | 生成物 +1 key | 集成阶段统一 `i18n:gen` 重生成，避免手工合并冲突。 |
| `.gitignore` | 新增 `web/dist/` 构建产物忽略 | 与其他 lane 的忽略项合并即可。 |
| `web/src/features/admin/model/configs/registry.ts`、`ports.ts`、`hooks/use-admin-action.ts`、`app/adapters/admin-capability-ports.ts`、`app/routes/route-modules.ts`、`features/admin/messages/*` | **本 lane 未改** | 其他 lane 各自分支自洽；集成时按条目/端口合并，未接项 `disabled` 标记不要被误开。 |

## 10. 提交哈希列表

分支 `feat/admin-wire-policy`，基线 `439b85f17`（未 push、未合并）：

- `7ab2a9f60` — feat(policysettings)：策略键类型化读取器 - drawing_engine 公开读轴/interception/runtime_policy fail-closed 解码。
- `98ccfb68e` — feat(provider)：上游请求超时接 runtime_policy 阅读器 - 缺/坏/读取失败回落传输层安全默认。
- `badf7cd5e` — feat(workbench)：response_interception 仅替换用户可见错误理由 - 上游原始体/调用日志/审计不经过拦截器。
- `8e068d075` — feat(canvas)：drawing_engine 策略接入画布编辑器选择 - 公开轴读取/fail-closed excalidraw/未打包引擎占位回退。
- `22e072e45` — chore(gitignore)：忽略 web/dist 前端构建产物。
- 本报告文档：随分支的 docs 提交（见 `git log --oneline`）。
