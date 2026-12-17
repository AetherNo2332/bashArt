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
