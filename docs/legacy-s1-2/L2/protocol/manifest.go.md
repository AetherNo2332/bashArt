# `protocol/manifest.go`

> 域：protocol · 角色：插件 Manifest 校验、归一化与加载入口（含支付/短信/工作流等贡献） · 迁移判断：改判修订 · 代码量：约 629 行

## 1. 角色（承担什么）

清单的形状校验与“provider 贡献 → 可执行 Adapter”的加载：`LoadManifest`/`LoadInstalledPlugin`/`LoadInstalledProviders`、`ValidateManifest`、provider 归一化（把 `Contributes.Providers[i]` 投影到 `Metadata` 与顶层操作字段）、manifest 错误判定辅助。它还校验支付、短信、工作流、画布节点等非 provider 贡献——这是旧“插件平台”而非纯翻译层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`LoadInstalledProviders(data, resolve)`：解码/校验 manifest；`Runtime.Backend` 以 `host:` 开头→必须恰好 1 个 provider、必须有 resolver 且能解析（否则报错），返回 `metadataAdapter{metadata, delegate}`；无 provider 贡献→`loadDeclarativeManifest` 返回单个 `manifestAdapter`；否则逐个 `loadDeclarativeManifestProvider` 返回多 adapter（包是生命周期/权限单元，provider 是执行条目）（`manifest.go:94-149`）。
- ✅ 沿用：`LoadManifest` = decode + `loadDeclarativeManifest`（强制 `Runtime.Backend="declarative"`）；`decodeManifest` = json.Unmarshal + `ValidateManifest`（`manifest.go:234-267`）。
- ✅ 沿用：`ValidateManifest` 硬规则（`manifest.go:269-394`）：
  - SMS provider：ID 合法且不重复、Label 非空；
  - `APIVersion` 只接受 `yingce.plugin/v1` 或 `yingce.plugin/v2`；
  - Metadata：ID/Version 非空、Name 非空、ID 合法（`validManifestIdentifier`：1..96 位小写字母/数字/`-_.`，首字符不能是 `-_.`）、Name ≤160、Vendor ≤120；
  - 至少要有一项贡献（provider 或其他贡献）；
  - Runtime.Backend 允许 `""|declarative|rpc|wasm|trusted-backend|host:*`；
  - 无 provider 时只再做 payment 校验；有 provider 时：ID/Label 合法不重复、ImageParameters 合法、每个 image param 必须有 Binding 且 `providerOptions.` 绑定必须用**自己的 providerID 命名空间**、Capabilities/Scopes 非空、Kind 只能是空/`generation`/`processing`（processing 必须恰好 1 个非 text 媒体能力）、能力/作用域枚举合法；
  - 操作校验：Create 必须、Agent 可选（但声明 Agent 必须给 AgentResponse）、Poll 可选（`detachedPolling` 必须有 poll）、Upload 可选（需 `Kinds` 与 `ID` 映射，kinds ⊆ `image|video|audio`）、Cancel/Result 可选；
  - 每条 Validation 必须有 Assert 与 Message；
  - 最后校验 payment providers（CheckoutMode `qr_code|redirect`、ExpiryPolicy `min>0 && min≤default≤max`、IdentityFields 非空且 ≤80、通知响应 status 0..599、Methods/ MethodsField 合法且 MethodsField 必须是 Configuration.Fields 中声明字段）。
- ✅ 沿用：`validateManifestOperation`：method 只允许 GET/POST/DELETE/PUT（转大写）；path 必须相对（`PathTemplate==nil` 时）；contentType 允许 `application/json|multipart/form-data|application/x-www-form-urlencoded|application/octet-stream|""`；有 Files 且未用 ContentTypeTemplate 时必须 multipart；每个 file 需 name+source（`manifest.go:535-558`）。
- ✅ 沿用：`normalizeManifestForProvider`：把 provider 的 id/capabilities/scopes/parameters/imageParameters/create/agent/poll/cancel/result/response/auth/validations 投影到 `Metadata` 与 Manifest 顶层执行字段；`TextWire`/`AgentWire` 仅在含 text 能力时按路径计算；`Execution = Runtime.Backend`（`manifest.go:474-513`）。
- ✅ 沿用：`manifestError(payload, paths...)`：任一错误路径的值：nil/空串/`0`/`ok`/`success`/`succeeded`/`true` 或数值 0 视为“无错”；非零数值、其它非空串、对象/数组等视为“有错”（`manifest.go:560-598`）。
- ✅ 沿用：`ValidPaymentMethodID`：1..32 位，仅 `[a-z0-9]` 且首字符字母/数字，后续可 `-`/`_`；要求以字母或数字开头（`manifest.go:436-452`）。
- ✅ 沿用：金额/时长常量：`PluginPackageMaxBytes=48<<20`、`PluginManifestMaxBytes=512<<10`（在 `package.go:14-20`）。
- ✅ 沿用：`operationSummary`：`{{model}}`→`{model}`、`{{taskId}}`→`{task_id}`，`METHOD PATH` 大写方法（`manifest.go:522-533`）。
- ❓ `ValidateManifest` **不校验 `Documentation` 必填**；测试 `TestDeclarativeManifestRequiresDocumentation` 实际因 `apiVersion="v1"` 被拒而通过（`builtin_test.go:449-462`，`manifest.go:277-279`）。文档强制只在官方包测试。
- ❓ `manifestError` 的字符串白名单：错误字段若恰为 `"true"`/`"succeeded"` 会被当无错；错误字段若是对象/null 等按“有错”处理；与真实上游布尔/状态混用有误判空间。

