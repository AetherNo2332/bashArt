# `runtime_catalog.go`

> 域：channeladmin · 角色：上游 `/models` 目录拉取与规范化投影（自定义渠道辅助） · 迁移判断：改判修订（W1 不做） · 代码量：约 263 行

## 1. 角色（承担什么）

管理端「从上游拉模型目录」的 HTTP 侧用例：按渠道的 `baseUrl` + `apiKey` + `apiFormat` 请求上游 `/models`（OpenAI 形状 `data[]` 或 Gemini 形状 `models[]`），把返回投影成前端可用的最小 `ChannelModelCatalogItem` 列表（含能力参数选项/默认值/图片数限制），并做协议归一与错误分类。它是管理员自定义渠道（非 system 渠道）和「一键接入服务商目录」的支撑，W1 锁定不做自定义渠道与在线目录接入。

## 2. 业务逻辑（可验证的事实）

- ✅ 调用前置（106-129）：只要求已登录（actor 非 nil 且 ID 非空），**不要求管理员**；`prepareCatalogRequest` 校验；`ports.Catalog.FetchChannelCatalog` 执行；错误经 `channelModelsUpstreamError` 映射；`projectCatalogPayload` 解析；若 `ENABLE_PROVIDER_PLUGINS` 开启再叠加 `extendChannelModelCatalog`（`runtime_catalog_plugin.go`）。
- ✅ `prepareCatalogRequest`（165-214）：`baseUrl` 去空白去尾 `/` 必填；`apiKey` 必填；`apiFormat` 缺省 `openai`，只允许 `openai|gemini`（否则 400「接口协议不支持拉取模型」）；`NormalizeOutboundHeaders`；目标 = `provider.APIURL(baseURL, "/models")`；Gemini 若 baseURL 不以 `/v1beta` 结尾则补 `/v1beta` 再拼 `/models`；**目标 URL 再经 `outbound.ValidateOutboundURL` 做 SSRF 校验**；Gemini 用头 `x-goog-api-key: <key>`，OpenAI 用 `Authorization: Bearer <key>`；再 `ApplyOutboundHeaders` 应用自定义头；把最终请求头拍平成 `[]OutboundHeader` 传给 `CatalogHTTPPort`（HTTP 实际由端口执行，如 `generation.Engine.ExecuteProtocolRequest`）。
- ✅ 上游错误分类（144-163）：`*kernel.AppError` 原样返回；`provider.HTTPError`：401/403 → 502「模型服务鉴权失败，请检查 API Key」；404 → 502「模型服务未提供 /models 接口」；429 → 502「模型服务请求过于频繁或额度不足」；其它 → 502 带原始错误；非 HTTP 错误 → 502「连接模型服务失败，请检查渠道地址和网络」。
- ✅ 响应投影（215-263）：非 JSON → 502「模型服务返回的不是有效 JSON」；`payload.error.message` 非空或 `code != 0` → 502「模型服务返回失败，请检查渠道配置」；`apiFormat=="gemini"` 取 `models`，否则取 `data`；`id` 取 `providercatalog.NormalizeModelID(firstNonEmpty(id, name))`，空或重复跳过；输出 `displayName/modelType/supportedEndpointTypes/defaultParameters/aspectRatio|durationSeconds|resolution/options/supportsImages/minImages/maxImages`；options 经 `providercatalog.NormalizeModelOptions`；按 ID 升序排序。
- ✅ `FetchChannelModels`（56-73）：只取去重后的 ID、排序，供导入/校验 key 使用。
- ✅ `channelModelCatalogItem` 等结构（75-104）是前端最小合同，明确不展开供应商内部兼容模型（注释 75-76）。
- 🛠️ W1 范围锁定：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §1.1 与 `docs/README.md` 三节明确「W1 只落 System 渠道，不做 `/api/ai/custom` 中转、`ModelProbe` 在线测模与用户自建渠道 API」；`runtime_model_probe.go` 与自定义渠道目录拉取都不在 W1。此处保留为后续切片参考，**不建议绿地 W1 恢复**。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime_catalog_import.go`（`FetchAdminChannelModels` / `Preview` / `Import`）、`catalog_application_0.go`（`VerifyProviderCatalogKey`）、`runtime_catalog_plugin.go`。
- 下游：`ports.Catalog`（`CatalogHTTPPort`，旧 `bootstrap` 用 `CatalogFetcher` 延迟取 `generation.Engine` 后 `ExecuteProtocolRequest`，见 `runtime_adapters.go:39-66`；裸 HTTP 路径也在 `prepareCatalogRequest` 里 build `http.Request` 仅为提取头与做校验）、`outbound.NormalizeOutboundHeaders / ApplyOutboundHeaders / ValidateOutboundURL`、`provider.APIURL`、`providercatalog.*`、`kernel`。
- 02 边：`channeladmin → providercatalog`（模型目录规范化）、`channeladmin → outbound`（SSRF 与头清洗）、`channeladmin → generation.Engine`（通过端口执行出站，旧仓桥接）；绿地若恢复目录能力，出站必须走 `foundation/outbound` 的 `Fetch` 端口。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：函数里用 `http.NewRequestWithContext` 构造请求只为拿头，但实际执行在端口；同一 HTTP 语义分散三处（`prepareCatalogRequest`、`ports.Catalog`、`FetchChannelCatalog`），绿地应让端口直接接收 `{URL, Headers}` 或 `Fetch` 请求并统一构造。
- 病灶：仅要求登录、不要求管理员即可拉目录（107-109），凭据由调用方传入/内部取用；在 W1 无此入口，若恢复需明确权限（管理员才可探测外部 key/URL，且不得把 key 回显/写日志）。
- 病灶：`explicit headers` 来自入参并原样进上游请求（`ApplyOutboundHeaders`），可能含鉴权头；错误链可能带出上游体（由 `provider` 控制）——恢复时必须统一脱敏。
- 可复用内核：SSRF 校验；错误 401/403/404/429 的对外文案（不泄露上游细节）；ID 归一/去重/排序；Gemini vs OpenAI 响应形状差异；options/默认参数投影。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不做**。若后续立项：`capability/channeladmin/channels/internal` 放「上游目录响应 → 领域目录」纯解析，出站调用经 `foundation/outbound` 的 `Fetch` 端口（assembly 注入），不放在 `channeladmin` 的 HTTP surface 内直接发请求；`providercatalog` 的外部目录归 `provider` 或其独立 capability。
- 必须保留（若恢复）：只允许 `/models`；Gemini `/v1beta` 路径与头；SSRF 校验；错误分类文案；ID 归一/去重/排序；能力选项投影。
- 必须改变：管理员权限；端口只收中性请求、不 import `net/http`（G5 子包纪律）；key/头不含入日志；VA 目录能力不在 channeladmin。
- 最小测试点（若恢复）：openai/gemini 两种 payload；401/404/429/HTML/坏 JSON；`id` 重复/空；SSRF 私网；key 在错误中不出现。

## 6. 证据

- `backend/internal/channeladmin/runtime_catalog.go:56-129` — 拉取入口、仅登录要求、端口调用。
- `backend/internal/channeladmin/runtime_catalog.go:144-163` — 上游错误分类。
- `backend/internal/channeladmin/runtime_catalog.go:165-214` — 目标 URL/头/Gemini 路径/SSRF 校验。
- `backend/internal/channeladmin/runtime_catalog.go:215-263` — 响应形状与投影规则。
- `backend/internal/channeladmin/runtime_adapters.go:39-66` — 目录 HTTP 端口经 generation 引擎执行。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1 — W1 不做自定义渠道、ModelProbe。
