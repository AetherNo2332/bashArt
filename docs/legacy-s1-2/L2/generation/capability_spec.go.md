# `capability_spec.go`

> 域：generation · 角色：由模型能力配置投影出路由/准入/报价共用的 `CapabilitySpec` · 迁移判断：保留并重写 · 代码量：约 223 行（非空）

## 1. 角色（承担什么）

把“渠道模型的真实供应能力”收敛成一份纯数据规格：`operations`、各引用输入的数量约束 `inputs`、选项约束 `options`、图片尺寸预设 `imageSize`、图片参数表 `imageParameters`。它是 logicalmodel 路由/报价与 task 准入的共用事实来源（`capability_spec.go:1-3`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 空/缺失配置：除 `audio` 外，`CapabilitySpecFromModelCapabilityConfig` 在 `config==nil` 或对应子配置为 nil 时返回 `kernel.BadAuthRequest("…尚未配置能力参数")`（`:49-89,92-95,129-132`）。
- ✅ 文本：`inputs.image=[0, MaxImages]`、`inputs.video=[0, MaxVideos]`（`:83-90`）。
- ✅ 图片：`inputs.image=[0,MaxImages]`；`MaskSupported` 时 `inputs.mask=[0,1]`；`Size.Parameter!="none"` 时给 `options.size`（值列表去重，`AllowCustom` 追加 `*`，无值时用 legacy 基础值）与 `imageSize`（参数化线路用 `ActiveImageSizePresets`）；`Resolution/Quality` 给枚举；`TransparentBackground` 永给布尔约束（不支持时仅 `false`）；`count=[1,MaxOutputs]`；有 `Parameters` 时**选项改为 `ImageParameterConstraints`** 并公开 `ImageParameters`（脱敏 binding/encoding/models）（`:92-127,173-216`）。
- ✅ 视频：`operations` 原样；`inputs.image=[MinImages,MaxImages]`、`video=[0,MaxVideos]`、`audio=[0,MaxAudios]`；时长 enum→`videoSeconds` 值列表，range→`[Min,Max,Step]`；`size`（比例）/`vquality`（分辨率）；`GenerateAudio/Watermark` 布尔约束（不支持仅 false）；`Processing!=nil` 时 `videoSeconds=[1,MaxSourceSeconds]`、`fpsBand ∈ le30/le60/le120`（`:129-169,43-45`）。
- ✅ `audio`：硬编码返回空规格（`Version=1, Capability=audio`，无任何约束），注释称“音频模型当前没有可编辑的渠道能力 JSON，用空规格表示无额外路由约束”（`:51-54`）。🛠️ 与“缺失 profile 必须 fail-closed”冲突：绿地 audio 也必须有显式 profile（无约束可以，但必须来自声明而非缺省）。
- ✅ `imageSizeOptionConstraint` 过滤空/`*` 并去重；`AllowCustom` 时补 `*`；`addInputConstraint` 在 `min<=0 && max<=0` 时省略该项（即“无此输入约束”，上层的 `SupportsInput` 会解释为只允许 0 个，见 `capability_view.go:174-183`）。
- ❓ `options.size` 会在 `image.Parameters!=nil` 时被 `ImageParameterConstraints` 整体**替换**，此前计算的标准 `size` 约束被覆盖；若参数表未含 `size`，则路由侧看不到 size 选项。依赖 `protocol.ImageParameter` 声明的完整性，编码前需核对。

## 3. 连接（谁用它 / 它用什么）

- 上游：`logicalmodel/runtime_catalog.go:122,183`、`logicalmodel/source.go:156`、`task/application/creation_system_selection.go:53`、`canvas/agentadapter/runops/projection.go:72`、`drama/application_models.go:155`、`internal/service` 的模型探测。
- 下游：`protocol.ImageParameter`、`protocol` 图片参数约束、本包 `ActiveImageSizePresets`/`ImageParameterConstraints`/`PublicImageParameters`、`kernel`。
- 跨域边：渠道能力（channeladmin）→ **generation spec 投影** → logicalmodel 路由/报价（`Options/Inputs/Operations` 匹配）、task 预检；绿地这份 spec 应由 `capability/generation/api` 定义，投影函数归 `submission`，消费方经 `api` 取。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`CapabilitySpec` 把“路由可选值、输入上下限、报价维度”统一成纯数据，是旧包中最适合绿地保留的抽象（对应新仓 `api.CapabilitySpec`）。
- 反例：`audio` 缺省空规格是 fail-open 的口子；缺 profile 的报错用 `kernel.BadAuthRequest`（400）而非 `ErrCapabilityUnsupported/Unavailable` 语义，无法让调用方区分“不支持”与“未配置”。
- 反例：图片参数表与旧字段双轨（`Parameters` 与 `Size/Quality/Resolution`），选项集合会被参数表整体覆盖；绿地只保留一条投影路径（参数表 → 约束/默认值），避免两套真相。
- 反例：规格投影依赖具体协议元信息（`protocol.ImageParameter`）混在 generation；绿地让 `protocol` 提供声明，`generation` 做约束收敛，避免 generation 读注册表。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api`（`CapabilitySpec`：version/capability/operations/inputs/options/resolutions/tolerance）+ `capability/generation/submission/internal`（profile→spec 投影，纯函数）。
- 保留：输入约束、选项约束、`imageSize`、参数化图片的约束投影、`*` 自定义标记。
- 改变：音频必须有显式 profile 或明确 `Unsupported`；缺 profile 一律 `ErrCapabilityUnsupported/Unavailable`；去掉对 `protocol` 具体结构的依赖（参数定义经 api 传入）。
- 最小测试：缺 profile/缺子配置/未知 capability 全部 fail-closed；`AllowCustom` 与 `*`；`inputs` 上下界；视频 processing 的 fpsBand 三档；audio 空规格行为按新决策断言。

## 6. 证据

- `backend/internal/generation/capability_spec.go:49-90` — 入口、audio 空规格、text/image 缺失报错。
- `backend/internal/generation/capability_spec.go:92-169` — 图片/视频规格投影。
- `backend/internal/generation/capability_spec.go:173-243` — size 选项与约束辅助。
- 调用点：`backend/internal/logicalmodel/runtime_catalog.go:122,183`、`backend/internal/task/application/creation_system_selection.go:53`。
