# provider · Gemini Prompt Cache（geminicache）补漏笔记

> 范围：`backend/internal/provider/text/geminicache/{contracts,create,execute,identity,lock,prepare,wire}.go`（7 文件，约 587 物理行）｜基线 pr10@1b8377ae5｜圣经审计：PR13 `greenfield/` 与 `distilled/` 全文无 `geminicache`/`CachedContent` 命中 → 无锁定裁决，按 ✅ 候选 + ❓ 范围处理｜供 `L1/provider.md` 合成。
> L2 七篇：`L2/provider/text/geminicache/{contracts,create,execute,identity,lock,prepare,wire}.go.md`（本目录相对 `../L2/...`）。

## 业务摘要

- **是什么**：Gemini **官方显式 Prompt Cache**（`cachedContents`）的按用户资源管理器 + 执行装饰器。目的：把 Agent 请求里反复出现的稳定前缀放到上游缓存，降低延迟/成本；不是响应缓存、不缓存模型输出。
- **触发**：仅 `InterfaceType == "gemini-generate-content"` 且非流式的声明式 Agent 路径：`task_declarative_agent.go:52` 调 `Host.ExecuteCachedAgent`；流式在 `task_declarative_agent.go:41-43` 提前返回，不走缓存；bootstrap 在 `generation_bootstrap.go:45-50` / `text_gemini.go:45-58` 装配。
- **缓存什么**：只缓存 `systemInstruction`、`tools`、`toolConfig` 三字段（`identity.go:20-37`）；`contents`/`generationConfig` 不缓存、每次照发；准备时把这三个字段从 body 删除并写 `cachedContent: <resourceName>`（`wire.go:36-47`）。
- **作用域（键）**：`sha256(JSON{formatVersion:"v2", userID, credentialHash:sha256(APIKey), channelID, model, baseURL, apiFormat, headers(规范化排序), stable})`，64 hex（`identity.go:39-67`）。即**按用户 × 凭据 × 渠道 × 模型 × BaseURL × APIFormat × 自定义头 × 稳定前缀**缓存；`contents`/`temperature`/taskID 不入键；不同用户/不同 Key 永不共享。
- **TTL**：创建时 `ttl:"3600s"`（`contracts.go:15`、`create.go:42`）；本地可用要求 `expireTime > now+30s`（`identity.go:16-18`）；不续期、无巡检、无主动回收；过期后按需“删旧建新”。
- **资格门**（`prepare.go:18-38`）：官方接口 → body 为 JSON 对象 → 有稳定前缀 → 估算 token ≥ 门槛 → 执行上下文含非空 `UserID`。门槛：模型名含 `gemini-2.5` 为 2048，否则 4096（`identity.go:69-78`）；估算 `(len(stable JSON)+3)/4`（`identity.go:80-82`），非真 tokenizer。
- **生命周期**：`Prepare` 无锁查行命中即用；未命中→750ms 内取锁→`getOrCreate`：复读→仍不可用则 best-effort 删远端→按 `resourceName` CAS 删行→显式创建→`Upsert`；`Execute` 正常 1 次上游生成。
- **并发**：两层——进程内 per-key channel 锁 + 可选分布式租约（`AcquireWithWait(ctx,"gemini-agent-cache:"+key,1,10s)`，Redis ZSET 或本地 map；Postgres 多实例强制 `REDIS_URL`，`platform/coordination.go:87-95`；`lock.go:22-46`）。10s 租约不续期；真正兜底是 DB `(user_id, cache_key)` 唯一键与 `resourceName` CAS 删除，`Upsert` 是覆盖写。
- **失败语义**：缓存是优化，prepare 错误/锁超时→`warn` 后用原始无缓存请求（`execute.go:71-76`、`prepare.go:70-74`）；远端删除失败仅 warn（`create.go:72-81`）；仅当“官方接口 + 确实用了缓存 + 404 精确指向该 `cachedContents` 资源”才失效并**最多重试 1 次**（`execute.go:11-31,79-91`）。
- **凭据/隐私**：`APIKey` 不落库，只有无盐 `sha256(APIKey)` 的 `CredentialHash` 落库；自定义头不落库但参与 key；提示/工具正文不落库；上游远端资源在用户自己凭据下；`cachedContents/` 资源名白名单防 DELETE 路径注入（`identity.go:89-105`）。
- **存储**：`cloud_agent_gemini_caches`（`user_id+cache_key` 唯一、`resource_name`、`expire_time` 等；`model/cloud_agent_gemini_cache.go:8-19`）；v36 曾误把 `cache_key` 设全局唯一，v37 才改成 `(user_id, cache_key)`（`database/migrations.go:380-392`）——作用域教训。

## 关键不变量（坐标）

