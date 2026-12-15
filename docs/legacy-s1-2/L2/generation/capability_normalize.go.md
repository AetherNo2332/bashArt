# `capability_normalize.go`

> 域：generation · 角色：模型能力配置的归一化（按能力分派，依赖宿主回调）· 迁移判断：改判修订 · 代码量：约 120 行（非空）

## 1. 角色（承担什么）

在保存/读取能力配置时，把原始 `ModelCapabilityConfig` 归一成合法值：补默认（streaming/上下文/输出）、调协议参数表、投影旧字段、校验；文本 thinking 与视频 screen-spec 依赖宿主注入的 `CapabilityNormalization` 回调（`Registry/NormalizeThinking/NormalizeScreenSpec`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `NormalizeModelCapabilityConfigWith` 按 capability 分派；text/image/video 以外返回 `nil,nil`（未知能力被静默忽略）（`capability_normalize.go:20-39`）。
- ✅ 文本：缺 `Text` 报错；`Streaming` 缺省 true；`ContextWindowTokens==0→128000`；`MaxOutputTokens==0→16384`；校验；`NormalizeThinking` 未注入则报错（不是跳过）（`:41-69`）。
- ✅ 图片：缺 `Image` 报错；有 registry 且 adapter 声明 `ImageParameters` 时走 `ResolveImageCapabilityParameters`，声明了合同但 adapter 未声明参数表则报“请先更新插件”；有参数表→`ProjectImageParameters`；否则做旧 quality→resolution 投影、`ResolutionUsesQuality`（仅 gemini-image）、补缺失预设；校验后验证默认档位与比例组合（`:71-105`）。
- ✅ 视频：缺 `Video` 报错；先 `ApplyModelSpecificVideoCapability`（Agnes 特例）；`autodl-comfyui` 需宿主 `NormalizeScreenSpec`，未注入报错；校验（`:107-127`）。
- ✅ `NormalizeReferenceMediaTransport` 先规范化三通道值（只允许 `""/inherit/protocol/url/base64`），非法即报错（`:21-28`）。
- ❓ `unknown capability` 返回 `nil,nil` 是 fail-open；绿地必须返回 `ErrCapabilityUnsupported`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`logicalmodel/runtime_bridge.go:13-20`（`normalizeConfig` 调 `deps.NormalizeCapability`）、`channeladmin` 保存能力、`task_capability` 的 `normalize` 回调；`providercatalog.NormalizedChannelModelCapability`。
- 下游：`protocol.Registry`、`capability_image_config`、`capability_rules`、`capability_validate_*`、`capability_screen_spec`、`kernel`、`model`。
- 跨域边：`channeladmin`/`logicalmodel` → generation 归一化 → 落库能力 JSON；绿地归一化可在 `channeladmin` 保存时做（纯规则 + protocol 声明的参数定义），运行时不在 generation 里调宿主回调。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把“默认值补齐 + 合法性校验 + 旧字段投影”放在一处，保证保存后的 profile 一定可执行；`NormalizeThinking`/`NormalizeScreenSpec` 缺失即报错的做法正确。
- 反例：**通过宿主回调（`CapabilityNormalization`）取 thinking 规则与 screen-spec**，使归一化依赖组合根；旧 `task_capability.go` 还通过 `s.Normalize` 反复 JSON 往返（`:42-61`）。绿地拆为纯函数 + 显式声明数据。
- 反例：`NormalizeModelCapabilityConfigWith` 未知能力返回 `nil,nil`（fail-open），且 `registry==nil` 时跳过参数合同校验（`:75-83`），行为依赖是否注入注册表。
- 反例：同一归一化既在保存也在运行时执行（读取时再次归一化），副作用改内存对象；绿地只做一次并版本化。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（纯归一化）+ `capability/channeladmin`（保存期能力配置归一化/版本）；thinking/screen 规则由 `capability/provider` 或 manifest 提供数据，不做回调。
- 保留：默认值（128k/16384/streaming=true）、旧字段投影、缺回调即拒绝。
- 改变：未知能力/未知协议 fail-closed；registry 非必需依赖；不 JSON 往返；不在读路径重复归一。
- 最小测试：缺 Text/Image/Video 报错；未知 capability 报 `ErrCapabilityUnsupported`；Agnes/autodl 特例；无 registry 时参数合同缺失的行为应明确（拒绝或纯声明）。

## 6. 证据

- `backend/internal/generation/capability_normalize.go:14-39` — 宿主回调与分派。
- `backend/internal/generation/capability_normalize.go:41-127` — 文本/图片/视频归一。
- 调用点：`backend/internal/logicalmodel/runtime_bridge.go:13-20`。
