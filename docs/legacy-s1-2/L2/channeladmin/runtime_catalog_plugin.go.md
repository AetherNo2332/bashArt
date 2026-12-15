# `runtime_catalog_plugin.go`

> 域：channeladmin · 角色：厂商目录插件扩展（bailian）与环境开关 · 迁移判断：明确退役 · 代码量：约 118 行

## 1. 角色（承担什么）

在「统一安全出站拿到的标准 `/models` 目录」之上，按 `baseURL` + 请求头匹配厂商插件（如百炼/bailian），补充厂商特有模型条目（`AdditionalModels`），再按 ID 合并/补全到目录。通过 `ENABLE_PROVIDER_PLUGINS` 环境变量开关，并用包级 `sync.Once` 向全局 `provider` 注册表注册 `bailian.New()`。属于旧仓「插件式厂商目录」的兼容桥，W1 不做。

## 2. 业务逻辑（可验证的事实）

- ✅ `initModelCatalogPlugins`（17-21）：`pluginsInitOnce.Do(...)` 向 `provider.Register(bailian.New())` 注册；这是**进程级全局可变注册表 + sync.Once**（G4 明确禁止绿地）。
- ✅ `extendChannelModelCatalog`（25-61）：先确保插件已注册；`provider.MatchProvider(baseURL, headersMap)` 匹配厂商，未命中直接返回原目录；命中则 `discovery.AdditionalModels(DiscoveryConfig{BaseURL, APIFormat, Headers, Region})`；无额外条目直接返回；否则以 ID 建索引合并：已存在 → `enrichCatalogItem`（只在 `DisplayName`/`ModelType`/`SupportedEndpointTypes` 为空时用插件值补）；不存在则 `providerCatalogItem` 新增（能力取第一个归一化 `ModelType`）；最终按 ID 升序排序（57-60）。
- ✅ 区域推断 `modelCatalogRegion`（100-113）：`dashscope-us` → `us-east-1`；`ap-southeast-1` → `ap-southeast-1`；其它默认 `cn-beijing`。
- ✅ 插件不持有密钥、不自行发 HTTP（注释 23-24）：目录条目只是元数据，不绕过 `ValidateOutboundURL`、请求头、响应大小限制。
- ✅ 开关 `isPluginEnabled`（115-118）：读 `os.Getenv("ENABLE_PROVIDER_PLUGINS")`，`true` 或 `1` 开启（大小写不敏感 trim）；**依赖进程环境变量，多实例/部署配置不一致会行为不同**。
- 🛠️ 退役判断：PR13 §1.1 的 W1 渠道范围只做系统渠道，自定义渠道目录与在线发现不落；`docs/README.md` 三节也明确 `/api/ai/custom` 与 `ModelProbe` 延后。旧仓这种「channeladmin 反向 import provider/bailian + 全局注册」形态与 G2/G4 冲突，绿地不保留。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime_catalog.go:125-127` 在 `FetchChannelModelCatalog` 末尾按开关调用 `extendChannelModelCatalog`。
- 下游：`provider.Register / MatchProvider / Model / DiscoveryConfig`、`provider/bailian.New`、`providercatalog.NormalizeModelType / NormalizeModelID / NormalizeEndpointTypes`、`outboundHeadersMap`、`os.Getenv`、`sync.Once`。
- 02 边：`channeladmin → provider`（厂商发现插件）在旧仓是直接 import；绿地跨域只准 `→ 对方/api`，且 `capability` 不应 import `provider` 内部。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`sync.Once` + `provider.Register` 是全局可变状态，测试间互相污染、实例隔离失败（G4/G5）；`os.Getenv` 在 capability 内读取（PR13 铁律：非 assembly/cmd 不读 env）；`provider` 内部实现被 channeladmin import，依赖方向倒挂。
- 病灶：把「厂商专有目录」做成 channeladmin 的隐式扩展，而不是 `providercatalog`/`provider` 自己的目录数据；导致目录来源不可审计、行为随环境变化。
- 可复用内核（若后续恢复目录能力）：只在标准目录上「补缺不覆盖」；按区域推断；插件只给元数据不持密钥不发 HTTP；合并后稳定排序。
- W1 处理：**整文件退役**；不要为了保留 `bailian` 而把 `provider` 的注册逻辑塞进 `channeladmin`。

## 5. 绿地重写落点（What if rewriting）

- 落点：驳回/退役（PR13 §1.1 W1 不做自定义渠道目录）。若未来恢复厂商目录：归 `provider`/`providercatalog` 的显式目录数据或在 `assembly` 注入的只读 `Catalog` 端口；`channeladmin` 只消费 `api.Deps` 暴露的目录查询；开关走 `policysettings` 或 assembly 配置，不读 env；不建全局注册表。
- 必须保留（若恢复）：补缺不覆盖、区域默认、稳定排序、插件不碰 HTTP/密钥。
- 必须改变：去 `sync.Once`/`provider.Register`/`os.Getenv`/跨域直接 import。
- 最小测试点（若恢复）：命中/未命中插件；已有条目不被覆盖；ID 排序；开关关闭时零扩展；无密钥/无 HTTP。

## 6. 证据

- `backend/internal/channeladmin/runtime_catalog_plugin.go:15-21` — `sync.Once` + 全局 provider 注册。
- `backend/internal/channeladmin/runtime_catalog_plugin.go:23-61` — 补全/合并/排序逻辑。
- `backend/internal/channeladmin/runtime_catalog_plugin.go:63-113` — 条目投影与区域推断。
- `backend/internal/channeladmin/runtime_catalog_plugin.go:115-118` — env 开关。
- `backend/internal/channeladmin/runtime_catalog.go:125-127` — 调用点。
