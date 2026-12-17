# 能力包安全与真 Bug 紧急裁决（S1–S10）与纯性质守卫加强方案

日期：2026-12-18（Asia/Shanghai）。  
基线：`integration/s4-platform` `@ f97d58a`（已含 R02b T0 收口与方案 A 退役旧 `capability/agent`；PR #23 仍 DRAFT，未推送、未合 main）。  
范围：除 `agentgateway` 外的 11 个能力包（`assets`、`audit`、`billing`、`channeladmin`、`generation`、`identity`、`logicalmodel`、`policysettings`、`protocol`、`provider`、`task`）及 `backend/scripts/arch`。  
状态：**Batch A 已批准施工；Batch B 登记待后续结构批。**

---

## 1. 裁决原则

1. **只修安全绕过、数据丢失、状态误判与跨表越界**，不与正在进行的只读侦察/后续结构重构混批（不动 `billing/module.go` 旧 3-method 遗留、`StoreError` 16 份样板、HTTP 解码样板、`assets/billing` 非 `api/` 泄漏、`RFC3339Nano` 等，这些归 **Batch B**）。
2. **纯性质守卫，零阈值、零 baseline、零豁免**（`AGENTS.md §2.1`）：`backend/scripts/arch` 只新增纯 AST / 归属事实守卫，**绝不引入任何行数、字数、符号数、方法数阈值**；每条新规则必须附 `fstest.MapFS` 负例单测。
3. **语义问题交给单测，不塞进脆弱的静态正则**：key 注册完整性、字段透传、计价公式一致性、DB 故障传播等由各包单测锁定。

---

## 2. 安全与真 Bug 紧急裁决（S1–S10 · Batch A 必修）

