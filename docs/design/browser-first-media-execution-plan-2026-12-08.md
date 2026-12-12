# 浏览器优先媒体交付：验收口径与施工执行规划（2026-12-08）

> **现状校正（2026-12-11）**：文中 `app/settings.go:362-414` 等 `internal/app` 路径已随该目录删除（step 18，`9aada8da2`）；对应能力现位于 `backend/internal/storage/**`、`backend/internal/assets/**`、`backend/internal/policysettings/**`。文中行号按 2026-12-08 实测保留。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](./architecture-current-state-2026-12-11.md)，验证口径见 [验证手册](./verification-playbook-2026-12-11.md)。

> 状态：**裁决已定，Wave 1 前置施工**。2026-12-08。
> 单一事实源：本文固化验收口径与施工排期。设计取证与裁决原文见 `browser-first-media-delivery-design.md`（2026-12-05）；本文与之冲突时**以本文为准**。
> 证据：2026-12-08 两路只读子 agent 前端/后端当前工作树取证 + 主 agent 复核。文档中的 12-05 行号已因 merge `d0b6d626c` 漂移，本文一律用 12-08 实测位置。

---

## 0. 结论先行

1. **裁决是后续产品代码演进方向，不是作废方案**；但截至 12-08，裁决代码基本零落地，`d0b6d626c` 大 merge 未改后端媒体核心（无新增冲突）。
2. **验收口径修订**：从原裁决的「默认态全量零字节」改为 **「direct 分支零字节 + store 分支明确标注」**。CORS（上游多无 ACAO）与鉴权 header（渠道 Key 不能进浏览器）两道卡点决定 direct 不能覆盖全部生成场景，全量零字节无法作为验收标准；TTL 不再是卡点（后端兜底为长期存储，见第 4 条）。
3. **指针的精确定义**：前端后端保留的「指针」= 签过名的 media 内容（`MediaDescriptor`）。它有三态——**纯前端 / 后端兜底 / 已清理**，三态构成完整状态机（§2）。
4. **后端兜底的语义（2026-12-08 用户明确）**：后端兜底 = 字节存到后端服务端，**不限时间**，但**计入用户空间/配额**。不存在「24h 临时缓冲、不计配额、到期自动删」这一态——原裁决 §3.3 / §5 裁决 3 的 TTL 缓冲口径**作废**。实现上**消费或扩充后端现成能力包**（`storeResourceWithWriter` / `storage` / `upload_quota` / `resource_delete` / `assets.ResolveAccess` + 307），不自造媒体存储实现。
5. **施工顺序**：S0 盘点 → P0 堵洞 → P1 本地主链 → P2 opt-in → P3 签名收紧 →（P4 presigned 可选）；S1 架构守卫在 `assets.Decide` 接进组合根**之后**才开。

---

## 1. 验收口径修订（本次裁决）

| 项 | 12-05 原裁决 | 2026-12-08 修订口径 | 理由 |
| --- | --- | --- | --- |
| 服务端字节 | 默认态服务端零字节 | **direct 分支零字节**；store 分支允许落字节 | CORS（上游多无 ACAO）、鉴权（渠道 Key 不能进浏览器）两道卡点压缩 direct 适用范围，全量零字节不可达 |
| store 分支可见性 | 未定义 | **明确标注**：descriptor 携带来源态，UI 明示「本地 / 云端（占配额）/ 已清理」 | 不让用户误以为本地可失效字节就是持久副本；「开关状态不能说谎」原则的延伸 |
| 后端兜底语义 | §3.3 / §5 裁决 3：24h 缓冲、不计配额、到期自动删 | **改为**：长期存储、不限时间、**计入用户配额**；无临时缓冲态 | 用户 2026-12-08 明确；省掉一整套缓冲 + 到期回收机制，直接复用现有 resource 存储与配额链路 |
| 验收命题 | API 响应无明文上游 URL | 保留；并新增：direct 分支服务端 `stored_bytes=0`、store 分支 descriptor 标注 `origin=store` 且 `stored_bytes>0` | 可单测、可观测 |

