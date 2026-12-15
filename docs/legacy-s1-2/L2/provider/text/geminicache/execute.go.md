# `text/geminicache/execute.go`

> 域：provider · 角色：带缓存执行的装饰器与 404 单次自愈 · 迁移判断：保留并重写（修复 404 重建缺陷） · 代码量：约 92 行

## 1. 角色（承担什么）

`Execute` 是 Gemini Agent 非流式执行的缓存装饰层：先 `Prepare` 改写请求，再调用上游执行；仅当官方接口、确实用了 `cachedContent`、且上游 404 精确表明“这个缓存资源不存在”时，做一次 `Invalidate → Prepare(force) → 重执行`。`Invalidate` 负责在锁内删除旧远端资源与本地行；`isGeminiCachedContentNotFound` 是错误分类器。

## 2. 业务逻辑（可验证的事实）

- ✅ 404 分类器（`execute.go:11-31`）：必须 `errors.As` 到 `generation.HTTPError` 且 `StatusCode==404`；小写化后的请求资源名非空且出现在响应 body 中；`error.code` 为 0 或 404；`error.status` 为空或 `NOT_FOUND`。其余 404（模型不存在、400、`PERMISSION_DENIED`）一律 false（表驱动断言 `runtime_test.go:159-172`）。
- ✅ `Invalidate`（`execute.go:33-62`）：解码+身份判定；不eligible 返回 nil；`s==nil || ops.Delete==nil` → `ErrUnavailable`；750ms 内取不到锁就**静默返回 nil**；`lookup` 错误/无行返回 err/nil；`expected` 非空且与行内 `ResourceName` 不同 → 不删（保护更新的缓存）；否则 `deleteRemote` + `DeleteIfResourceMatches`，返回后者错误（bool 结果被忽略）。
- ✅ `Execute`（`execute.go:63-92`）：`ops.Execute==nil` → `ErrUnavailable`；复制 raw 并 `json.Valid`，失败报“无效 JSON”；`Prepare(force=false)` 出错只 `warn("unavailable")` 并退回原始请求（`used=false`）；执行后，仅当 `err!=nil && InterfaceType==OfficialInterface && used && name!="" && isGeminiCachedContentNotFound(err,name)` 才进入自愈；否则原样返回首次结果。
- ✅ 自愈顺序：`Invalidate(original, name)`（错只 `warn("invalidation")`）→ `Prepare(original, force=true)`（错只 `warn("rebuild")` 并退回 original）→ `ops.Execute(rebuilt)`。**最多重执行一次**，即使第二次又是缓存 404 也直接返回（`execute.go:90-91` 注释）；正常路径上游生成只调用 1 次，自愈时 2 次。
- ✅ 失败降级取向：缓存准备/失效/重建的任何错误都不让用户请求失败（缓存是可选项）；只有两次执行本身都失败才把第二次错误返回。
- 🛠️ **重建不等于强制重建**：`force=true` 只跳过 `usableName` 快路径，随后 `getOrCreate` 仍会因 `geminiCacheUsable` 命中旧行而返回同一个 `ResourceName`（`execute.go:82-91` + `prepare.go:68-76` + `create.go:14-20`）。若 `Invalidate` 因取锁失败静默返回 nil、CAS 删除报错（旧行仍在），或远端删除成功但本地行未删，则重试仍带同一个失效资源名、必然再 404。新口径：404 后必须绕过“可用行复用”强制物化新资源，或先条件标废本地行；不得把“同名单重试”当重建。
- ❓ 分类器在 body 不是 JSON 时 `json.Unmarshal` 失败、payload 为空，只要 404 且正文含资源名就判 true（`execute.go:27-30`）；可能把网关/HTML 404 误判为缓存缺失而多执行一次。编码前应确认是否要求可解析 JSON。
- ❓ `Invalidate` 只 warn 不阻断；自愈失败后无指标/无告警计数，只有可选 `Warn` 回调，线上不可观测。