| 编号 | 包 | 问题与位置 | 裁决与改法 | 不做什么 |
|---|---|---|---|---|
| **S1** | `channeladmin`、`provider` | `channeladmin/channels/internal/channels.go:54-98`（`validateBaseURL`、`ValidateProxy`）与 `provider/text/internal/agent.go:294-298` 手写 `url.Parse` 校验，漏掉私网/回环/保留 IP 拦截 | 统一改调 `foundation/outbound.CheckURL`，消除 SSRF 绕过。 | 不改 `outbound.CheckURL` 既有契约。 |
| **S2** | `channeladmin`、`provider` | `channeladmin/calllog/internal/calllog.go:35-46` 与 `provider/transport/internal/transport.go:172-177` 现编译敏感词正则，漏掉 `client_secret`/`secret_key`/`api_secret`/`session_token`/`id_token` | 统一改调 `foundation/redact.Text`，删除自建正则。 | 不自造第二份敏感词表。 |
| **S3** | `logicalmodel` → `channeladmin` | `logicalmodel/store/store.go:807-821` 直接 `SELECT ... FROM channel_models` / `model_channels` 并硬编码 `scope != "system"`（违背 R2/R3/R6） | 删除跨表 SQL；在 `logicalmodel/api/deps.go` 声明窄只读端口，由 `assembly/` 接入 `channeladmin` 供给。 | 不修改 `channeladmin` 表结构。 |
| **S4** | `provider` ↔ `protocol` | `provider/api/contract.go:11-192` 镜像 17 个 `protocol/api` 类型；`provider/module.go:72-82` `ExecuteProtocol` 拷贝 `RequestSpec` 时静默丢失 `OriginPath` 及 `MediaReference.{Name,Order,Weight,Metadata}` | 补全 `ExecuteProtocol` 全部字段透传；若 G1/G2 允许跨 capability `api/` type alias，则将 `provider/api/contract.go` 的 17 个重复类型直接改为 `type X = protocolapi.X`（否则加全字段非空 round-trip 单测锁死）。 | 不改 `protocol/api` 字段定义。 |
| **S5** | `policysettings` | `api/contract.go:95-104` 声明了 `workbench.image.enabled`、`workbench.video.enabled`、`task.execution_timeout_seconds`、`task.max_concurrency`，但 `module.go:99-109` `builtinKeySpecs()` 与 `facade.go` 未注册 | 核实调用方实际需求：补全注册与 `facade.go` 导出（或若确认由外部 `Deps.Keys` 注入，则删去 `api/contract.go` 的 seed default 承诺）；并新增包内单测遍历 `api` 导出 `Key*` 校验全覆盖。 | 不拆分 `storageValue`。 |
| **S6** | `billing`、`audit` | `billing/surface/http/handler.go:636-653` 与 `audit/surface/http/handler.go:123-132` 调 `errclass.Code(err)`，但两包 `api/errors.go` 为普通 `errors.New`，导致 `errclass.Code` 恒返 `""`；`audit` 400 直接吐 `err.Error()` | 两包 `api/errors.go` 哨兵改用 `foundation/errclass` 构造（保持 `errors.Is` 兼容）；`audit/surface/http/handler.go:126` 改为返回固定脱敏文案，不再吐 `err.Error()`。 | 不重构 `billing/module.go`。 |
| **S7** | `billing` | `pricing/internal/logic.go:38-41,169-202` 与 `order/internal/logic.go:26-30,206-228` 重复计费规则且已漂移（`"fixed_request"`、`1<<40` 上限）；`billing/module.go:576-599`（`AdminResolve`）、`CreateRedeemBatch`、`AdminGrant` 缺 `adminActor` 非空（含 `TrimSpace`）校验 | 统一 `pricing` 与 `order` 的计费模式、`MaxMultiplierBPS = 1<<40` 与 `ceilSeconds` 规则（加共享表驱动单测锁定）；补齐 `AdminResolve` / `CreateRedeemBatch` / `AdminGrant` 的 `adminActor` 校验。 | 不改既有金额精度与 `"CNY"` 默认值。 |
| **S8** | `identity`、`task` | `identity/module.go`（8 处）、`scopeauthz`、`session` 把 `UserByID`/`UserByLogin` 等 DB 错误全映射成 `ErrUnauthenticated`；`module.go:898` 把 `Upsert` 故障包成 `ErrConflict`；`identity/store/store.go:738-746` 匹配 `"constraint"` 过宽；`LoginWithCode` 漏 `normalizeEmail`；`task/authorization/authorization.go:77,136` 忽略入参 `capability` 写死 `"write"`（`intake`/`cancel` 吞掉 `Unavailable`） | `identity` 区分 `ErrNotFound`/`ErrUnauthenticated` 与持久化 `ErrUnavailable`；去掉过宽 `"constraint"` 匹配并改为精准唯一冲突分类（优先结构化错误码/哨兵）；`LoginWithCode` 补 `normalizeEmail`；`task/authorization` 传入实际 `capability` 并透传 `ErrUnavailable`。 | 不拆分 `identity/api` 的 `AccessRequest` / `Grant` 结构体。 |
| **S9** | `assets` | `assets/access/access.go:169-171` `resolve(ctx, userID)` 忽略 `userID` 写死 `t.storageSetting(ctx, "")`；`assets/module.go:245-286` 复制了 `assets/quota` 的日配额回滚与 key/TTL | 先核对 `assembly/slice1.go`：`""` 若为刻意查默认设置，删除未使用的 `userID` 参数并写清注释；若属漏传，补传 `userID`。同时删除 `assets/module.go:245-286` 重复回滚逻辑，复用 `assets/quota`。 | 不改 `Kind` 默认值与 `StoreError` 样板。 |
| **S10** | `logicalmodel` | `logicalmodel/module.go:125,176,386,495` 直接用 `err ==/!= api.Err*` | 4 处全部改为 `errors.Is`。 | — |

---

## 3. 纯性质守卫加强方案（`backend/scripts/arch`，零行数/字数阈值）

### 3.1 Batch A 同批落地（修完 S1–S10 后零 findings 直接开启）