**不改变**的裁决：上游域名只暴露一次（明文 URL 不写画布/任务结果/持久化层）；媒体服务模块标准化（复用 `assets`+`storage` 域）；架构首位 + 门面消费；Wails 不纳入；四项开关语义中——开关粒度（裁决 1）、补传（裁决 2）、关闭后字节保留+显式删除（裁决 4）继续有效，**只有裁决 3 的 TTL 缓冲口径被上表覆盖**。

---

## 2. 指针模型：`MediaDescriptor` 三态

**指针 = 签过名的 media 内容**。前端与后端保留的不是字节本身，而是一份可解析的签名描述；字节可在前端、可在后端兜底，也可因两端都缺而进入清理终态。

### 2.1 三态定义

| 态 | 名称 | 字节位置 | 后端字节 | descriptor 标注 | 用户可见 |
| --- | --- | --- | --- | --- | --- |
| A | **纯前端**（direct） | 浏览器 IDB（`resource-blob-cache`） | 零（`stored_bytes=0`） | `origin=direct`，含签名 URL + TTL + hash/mime/size | 正常渲染；本地丢且无兜底 → 转 C |
| B | **后端兜底**（store） | 后端 resource / OSS（**长期、不限时间、占配额**）+ 前端可失效缓存 | 有（`stored_bytes>0`） | `origin=store`，指向我方资源/307 | 正常渲染；明示已占用户空间，避免误认为本地临时副本 |
| C | **已清理**（终态） | 无 | 无（direct 未兜底） | `origin=cleaned` | **显示「media 已被用户清理」**，不可恢复 |

**没有独立的 buffer 态**：后端兜底就是 B，长期存储、占配额；不引入「24h 缓冲 / 不计配额 / 到期自动删」这一中间态。

### 2.2 状态转换

```
上游返回
  ├─ direct 成功（b64 / ACAO 放行 / URL 自带签名） → A 纯前端（后端零字节）
  └─ store 分支（同域渠道 Key / 无 ACAO） → B 后端兜底（落字节、占配额）
A --用户开启云同步--> B（补传字节入后端，descriptor 改标 store，开始占配额）
A --前端 IDB 被清 + 上游链接过期--> C（后端无兜底，显示已清理）
A --前端 fetch 失败--> 默认态提示手动下载；已开同步者回落 B（长期存储、占配额）
B --用户关闭同步--> B（停止新增；已存字节保留占配额，显式删除才释放）
B --用户显式删除云端副本--> A（若前端仍有缓存）或 C（前端也无缓存）
```

### 2.3 与前端既有机制的衔接（关键）

状态 C 不是新概念——前端已有对应实现，施工时**复用而非新造**：

- `web/src/stores/use-asset-store.ts` 的 `tombstones.assets` 文档字段（`:94,149-176`）：删除墓碑即「用户清理」语义的持久载体。
- `web/src/services/project-asset-sync.ts:642-655` 的 `GenerationOutputAssetDeletedError`（「生成任务输出素材已被用户删除」）：终态异常，重新获取不恢复、不复活素材。
- `materializeGenerationTaskAssets` 读墓碑判定终态（`:669-678`）。

**施工要求**：新增 `origin` 标注时，C 态展示统一走「已被用户清理」文案 + tombstone 判定，不得另建一套「媒体丢失」提示。

---

## 3. 现状基线（2026-12-08 实测）