## 3. 连接（谁用它 / 它用什么）

- 上游：`bootstrap/text_gemini.go:45-57` 的 `newGeminiExecution` 闭包 → `generation_text.go:31` 注入 `text.RuntimeRunnerOptions.ExecuteCached` → `text/task_declarative_agent.go:52` 的 `Host.ExecuteCachedAgent`；流式分支在 `task_declarative_agent.go:41-43` 提前返回，不走缓存。
- 下游：`generation.HTTPError`、`WithExecutionRequestKind`（经 `deleteRemote`/`Prepare`）；`Prepare`、`Invalidate`、`deleteRemote`；`cachedName`（wire.go）。
- 跨域边：`provider/text → generation`（错误类型与请求 kind）；`bootstrap → provider/text`（执行与缓存管理闭包装配）；表现为 `protocol.RequestSpec` JSON 的生成执行（bootstrap 侧 `geminiCacheOperations.Execute` 再解码成 RequestSpec）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：错误分类精确到资源名与 `NOT_FOUND`，不把“模型 404/权限 404”误当缓存失效；最多重试一次防放大；准备失败 fail-open 到原请求；失效前比对 `expected` 资源名防误删新缓存。这些是打磨过的线上语义，绿地保留。
- 反例（重）：`Invalidate` 的“取锁失败返回 nil”与 `force Prepare` 的“可用即复用”组合，让自愈在最需要生效时候选路径失效（上文 🛠️）；同时 `Invalidate` 对 `DeleteIfResourceMatches` 的 `false` 不区分“已被别人删”与“资源名已变”，调用方无法判断重建是否可行。
- 反例：`Invalidate` 用 `nil` 同时表示“无需处理/未取到锁/资源已更新”三种语义，错误被合并后无法做策略（是否跳过重试、是否换新键）。
- 反例：`Warn` 是唯一观测出口且可选；`warn(..., nil)` 的 `lock_unavailable` 不携带原因；没有缓存命中/创建/失效计数，无法评估成本收益。
- 反例：首次执行失败后的 `body`（哪怕是非空错误响应）在自愈时被丢弃，只返回第二次结果；若上游 404 响应内含可诊断信息，排障信息丢失。

## 5. 绿地重写落点（What if rewriting）

- 落点：保留在 `capability/provider/text/internal/geminicache` 的“执行装饰器”策略；`Execute` 由 `capability/provider/text` 的 Agent 执行路径显式调用，不塞进通用 `Runner` 的 `Host` 回调。W1 是否做 Gemini Agent 缓存见 `contracts` 的 ❓。
- 必须改变：把自愈写成显式状态机——(1) 分类器；(2) 条件标废/删除本地行（带 `expected` 资源名，返回“是否已清”；锁不可得或删除失败则**不重试同名**）；(3) 强制新建（跳过 usable 快路径）并重写；(4) 恰好一次重执行，返回正确错误。观测点：命中/创建/失效/自愈/失败计数。
- 最小测试点：分类器 4 例；自愈恰好 2 次调用且第二次仍 404 不再循环；`Invalidate` 取锁失败/DB 删除失败时期望行为（不得同名单重试）；首次成功不触发失效；Prepare 失败退回原请求且 `used=false`；`ops.Execute==nil` 报 `ErrUnavailable`。

## 6. 证据

- `backend/internal/provider/text/geminicache/execute.go:11-31` — 缓存 404 分类器。
- `backend/internal/provider/text/geminicache/execute.go:33-62` — `Invalidate` 的锁、expected 校验与静默分支。
- `backend/internal/provider/text/geminicache/execute.go:63-92` — `Execute` 降级、自愈与单次重试。
- `backend/internal/provider/text/geminicache/runtime_test.go:106-133,159-172` — 自愈重试与 404 分类断言。
- `backend/internal/provider/text/geminicache/prepare.go:68-76`、`create.go:14-20` — `force` 仍复用可用行的路径。