1. 键维度与公式：`identity.go:39-67`；`credentialHash` 入键防跨凭据复用（`cloud_agent_gemini_cache.go:5-7`）。
2. 只缓存三字段 + 重写请求：`identity.go:20-37`、`wire.go:36-47`；非 body 字段与 >2^53 整数保真：`wire.go:11-35`、`runtime_test.go:49-54,86-104`。
3. TTL 3600s / 30s 余量：`contracts.go:15`、`identity.go:16-18`。
4. token 门槛 2048/4096 + 粗估：`identity.go:69-82`；未知模型宁跳过（注释 70-72）。
5. 资格门（接口/对象/前缀/门槛/userID）：`prepare.go:18-38`。
6. 锁：本地 + 分布式、limit=1、TTL=10s、等 750ms、无续期：`lock.go:9-47`、`contracts.go:19-20`。
7. 双读 + CAS 删 + 复读复用：`create.go:13-40`；CAS SQL：`repository/cloud_agent.go:671-676`；Upsert 覆盖写：`657-665`。
8. 404 分类器四条件 + 恰好一次重试：`execute.go:11-31,79-91`、`runtime_test.go:159-172`。
9. 失效保护：`expected` 不匹配不删、锁失败静默：`execute.go:47-58`；资源名白名单：`identity.go:89-105`、`identity_test.go:9-29`。
10. 降级：`Prepare` 错→原请求、锁超时→无缓存、清理失败→warn：`execute.go:71-89`、`prepare.go:70-74`、`create.go:72-81`。
11. CAS 语义的旧实现证据与集成测试：`step16_text_gemini_test.go:27-182`（建一次、复用、删三字段、不污染原 spec、缓存管理不计渠道槽位）。

## 反例（旧架构病灶，逐条有据）

1. **职责错位**：一个有 DB 行、外部资源生命周期、分布式锁的状态机塞进 `provider/text` 纯协议子包；直接 import `model`/`outbound`/`generation`（`contracts.go:10-11`、`identity.go:12-13`、`prepare.go:9`），把“协议翻译层”变成资源管理器。
2. **导出面超 G1**：根目录 12 个导出符号、2 个 interface、多方法 `Runtime`（`contracts.go` 全文件），超出子包根 ≤10 符号/≤1 interface 的预算；进程内 `locks` map 是包内可变状态，多实例化即失效。
3. **隐式上下文依赖**：userID 取 `generation.ExecutionFromContext`（`prepare.go:32-37`）；缺失时静默不缓存，无 reason/告警；provider 因此反向依赖 generation 的执行上下文类型。
4. **隐式 JSON 形状契约**：`wire.go` 用字符串 key 猜 `protocol.RequestSpec` 的 `body`，不 import 类型也不校验；协议字段调整会静默失效；body 重序列化会重排键/HTML 转义。
5. **锁不保证正确**：`Coordinator` 可空（`contracts.go:80-82`）；10s 租约不续期而临界区最坏 3s+2s+多次 DB；`Upsert` 覆盖写非 CAS；崩溃/租约过期/清理/Upsert 失败会留远端孤儿（TTL 1h 兜底）与丢引用（`create.go:41-70`、`lock.go:26-33`）。
6. **404 自愈缺陷**：`force=true` 只跳过快路径，`getOrCreate` 仍复用“可用”旧行（`execute.go:82-91` + `prepare.go:58-76` + `create.go:14-20`）；若 `Invalidate` 取锁失败静默返回 nil（`execute.go:47-50`）或 DB 删除失败，则唯一重试仍带同一失效资源名→必然再 404。`Invalidate` 用 nil 混淆“无需处理/没取到锁/已被替换”。
7. **观测与成本盲区**：缓存管理 HTTP 在 bootstrap 直连 `transport.Client.Do`（`text_gemini.go:97-114`），绕过渠道并发槽/熔断/调用日志/计费——`step16_text_gemini_test.go:230-245` 明确槽位只计 1 次；`Warn` 可选且无指标、无命中/创建/自愈计数。
8. **硬编码与表增长**：TTL、30s 余量、2048/4096、`formatVersion`、3s/2s/750ms/10s 全在常量；换 Key/模型/渠道/头/版本后旧行永久留表，无按 `expire_time` 清理；自定义头若含每次变化的请求 ID，命中率会归零。
9. **凭据暴露面**：落库 `sha256(APIKey)` 无盐可离线校验；`credentialHash` 与缓存键需要明确 HMAC/服务器密钥策略（`identity.go:40,84-87`、`model/cloud_agent_gemini_cache.go:14`）。
10. **分类器边界**：404 body 非 JSON 时 `json.Unmarshal` 失败后 payload 为空，只要正文含资源名就判 true（`execute.go:27-30`）——可能误把网关 404 当缓存缺失。
11. **只读命中仍强制写依赖**：`Prepare` 先检查 `ops.Create/Delete==nil` 再查可用行（`prepare.go:55-66`），有可用缓存也无谓降级；`force` 的名称与语义相反（`prepare.go:40-41`）。

