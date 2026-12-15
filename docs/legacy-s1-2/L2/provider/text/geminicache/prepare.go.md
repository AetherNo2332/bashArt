# `text/geminicache/prepare.go`

> 域：provider · 角色：缓存资格判定 + 准备编排（快路径/加锁重建/改写请求） · 迁移判断：保留并重写 · 代码量：约 111 行

## 1. 角色（承担什么）

`Prepare` 决定“这次 Gemini Agent 请求能否、是否用缓存”：先走资格门（接口/请求体/稳定前缀/token 门槛/执行元数据里的用户），再走无锁快路径查可用行；未命中才在 750ms 锁内 `getOrCreate`，最后把请求体改写成 `cachedContent` 形式返回。`cacheIdentityFor` 是共享的资格/身份计算，`Invalidate` 也用它。

## 2. 业务逻辑（可验证的事实）

- ✅ 资格门顺序（`prepare.go:18-38`）：`InterfaceType != "gemini-generate-content"` → 不合格；`w.body == nil` → 错误“Gemini Agent 请求体必须是 JSON 对象”；无稳定前缀 → 不合格；`estimateGeminiCacheTokens < geminiAgentCacheMinimumTokens(config.Model)` → 跳过；`generation.ExecutionFromContext(ctx)` 缺失或 `UserID` 为空 → 跳过；最后用 `geminiAgentCacheKey` 得 key（错误则返回 err）。
- ✅ `Prepare` 主流程（`prepare.go:42-85`）：复制 raw；非官方接口 → `(original,false,nil)`；`decodeRequest` 失败 → `(original,false,err)`；身份错误/不合格 → `(original,false,err)`；`s==nil || ops.Create==nil || ops.Delete==nil` → `(original,false,ErrUnavailable)`；**非 force** 时 `usableName`（读失败 → err；命中 → `w.cached(name)` 并返回 `(out, err==nil, err)`）。
- ✅ 未命中/force：`lockCtx` 750ms → `acquire(lockCtx, identity.key)`；失败 → `warn(ops,"lock_unavailable",nil)` 并 `(original,false,nil)`（降级为无缓存）；成功 → `getOrCreate`（失败 `(original,false,err)`）→ `w.cached(name)`（失败 `(original,false,err)`）→ `(out,true,nil)`。
- ✅ `force` 语义（`prepare.go:40-41,58-67,76`）：只跳过“无锁快路径”；仍会拿锁并走 `getOrCreate`，而后者第一步就检查 `geminiCacheUsable`——所以**force 不会替换仍然可用的缓存**，只在行不可用/不存在时重建。测试 `TestPrepareForcedRecheckPreservesFreshCacheAndRawIntegers` 断言 force 后 `creates==1 && deletes==0`（`runtime_test.go:96-101`）。
- ✅ 不修改调用方入参：`original := append(json.RawMessage(nil), raw...)`，`decodeRequest` 生成新 map；测试断言原始 raw 与原始 spec 不变（`runtime_test.go:90-92`、`step16_text_gemini_test.go:154-156`）。
- ✅ 辅助：`warn` 仅在 `ops.Warn != nil` 时回调；`lookup` 把 `ErrNotFound` 归一成 `(nil,nil)`，其它错误包裹“读取 Gemini 缓存失败：%w”；`usableName` 仅返回可用行的 `ResourceName`（`prepare.go:86-110`）。
- ❓ `ops.Create/Delete` 的 nil 检查在快路径之前：即使库里有可用缓存，只要 `Delete` 回调缺失也会返回 `ErrUnavailable`、放弃命中（`prepare.go:55-57` 先于 `58-66`）。生产两条都注入，但契约上可更合理：只读命中不需要 Create/Delete。
- ❓ 资格门“静默跳过”的场景（非官方接口、无稳定前缀、token 不足、无 userID）无任何 reason/告警；线上若 userID 没进 context，缓存会无声退化为永不命中。
- ❓ 用户身份来自 `generation.ExecutionFromContext`（`prepare.go:32-37`），是隐式上下文输入；同一请求换调用入口就可能丢失 userID，key 也随之变化/失效。

## 3. 连接（谁用它 / 它用什么）

- 上游：`execute.go:71`（首次准备）与 `execute.go:85`（404 后强制准备）；`runtime_test.go`、`step16_text_gemini_test.go:139,162` 直接调用。
- 下游：`cacheIdentityFor`（`execute.go:38` 的 `Invalidate` 复用）；`wire.go` 的 `decodeRequest`/`w.cached`；`create.go` 的 `getOrCreate`/`usableName`；`lock.go` 的 `acquire`；`generation.ExecutionFromContext`。
- 跨域边：`provider/text → generation`（执行元数据取 userID）；`provider/text → protocol`（隐式：raw 是 `protocol.RequestSpec` 的 JSON，由 bootstrap 序列化）；无直接 HTTP/DB 调用（都经端口）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：资格门宁严勿松（门槛/前缀/用户缺一不缓存，避免让上游因缓存过小而整单失败）；无锁快路径 + 锁内重建；miss/不可用/无缓存三种降级都返回原请求而非报错；不改调用方请求；`force` 时在锁内复检避免把别人刚重建的新缓存删掉。
- 反例：`force` 的命名与真实语义相反——它不能强制重建；`execute` 的 404 自愈依赖它，于是出现“重建仍复用旧名”的缺陷（详见 `execute.go` 🛠️）。绿地应把“命中快路径/锁内复检/404 强制新建”拆成三种显式意图。
- 反例：资格判断与“为什么跳过”被丢弃；`cacheIdentityFor` 既做校验又做身份，返回三值 `(id, eligible, err)`，调用方难以区分“不适用”与“出错”。
- 反例：把 `generation.ExecutionFromContext` 作为 userID 唯一来源，使 provider 的缓存键正确性取决于调用链是否记得塞上下文；`missing user` 不告警，故障静默。
- 反例：依赖注入用函数袋 `Operations`；只读命中仍要求写/删回调存在；`ErrUnavailable` 与降级 `false,nil` 混用，排障成本高。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/internal/geminicache` 的纯资格函数 + 准备编排；userID 等执行范围由调用方显式传入 `Scope`（不读 context）；`Store`/`Lease`/`Fetch` 由 `assembly` 注入；密码学与常量见 `identity`。
- 必须改变：返回 typed outcome（`MissReason`/`Used`/`Created`）；404 自愈路径提供“强制新建”独立入口（跳过 usable 复用，但仍锁内复检防误删）；只读命中不要求写依赖；无 userID 等跳过要可观测（计数/日志）。
- 最小测试点：资格门逐条（接口、body 非对象/null、无 stable、token 边界、无 userID）；非 force 命中不再加锁；锁超时返回 `(original,false,nil)`；`force` 不替换新鲜行；`ops.Create/Delete` 缺失时命中行为；调用方 raw 不被修改。

## 6. 证据

- `backend/internal/provider/text/geminicache/prepare.go:18-38` — `cacheIdentityFor` 的五道资格门。
- `backend/internal/provider/text/geminicache/prepare.go:40-85` — `Prepare` 快路径、锁、force 与返回约定。
- `backend/internal/provider/text/geminicache/prepare.go:86-110` — warn/lookup/usableName。
- `backend/internal/provider/text/geminicache/runtime_test.go:76-105` — 不修改原请求、force 保留新鲜缓存、锁不泄漏。
- `backend/internal/provider/text/geminicache/execute.go:38,71,85` — `cacheIdentityFor`、首次与重建调用点。
