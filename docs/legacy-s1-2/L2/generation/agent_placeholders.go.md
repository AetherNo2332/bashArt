# `agent_placeholders.go`

> 域：generation · 角色：Agent 工具请求中的资源占位解析（委托通用占位解析）· 迁移判断：收敛合并 · 代码量：约 34 行（非空）

## 1. 角色（承担什么）

`ResolveAgentResourcePlaceholders(input, hydrate)`：若 `input.AgentRequests` 非空，序列化后交给 `ResolveResourcePlaceholders`，用 `ReferenceImages` 构造引用清单；解析后还原 `AgentToolRequests`，并保留 `Canonical.PassReasoning`（该字段 `json:"-"`，序列化会丢）（`agent_placeholders.go:8-36`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 无 `AgentRequests` → 原样返回；`hydrate=true` 且序列化后无 `"resource:` → 快速返回（`:9-18`）。
- ✅ 引用清单只来自 `input.ReferenceImages`（StorageKey/DataURL/URL）；由 `ResolveResourcePlaceholders` 做 `resource:` 白名单/信封转换（`:19-26`）。
- ✅ 解析失败原样返回 input + error；成功后替换 `AgentRequests` 指针；`Canonical.PassReasoning` 从旧值恢复（`:27-35`）。
- ✅ `PassReasoning bool json:"-"` 是进程内信号（不随 JSON 持久化），此函数保证解析前后不丢。

## 3. 连接（谁用它 / 它用什么）

- 上游：`creationplatform`/agent 请求准备路径（`ResolveAgentResourcePlaceholders` 被 `application_projection`/agent 执行准备调用；grep 快照可见 `creationplatform` 用 `ResolveResourcePlaceholders`，agent 侧调用点在 `AssistantRuntime`/cloud_agent 旧路径）。
- 下游：`ResolveResourcePlaceholders`、`AgentToolRequests/CanonicalAgentRequest`。
- 跨域边：canvas agent → generation 占位解析 → provider 文本/Agent 请求；绿地归 `capability/provider/text`（Agent 信封）或 `capability/task` 准备，不属 generation 不变量。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：解析/水合后保留 `json:"-"` 的进程内信号（`PassReasoning`）——这是序列化往返的易漏点，绿地若仍走 JSON 转换需保留；更好的做法是不往返 JSON。
- 反例：为保留一个 `json:"-"` 字段专门在解析后手工回填，说明“用 JSON 中转结构体”本身是脆弱设计；绿地直接传结构/显式拷贝。
- 反例：资源占位校验与 Agent 信封协议解析耦合在 generation；绿地按职责拆到 provider/task。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/text`（Agent 请求信封与占位替换）+ `capability/generation/submission`（资源引用授权，如仍需要）；若 Agent SDK 2.0 改用统一工具协议，旧 `AgentToolRequests` 可退役。
- 保留：`PassReasoning` 不丢、只认当前参照图、hydrate 快速路径。
- 改变：不 JSON 往返；占位授权归 reference/submission；不把 Agent 信封结构放 generation。
- 最小测试：hydrate=false 校验；hydrate=true 替换；`PassReasoning` 保留；无 AgentRequests 返回原值。

## 6. 证据

- `backend/internal/generation/agent_placeholders.go:8-36` — 全部逻辑。
- 通用解析：`backend/internal/generation/resource_placeholders.go:17-157`。
- 相关：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §1.4（generation 只保留能力/参考/操作/冻结/轮询）。