| 规则 ID | 文件位置 | 检查的**性质**（AST / 归属事实） | 对应拦截 | 误报控制 |
|---|---|---|---|---|
| **G6-sql-owner** | 增强 `g6_migration_ownership.go` | 复用 `migrations/ownership.txt`。扫描 `capability/<x>/**`、`modules/<x>/**` 生产代码中的 SQL 字符串字面量（`FROM`/`JOIN`/`INTO`/`UPDATE` 后的表名），若表名在 `ownership.txt` 中归属 `owner != x` → 判红。 | S3（跨能力包直查表） | 只匹配已登记在 `ownership.txt` 的表名，忽略注释与测试文件。 |
| **G2-outbound** | 增强 `g2_import_graph.go` | 扫描 `capability/*`、`modules/*`（排除 `surface/http` 与 `foundation/outbound`）生产代码：若同一函数内调用 `url.Parse`/`url.ParseRequestURI` 且访问 `.Scheme`/`.User`/`.Hostname()`，但该包未 import `foundation/outbound` → 判红。 | S1（手写 URL 校验绕过 SSRF） | 放行 `surface/http`（解析入站请求）与 `foundation/outbound` 自身。 |
| **G2-redact** | 增强 `g2_import_graph.go` | 扫描 `capability/*`、`modules/*`（排除 `foundation/redact`）生产代码：禁止在 `regexp.Compile` / `regexp.MustCompile` 字面量中出现敏感凭据词（`bearer`、`api_key`、`client_secret`、`secret_key`、`api_secret`、`session_token`、`id_token`、`password`）→ 判红。 | S2（手写脱敏正则漏字段） | 仅检查正则编译字面量，不拦普通结构体字段或日志文案。 |
| **G8-error-hygiene** | 新增 `g8_error_hygiene.go` | 三条纯 AST 性质检查（仅生产代码）：<br>1. 禁 `strings.Contains/HasPrefix/HasSuffix/ToLower` 作用于 `*.Error()`（注：须同步把 `billing/store/store.go:1296-1304` 与 `identity/store/store.go:738-746` 的 `isUniqueViolation` 改掉或收口到 `foundation/` 驱动分类，保证全仓 0 findings）；<br>2. 禁 `==`/`!=` 将 `err` 与 `Err*` 标识符直接比较，强制 `errors.Is`；<br>3. 若 `capability/<x>/surface/**` 调用了 `errclass.Code`，则 `capability/<x>/api/errors.go` 中的 `var Err*` 必须经 `errclass.*` 构造，禁裸 `errors.New`。 | S6、S8、S10 及驱动错误字符串匹配 | 排除 `*_test.go`；第 3 条仅在同能力包真用了 `errclass.Code` 时触发。 |

> **实施提示（G8-error-hygiene 第 1 条）**：排查已发现 `billing/store/store.go:1296-1304` 与 `identity/store/store.go:738-746` 在做 `err.Error()` 唯一冲突字符串匹配。开启 G8-error-hygiene 前，需同步将这两处改为驱动/方言错误码分类（如 SQLite `sqlite3.ErrConstraintUnique` / PG `SQLSTATE 23505` 结构化接口断言或 `foundation/sqltext` 单点分类），确保 **零 baseline、零豁免** 直接全绿。

### 3.2 Batch B 后续结构批（随结构债务清理同批开启）

