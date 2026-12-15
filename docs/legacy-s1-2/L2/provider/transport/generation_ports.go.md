# `transport/generation_ports.go`

> 域：provider · 角色：transport 实现 generation 端口的旧架构桥接 · 迁移判断：明确退役 · 代码量：约 96 行

## 1. 角色（承担什么）

旧架构特有桥接文件：把 transport 的 `ConfigResolver`、`MediaHydrator`、`StyleApplication` 适配成 `generation` 的端口（`MediaResolver`、`ConfigResolver`、`StyleProfileApplier`、`CapabilityValidator`、`MediaPreparation`），并定义 `PortraitReferenceValidator` 与两个组合器（`CapabilityValidator`、`MediaPreparation`）。它存在的唯一理由是“不用改调用方、避免 import 循环”。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用（转发）：`ConfigResolver.ResolveConfig(config) → s.Resolve(config)`；`MediaHydrator.HydrateGenerationMedia(userID, input, preferURL) → s.Hydrate(userID, input, MediaHydrationPolicy{PreferURL: preferURL})`；`StyleApplication.ApplyStyleProfile(userID, projectID, input) → s.Apply(...)`（`generation_ports.go:9-24`）。
- ✅ 沿用：`PortraitReferenceValidator` 单方法 `ValidateArkPortraitReferences(userID, input) error`（`generation_ports.go:26-30`）。
- ✅ 沿用：`CapabilityValidator.ValidateCapabilityAndAssets(ctx, userID, input, _ bool)`：Resolver 为 nil/未 Ready/input nil → `ErrExecutionUnavailable`；`Mode=="image"` → `ValidateImageCapability`；`Mode=="video"` → `ValidateVideoCapability`；References 为 nil → `ErrExecutionUnavailable`；否则 `References.ValidateArkPortraitReferences`（`:32-58`）。第四个 bool 参数被丢弃（`_`）。
- ✅ 沿用：`MediaPreparation.HydrateAndPrepareMedia(ctx, userID, input, policy)`：Hydrator nil 或 input nil → 不可用；`Hydrate`；`Prepare` 非 nil 则执行；当 `Mode=="video" && VideoCapability != nil` 时**必须**有 `Validate`（nil → 不可用）并调用；其他模式返回 nil（`:60-88`）。
- ✅ 沿用：编译期接口断言 `*MediaHydrator = generation.MediaResolver`、`*ConfigResolver = generation.ConfigResolver`、`*StyleApplication = generation.StyleProfileApplier`、`CapabilityValidator{} = generation.CapabilityValidator`、`MediaPreparation{} = generation.MediaPreparation`（`:90-96`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap` 把 transport 的这些对象装配进 `generation` 的端口；generation 运行时调 `ResolveConfig`/`HydrateGenerationMedia`/`ApplyStyleProfile`/`ValidateCapabilityAndAssets`/`HydrateAndPrepareMedia`。
- 下游：`generation` 的全部端口/输入类型、`ConfigResolver`/`MediaHydrator`/`StyleApplication`（同包）、`context`。无直接 IO。
- 跨域边：`generation → provider/transport`（以端口实现形式）；绿地里端口应由 generation api 定义、assembly 注入实现，transport 只保留 HTTP 执行。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例（旧架构桥梁）：文件头注释自己说“expose the generation config port without duplicating … rules”“generation media port over the existing hydrator”“generation style port over the existing projector”——全是“把 transport 现有实现包成 generation 端口”的适配壳。绿地不应存在本文件：端口应定义在 `capability/generation/api`，实现者应是 generation 自己的子包或 channeladmin/assets，transport 不是这些职责的 owner。
- 反例：`CapabilityValidator` 与 `MediaPreparation` 是“结构体 + 多个导出字段 + 函数字段（Prepare/Validate）”的依赖袋（≥5 func 字段粒度），靠 nil 判断做 fail-closed；第四个 bool 入参被忽略，说明端口签名曾变更而实现未跟上。
- 反例：`MediaPreparation` 把 hydration（transport）、provider-specific prepare（外部注入）、video validate（外部注入）三者拼在一个方法里，执行顺序隐式；任一注入缺失到运行期才知。
- 可复用内核：端口的**顺序语义**是真实的：解析 config → 归一化 capability → 校验资产（含 Ark 肖像引用）→ 媒体 hydrate/prepare → 视频能力校验；STEP 失败即中止且不可用即 fail-closed。且“generation 不直接读 repository、只经端口”的边界意识在旧文件注释里已出现，绿地应继承这个方向、把实现换成对的 owner。

## 5. 绿地重写落点（What if rewriting）

- 落点：**明确退役**，不迁入 `capability/provider/transport`。`capability/generation/api` 定义所需端口；配置解析/媒体 hydration/style/capability 校验分别落在 generation 的对应子包（或 channeladmin/assets 提供的端口），由 `assembly` 窄注入（G3）。transport 只实现“执行 `RequestSpec`（经 `Fetch` 端口）→ 响应/错误”的中性职责。
- 保留：端口语义与顺序（config → capability → assets(肖像) → media → validate）；缺依赖/缺资产 fail-closed；`PreferURL` 是媒体 hydration 唯一调用方可见开关；`Mode` 分支（image/video）与“视频才需最终 Validate”的顺序。
- 改变：删除桥接实现与函数字段依赖袋；端口签名不用 bool 魔法参数；Style/Hydrate/Capability 不属 transport。
- 最小测试点：每种 Mode 的顺序与短路（image 不跑 video 校验；video 缺 Validate 报不可用）；References nil 报不可用；port 接口由 assembly 注入的 contracttest。

## 6. 证据

- `backend/internal/provider/transport/generation_ports.go:9-24` — 三个纯转发端口方法。
- `backend/internal/provider/transport/generation_ports.go:26-58` — `PortraitReferenceValidator`、`CapabilityValidator` 及调用顺序。
- `backend/internal/provider/transport/generation_ports.go:60-88` — `MediaPreparation` 的 Prepare/Validate 顺序与 fail-closed。
- `backend/internal/provider/transport/generation_ports.go:90-96` — 编译期接口断言（桥接证据）。
- `backend/internal/generation/deps.go` — generation 端口定义位置（对照）。
- `PR13 docs/greenfield/05-gen2-impact-and-legacy-distillation.md:28` — 端口不吞差异化失败语义、旧结构重写口径。