## 3. 连接（谁用它 / 它用什么）

- 上游：`registry.go:57-63`（RegisterManifest）；`plugincenter`：`ParsePluginPackage`（`package.go`）→ `ValidateManifest`、`reload.go:85` `LoadInstalledProviders`、`registry.go:47-57` 安装校验、`official_packages.go:57` `InspectPluginPackage`；`generation/registry.go:165-175` 官方回退解析；`payment` 读取 `ManifestPaymentProvider` 校验（`payment/types.go`、`payment/providers.go`、`payment/rpc.go`）。
- 下游：`encoding/json`、`context`、`fmt`、`net/http`（仅取 method 常量）、`strings`；`manifestError` 的数值零判定由同文件 `reflectValueIsZero`（`manifest.go:600-625`）手写各整数类型分支，未 import `reflect`。
- 跨域边：`plugincenter → protocol`（装载/校验）；`payment → protocol`（payments manifest 类型与 RPC 后端选择）；`generation → protocol`（LoadManifest 官方回退）；`channeladmin` 经 Normalize provider metadata。

## 4. 反思（旧实现的反面教材或可复用内核）

- **职责越界**：manifest 同时是“AI provider 协议清单”和“支付/短信/工作流/画布节点/命令/导入导出插件清单”，并在这里校验 CheckoutMode、退款通知响应、过期策略、支付方式 ID。PR13 04 §1.3 的 `capability/protocol` 是纯翻译层；这些校验应归 plugin 管理/支付域（W1 甚至没有插件市场）。旧仓把 `protocol` 放在 `internal/architecture/package_roles.go:31-38` 的 foundation 角色，是这次膨胀的结构原因。
- **加载入口多**：`LoadInstalledPlugin`（取首个）、`LoadInstalledProviders`（全量）、`LoadManifest`（单 manifest）、`RegisterManifest`、`registry.Register`、`generation.LoadOfficialFallbackRegistry`、`plugincenter.reload`——至少 6 条装载路径与 3 套回退（Builtins、官方包、注入 registry），排障需要知道当前走哪条；`generation` 还按 `Metadata.Execution=="declarative"` 字符串决定是否走声明式执行（`generation/registry.go:51,118,130`）。
- **校验与文档脱节**：见上 ❓；文档靠测试而非校验。
- 可复用内核：provider 贡献的硬校验（processing 单媒体能力、upload kinds、`providerOptions.<id>` 命名空间、操作 method/content-type、Agent 需 AgentResponse、detached 需 poll）都是真实安全/正确性边界；`ValidateManifest` 的“先逐 provider 再支付”结构可拆成两个域各自校验。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/manifest/` 只保留 **provider 协议 manifest**（当前绿地 `manifest/internal/manifest.go` 已是精简形：id/version/name/vendor/categories/scopes/legacyAliases/enabled/execution + create/poll/cancel + response paths/statusMap）；支付/短信/工作流/画布等贡献整体迁出（本域不建；若未来恢复插件市场，归 `modules/pluginadmin` 之类，W1 不做）。
- 保留：provider 级校验规则中与翻译相关的部分：能力/作用域枚举、processing 限制、upload kinds、Agent/Poll/Detached 的依赖、operation 方法/内容类型/相对路径、`providerOptions.<id>` 命名空间；`manifestError` 语义如果保留需改为显式错误类型/布尔语义，不再用字符串白名单。
- 改变：删除或分离 `host:` resolver 与 `metadataAdapter` 的“宿主执行器包壳”（W1 全内置/声明式即可；PR13 provider 由 Go 内置实现）；删除支付校验；`APIVersion` 只保留绿地自己的 `bashart.protocol/v1` 或最小兼容值（❓ 若需导入旧 manifest）。
- 最小测试点：缺 id/version/name 拒绝；非法 capability/scope；processing 多能力拒绝；upload 缺 kinds/id；detached 无 poll 拒绝；agent 无 agentResponse 拒绝；method/content-type 非法；相对路径；错误字段判定；payment 校验已移出（本包不认 payment 字段）。

## 6. 证据

- `backend/internal/protocol/manifest.go:94-149` — 加载入口与 host 分支。
- `backend/internal/protocol/manifest.go:269-394` — ValidateManifest 全规则。
- `backend/internal/protocol/manifest.go:396-434` — 支付 provider 校验。
- `backend/internal/protocol/manifest.go:436-533` — payment method ID、归一化、operationSummary。
- `backend/internal/protocol/manifest.go:535-598` — 操作校验与错误判定。
- `backend/internal/protocol/builtin_test.go:449-462` — 名不副实的 documentation 测试。
- 绿地对照：`capability/protocol/manifest/internal/manifest.go:44-113`（精简 document 与校验）。