| 项 | 裁决要求 | 12-08 代码现实 | 判定 |
| --- | --- | --- | --- |
| 明文上游 URL | 只暴露一次、不写持久化 | `provider_image.go:544-549` 仍写 `dataUrl`；`task/output.go:303-338` 仍回 `previewUrl` | ❌ 冲突，P0 堵洞 |
| 摄取门面 | `assets.Decide` 纯函数 + 组合根 | 无 `ingest.go`、`Decide`、`MediaCandidate`；分支散在 `provider_http_client.go:95-187` 等 | ❌ 缺失 |
| 配额字段 | `stored_bytes`/`ingest_mode` 只计真落字节 | `models_project.go:31-65` 无字段；`repository_storage_resources.go:126-141` 对所有 ready 计 `size` | ❌ 缺失，P2 硬前置 |
| 本地缓存注入点 | 统一 `primeResourceBlobCache` | 注入点在 `resource-blob-cache.ts:92-99`，但 TTL 重建仍靠服务端字节（`user-data-sync-media.ts:154-164`） | ⚠️ 壳在、链路反向 |
| 前端解密 | Web Crypto AES-GCM | `services/local-runtime-session.ts:98-100,270-273,319-331` 仅 ECDSA/SHA256 | ❌ 缺失，净新增 |
| 云同步 scope | 项目/canvas/resource 三层 | `sdk/agent/contract.ts:3-6` 的 `{type,id}` 在，无 `MediaSyncScope` / 开关 UI | ⚠️ 类型可复用 |
| 分发签名 | 307 直签 + 修公开 CDN 永不过期 | 307 在 `handler/resource_delivery.go:51-58`；public CDN `ExpiresAt=nil` 洞未修（`assets/access.go:105-135`） | ⚠️ 一半已具备 |
| 加密载荷 | 服务端 AES-GCM 产出 `{url,expiresAt,nonce}` | `app/settings.go:362-414` 有 helper，但封装为字符串密文，不能直接产出结构化载荷 | ⚠️ 需薄封装 |
| 后端存储能力 | 消费现成能力包，不自造 | 写字节 `storeResourceWithWriter`（`resource_store.go:287,300,410`）；配额 `UserStoredFileBytes`（`repository_storage_resources.go:126-141`）+ `upload_quota.go:118-186`；删除 `resource_delete.go:119-168`；分发 `assets.ResolveAccess` + 307（`resource_delivery.go:51-58`）；位置 `StorageLocation{Scope,OwnerID,Provider}` | ✅ 现成，扩充字段即可 |
| TTL 缓冲 | 无临时缓冲态（口径作废） | `task_media_storage.go:22-23,73-132,387-424` 的 24h/7d staging 清理是 staging 用途，**不复用为媒体兜底**；B 态走正常 resource 生命周期 | ❌ 不作为兜底路径 |
| 架构守卫 | media 能力消费表 + baseline | 无 `capabilityRules`/media 规则/审计命令；`architecture/package_roles.go:31-55` 仅登记 `assets` 为 capability | ❌ 缺失，S1 后置 |

---

## 4. 施工排期（前后端对齐）

### 4.1 前置与后端

| 阶段 | 后端动作 | 硬前置 | 验证 |
| --- | --- | --- | --- |
| **S0** 盘点 | 加 `media-boundary-audit` 只读报表，冻结存量 baseline（不进 CI） | 最先，纯报表 | 四类触点 CSV/JSON 产出 |
| **P0** 堵洞 | `provider_image.go:544-549` 的 `url` 分支不再写明文 `dataUrl`；`task/output.go` 的 `previewUrl` 改 descriptor；`settings.go` AES-GCM 薄封装产出 `{url,expiresAt,nonce}` | 无依赖，可立即开工 | API 响应无明文上游 URL；无 `previewUrl` 泄漏 |
| **S1** 门面接线 | `assets/ingest.go` 落地 `Decide(MediaCandidate, policy, now) → DirectPlan\|StorePlan` 纯函数 → 接进组合根 → **之后**才登记 `capabilityRules` media 基线 | 必须 P0 后、先接线后开守卫 | 负例测试证明绕过门面即失败；baseline 只减不增 |
| **P2** opt-in | 扩充现成能力包而非自造：`Resource` 加 `stored_bytes`/`ingest_mode` 字段 → 配额 SQL 加过滤 → reserve/commit → 删除 job 只为真落字节建；三层 `MediaSyncScope`；开启补传复用 `storeResourceWithWriter` 既有上传口 | **`stored_bytes` 是硬前置**；复用 `resource_store.go` / `upload_quota.go` / `resource_delete.go` / `assets.ResolveAccess`，不新增存储写路径 | 关闭时零字节/零配额；开启后字节入 resource/OSS 且**长期占配额**；scope 优先级正确 |
| **P3** 签名收紧 | 修 public CDN `ExpiresAt=nil` + Referer/绑 session | 可与 P1/P2 并行 | 公开 URL 不再永久有效 |
| **P4** 直传（可选） | presigned PUT/POST，字节不二次过服务端 | 最后，当前完全缺失 | 上传链路服务端零字节中转 |

### 4.2 前端

