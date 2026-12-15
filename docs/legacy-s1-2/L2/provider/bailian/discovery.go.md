# `bailian/discovery.go`

> 域：provider · 角色：百炼（DashScope）静态补充模型目录插件 · 迁移判断：收敛合并 · 代码量：约 376 行

## 1. 角色（承担什么）

`bailian.Discovery` 实现 `provider.ModelCatalogPlugin`：按渠道 BaseURL 的 host 识别百炼/DashScope，返回标准 `/models` 接口未暴露的**静态补充模型目录**（HappyHorse、Wan、Kling、PixVerse、Vidu、Qwen 图像、wan3 等）。它不持有密钥、不发 HTTP、不做模型探测——只是编译进二进制的厂商目录声明，供 `channeladmin` 在拉取标准目录后合并。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`GetProviderID()="bailian"`；`GetMetadata()` 返回 Name/Version `1.0.0`/Description/Author `yingce`/`SupportedRegions=["cn-beijing","ap-southeast-1","us-east-1"]`（`discovery.go:18-21,39-48`）。
- ✅ 沿用：`Match(baseURL, headers)`（`:23-32`）忽略 headers，仅解析 URL 的 `Hostname()` 并小写：命中 `dashscope.aliyuncs.com`、`*.dashscope.aliyuncs.com`、`dashscope-*.aliyuncs.com`、`maas.aliyuncs.com`、`*.maas.aliyuncs.com`；URL 解析失败返回 false。
- ✅ 沿用：`AdditionalModels(config)` 忽略 `DiscoveryConfig`（BaseURL/APIFormat/Headers/Region），返回 `deduplicate(getExtendedModels())`（`:34-37`）；去重按 `Model.ID` 保序、首次出现胜出（`:383-396`）。
- ✅ 沿用：目录内容（`:50-381`）：22 条 `provider.Model`，每条含 `ID/DisplayName/Provider="bailian"/Capability`（`video` 或 `image`）/`SupportedEndpointTypes`（同能力）/`APIPath`/`Metadata`。视频条目统一 `APIPath=/api/v1/services/aigc/video-generation/video-synthesis`，图像条目 `/api/v1/services/aigc/multimodal-generation/generation`；`Metadata` 标注 `source:"extended"`、`model_type`（`video_generation`/`image_generation`）、`generation_mode` 或 `generation_modes`（text_to_video / image_to_video / reference_to_video / video_edit）、部分含 `resolution`、`duration`、`audio`、`recommended`、`deprecated`。
- ✅ 沿用：`wan3ExtendedModels()` 追加 `wan3.0-video-prime`、`wan3.0-video`（video，`generation_modes=[text_to_video,image_to_video,reference_to_video]`、`resolution=480P-1080P`、`duration=2-30s`、`audio=auto`）（`:346-381`）。
- ✅ 沿用（调用链）：`channeladmin/runtime_catalog.go:125-126` 仅在 `ENABLE_PROVIDER_PLUGINS` 为 `true`/`1` 时调用 `extendChannelModelCatalog`（`runtime_catalog_plugin.go:25-61`）：`provider.MatchProvider(baseURL, headers)` → `AdditionalModels` → 逐条转 `ChannelModelCatalogItem`，同 ID 与标准目录合并并只补空字段（`displayName`/`modelType`/`supportedEndpointTypes`），最后按 ID 排序。该环境变量由 `config/load.go:94` 读入、默认 `false`（`isPluginEnabled` 直接读 `os.Getenv`，`runtime_catalog_plugin.go:115-118`）。
- ❓ 待确认：唯一调用方 `providerCatalogItem`（`runtime_catalog_plugin.go:63-77`）**只取 ID/DisplayName/Capability/SupportedEndpointTypes**，`APIPath` 与 `Metadata`（generation_mode/resolution/duration/audio/deprecated）在校验、合并时被丢弃；`Model.Deprecated` 字段从未设置（用 `Metadata["deprecated"]` 字符串替代）。这些模型是否真实可调用、`APIPath` 与 generation_mode 是否被上游协议使用，需在绿地核对，不能当“已验证目录”。
- ❓ 待确认：插件无任何测试（`bailian/` 只有本文件）；目录内如 `happyhorse-1.1-*`、`wan2.7-*-2026-*` 等为静态硬编码条目，随上游变化会陈旧；“标准 `/models` 未暴露”的判断没有代码验证，仅注释声明。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channeladmin/runtime_catalog_plugin.go:17-21` 在 `sync.Once` 中 `provider.Register(bailian.New())`（受 `ENABLE_PROVIDER_PLUGINS` 门控，默认关闭）；`provider.MatchProvider`（`provider/registry.go:44-55`）按注册顺序调 `Match`，命中后 `Runtime.FetchChannelModelCatalog` 调 `AdditionalModels` 并合并。
- 下游：`provider`（`ModelCatalogPlugin`、`DiscoveryConfig`、`Model`、`ProviderMetadata`），标准库 `net/url`、`strings`。**无网络、无存储、无密钥**。
- 跨域边：`channeladmin(渠道模型目录抓取) → provider/bailian.Discovery(静态补充目录)`；绿地里补充目录可由 `capability/channeladmin`（或 provider 适配器声明的厂商元数据）拥有，不需要 `provider` 全局插件注册表。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：作为“厂商模型发现插件”，它注册在 `provider` 的**包级全局 `globalRegistry`**（`provider/registry.go:13-55`），由 `channeladmin` 用 `sync.Once` 懒注册、并用进程级环境变量 `ENABLE_PROVIDER_PLUGINS` 开关（`os.Getenv` 绕过统一配置注入）；违反绿地 G4（无全局状态、依赖显式注入）。匹配顺序依赖注册顺序、跨实例不可控。
- 反例：目录是**大段手写字面量**（22 条、约 330 行），ID/能力/元数据无 schema 校验，且其中大部分字段被调用方丢弃（`providerCatalogItem` 只映射 4 项）；它既不是上游事实，也不是可验证契约，却会被合并进管理员可选的模型目录。
- 反例：`Match` 只看 hostname 后缀，忽略 scheme/端口与 headers；`AdditionalModels` 忽略 Region/BaseURL（metadata 宣称多 Region 但目录不区分）；`ENABLE_PROVIDER_PLUGINS` 默认 false 使整条目录能力在默认部署不可见，行为依赖部署环境。
- 可复用内核（值得保留的**边界意识**）：插件**不自行发 HTTP、不接触密钥**，标准目录抓取/鉴权/SSRF/响应上限仍由统一安全出站链路负责（`runtime_catalog_plugin.go:23-24` 注释）；补充目录与标准目录按 ID 合并且不覆盖已有字段；`GetProviderID` 去重、按 ID 去重保序；只补充“上游标准接口没有的条目”这一职责边界清晰。
- 判断：这类“静态厂商目录”在绿地更像**声明式 manifest/配置数据**，而不是带 host 匹配、全局注册、环境变量开关的运行时代码；若保留，应只作为 channeladmin 拉取目录时的可选 enrichment，并标注来源与可信度。

## 5. 绿地重写落点（What if rewriting）

- 落点：**收敛合并**。补充目录属 `capability/channeladmin` 的“渠道模型目录”用例（拉取 `/models` 后的 enrichment），或落为 `capability/provider` 适配器 manifest 的静态元数据；不要进 `capability/provider/transport`。绿地的 `protocol.Registry` 是“适配器注册表”（编译期枚举 + 声明式 manifest、每实例构造只读），与这里的“模型目录插件”不是同一概念，不要混用。
- 保留语义：仅命中百炼/DashScope 与百炼 MaaS 域名才补充；条目不覆盖标准目录已有字段，仅补空；按 ID 去重；视频/图像的能力与端点类型映射；补充目录不触发任何网络/凭据操作。
- 必须改变：删除全局 `provider.Register`/`sync.Once`/`os.Getenv` 开关，改为 `assembly` 显式注入或配置；目录改为 JSON manifest 并做 schema 校验（含 `generation_modes`、`duration`、`deprecated` 等被真正消费的字段）；`Match` 复用 `foundation/outbound` 的 URL 解析/安全校验结果，而不是自己对 host 做字符串判断；无测试的条目不得直接当可用模型，加“目录来源/已探测”区分与至少表驱动匹配测试。
- 最小测试点：匹配/不匹配的域名矩阵（含子域、`dashscope-us` 等）；`AdditionalModels` 去重保序；合并只补空不覆盖、按 ID 排序；关闭开关时不补充；manifest schema 校验拒绝非法条目；静态目录条目与调用方实际消费字段一致。

## 6. 证据

- `backend/internal/provider/bailian/discovery.go:10-48` — 插件实现、`Match` 域名规则、元数据。
- `backend/internal/provider/bailian/discovery.go:50-381` — 扩展目录内容与字段语义（视频/图像、`generation_mode(s)`、`APIPath` 等）。
- `backend/internal/provider/bailian/discovery.go:383-396` — 按 ID 去重。
- `backend/internal/provider/interface.go:3-48` — `ModelCatalogPlugin` 契约与 `Model`/`ProviderMetadata` 字段。
- `backend/internal/provider/registry.go:13-55` — 包级 `globalRegistry` 与按注册顺序匹配。
- `backend/internal/channeladmin/runtime_catalog_plugin.go:17-61,63-77,115-118` — 注册门控、合并与**字段丢弃**的实际调用。
- `backend/internal/channeladmin/runtime_catalog.go:125-126`、`config/load.go:94` — `ENABLE_PROVIDER_PLUGINS` 默认 false 的调用点。
