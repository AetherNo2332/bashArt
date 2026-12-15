# `application/creation_system_options.go`

> 域：task · 角色：系统渠道请求参数归一与图片计价意图 · 迁移判断：收敛合并 · 代码量：约 121 行

## 1. 角色（承担什么）

系统渠道工艺：把客户端 config 收成安全的下游配置，并按模型能力配置做屏幕/分辨率/参数归一与计价维度补齐。

## 2. 业务逻辑（可验证的事实）

- ✅ `systemConfig`：剔除 `channelId/channelModelKey/priceTierId/providerModelKey/apiFormat/interfaceType/baseUrl/apiKey/secretKey/headers/model/capabilityConfig`；`capabilityOptions` 覆盖同名字段（canonical 且 IsCapabilityOptionFor）（`creation_system_options.go:13-35`）。
- ✅ `normalizeSystemScreen`：legacy 图片协议若配置了支持的分辨率列表，客户端 `quality` 非空/auto/any 且不在列表→拒绝；`NormalizeLegacyImageResolutionRequest` 归一 legacy quality；`FixedScreenSpec` 视频经 `ApplyAutoDLVideoScreenSpec` 重写 size/vquality（`:36-52`）。
- ✅ `resolveSystemImageParameters`：声明参数取值（显式 capabilityOptions 优先）；size 命中预置时编码成实际值；`ResolveImageParameterValues` 失败即报错；写回 `imageParameters` 与同名 config，删除未在 resolved 中的 size/quality/imageResolution/transparentBackground（`:53-83`）。
- ✅ `systemPricingIntent`：非 image 或声明了 image parameters 则原样；否则补 quality（legacy tier 优先，其次配置的 quality，默认 `1k`）与 `imageResolution/size` 维度（`:84-126`）。

## 3. 连接（谁用它 / 它用什么）

上游：`creation_system_route.go:17-45`；下游：`generation`（Canonical/ Normalize/ Resolve/Apply…）、`logicalmodel.Intent`、`kernel`。跨域边：task → generation 内部规格算法。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：路由/校验/计价/真实请求共用 canonical options 与“显式优先、声明才允许”的规则，legacy 质量值兼容有明确拒绝；防止客户端用旧 `quality` 绕过新能力规格。问题：这些是 generation 能力规格 + logicalmodel 计价的领域算法，被复制进 task（同时 generation 里也有类似函数），双实现容易漂移；`fmt.Sprint(nil)`→`"<nil>"` 需要到处特判，反映参数类型未建模。

## 5. 绿地重写落点（What if rewriting）

全部归 `capability/generation`（参数求解）与 `logicalmodel`（计价意图/价档匹配）由 `Preparer` 调用；task 不再 import generation 内部函数。报价与提交必须共用该求解结果（TSK-05）。最小测试：未声明 quality 不接受；旧分辨率超列表拒；size 预置编码。

## 6. 证据

`backend/internal/task/application/creation_system_options.go:13-35,36-52,53-83,84-126`；调用 `creation_system_route.go:17-45`。