| 阶段 | 前端动作 | 依赖 | 验证 |
| --- | --- | --- | --- |
| P0 配套 | `api/resources.ts`、`image-storage.ts`、`canvas-media-download.ts` 等消费点改吃 descriptor，不再读明文 `dataUrl`（340 处/110 文件的收敛是大头） | 等 P0 后端协议定稿 | 前端无明文上游 URL 持久化 |
| **P1** 主链 | 新写 AES-GCM 解密（Web Crypto）→ 解密 `{url,expiresAt,nonce}` → fetch 上游字节 → `primeResourceBlobCache`；b64 类直通；descriptor `origin` 三态解析 | 等 P0 载荷协议 | 与服务端解耦后媒体仍能落 IDB 并渲染 |
| P2 配套 | `MediaSyncScope` UI 三层开关 + 开启补传 + 配额预估 + 关闭后显式删除（保留+明示）；C 态复用 tombstone 文案 | 等后端 P2 scope 与配额 API | 开关名实相符；关闭不销毁；三态展示正确 |
| P1/P2 并行 | 媒体触点 eslint 门面守卫（`no-restricted-imports`），收敛 49 处 `uploadResourceFile` / 12 处 `getResourceBlob` | 独立，可早做 | 绕过 `primeResourceBlobCache` 即 lint 失败 |

---

## 5. 依赖链与硬前置

```
S0 盘点 ──> P0 堵洞（后端，独立可开工）
                │
                ├─> P1 前端解密 + 本地主链（等 P0 载荷协议）
                ├─> S1 门面接线 ──> 开 media 守卫（顺序不可反）
                └─> P2 opt-in
                      └─ 硬前置：stored_bytes 字段 + 配额 SQL + delete job
P3 签名收紧（可并行）        P4 presigned 直传（最后）
```

**两条铁律**：
1. **先接线后开守卫**（§2.6.3 第 4 条）：`assets.Decide` 未进组合根前开零容忍规则，会挡住不存在的入口。
2. **配额字段先于 opt-in**：不加 `stored_bytes`/`ingest_mode`，「默认不占配额」无法成立，P2 整体卡死。

---

## 6. 验收清单

- [ ] direct 分支：服务端 `stored_bytes=0`，descriptor `origin=direct`，响应无明文上游 URL
- [ ] store 分支：descriptor `origin=store`，字节存后端 resource/OSS **长期不限时间、`stored_bytes>0` 且计入用户配额**；UI 明示「已占空间」；复用现成存储/配额/删除能力包，无自造实现、无 buffer 态
- [ ] C 态：前端 IDB 被清 + 后端无兜底 → 显示「media 已被用户清理」，走 tombstone / `GenerationOutputAssetDeletedError`，不复活
- [ ] A→B 补传：开启同步后本地字节批量上传，配额不足只补放得下的、其余标失败
- [ ] B 关闭：停止新增、已同步字节保留占配额、显式删除才释放
- [ ] 架构守卫：绕过 `assets.Decide` / `primeResourceBlobCache` 即失败，baseline 只减不增
- [ ] 字段化真相源（R1–R4）为独立施工线，不阻塞本方案；长期收敛到同一「服务端留信息不留字节」原则

---

## 7. 边界声明

- §3 记录施工前的取证快照。本轮落地进度见 §8。
- 与 `browser-first-media-delivery-design.md` 的关系：设计取证保留；验收口径以本文 §1 为准，指针三态以本文 §2 为准；**原 §3.3 / §5 裁决 3 的 TTL 缓冲口径以本文 §1 为准（作废）**。
- 两道卡点中 CORS 行为需实际联调验证，文档不臆断；`Decide` 应探测/记录 ACAO，不可直取则直接走 store 分支。TTL 不再作为「卡点」——后端兜底是长期存储、占配额，不走临时缓冲。
- 后端兜底实现纪律：**消费或扩充现成能力包**（`storeResourceWithWriter` / `storage` / `upload_quota` / `resource_delete` / `assets.ResolveAccess` + 307），`Resource` 只加 `stored_bytes`/`ingest_mode` 字段；不新增并行的媒体存储服务或字节写路径。
- Wails 桌面壳不在范围；前端完全隐藏上游域名（DevTools 层）不作验收标准。

## 8. Wave 1 实施记录