## 绿地落点（若重写）

- **范围判断**：PR13 `greenfield/04-slice2-w1bc-spec.md` §1.3 文本轴只列 `chat-completion`/`openai-response`/`claude-api`，未列 Gemini `generateContent`；本子包**不是 Batch 2A 验收项**。若 W1 不含 Gemini Agent，整体**延后（保留规格、不实现）**，不能当成已覆盖；若包含，则按下面形状落地。无圣经冲突需改判。
- **形状**：纯身份/资格/生命周期/分类器落 `capability/provider/text/internal/geminicache`（无 `database/sql`/`net/http`/`os.Getenv`/`log.*`，禁 import 旧 `model`/`outbound`/`generation`）；`capability/provider/text` 只保留一层执行装饰器；`userID` 等改显式 `Scope` 入参。
- **端口与表**：`Store`（Find/Upsert/CAS 删除）、`Lease`（跨实例，可选但推荐必需）、`Fetch`（经中性端口发缓存管理 HTTP）全部 `assembly` 注入；表归 provider 迁移（如 `provider_gemini_caches`，`(user_id, cache_key)` 唯一、按 `expire_time` 索引可清理、条件写 `(user_id,key,resource_name)`）；不再挂 `cloud_agent_*`。
- **正确性**：不把正确性押在租约上——DB 唯一键 + 条件更新/删除兜底；租约只减少重复上游调用（需续期或缩短临界区）；进程内 per-key singleflight 可保留但非必需；删除/过期/崩溃的孤儿由 TTL + 定期清理兜底。
- **404 自愈**：显式状态机：精确分类→条件标废/删行（返回“是否已清”，锁不可得/删除失败则不重试同名）→强制新建（跳过 usable 复用）→恰好一次重执行；指标：命中/创建/失效/自愈/失败/降级。
- **常量与安全**：TTL/余量/门槛/版本常量集中可配；`formatVersion` 升级即逻辑失效旧键；`credentialHash` 用 HMAC；明确自定义头白名单（仅影响上游响应的头）；清理过期行；缓存管理调用纳入观测或显式标记为不计费。
- **最小测试**：键的每个维度变/不变；头顺序空白无关；token 2047/2048、4095/4096 与 `gemini-2.5` 子串；30s 边界；资源名 5 个负例；404 分类 4 例；恰好 2 次调用且第二次 404 不再循环；`force` 保留新鲜行；`Invalidate` 取锁失败/DB 失败不重试同名；两 Runtime/共享 store 并发只建一行；raw 大整数与原请求不变；缺 userID/非官方接口静默不缓存的 reason 可观测。

## ❓（编码前必须核对）

1. **W1 范围**：Gemini `gemini-generate-content` 的声明式 Agent 路径（manifest 插件）是否在 Batch 2A 验收内？圣经 §1.3 未点名；若不在，本子包应明确记为「延后」而非「已覆盖」。
2. **上游真实约束**：`cachedContents.create` 是否接受“只有 systemInstruction/tools/toolConfig、无 contents”的 body；`gemini-2.5` 的 2048 与其它模型 4096 是否与 Google 真实最小值一致——旧证据只有 httptest 假响应（`step16_text_gemini_test.go:43-49`）。
3. **多实例部署**：`geminicache.Runtime` 是否恒为进程单例、生产是否必配 Redis（旧 Postgres 分支强制，SQLite 可本地）；10s 租约不续期在慢库下是否可接受；是否要把 `Lease` 设必需。
4. **自定义头集合**：`config.Headers` 是否按渠道静态；若含每请求变化的头，键身份会每请求变化（`identity.go:41-50`）。
5. **过期行/孤儿清理**：是否新增按 `expire_time` 的清理任务；旧表只懒清理、无巡检，持续轮换配置会单调增长。
6. **凭据哈希**：无盐 `sha256(APIKey)` 落库是否可接受；是否改 HMAC；header 值参与哈希但仅内存，符合“不落凭据”的口径吗。
7. **缓存管理 HTTP 的计费/日志归属**：绕过渠道槽位与 `api_call_logs` 是有意（不计渠道并发）还是缺口；其成本是否需要在账/审计体现。
8. **404 分类器**：是否要求响应为可解析 JSON 且 `error.status=="NOT_FOUND"`；非 JSON 404 含资源名是否仍自愈。
9. **错误/观测**：`Warn` 无指标、`acquire` 压平错误类别；绿地是否补计数器/结构化日志（脱敏后）。
