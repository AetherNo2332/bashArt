# `rules.go`

> 域：provider · 角色：提交键与价格档模型解析（纯规则） · 迁移判断：收敛合并 · 代码量：约 44 行

## 1. 角色（承担什么）

两个彼此无关的纯函数：`SubmissionKey` 是单次持久化 attempt 的稳定幂等提交键；`ResolvePriceTierProviderModel` 把“价格档/系统渠道模型”解析成真实上游模型键并拒绝失效档位。典型“哨兵规则被放进 provider 根包”的历史摆放。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`SubmissionKey(taskID, attemptID)`：任一为空/全空白返回 `""`；否则 `uuid.NewSHA1(uuid.NameSpaceOID, []byte(taskID+":"+attemptID)).String()`（UUIDv5，确定性）。同一 attempt 在 worker 重试/进程恢复后键不变；用户重试或重新路由得到新 attempt ID → 新键（`rules.go:11-18`；测试 `rules_test.go:27-37`）。
- ✅ 沿用：`ResolvePriceTierProviderModel(providerModelKey, priceTierID, modelKey, requestedModel, tiers)`：
  - 先 `strings.TrimSpace` 并 `TrimPrefix(..., "models/")` 去掉模型键前缀（`rules.go:22`）；
  - `priceTierID != ""` 时，仅在 `tiers` 中找到 `ID == priceTierID && Enabled && PriceConfigured` 的档才通过，返回 `firstNonEmpty(providerModelKey, tier.ProviderModelKey)`；找不到（含 ID 不存在、已禁用、未配价）统一报错“当前模型规格价格档已更新，请重新创建任务”（`:23-30`）；
  - 无 `priceTierID` 时，若 `modelKey != "" && requestedModel != "" && modelKey != requestedModel` 报错“系统渠道模型标识不一致”；否则返回 `providerModelKey`（`:31-34`）。
  - 测试覆盖：`rules_test.go:10-24`（tier 命中/禁用、modelKey 不一致）。
- ✅ 沿用：`firstNonEmpty` 以 `TrimSpace` 判非空，返回原文值（`:37-44`）。
- ❓ 待确认：`priceTierID != ""` 但 `providerModelKey` 与 `tier.ProviderModelKey` 都为空白时返回 `("", nil)`，把“没有上游模型键”放行给下游；绿地解析到期模型时应对结果非空做显式校验。另：`models/` 前缀只剥一次且只对 `providerModelKey`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`SubmissionKey` 由 `task/application/execution.go:83` 写入 `metadata.SubmissionKey`（随后 `generation` 通过 `Lifecycle.SubmissionKey` 消费）；测试替身 `legacy_cloud_agent_reliability_test.go:346-347` 构造携带该键的 context。
- `ResolvePriceTierProviderModel` 由 `provider/transport/config.go:97` 调用（请求配置解析阶段），依赖 `model.ChannelModelPriceTier`。
- 下游：`github.com/google/uuid`、`model`（仅价格档类型）。无 IO。
- 跨域边：`task → provider.SubmissionKey`（幂等键派生）；`transport → provider`（模型解析）。绿地两者都不应经 provider：提交键归 `task`/`generation` 的提交快照，价格档解析归 `logicalmodel`/`channeladmin` 的模型解析。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：文件把“任务幂等键”和“渠道价格档解析”两个完全不同的业务域塞进 provider 根包，说明旧 `provider` 是一个没有边界的杂物抽屉。`SubmissionKey` 的命名与 `task/idempotency.go` 的 `SubmissionKey`（用户幂等键）同名不同义，容易混淆。
- 反例：`ResolvePriceTierProviderModel` 的报错是中文自由字符串而非可识别错误类型/码，调用方无法区分“档位失效”与“标识不一致”，绿地上层无法做差异化的用户提示或监控归因；同时它 import `model`（持久化 DTO），把存储形状带进“纯规则”。
- 可复用内核：UUIDv5 确定性键“同 attempt 稳定、换 attempt 变化”的语义是防重复提交的核心；价格档必须同时满足 `Enabled && PriceConfigured` 才可用，禁止用已下架/未配价档——这两条是硬业务不变量。`models/` 前缀剥离也是对接上游模型键的真实兼容细节。

## 5. 绿地重写落点（What if rewriting）

- 落点：`SubmissionKey` → `capability/task`（或 `generation` 提交快照/幂等键子包）的确定性键派生；`ResolvePriceTierProviderModel` → `capability/logicalmodel` 路由报价/模型解析或 `channeladmin` 目录解析（不接受 `model.ChannelModelPriceTier` DTO，改为领域值类型）。
- 保留：UUIDv5(taskID+":"+attemptID)、空白返回空串；价格档 `Enabled && PriceConfigured` 双重门槛、失效档拒绝、模型标识一致性校验、`models/` 前缀归一。
- 改变：拆散文件归位；错误改为 `ErrPriceTierStale`/`ErrModelKeyMismatch` 等哨兵（`api/errors.go`），由 surface 映射文案；补空模型键的显式失败。
- 最小测试点：同 attempt 稳定/不同 attempt 不同/空参数为空；禁用档与未配价档拒绝；modelKey≠requestedModel 拒绝；两键都空格时的行为。

## 6. 证据

- `backend/internal/provider/rules.go:11-18` — `SubmissionKey` 算法与空值。
- `backend/internal/provider/rules.go:20-35` — `ResolvePriceTierProviderModel` 全部分支。
- `backend/internal/provider/rules.go:37-44` — `firstNonEmpty`。
- `backend/internal/provider/rules_test.go:10-37` — 两函数的行为断言。
- `backend/internal/task/application/execution.go:83` — `SubmissionKey` 写入 attempt metadata。
- `backend/internal/provider/transport/config.go:97` — 价格档解析的调用点。
- `backend/internal/generation/protocol_runtime.go:507` — `SubmissionKey` 经 Lifecycle 消费。