- S0 命令 `cd backend && go run ./cmd/media-boundary-audit` 只读取源代码，输出摄取、缓存、同步、签名分发四类触点。前端 ESLint 冻结 `uploadResourceFile` 的 49 处及 `getResourceBlob` 的 12 处存量触点。
- `assets.Decide` 根据候选形态、上游鉴权、有效期和浏览器 CORS 探测结果分流。`MediaDescriptor` 使用 `direct`、`store`、`cleaned`。URL 交付封装 `sealed.iv` 和 `sealed.ciphertext`，均为无填充 base64url。AES-256-GCM 使用 96 位 IV、末尾认证标签和 AAD `bashart:media-descriptor:v1`。密文载荷含 `url`、Unix 毫秒 `expiresAt` 和随机 `nonce`。
- 平台本地或代理路径的浏览器签名绑定会话、资源、变体和用途，浏览器资源路由检查 Referer 与 Fetch Metadata。提供给模型的链接采用独立签名域。资源策略仅签发有到期机制的 CDN 或源站地址。仅配置公开 CDN 时，公网源站可签名便回退到源站，源站私有时分发拒绝。已经公开的 CDN 地址需要由存储配置管理员撤销。
- `MEDIA-W1-KEY`：浏览器 AES 解密原语已就绪，仍需接入专用交付密钥、非持久化字节交接与真实浏览器 CORS 验收。服务端设置加密密钥仅留在服务端。由 Wave 2/3 实现，验收须覆盖过期、跨会话和刷新丢失的路径。

## 9. Wave 2 实施记录

- 任务摘要使用 `previewMedia` 和 `previewPosterMedia`。任务详情过滤已知媒体结果字段内的外链与内联地址。手写图片协议把 URL 交给摄取决策和加密检查点，服务端保存走原有配额和资源链路。
- 组合根注入 `assets.MediaIngestor`。浏览器密钥端点按账号、任务和单个产物授权。媒体架构门禁在注入后启用，S0 触点基线只减不增。
- 首个可直取生产路径为浏览器显式声明协议支持、无项目或画布绑定的图片任务。签名和 CORS 不满足时回落长期存储。项目和画布绑定产物以及内联图片当前仍走持久资源路径。

## 10. Wave 3 实施记录

- 任务中心、工作台、电商和通知消费 `previewMedia`。共享解析器先读取服务端交付状态，再按状态读取云端副本或本机 Blob。持有任务描述符的消费者在缓存未命中且允许直取时获取单产物解密密钥，经无凭据请求下载上游字节。同步文档保留 `direct-media:` 引用并剥离临时地址和内联数据。
- `MEDIA-W3-CONSUMERS` 已将工作台、项目素材、下载、通用图片预览、全尺寸画布和原图重签接入副本发现。服务端按账号和产物保存清理终态，阻断重新取密钥、补传与素材物化。画布展示清理状态并忽略陈旧预览地址。Web 基线由 49 降到 41 处 `uploadResourceFile`，由 12 降到 4 处 `getResourceBlob`。真实供应商 CORS、跨设备展示与删除仍待手工验收。

## 11. Wave 4 实施记录

- Schema 119 增加 `stored_bytes` 和 `ingest_mode`，回填历史就绪对象。配额按账号内同一物理原件去重。补传复用上传预留和原件写入流程，镜像模式与资源状态一同落库。已同步副本长期占用配额，显式删除经引用守卫和现有删除队列。
- 任务同步接口按账号和任务查询实际画布与项目。开关优先级为单图、画布、项目。任务详情估算补传量、显示配额，按图片反馈成功或失败。打开详情时可在另一设备读取云端副本。关闭同步保留已有副本，删除副本后重新解析本地原件，交付已失效时展示清理状态。
- 已声明协议支持的普通画布图片可进入签名 URL 直取分支，新增 Azure Blob 只读 SAS URL 支持，沿用 HTTPS 和 CORS 决策。需要服务端结果回写的任务、其他媒体类型和内联图片仍走持久化路径。项目、画布同步开启时分页查找范围内的直取产物，并补传本机已有的缓存。P4 预签名直传保留为可选阶段。
- 上传预约提交在事务内使用候选资源记录，提交成功后才向调用方回填计费字节。预约不匹配或配额拒绝后，修正大小并重试会依据新输入重新计算。
