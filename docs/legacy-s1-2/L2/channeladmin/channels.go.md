# `channels.go`

> 域：channeladmin · 角色：系统渠道 CRUD / 复制 / 凭据加解密 / 公开投影（核心用例） · 迁移判断：保留并重写 · 代码量：约 576 行

## 1. 角色（承担什么）

旧 `Service` 的主用例文件：系统渠道（`Scope = "system"`）的公开目录读、管理员分页读、创建、复制、更新、删除，以及 `PublicChannel` 展示投影和渠道级参考素材传输策略（`ReferenceMediaTransport`）。它属于「用例编排 + 展示投影」层，却直接持有 `*repository.Repository` 并在文件内完成凭据加解密与审计写入，是旧包最典型的「域服务直连仓储」形态。

## 2. 业务逻辑（可验证的事实）

- ✅ 公开目录只返回**启用的系统渠道 + 其启用模型**（`PublicSystemChannels`，21-35）。非管理员投影把 `apiKey` 固定为 `"system"`、`baseUrl` 改写为 `/api/ai/system/<channelID>`，不返回 `headers` / `proxyUrl` / `catalogProviderId`（482-511）。🛠️ 绿地把 `/api/ai/system/*` 同步代理中转列在 W1 范围外，该掩码投影不应原样恢复。
- ✅ 管理员投影对 **system 渠道同样不回显 `APIKey`**（`apiKey` 留空），只给 `hasApiKey` / `hasSecretKey`（按字段非空判定：列表读的是密文、单条/写入路径读的是解密后明文）、`headers`、`proxyUrl`、`catalogProviderId`；`SecretKey` 从不出现在 DTO（`types.go:28-49`、`channels.go:482-511`）。这是绿地硬红线的旧实现依据：`ChannelSnapshot` 不带明文密钥。
- ✅ 分页边界：`page<=0 → 1`；`limit<=0` 或 `>100 → 20`（`service.go:53-61`）；关键字命中 `name` 或 `base_url` 的忽略大小写模糊匹配，`status` 只认 `enabled` / `disabled`（`repository_channels_settings.go:50-70`），排序 `sort_order asc, created_at asc, id asc`。
- ✅ 创建：`RequireAdmin` → 生成 `CHANNEL` 前缀 ID → `Scope=system`、`UserID=actor.ID`、默认 `Enabled=true` → 校验入参 → 加密 `APIKey`/`SecretKey` → 单事务写渠道 + 媒体传输策略 + 初始模型同步 + 审计（`ActionChannelCreate`；`CreateImportedSystemChannel` 用 `ActionChannelImport`）→ 提交后失效路由目录（95-140）。
- ✅ 复制：要求管理员；源必须是系统渠道；源若没有 `channel_models` 记录，则按 `ModelsJSON` 兜底生成「禁用、`fixed_request`、`priceVersion=1`」模型；价格档复制为新 ID 且清空 `Selector`（重存时再规范化）；复制素材传输策略；名称加 ` - 副本` 并按 80 rune 截断；审计 `ActionChannelDuplicate`；单事务 + 失效目录（142-235，566-576）。
- ✅ 更新：`RequireAdmin`；若请求是「仅排序」（仅传 `sortOrder`，其余全部为空/nil）走 `presentation.go` 的专用路径；否则先解密读取当前渠道，合并空字段（空 `name`/`baseUrl`/`models`/`headers`/`proxyUrl` 沿用旧值，432-449），**`apiKey`/`secretKey` 传空表示不修改**（261-266）；重新加密后单事务保存 + 审计 `ActionChannelUpdate` + 失效目录（237-298）。
- ✅ 删除：`RequireAdmin`；事务内 `DeleteSystemChannelInTransaction` 会清空 `api_key`/`secret_key`、置 `enabled=false`、软删渠道及全部渠道模型，再写审计 `ActionChannelDelete`；不存在或已删返回 400「系统渠道不存在或已删除」；成功后失效目录（300-329）。
- ✅ 入参规则（`channelFromRequest`，367-430）：`name`、`baseUrl` 去空白后必填；**仅在归一化后 URL 变化时才重跑 `outbound.ValidateOutboundURL`**（防 SSRF，同时允许旧地址原地编辑）；`baseUrl` 去掉尾部 `/`；`APIFormat` 强制 `"openai"`；`models` 去空去重；`headers` 用 `outbound.EncodeOutboundHeadersJSON` 校验编码；`sortOrder` 必须在 `0..999999`；并发：`useGlobalConcurrency=true → 0`（0 语义 = 用全局），否则 `concurrencyLimit` 必须 `1..999`，两者都不传报错「请填写渠道最大并发数」；`proxyUrl` 经 `outbound.ValidateProxyURL`（支持 socks5/http(s)，白名单由 outbound 决定）；`enabled` 仅在显式传入时覆盖。
- ✅ 凭据：写入前 `deps.EncryptSecret(APIKey/SecretKey)`，管理员读取前 `DecryptSecret`；`HasAPIKey/HasSecretKey` 只看非空（331-365）。
- ✅ 媒体传输策略存于通用 `SystemSetting` 表，键为 `channel_media_transport:<channelID>`，值为规范化后的 `generation.ReferenceMediaTransport`；空值不落库；仅管理员响应 decorate（514-564）。注意：删除渠道的事务**未清理该 SystemSetting**（对比 `repository_channels_settings.go:101-119`），会留下孤儿键 ❓。
- ✅ 事务与补偿边界：创建/复制/更新/删除都把业务写入与审计放在同一 `repo.Transaction`；**提交成功后**才 `InvalidateRouteCatalog`；失败整体回滚（119-130、214-225、275-288、316-328）。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 `handler` 的管理端渠道路由与 `cmd/server/bootstrap` 经 `channeladmin.Service` / `Runtime` 调用；`health`、`auditview`、`accounts` 通过它读取渠道/模型与审计。
- 下游：`repository.Repository`（`model_channels`、`channel_models`、`channel_model_price_tiers`、`system_settings`、`admin_audit_events`）、`audit` + `correlation`、`generation.NormalizeReferenceMediaTransport`、`outbound.ValidateOutboundURL / EncodeOutboundHeadersJSON / ValidateProxyURL`、`platform.Min/MaxChannelConcurrencyLimit`。
- 依赖注入：`deps.EncryptSecret/DecryptSecret`、`deps.InvalidateRouteCatalog`、`deps.DecodeCapability`、`deps.ProtocolRegistry`。
- 02 连接图边：`channeladmin → audit`（管理写审计）、`channeladmin → outbound`（URL/代理/头校验）、`channeladmin → generation`（媒体传输策略类型）、`channeladmin → platform`（并发常量，绿地改由本域拥有 1..999 边界）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：用例、凭据加解密、投影、SystemSetting 小表持久化揉在一个 576 行文件，且直接依赖 `*repository.Repository`——绿地必须拆为 `channels`（规则/校验）、`store`（SQL）、`surface/http`（投影）与 `module.go`（编排）。
- 病灶：`deps.EncryptSecret/DecryptSecret/InvalidateRouteCatalog/ProtocolRegistry/DecodeCapability` 都可为 nil；legacy `New(repo, Deps{})` 合法构造，调用时才可能 nil 函数 panic（331-343、367-430），属于隐含的构造函数期不变量。绿地在 `module.New(Deps)` 一次性校验并返回 error。
- 病灶：`PublicChannel` 带 `APIKey` 字段，靠「system + admin 时留空」的约定脱敏；`headers`、`proxyUrl` 却会在管理员投影回显（可能含鉴权头）。绿地按 PR13 §1.1 硬红线把 `Channel`（展示）与 `ChannelWrite`/`ChannelCredentials` 分开，展示 DTO 永不带密钥；自定义 headers 若要保留，需重新评估回显边界。
- 病灶：`channelFromRequest` 里 `APIFormat` 被硬编码为 `openai`，`models` 同步失败可能只关闭旧模型（模型侧见 `models.go`）；媒体传输策略与渠道生命周期不同步（删除留孤儿）。绿地若 W1 不保留媒体传输策略则直接删除；若要保留，必须同事务或随聚合删除。
- 可复用内核：管理员写与审计同事务（失败一起回滚）；更新时空密钥不覆盖；只在实际改 URL 时重做出站校验；复制时清空 `Selector` 重新规范化；删除时先清密钥再软删并级联禁用/软删模型（凭证不残留）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/channels/`（渠道校验：名称/URL/并发/代理/proxy 白名单、密钥不回显规则）、`capability/channeladmin/surface/http`（管理 DTO 与权限入口）、`capability/channeladmin/store/`（`model_channels` 单表 ownership）；编排在 `module.go`（按 G1 只有一个 `New`，`api.Deps` 注入 `audit.Recorder`、凭据加密端口、可选代理白名单）。
- 必须保留：`RequireAdmin`（401/403）；system scope 判定；`1..999` 并发与 `0=全局`；失败/空密钥不覆盖；审计与写同事务（或至少写失败可见、可补偿，不能静默）；管理投影绝不含 `APIKey`/`SecretKey`；软删 + 清密文。
- 必须改变：去掉 `PublicChannel` 上的 `APIKey` 字段与 `/api/ai/system/*` 掩码；凭据读取只保留 `CredentialReader` 内部接口给 assembly；去掉 `*repository.Repository` 直连与 deps 函数字段；`ReferenceMediaTransport` 不在 PR13 §1.1 表结构内，W1 不做（若要恢复另立切片）。
- 最小测试点：401/403；创建后库中 `api_key` 为密文且响应无密钥字段；空 key 更新保持旧密文；`baseUrl` 改到私网被拒；`concurrencyLimit` 0/1/999/1000 边界；删除清密钥且模型不可见；仅排序请求只改 `sort_order` 并写审计；审计写失败时业务写入回滚。

## 6. 证据

- `backend/internal/channeladmin/channels.go:21-35` — 公开目录只取启用渠道 + 启用模型。
- `backend/internal/channeladmin/channels.go:95-140` — 创建流程、事务、审计、失效目录。
- `backend/internal/channeladmin/channels.go:237-298` — 更新合并规则与空密钥保留。
- `backend/internal/channeladmin/channels.go:300-329` — 删除与 audit 事务。
- `backend/internal/channeladmin/channels.go:367-430` — 渠道入参与并发 1..999、URL/代理/头校验。
- `backend/internal/channeladmin/channels.go:451-512` — 公开/管理员投影与密钥脱敏。
- `backend/internal/channeladmin/channels.go:514-564` — `channel_media_transport:<id>` 读写。
- `backend/internal/repository/repository_channels_settings.go:101-119` — 删除事务清密钥、软删模型（未删 SystemSetting）。
- `backend/internal/channeladmin/platform_access.go` / `backend/internal/channeladmin/presentation.go` — 互补的并发读取与仅排序路径。
