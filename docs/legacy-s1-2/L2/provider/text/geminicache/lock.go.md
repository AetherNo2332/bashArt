# `text/geminicache/lock.go`

> 域：provider · 角色：按缓存键的两层互斥（进程内 channel 锁 + 可选分布式租约） · 迁移判断：保留并重写（结构重写为跨实例安全） · 代码量：约 55 行

## 1. 角色（承担什么）

`acquire(ctx,key)` 为同一个缓存键串行化“重建/失效”临界区：先取进程内 per-key 令牌（引用计数、空闲即删），再在注入 `Coordinator` 非空时取分布式租约；返回幂等 `release`；等锁超时/被取消/协调失败都返回 `false`，由调用方决定降级还是跳过。

## 2. 业务逻辑（可验证的事实）

- ✅ 进程内锁（`lock.go:13-24,48-55`）：`Runtime.mu` 保护 `locks[key]`；懒建 `keyLock{token: cap-1 chan}` 并预置令牌；`refs++` 后解锁；`select` 等 token 或 `ctx.Done()`。等锁期间一直持有 ref，取消时 `releaseRef`。
- ✅ 释放（`lock.go:34-41`）：`sync.Once` 包裹；先 `distributedRelease()`，再 `localRelease()`（还令牌 + `releaseRef`）；`releaseRef` 在 `refs<=0` 且 map 项仍是自己时删除，防空闲锁泄漏（测试断言 `len(r.locks)==0`，`runtime_test.go:102-104,152-156`）。
- ✅ 分布式层（`lock.go:26-33`）：仅当 `s.coordinator != nil`，以 scope `"gemini-agent-cache:"+key`、`limit=1`、`ttl=10s` 调 `AcquireWithWait`；返回 err 或 nil release 时先 `localRelease()` 再 `return false`。
- ✅ 调用方 ctx 是 750ms 超时（`prepare.go:68-70`、`execute.go:45-47`）；旧 `Coordinator` 的 `AcquireWithWait` 指数退避（基准 200ms→上限 2s、带随机抖动；`platform/coordination.go:271-294`），所以 750ms 内通常只有 2–3 次机会。等不到锁：`Prepare` 告警 `lock_unavailable` 后走无缓存请求（`prepare.go:71-74`）；`Invalidate` 静默返回 nil（`execute.go:47-50`）。
- ✅ 分布式实现事实：`platform.NewCoordinator` 读 `REDIS_URL`；为空时退化为进程内 `localSlots`，且 **postgres 方言下直接报错要求配置 Redis**（`platform/coordination.go:87-95`）；有 Redis 时租约落 `canvas:slots:gemini-agent-cache:<key>` 的 ZSET，TTL 10s（`platform/coordination.go:157-196`）。
- ❓ **锁是进程内还是跨实例**：两层都有；但 `Coordinator` 在 `geminicache` 契约里可空（`contracts.go:38-40,80-82`），只有装配者传入真实 Redis 实现才跨实例；本地 map 只保证同进程、且要求 `Runtime` 是单例（`bootstrap` 在生产 `composeGenerationExecution` 只建一次，`generation_bootstrap.go:45-50`）。
- ❓ 租约 **10s 固定、不续期**；而一次临界区含 `createTimeout=3s` + `deleteTimeout=2s` + 多次 DB 读写，慢库/慢网络下可能超过 10s。租约过期后第二个实例可进入，导致重复创建；`Upsert` 覆盖写可能丢引用（见 `create.go`）。
- ❓ `acquire` 把 nil runtime/空 key/锁超时/ctx 取消/Redis 失败全部压成 `false`，调用方无法区分“正常竞争”与“协调器故障”；`warn("lock_unavailable", nil)` 没有原因。

## 3. 连接（谁用它 / 它用什么）

- 上游：`prepare.go:68-75`（`Prepare` 重建临界区）与 `execute.go:45-51`（`Invalidate`）。
- 下游：`Runtime.mu/locks`（`contracts.go:54-63`）；`Coordinator.AcquireWithWait` 注入实现 `platform.Coordinator`（经 `svc.PlatformCoordinator()`，`generation_bootstrap.go:45`、`text_gemini.go:37-41`）；context。
- 跨域边：`provider/text → platform`（借用平台的并发租约设施，键前缀 `gemini-agent-cache:`）；这正是“provider 子包引入共享协调设施”的耦合点。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：per-key 而非全局锁，不同缓存身份可并行；本地令牌先拿、远端租约后拿的获取顺序避免“拿着分布式租约本地排队”；`sync.Once` 幂等释放；空闲锁自清理；租约带 TTL 防实例崩溃永久占槽——这些都是正确的并发形态。
- 反例：把正确性押在可选、无续期、10s 的租约上；真正兜底的是 DB 的 `(user_id, cache_key)` 唯一键与 `resourceName` CAS 删除，而不是锁。绿地应明确“锁只为减少重复上游调用，正确性由存储层条件写保证”。
- 反例：进程内 `map[key]*keyLock` 是 package 内可变状态；若 Runtime 被多处构造（测试、未来按请求构造）互斥立刻失效。G4 要求无全局可变态，应把进程内 singleflight 做在单例子包内部或直接用存储层条件写。
- 反例：把平台租约接口直接塞进 provider 子包契约，导致 provider 知道 `platform.Coordinator` 的 `AcquireWithWait` 形状（limit/ttl 语义）；绿地应定义窄 `Lease` 端口（如 `TryLock(ctx,key) (release, bool)`），`assembly` 用 Redis/PG advisory lock 实现。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/internal/geminicache` 内的进程内 singleflight（保留）；跨实例互斥经 `api`/`Deps` 注入窄 `Lease` 端口，由 `assembly` 用 Redis（带续期或短临界区）或 Postgres advisory lock 实现；不允许为零成本把 `platform` 类型搬进 provider。
- 必须改变：让**无锁也正确**——DB 唯一键 + 条件更新/删除；租约有续期或只包住 3s 创建；`acquire` 返回错误类别（taken/timeout/unavailable）供降级与观测；多实例不依赖 `Runtime` 单例。
- 最小测试点：取消等待者 `releaseRef` 正确；重复 release 只释放一次分布式租约；空闲锁不泄漏；两 Runtime 实例共享 store 并发建同键只产生一个有效行；租约过期后旧请求 CAS 删除不误删新缓存；锁失败时 `Prepare` 走无缓存、`Invalidate` 不重试同名单（配合 `execute` 修复）。

## 6. 证据

- `backend/internal/provider/text/geminicache/lock.go:9-47` — 本地令牌、引用计数、分布式租约获取与幂等释放。
- `backend/internal/provider/text/geminicache/lock.go:48-55` — 空闲锁回收。
- `backend/internal/provider/text/geminicache/runtime_test.go:135-157` — 取消等待、重复 release、锁表清空断言。
- `backend/internal/platform/coordination.go:87-95,157-196,271-294` — Redis 必配、租约 ZSET 与轮询退避。
- `backend/cmd/server/bootstrap/generation_bootstrap.go:45-50`、`text_gemini.go:37-41` — 生产装配与 `svc.PlatformCoordinator()` 注入。
