# `source.go`

> 域：logicalmodel · 角色：系统渠道模型 → 逻辑模型的来源投影与默认值/能力规格推导 · 迁移判断：保留并重写 · 代码量：约 318 行

## 1. 角色（承担什么）
把一条权威的系统渠道模型（`model.ChannelModel`）投影成逻辑模型请求的可用形态：当请求没有线路时自动补一条 priority=100/weight=100 的线路；强制 `pricePolicy=channel`、`billingMode=fixed_request` 并清零统一价；从渠道能力配置推导 `CapabilitySpec` 与默认参数；按价格档收窄视频可选分辨率/时长。也负责逻辑模型默认参数的归一化与解码。

## 2. 业务逻辑（可验证的事实）
- ✅ `ApplySource(req, source, spec, defaults, creating)`（`source.go:18-38`）：
  - `len(req.Routes)==0` 时：写入来源 `spec` 与默认参数，并生成单线路 `{ChannelModelID: source.ID, Enabled: true, Priority: 100, Weight: 100}`；
  - 无论原请求如何，都强制 `PricePolicy="channel"`、`BillingMode="fixed_request"`、五个统一价清零（统一价逻辑模型不能带来源渠道模型）；
  - `creating=true` 时 `Enabled = source.Enabled && HasActivePriceTier(source)`（无有效价格档不得一创建就启用）；更新时不动 enabled；
  - 返回归一化能力名（`generation.NormalizeCapability`）。
- ✅ `NormalizeLogicalDefaults`（`source.go:55-81`）：图片模型若有 `ImageParameters`，把所有参数 `Required=false` 后整体解析默认值，未知/不满足约束直接报错；参数名按 `CanonicalModelOptionName` 归一；出现两个别名映射到同一 canonical 名 → 报“默认参数存在重复别名”；未在 `spec.Options` 声明或 `MatchOptionConstraint` 不通过 → 报“默认参数不在前台模型能力范围内”；值为 `*` 时取该约束中第一个非 `*` 的具体值。
- ✅ `DecodeLogicalDefaults`（`source.go:92-101`）：JSON 解码后，图片模型把 `ImageParameterDefaults(parameters)` 与已存默认值按“启用且 Accepts”逐项合并，再做 `NormalizeLogicalDefaults`。
- ✅ `ChannelModelCapabilitySpec`（`source.go:140-161`）：解码 `CapabilityConfigJSON`（失败 → “渠道模型能力配置无效，请先修复渠道模型”），可经 `normalize` 钩子按能力/协议/模型名归一，再 `CapabilitySpecFromModelCapabilityConfig`，最后叠加价格档约束。
- ✅ `CapabilitySpecWithPriceTiers`（`source.go:165-175`）：仅 video 且存在价格档时生效；只统计 `Enabled && PriceConfigured` 的档：分辨率与视频时长取去重集合；若任一带 `*`（分辨率 `*` 或时长 0）则视为通配，不收窄；`autodl-comfyui` 协议下还要与已声明的 `vquality` 求交；不修改图片/其他能力。
- ✅ `ChannelModelDefaultOptions`（`source.go:251-271`）：图片模型直接取 `ImageParameterDefaults` 并归一；其他取能力配置里的默认值（image: size/quality/transparentBackground；video: videoSeconds/vquality（取 DefaultResolution 归一）、size（有 ratios 时取 DefaultRatio）、videoGenerateAudio/videoWatermark（仅 Supported 时））；video 若按当前默认值找不到价格档，则用第一个 `Enabled && PriceConfigured` 档的 resolution（非 `*`）与 videoSeconds（>0）覆盖默认（`source.go:317-330`）。
- ✅ `HasActivePriceTier` 来自 `quote.go:312-319`；价格档收窄只影响“可选枚举”，不清空原始能力声明（`tierConstraints` 保留通配标志，`source.go:195-217`）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`service.go:127-144`（`applySource`，仅当请求给出 `SourceChannelModelID` 时）、`runtime_management.go:183-216`（旧重复实现）；`ChannelModelCapabilitySpec` 被 `runtime_bridge.go:37-43`、`runtime_router.go`、`runtime_attempts.go`、`runtime_catalog.go` 广泛调用。
- 下游：`generation`（能力配置解码/归一/默认值/图片参数）、`model.ChannelModel`、`protocol.ImageParameter`、`kernel` 错误。
- 跨域边：渠道模型事实归 `channeladmin`；绿地 `catalog` 应从 `channeladmin/api.Directory` 取**已归一的能力/价格档事实**，不应直接解 `CapabilityConfigJSON`。`logicalmodel` 只负责“投影成逻辑模型 revision/默认值”。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：来源投影的保守性（强制 channel 价、无有效档不得启用、默认值必须满足能力约束、`*` 不得当默认值）以及视频价格档收窄（只暴露可买到的分辨率/时长）。
- 反面 1：旧包直接解析 `channeladmin` 的 `CapabilityConfigJSON` 并调 `generation` 归一化，跨域读内部存储格式；绿地违反 G2/G6 的所有权边界。
- 反面 2：“来源渠道模型”与渠道模型管理的关系不清：`channeladmin/runtime_tiers.go:86-93` 注释明确“保存渠道模型不得自动创建/覆盖/删除前台模型”，只失效路由目录；`ApplySource` 只在管理请求显式带 `SourceChannelModelID` 时生效。这种“半自动投影”是历史折中，绿地要明确是显式导入还是自动维护，避免双写。
- 反面 3：`ChannelModelCapabilitySpec` 同时负责“能力解码、供应商归一、价格档约束”，宽依赖 `generation`；图片默认值处理在 `source.go` 与 `generation` 各有一套判断。
- 删掉 `ApplySource` 的业务会消失：来源投影是“一个系统模型快速生成逻辑模型”的入口，应在绿地以显式命令保留。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/catalog/internal`（默认参数归一、来源投影、价格档收窄）+ `catalog/catalog.go` 门面；渠道能力事实经 `api.Deps` 的 `ChannelDirectory` 窄端口从 `channeladmin/api` 获取；`generation` 提供纯能力规格解析函数（或 `logicalmodel` 持有该合同，二者择一，❓见 L1 §8）。
- 要保留的语义：单线路默认 priority/weight 100；强制 channel/fixed_request/零统一价；create 时启用条件；重复别名拒绝；`*` 默认值回退；视频档位收窄与 autodl 交集；默认值必须满足约束。
- 必须改变的做法：不直接读 `capabilityConfig` 原始 JSON；不提供第二套 `applyLogicalModelSource`（`runtime_management.go` 重复）；`ChannelModelDefaultOptions` 的配置默认解析归渠道域。
- 最小测试点：空线路来源→单线路；来源价格档全禁用→create 不启用；重复别名报错；`*` 取首具体值；视频仅暴露已配置档位、通配不收窄；autodl 交集。

## 6. 证据
- `backend/internal/logicalmodel/source.go:18-38` — 来源投影强制规则。
- `backend/internal/logicalmodel/source.go:55-111` — 默认值归一与图片参数合并。
- `backend/internal/logicalmodel/source.go:140-175,195-271` — 能力规格、价格档收窄、默认选项。
- `backend/internal/logicalmodel/source.go:273-330` — 配置默认值与首个价格档回退。
- `backend/internal/logicalmodel/service.go:127-144` — 来源投影仅由 `SourceChannelModelID` 触发。
- `backend/internal/channeladmin/runtime_tiers.go:86-93` — 保存渠道模型不得自动改前台模型。