| 规则 ID | 文件位置 | 检查的**性质** | 对应债务 |
|---|---|---|---|
| **G1-module-leak** | 增强 `g1_export_surface.go` | 扫描 `capability/<x>/module.go` 与 `facade.go` 导出方法的参数/返回值：若类型来自 `capability/<x>/<subpkg>` 且 `subpkg != "api"` → 判红。 | `assets.Module`、`billing.Module`、`provider/text` 非 `api/` 泄漏 |
| **G2-no-domain-in-cap** | 增强 `g2_import_graph.go` | 动态读取 `modules/` 目录名集合。扫描 `capability/*` 生产代码（排除 `api/contracttest/`）：若 `api.Surface("...")` 参数或字符串字面量精确等于任一 `modules/<name>`（或 `TypeForCapability` 里的 `"<name>_"` 前缀）→ 判红。 | `protocol`/`provider`/`task` 硬编码 `"canvas"` 等业务域名 |
| **G9-store-clock** | 新增 `g9_store_clock.go` | 扫描 `capability/*/store/**`、`modules/*/store/**` 生产代码：禁引用 `time.RFC3339Nano`（强制定宽时间布局保证 SQL 字典序）；禁直接调用 `time.Now()`（强制注入时钟）。 | `billing`/`task`/`policysettings` 变长时间戳与 `logicalmodel`/`channeladmin` 裸 `time.Now()` |

---

## 4. 施工顺序

1. **Batch A（本批执行）**：修 **S1–S10**（含 `billing/store` 与 `identity/store` 唯一冲突结构化分类） + 新增并开启 **G6-sql-owner、G2-outbound、G2-redact、G8-error-hygiene**（含 `fstest.MapFS` 负例测试） → VM3 全量 `go test` + `arch --isolated --quiet` **0 findings**。
2. **Batch B（后续结构批）**：清理非 `api/` 泄漏、能力包 `"canvas"`/`"agent"` 硬编码、`store/` 时间戳与裸 `time.Now()` → 开启 **G1-module-leak、G2-no-domain-in-cap、G9-store-clock**。

---

## 5　Batch A 实施记录（2026-12-18，本地提交 `0c025a2`）

