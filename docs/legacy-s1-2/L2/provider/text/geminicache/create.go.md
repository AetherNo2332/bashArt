# `text/geminicache/create.go`

> 域：provider · 角色：缓存记录的“取或建”与远端清理（CAS 生命周期） · 迁移判断：保留并重写 · 代码量：约 81 行

## 1. 角色（承担什么）

在持锁状态下完成一次缓存物化：先读本地记录，可用则复用 `ResourceName`；不可用则 best-effort 删除旧远端资源、按 resourceName 做 CAS 删行，再 `POST /cachedContents` 新建并 `Upsert` 落库。同时提供 `deleteRemote`（2s 超时、失败只告警）供失效与回滚共用。

## 2. 业务逻辑（可验证的事实）

- ✅ `getOrCreate`（`create.go:13-40`）：锁内先 `lookup`；`geminiCacheUsable` 为真直接复用；否则**再 lookup 一次**（清理前复读，防删掉别的请求刚重建的新缓存）。记录存在时：先 `deleteRemote`（失败仅 warn），再 `DeleteIfResourceMatches(user,key,oldResource)`（错误包裹“清理过期 Gemini 缓存记录失败”）；CAS 返回 false 时再 lookup，最新可用则复用它，否则继续 `create`。
- ✅ `create` 上游请求体固定为 `{"model":"models/<canonical>","ttl":"3600s"}`，再把 `stable` 的 `systemInstruction`/`tools`/`toolConfig` 平铺进去；用 `WithExecutionRequestKind(ctx,"cache-create")` + 3s 超时（`create.go:41-52`）。
- ✅ 响应校验（`create.go:56-64`）：`Name` trim 后必须过 `ValidateResourceName`（`cachedContents/` 前缀 + 后缀字符白名单）；`ExpireTime` 必须 RFC3339；任一非法 → 先 best-effort 远端删除再报错。
- ✅ 落库行（`create.go:65-69`）：`ID="gcache_"+id.key`、`UserID`、`CacheKey`、`BaseURL`（去尾 `/`）、`Model`（canonical）、`CredentialHash`、`ResourceName`、`ExpireTime`；`Upsert` 失败 → best-effort 远端删除后报错。**不落系统提示/工具正文，也不落 APIKey**（对照 `model/cloud_agent_gemini_cache.go:5-19`）。
- ✅ `deleteRemote`（`create.go:72-81`）：空名跳过；`cache-delete` kind + 2s 超时；错误只经 `warn(ops,"remote_cleanup",err)` 记录，不阻断主流程。
- ❓ 两个孤儿窗口：`ops.Create` 成功与 `Upsert` 之间进程崩溃，或清理/回滚删除失败，都会留下上游 `cachedContents` 资源直到 3600s 到期；本包没有回收/巡检任务。
- ❓ `Upsert` 是 `(user_id, cache_key)` 覆盖写（`repository/cloud_agent.go:658-665`），只有删除是 CAS；10s 租约过期出现两个创建者时，后写覆盖行，先写的远端资源失引用，只能等 TTL。
- ❓ 错误分层：`Find`/`Upsert` 失败会抛出；远端删除与清理告警只 warn。语义是“读与写入库失败阻断本次缓存，清理失败放行”，需在绿地保持并在文档写清。

## 3. 连接（谁用它 / 它用什么）

- 上游：同包 `prepare.go:76` 的 `getOrCreate`；`execute.go:85` 的 force prepare 间接触发。
- 下游：`Operations.Create/Delete/Warn`（bootstrap `text_gemini.go:61-82` 用 `transport.Client` 直连 `POST /cachedContents`、`DELETE /{name}`）；`Store.Upsert/DeleteIfResourceMatches`；`generation.WithExecutionRequestKind`；`ValidateResourceName`、`canonicalGeminiModelName`、`warn`。
- 跨域边：`provider/text → generation`（请求 kind）；`bootstrap → provider/text`（缓存管理 HTTP 绕过 `generation` 引擎的渠道槽位/调用日志——`step16_text_gemini_test.go:230-245` 断言槽位只计模型请求一次、观测里只有 `cache-create` 与 `create`）。
- 生命周期：缓存行的“写”只在这里发生（prepare 只读），是 geminicache 唯一创建上游资源的入口。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：CAS 删除 + 复读后复用 + 删除失败降级 + 远端 TTL 兜底，是处理外部缓存最终一致的成熟写法；把“读/写失败报错、清理失败告警”分开，符合“缓存只是优化”的定位。
- 反例：持锁后仍连续 `Find` 两次，第二次只在无协调者或租约过期时有意义；这段并发意图只靠注释，重写时极易被删成一次 miss。
- 反例：`create` 与 `Upsert` 不原子，崩溃/租约过期产生孤立远端资源；`Upsert` 覆盖写而非 CAS，多实例无锁时同 key 竞争会丢引用。
- 反例：缓存管理 HTTP 走 bootstrap 直接 `transport.Client.Do`，不经过渠道并发槽、熔断、调用日志与计费观测；缓存创建/删除的成本与失败在旧系统不可见。
- 反例：TTL、超时、资源名规则硬编码；调 TTL 或换模型需改代码发版，运维无法按渠道限额。

## 5. 绿地重写落点（What if rewriting）

- 落点：同 `contracts`——纯生命周期放 `capability/provider/text/internal/geminicache`，`Store` 由 `assembly` 注入；缓存表归 provider 迁移，`(user_id, cache_key)` 唯一并保存 `resource_name/base_url/model/credential_hash/expire_time`。W1 若不含 Gemini Agent 则整体延后。
- 必须改变：写入改为两阶段（先落待绑定意图，再绑定 resource）或对 `(user_id, cache_key, resource_name)` 做条件写，消灭覆盖写与孤儿；远端缓存调用经中性 `Fetch` 端口并纳入调用观测（或显式记为不计费管理调用）。
- 最小测试点：过期行重建时远端删除失败仍能新建；CAS 落败且最新可用时复用最新；create 返回非法名/非法 `expireTime` 触发远端删除；`Upsert` 失败回滚远端；两个 Runtime 实例并发只创建一次（无协调者时以 DB 唯一键/CAS 兜底）。

## 6. 证据

- `backend/internal/provider/text/geminicache/create.go:13-40` — 复用、复读、远端删除、CAS 与重建分支。
- `backend/internal/provider/text/geminicache/create.go:41-71` — 创建请求体、响应校验、落库字段与回滚。
- `backend/internal/provider/text/geminicache/create.go:72-81` — 远端清理与 2s 超时。
- `backend/cmd/server/bootstrap/text_gemini.go:61-82` — `Create/Delete` 的实际 HTTP 形态（`/cachedContents`、`/{name}`）。
- `backend/cmd/server/bootstrap/step16_text_gemini_test.go:230-245` — 缓存管理不计渠道槽位、观测到 `cache-create`。
- `backend/internal/repository/cloud_agent.go:657-676` — Upsert 覆盖写与按 resourceName 的 CAS 删除。
