# `runtime/redaction.go`

> 域：task · 角色：用户可见文本的上游地址脱敏 · 迁移判断：收敛合并 · 代码量：约 28 行

## 1. 角色（承担什么）

taskruntime 包的包注释 + 一个脱敏函数：隐藏用户可见文本里的上游 URL/IP/网络操作地址；原始内容仍写请求日志与诊断供管理员排查。

## 2. 业务逻辑（可验证的事实）

- ✅ `RedactUpstreamAddress(text)`：空/空白原样返回；否则 `redact.UserText(text)`（`runtime/redaction.go:27-32`）。
- ✅ 占位符常量 LinkPlaceholder/HostPlaceholder 复用 `redact` 的 `[链接已隐藏]`/`[主机已隐藏]` 约定（`:16-23`）。
- 包注释：`taskruntime` 是“任务链路的计费与终态归属”，执行编排仍在 application；兑换码/充值/人工核对照归 finance（`:1-8`）。

## 3. 连接（谁用它 / 它用什么）

上游：`runtime/billing.go:88,96`（退款/待核对原因）、`output.go:239-244`（用户可见错误）；下游：`internal/redact`。跨域边：task → 通用脱敏基础能力。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：用户可见文本和后台日志用同一套占位符约定，避免“前端文案泄漏上游地址”；原始错误仍在日志。问题：脱敏属于通用文本能力却在 task runtime 留一层薄包装；且“用户可见文本必须脱敏”靠各调用点自觉，未在出口统一强制。绿地把 redact 放 `foundation/redact`（纯函数），view/surface 出口统一调用；task 不另立同名包装。

## 5. 绿地重写落点（What if rewriting）

并入 `foundation/redact`（按 G2 foundation 只依赖标准库）；`capability/task/view` 在对外序列化前统一脱敏；`execution` 写退款/待核对原因时也先过它。保留占位符措辞与“原文只进日志”。

## 6. 证据

`backend/internal/task/runtime/redaction.go:1-32`；调用 `runtime/billing.go:88,96`、`output.go:239-244`。
