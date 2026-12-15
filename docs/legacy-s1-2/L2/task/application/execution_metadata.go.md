# `application/execution_metadata.go`

> 域：task · 角色：执行元数据注入（billing/channel/capability 事实） · 迁移判断：收敛合并 · 代码量：约 54 行

## 1. 角色（承担什么）

把持久 task 投影成 `generation.ExecutionMetadata`（供 generation/provider 执行与记录使用）；依赖注入 BillingMode/SystemChannel/Capability 查询闭包。

## 2. 业务逻辑（可验证的事实）

- ✅ 基础：Task pointer/UserID/TaskID/TraceID/RequestID/BillingOrderID/Operation/Model/ProviderRequestID；Capability 回调给出（`execution_metadata.go:26-30`）。
- ✅ 无 BillingMode 或 SystemChannel 回调时只返回基础字段（不读库）（`:31-33`）。
- ✅ billingMode：从订单读（失败忽略）（`:35-39`）。解析 InputJSON 的 `mode/config`：channelId=config.channelId 或 baseUrl 推系统渠道；model=channelModelKey→model→metadata.Model；videoSeconds=strconv.Atoi；mode 归一后覆写 Capability；若 channelId 存在读 channel 取 ProxyURL（`:40-57`）。

## 3. 连接（谁用它 / 它用什么）

上游：generation 执行构建 context 时调用；下游：`BillingMode`/`SystemChannel` 注入（billing、channeladmin）。跨域边：task → generation 的元数据契约、channeladmin。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：task 读订单/channel 模型并解析任务 input 的 config 来拼元数据；这是执行编排的适配层，放在 `application` 已意味着“task 执行需要知道计费模式与渠道代理”。绿地 `ExecutionMetadata` 应作为一个明确端口（由 taskadapters/generation 填），task 只传 task 行与 Prepared 的 channel 引用；否则 task 又依赖 billing/channeladmin。

## 5. 绿地重写落点（What if rewriting）

落 `capability/taskadapters` 或 generation 侧适配：输入 `api.TaskSnapshot` + routing 字段，输出 `generation.ExecutionMetadata`；billingMode 由 billing api 查；proxy 只存引用（assembly 解析）。task 核心不应 import analytics/transport（本文件 `:10-11` 引了）。

## 6. 证据

`backend/internal/task/application/execution_metadata.go:17-30,31-58`。
