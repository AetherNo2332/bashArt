# `capability_legacy_request.go`

> 域：generation · 角色：旧请求字段 `quality` → `imageResolution` 的入口归一 · 迁移判断：收敛合并 · 代码量：约 25 行（非空）

## 1. 角色（承担什么）

针对“已把 quality 档位语义迁移为 resolution”的旧线路（Grok Image、agnes-image、seedream），把任务输入里仍写 `quality` 的值搬成 `imageResolution` 并删除旧键，供旧客户端平滑迁移。

## 2. 业务逻辑（可验证的事实）

- ✅ 仅当：`capability.Image.Resolution.Supported && !Quality.Supported`，且协议是 `grok-image`/`agnes-image`/协议名含 `seedream`（`capability_legacy_request.go:8-19`）。
- ✅ 只有当旧 `quality` 值在 `Resolution.Values` 内才迁移；`imageResolution` 已非空时只删 `quality` 不覆盖；否则写入 `imageResolution=legacy` 并删 `quality`，返回迁移值（`:20-27`）。
- ✅ 这是一个**请求边界兼容**，不修改持久化能力配置。

## 3. 连接（谁用它 / 它用什么）

- 上游：任务输入归一化路径（由 `task`/`logicalmodel` 的输入准备调用；当前 grep 未见外部调用，属于包内/旧兼容入口，需核对是否仍被调用）。
- 下游：`model` 接口枚举、`kernel`。
- 跨域边：`task` 入参 → generation 字段迁移；绿地可在 `capability/generation/submission` 的请求规范化中保留“显式旧字段别名”一步，或直接退役旧键。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：兼容迁移只做“值在支持范围内才搬”，且不覆盖显式新字段，语义安全。
- 反例：兼容逻辑按协议字符串硬编码白名单（`strings.Contains(protocol,"seedream")`），与默认能力表重复；绿地兼容层应集中、可显式关闭并标注弃用期。
- 反例：未在本包 grep 到调用点，说明历史兼容可能已成死代码；绿地不应无故背兼容壳。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（请求规范化，若 W1 仍需兼容旧客户端）或 `surface/http` 入参适配；建议默认不迁移旧键，直接 `unsupported option`，除非确认旧前端仍发。
- 保留：不覆盖显式新值、值域校验后迁移。
- 改变：协议清单从能力 profile/注册表声明来；弃用期与埋点。
- 最小测试：在值域内迁移并删旧键；不在值域保持原样；已有 imageResolution 时不覆盖。

## 6. 证据

- `backend/internal/generation/capability_legacy_request.go:8-27` — 全部逻辑。
- 相关：`capability_rules.go:395-437`（同类的旧 quality→resolution 投影，服务于能力配置而非请求）。
