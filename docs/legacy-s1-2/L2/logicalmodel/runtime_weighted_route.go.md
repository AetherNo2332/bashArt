# `runtime_weighted_route.go`

> 域：logicalmodel · 角色：同池加权随机选择 · 迁移判断：保留并重写 · 代码量：约 39 行

## 1. 角色（承担什么）
在已筛好的同优先级候选池中按 `Weight` 做无偏随机抽取。纯算法文件，输入必须是已满足 enabled/weight>0/能力/分组/健康条件的线路。PR13 §1.2 的 “priority + weighted” 中的 weighted。

## 2. 业务逻辑（可验证的事实）
- ✅ 单候选直接返回（`runtime_weighted_route.go:8-11`）。
- ✅ 总权重 `total = Σ int64(weight)`；`total <= 0` 时回退第一个候选（正常路径不应发生，因为入池已要求 weight>0）。
- ✅ 使用 `crypto/rand` 读 8 字节小端无符号数，**拒绝采样**去掉不能整除 total 的尾部：`threshold = -totalUnsigned % totalUnsigned`，`random < threshold` 时重抽，避免取模偏差（`runtime_weighted_route.go:19-32`）。
- ✅ `pick = random % total`；按输入顺序累减权重，`pick < weight` 即选中；循环异常兜底返回最后一个候选（`runtime_weighted_route.go:33-40`）。
- ✅ 随机源读取失败 → 回退第一个候选（可用性优先的确定降级）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_router.go:367`（正常选路）、`runtime_attempts.go:300`（切线选路）。
- 下游：`crypto/rand`、`encoding/binary`；输入 `[]cachedLogicalRoute`（内部缓存类型）。
- 跨域边：无；纯路由算法，应留 `routing/internal`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：拒绝采样保证无偏；权重分配按输入顺序稳定；单候选快速路径；总权非法时确定回退。
- 反面 1：函数依赖具体类型 `[]cachedLogicalRoute`（缓存内部结构）而不是纯权重视图，难以脱离 Runtime 单测；绿地应输入 `[]routing.WeightedCandidate`（id+weight）并返回 index/id。
- 反面 2：随机源不可注入，测试只能统计或走真随机；绿地 `internal` 可用可注入的 `io.Reader`/`randSource`（不引入全局状态）以便断言。
- 反面 3：`crypto/rand` 失败回退第一条是“可用性优先”的隐形选择；应在文档/监控中显式，不应被误读为权重偏向。
- 删除测试：若选路只有优先级不分权，业务会丢失“同价同级多渠道分流”；必须保留。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/routing/internal/weighted.go`（纯函数，`Pick(weights, entropy) (idx, error)`，可注入熵源）；`routing/routing.go` 的 `Select/Resolve` 调用。
- 要保留的语义：只接受正整数权重；最高池内按权重；无偏拒绝采样；单候选/总权非法/熵失败的回退语义。
- 必须改变的做法：不耦合缓存类型；不用包级 `math/rand`（避免全局可变状态，G4）；明确失败回退是否返回 typed 错误（❓见 L1 §8：熵失败是否应 fail-closed）。
- 最小测试点：权重 [1,3] 在固定熵下分布/边界；总权 0 与负权不选中；拒绝采样阈值边界；单候选；权重溢出防护（可选）。

## 6. 证据
- `backend/internal/logicalmodel/runtime_weighted_route.go:8-40` — 加权算法与拒绝采样。
- `backend/internal/logicalmodel/runtime_router.go:387-437` — 候选池已保证 enabled/weight>0/同 priority。
- `backend/internal/logicalmodel/runtime_attempts.go:287-301` — 切线复用同一加权函数。