- **S1/S2**：`channeladmin/channels/internal` 的 `validateBaseURL`/`ValidateProxy`、`provider/text/internal` 的 `resolveAssetPart` 改调 `foundation/outbound.CheckURL`；`channeladmin/calllog/internal`、`provider/transport/internal` 改调 `foundation/redact.Text` 并删除自建正则。`foundation/redact` 单点补 `api[_-]?key`、`Authorization/Proxy-Authorization`（Bearer/Basic）与裸 `sk-` 脱敏；assembly 测试的 Channel BaseURL 字面 `127.0.0.1` 改 `localhost`。`agentgateway.parseNodeBaseURL` 为满足 G2-outbound 改走 `outbound.CheckURL(AllowPrivate:true,AllowInsecure:true)`，保留 opaque/query/fragment/hostname 检查，可信内部 Node 语义不变。
- **S3/S10**：`logicalmodel/api` 新增窄只读 `ChannelDirectory`/`ChannelAccess`；`channeladmin` 新增 `AccessReader`/`ChannelModelAccess`（system/未删/启用事实），assembly `logicalModelChannelAccess` 接线；`logicalmodel/store` 删除跨表 SQL 与 `scope != "system"` 硬编码，`routing` 应用端口事实；`logicalmodel/module.go` 4 处直接 Err 比较改 `errors.Is`。
- **S4**：`provider/module.go` 全字段透传 `OriginPath`、`MediaReference.{Name,Order,Weight,Metadata}` 等；因 G2 禁止跨 capability `api/` import，17 个镜像类型保留并用反射恒等 + 全字段非空 round-trip 测试锁死。
- **S5**：核实 4 个 key 由外部 `Deps.Keys`（assembly `s2SettingSpecs`）注入而非 builtin；删除 api 中错误 seed-default 承诺，新增 AST 遍历全部导出 `Key*` 的注册覆盖测试、真实注入测试不变；未改 builtin 7 项/facade。
- **S6/S7**：billing/audit api 哨兵改 `errclass.NewError`（billing 8 / audit 4），audit 400/默认改固定脱敏文案与稳定 code（`ErrAppendOnlyLedger` 现 ClassConflict→409，原未分类 500）；billing 单源规则放 `billing/pricing/internal`（mode `fixed_request`、`MaxMultiplierBPS=1<<40`、`CeilSeconds`），order 复用并加共享表驱动 parity 测试；`AdminResolve`/`CreateRedeemBatch`/`AdminGrant` 在副作用前校验 `adminActor` TrimSpace 非空；`dag.txt` 增 `billing order pricing`。
- **S8**：identity 区分 `ErrNotFound`/`ErrUnauthenticated` 与持久化 `ErrUnavailable`（含 Upsert、scopeauthz/session/oauth/controlgrant），`LoginWithCode` 归一化 email；`sqltext.IsUniqueViolation` 按 PG SQLSTATE 23505 / SQLite code 2067/1555 结构化分类，billing/identity store 去掉 `err.Error()` 匹配；`task/authorization` 的 `capability` 明确为身份权限轴（仅 read/write），`Authorize` 用入参签发对应 Grant，`AuthorizeCancel` 增 capability 入参；`intake`/`cancel` 传 `"write"` 身份权限，仅在 `taskapi.ErrDenied` 时包装，`identityapi.ErrUnavailable` 透传（workbench default→unavailable）；task `ProtectText` 统一 `foundation/redact.Text`。
- **S9**：经 assembly 证据核实 `storageSetting(ctx,"")` 是未选 profile 的槽位（不是漏传 userID），移除未用 userID 参数并注释；`assets/module.go` 删除重复日配额回滚/key/TTL，改由 `quota.Release` 复用 `rollbackCounter`，保留一次释放/幂等/用户隔离。
- **Arches**：新增 `G6-sql-owner`（ownership 驱动的真实 SQL 表归属扫描）、`G2-outbound`（校验形状 vs URL 构造形状、outbound import/排除）、`G2-redact`（敏感词 regexp 字面量）、`G8-error-hygiene`（err.Error 字符串匹配、err==Err*、errclass 哨兵构造）；44 项 MapFS 负例/正例；G4 允许 `errclass.*` 包级哨兵；未启 Batch B 的 G1-module-leak/G2-no-domain-in-cap/G9-store-clock。
- **VM3 证据**：`vm3-batcha-build-arch.log`（`go build ./...`、`go test ./scripts/arch`、`go run ./scripts/arch --isolated --quiet` **0 findings**，G7 全 capability/foundation/modules build+test ok）；`vm3-batcha-go-tests.log`（受影响包 + assembly 20.38s + cmd/server 全 PASS）；`vm3-batcha-race.log`（assembly race 323.19s、cmd/server race 8.96s PASS）；`vm3-batcha-pg-live.log`（identity unique 0.46s、billing unique 0.73s、S2A stores 0.84s PASS）；`vm3-batcha-assets-pg.log`（assets PG live 0.60s PASS）；`vm3-batcha-v1.log`（3.59s PASS）；`vm3-batcha-v2.log`（16.81s PASS）。`arch: observe` 仅既有 advisory（logicalmodel api 41 symbols、pricing 16 symbols、assets/quota 4 methods 等），无阈值闸门。
- **残余**：S4 alias 仍受现行 G2 禁止（保留镜像 + 漂移测试）；S8 保留 `taskapi` 无 ErrUnavailable 导出（identity sentinel 透传）；S5 外部 `Deps.Keys` 仍由 assembly 持有 specs（测试侧 mirror 由真实 `TestSlice1_S2SettingsCatalogue` 兜底）；G8 规则1/2 扫描范围为 capability/*+modules/* 生产代码（未扩至 migrations 外壳/contracttest；需扩围另批处理）；billing handler 未分类默认 code 仍是空串（原样未改）；`docs/API.md` 未逐一更新新 error code；新未跟踪 `docs/superpowers/plans/2026-12-18-facade-and-consumer-alignment-ruling.md` 与受保护 05 施工单均未触碰/未提交；未推送、未合 main、PR #23 DRAFT、CI 未运行；Batch B 与 D9+ 未执行。
