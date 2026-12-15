# `text/geminicache/contracts.go`

> 域：provider · 角色：Gemini 官方显式 Prompt Cache 的常量、端口与运行时壳 · 迁移判断：保留并重写（收敛导出面；W1 是否纳入待确认） · 代码量：约 84 行

## 1. 角色（承担什么）

`geminicache` 子包的契约文件：定义缓存身份与生命周期用到的全部常量/错误、上游缓存响应形状、持久化端口 `Store`、跨实例互斥端口 `Coordinator`、把上游 HTTP 与生成执行以闭包注入的 `Operations`，以及持有进程内按 key 锁表的 `Runtime` 与 `NewRuntime`。它属于“策略 + 端口 + 运行时装配”，不是协议翻译，也不是 HTTP 适配。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量：`OfficialInterface = "gemini-generate-content"`（仅此接口启用缓存）、`cacheTTL = "3600s"`、`formatVersion = "v2"`；超时 `createTimeout=3s`、`deleteTimeout=2s`、`lockTimeout=750ms`、`leaseTTL=10s`（`contracts.go:14-20`）。
- ✅ 错误：`ErrNotFound`（Store 未命中）、`ErrUnavailable`（依赖缺失）（`contracts.go:22-23`）。
- ✅ `Store` 三方法：`Find(ctx,user,key)`、`Upsert(ctx,row)`、`DeleteIfResourceMatches(ctx,user,key,resourceName)(bool,error)`；删除按 resourceName 做 CAS，避免晚到请求删掉同 key 的新缓存（`contracts.go:33-37`；语义在 `repository/cloud_agent.go:671-676`）。
- ✅ `Coordinator.AcquireWithWait(ctx,scope,limit,ttl)(release,error)`：分布式互斥端口，生产实现为 `platform.Coordinator`（有 Redis 用 ZSET，否则进程内 map）（`contracts.go:38-40`；`platform/coordination.go:157-196,271-294`）。
- ✅ `Config` 携带 `InterfaceType/APIKey/BaseURL/APIFormat/Model/ChannelID/Headers`；`APIKey` 与自定义头仅内存使用，不落库（`contracts.go:25-28`）。
- ✅ `Operations` 四闭包：`Create(ctx,raw)→CacheResponse{Name,ExpireTime}`、`Delete(ctx,name)`、`Execute(ctx,raw)→[]byte`、`Warn(phase,err)`；注释明确闭包捕获原始执行 Config，私密生成设置与回调不走 JSON 往返（`contracts.go:42-49`）。
- ✅ `Dependencies{Store,Coordinator}`；`NewRuntime` 对 typed-nil 用 `reflect` 校验：`Store` 缺失 → `ErrUnavailable`；`Coordinator` 为 nil 允许（只有进程内锁），非 nil 的 typed-nil 也拒绝（`contracts.go:50-84`）。
- ❓ `Coordinator` 可空把“是否多实例安全”变成装配者的隐性责任；生产 `composeGenerationExecution` 要求它非 nil（`generation_bootstrap.go:24`），但包本身不强制。
- ❓ `cacheTTL`/`formatVersion`/各超时全部硬编码，不按渠道或模型配置；是否进 `policysettings` 圣经未裁决。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/text_gemini.go:37-58` 构造 `Runtime`，把 `Execute` 注入 `provider/text` 的 `ExecuteCachedAgent`（`generation_text.go:31`、`generation_bootstrap.go:45-50`）；唯一生产调用方是 `text/task_declarative_agent.go:52`（仅非流式 Agent 路径）。
- 下游：`model.CloudAgentGeminiCache`、`outbound.OutboundHeader`（包级类型依赖）；`Store` 实现在 bootstrap 包装 `repository` 的 `cloud_agent_gemini_caches` 读写；`Coordinator` 实现在 `platform`。
- 跨域边：`provider/text → generation`（执行元数据、请求 kind、HTTPError）；`provider/text → platform`（租约）；`provider/text → model/repository`（缓存行）；`bootstrap → provider/text`（装配）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：端口窄（`Store` 3 方法、`Coordinator` 1 方法）、依赖由组合根注入、缓存失败降级为不缓存；`Operations` 用闭包捕获运行时配置以免 `APIKey` 进 JSON，是安全上正确的取舍。
- 反例：端口定义在 provider 子包却直接依赖旧 `model`/`outbound`，方向倒挂——provider 不该知道旧 GORM 行类型与出站头类型。
- 反例：根导出 12 个符号、2 个 interface，再加多方法 `Runtime`，超过绿地子包 G1 的预算（≤10 符号/≤1 interface）；`mu/locks` 是 package 内可变状态，实例化多份就失去同进程互斥。
- 反例：缓存作用域、失败退化、锁都不是类型上的必填契约，全靠调用者读注释与停止；绿地应把“必须注入的端口”放进构造签名，让缺失在编译期/启动期暴露。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text/internal/geminicache`（纯身份/生命周期，不 import DB/HTTP）+ `capability/provider/text` 一层执行装饰器；`Store` 由 `assembly` 注入实现，缓存表归 provider 迁移，不挂旧 `cloud_agent_*` 域。PR13 `greenfield/04-slice2-w1bc-spec.md` §1.3 的文本轴只列 chat-completion / openai-response / claude-api；若 W1 不含 Gemini Agent，本子包整体延后，不占 Batch 2A 验收。
- 必须改变：端口与身份类型由本子包定义，不 import 旧 `model`/`outbound`/`generation`；`Coordinator` 改为必需端口，或让无锁路径也靠 DB 唯一键 + CAS 保持最终正确；导出面收敛为 1 个 `New` + 少量 `Err*`。
- 最小测试点：`NewRuntime` 的 nil/typed-nil 依赖矩阵；`Store`/`Coordinator` 可被内存替身替换；子包不依赖 `database/sql`/`net/http` 即可编译。

## 6. 证据

- `backend/internal/provider/text/geminicache/contracts.go:14-23` — 常量与错误。
- `backend/internal/provider/text/geminicache/contracts.go:25-63` — Config/CacheResponse/端口/Operations/Runtime。
- `backend/internal/provider/text/geminicache/contracts.go:65-84` — typed-nil 校验与构造。
- `backend/internal/repository/cloud_agent.go:648-676` — 按 (user_id, cache_key) 读写与 resourceName CAS 删除。
- `backend/internal/platform/coordination.go:87-94,157-196,271-294` — Redis 必配策略、租约实现与退避。
- `backend/internal/provider/text/task_declarative_agent.go:52` — 唯一生产调用点。
