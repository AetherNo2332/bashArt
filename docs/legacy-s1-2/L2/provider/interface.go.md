# `interface.go`

> 域：provider · 角色：模型目录补全插件端口 + 发现 DTO · 迁移判断：收敛合并 · 代码量：约 48 行

## 1. 角色（承担什么）

定义 `ModelCatalogPlugin` 端口及模型发现用的四个纯类型（`DiscoveryConfig`、`Model`、`ProviderMetadata`）。作用只是“补充标准 `/models` 未暴露的厂商目录项”；标准目录请求、鉴权与出站安全由 service 统一负责（`interface.go:3-4` 注释）。属于端口/纯类型层。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`ModelCatalogPlugin` 四方法：`GetProviderID() string`；`Match(baseURL string, headers map[string]string) bool`；`AdditionalModels(DiscoveryConfig) []Model`；`GetMetadata() ProviderMetadata`（`interface.go:5-18`）。`Match` 按 baseURL + headers 判断厂商，属于纯匹配。
- ✅ 沿用：`DiscoveryConfig{BaseURL, APIFormat, Headers, Region}`（`:21-26`）是发现请求的输入形状；`Model` 含 `ID/DisplayName/Provider/Capability/SupportedEndpointTypes/APIPath/Metadata/Deprecated/RequiresPlan`，`Capability` 注释的取值集合为 `text,image,video,audio,3d`（`:29-39`）；`ProviderMetadata{Name,Version,Description,Author,SupportedRegions}`（`:42-48`）。
- ✅ 沿用：唯一实现是 `provider/bailian/discovery.go:35` 的 `Discovery`，由 `channeladmin/runtime_catalog_plugin.go:17-33` 在启动时装载、用 `provider.DiscoveryConfig{...}` 取 `AdditionalModels` 补充目录。
- 🛠️ 改判/退役（范围）：`provider` 四轴重写只聚焦 `text/image/video/audio` 适配器 + transport；模型目录发现不是 W1 范围（distilled/02 明确 `/api/ai/custom` 与 `ModelProbe` 延后，`/api/ai/custom` W1 暂缓）。该插件面不应出现在 provider 核心四轴里；`bailian` 目录补全如需保留应归 `channeladmin` 的目录适配。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channeladmin/runtime_catalog_plugin.go:26-33` 通过 `provider.Register`/`GetProvider`/`MatchProvider` 装配后调用 `AdditionalModels`；`provider/registry.go` 持有 `[]ModelCatalogPlugin`。
- 下游：本文件不 import 任何包（纯类型）；实现方 `bailian/discovery.go` 只依赖本文件的类型。
- 跨域边：`channeladmin → provider`（目录补全插件）。绿地应改为 `channeladmin` 内部的厂商目录适配器/`provider` 的 manifest，不再经 provider 全局注册表。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：`Model` 把“展示字段（DisplayName）+ 能力（`[]string` 魔法值）+ 端点类型（`[]string`）+ 任意 `Metadata map[string]any`）”混在一个无校验 DTO 里，能力轴没有枚举/类型约束，与绿地四轴 `text/image/video/audio` 的强类型不变量不符；`DiscoveryConfig.Headers map[string]string` 携带可能含密钥的头并随插件传递，缺少脱敏约束（目录发现还有一层密钥暴露面）。
- 反例：`Match` 靠 baseURL/headers 字符串猜测厂商，属于隐式识别，容易因中转 URL/自定义 header 误匹配；且与 `registry.go` 的全局可变切片绑定（见 `registry.go`）。
- 可复用内核：`Deprecated`、`RequiresPlan`、`SupportedRegions`、`APIPath` 这些目录语义是真实业务字段（目录可见性/权限提示），绿地目录模型应保留其含义。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不落** `capability/provider` 四轴；如需保留，落 `capability/channeladmin/catalog` 的厂商发现适配（且 W1 延后），由 `assembly` 显式装配，不用 `Register`/全局 registry。`provider` 四轴不需要 `ModelCatalogPlugin`。
- 保留：`Deprecated`/`RequiresPlan`/`SupportedRegions` 目录语义；`AdditionalModels` “只补差集、不替代标准目录”的边界。
- 改变：能力/端点用强类型枚举（对应四轴）；headers 不得进入插件 DTO 或被记录；厂商匹配改显式配置（protocolID/providerID），不靠 URL 猜。
- 最小测试点：目录补全只返回标准目录之外的项；已废弃/需权限模型在目录投影上的可见性；header 不落日志。

## 6. 证据

- `backend/internal/provider/interface.go:3-18` — 端口定义与职责注释。
- `backend/internal/provider/interface.go:21-39` — `DiscoveryConfig` 与 `Model` 字段（能力集合含 3d）。
- `backend/internal/provider/interface.go:42-48` — `ProviderMetadata`。
- `backend/internal/provider/registry.go` — 全局注册表持有 `[]ModelCatalogPlugin`（`GetProvider`/`MatchProvider`）。
- `backend/internal/channeladmin/runtime_catalog_plugin.go:17-33` — 启动期装配与 `AdditionalModels` 调用。
- `backend/internal/provider/bailian/discovery.go:35` — 唯一实现。
