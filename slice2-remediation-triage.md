# Slice 1 / Slice 2 对账分流（主控工作记录，2026-12-15）

## 依据

- 审计基线：绿地 `feat/slice2-w1bc` @ `96aa580`；旧仓只读 HEAD `1b8377ae5`。
- 完整审计：[slice1-2-audit-report-2026-12-15.md](slice1-2-audit-report-2026-12-15.md)（只读对账，由 `deepseek:session-efa65288-13ef-4396-9eae-17b2cefb1db0` 完成）。
- **legacy-main 初核补丁（2026-12-15 00:55）**：见 [slice2-legacy-codegraph-verification.md](slice2-legacy-codegraph-verification.md)。原审计所用旧基线是 `1b8377ae`（codex/agent-sdk-v2），它比用户新给的 `legacy-main`（`e86c28e64`）前 909 个提交；以下原报告中的八段幂等 hash、`TargetAuthorizer`/`ResultSink`、5 分钟 TaskGrant 等不能直接当作 legacy-main 行为，需按该初核文件纠正/单列新架构自检。上文“已修”与 P0 启动/鉴权事实仍成立。
- 主控独立复核并复现的启动与鉴权问题，已在隔离分支 `fix/slice2-audit-p0` 修复；三笔提交 `0742b4e`、`b9fce08`、`128e5eb` 已快进合入 `feat/slice2-w1bc` 并推到 `origin`（PR #14 HEAD = `128e5eb`）。全量 `go test -count=1 -race ./...` 与最终工作区上的完整 `check.ps1`（G1–G6 0 findings、守卫自测通过、G7 20/20 isolated build+race）均通过；这是局部修复，不代表整场对账归零。

## 已核实的 P0（必须先进 PR #14）

1. **启动阻断**：`cmd/server/main.go` 的 `Slice1Deps` 未填 `Billing.Provider`，`payment.New` 对空 Provider 返回错误，`BuildWorkbench` 在监听前失败。
2. **计费面越权**：`/billing/ledger` 可读任意 `user_id`；`/billing/orders` 的 reserve/running/settle/refund/uncertain/resolve 全部无鉴权，并信任请求体的 `actor_user_id`/`user_id`；`/billing/recon/export` 无管理员校验。
3. **管理面匿名写入**：`/admin/audit`、`/admin/settings` 未做管理员鉴权；策略写接口直接信任 `X-Actor-Id`。

修复口径：
- `BASHART_BILLING_PROVIDER` 进入进程配置，缺省 `disabled`，由 `main` 显式传入 `BillingDeps.Provider`；`noGateway{}` 仍对实际支付调用 fail-closed。
- ledger 强制本人（`user_id` 必须等于认证会话）；reserve 仅本人或管理员；running/settle/refund/uncertain/resolve 仅管理员；refund/resolve 的 actor 取认证管理员，不取请求体；recon export 仅管理员。
- audit 与 policysettings 的 `Authorize` 端口必填（nil 时构造失败），由 `assembly` 注入真实会话 + `role == admin` 校验；审计条目 actor 强制覆盖为认证管理员，不再接受请求体自报。
- 新增正反例：匿名/跨用户 ledger、六种 order action 越权、导出越权、审计/设置匿名读取与写入、actor 伪造。

## 第二轮已修（`b9fce08`）

- **provider 出站 envelope**：新增 `assembly.NewProviderOutbound`，生产 worker 使用独立的 5m/64MiB 客户端；identity 仍用原 15s/8MiB 客户端。`AllowInsecureChannelBaseURL` 同时作用于保存校验与真实出站（不再“保存成功、执行必拒”）。`WorkbenchDeps.ProviderOutbound` 仅测试/旧调用方缺省回退 identity client。
- **后台循环**：新增 `MaintenanceRuntime`，由 `cmd/server` 启动；启动即扫一次后，删除 outbox 15s、offload outbox 30s、identity 90d 日志保留 1h。每项仍凭自己的分布式/条件租约抢占；单项失败不阻断后续项，下一 tick 重试并写日志（不会 15s 热循环）。
- 增加单测覆盖：维护运行的 owner/limit/now、单项失败不跳过后续项；provider 客户端选择。

## 第三轮已修（`128e5eb`）

- `WorkerRuntime.Run` 不再丢弃 `RunOnce`/`ProcessRefunds` 错误，统一通过注入的 `Report` 写日志；`RunOnce` 已领取但 fence 失败时返回 `processed=false`，避免持续错误时热循环。
- `FenceClaimed` 不再用 `_ = ReleaseLease` 吞掉释放失败：返回 `errors.Join(原 fence 错误, 释放错误)`，调用方仍可用 `errors.Is` 判定原错误；新增正反例。

## 仍然开放的真实缺陷（不得宣称 PR14 已可合入）

审计报告 §1.A / §2.A 除上面三笔已修项外，余项均未消失。按修复先后建议：

### 第一波：运行时阻断与资金安全

- 控制 grant 是 5 分钟未验签 worker grant：排队 >5m 的任务永远无法 claim，执行 >5m 的 fence 失败（报告 §2.A.2）。
- `Settle` 只收单个金额，worker 固定按预留额结算；token 三档/视频 OutputTokens-only、ChargeLimit 截断、差额退回缺失（§1.A.7–8）。
- 成功先结算后写任务终态、失败一律直接 failed/自动退款；`uncertain`、`BillingFailureRequiresReview`、`result_persistence_failed` 缺失（§1.A.7）。
- 自动退款状态条件/退避/开关/游标/超时与旧逻辑不符（§2.A.10）。
- 计费/支付/退款跨表原子性退化、部分退款 no-op、settled 可退、payment 回调不校验金额/币种/tradeNo（§2.A.11–12、§1.A.14）。
- 租约固定 2h 无续约、无并发槽、无续租（§2.A.3；其中“吞错误热循环”与“释放错误被吞”已修）。

### 第二波：用户可用性与真实运行时

- `/api/tasks`、QuoteTask 路由、任务限流/16MB 请求体、配额准入（§1.A.5–6）。
- 任务取消、provider_cancellation 循环、media_recovery、文本结果/SSE 回放、分离轮询与重试（§1.A.9–12）。
- 后台循环已启动三件（identity 90d Sweep、assets deletion outbox、offload drain）；但 offload 成功不切回 OSS、fallback 未接等仍见上。
- 生产 outbound 的 15s/8MiB 与 AllowInsecure 已修；provider 认证头/代理/headers/密钥/自定义头规范化仍未接（§2.A.13）。
- 任务幂等哈希/回退优先级/授权与事务边界（§2.A.1）；ApplyRetryCap 持久证据（§2.A.4）；轮询状态脱节（§2.A.6）。
- Assets 业务 HTTP 缺失、上传配额/用量/分片回收、probe.Backfill 空壳、写 OSS 无本地 fallback（§1.A.17–20）。
- Workbench 输入合同/引用校验收窄（§1.A.21）；workbench 语义退化（§2.A.19）。
- 注册验证/邮件发送、OIDC 签名校验与 state Cookie（§1.A.15–16）。
- 管理面 RouteAttempt/quote/profile-cache/seed 等未接线（§3）。

### 第三波：数值与语义精度

- 计费取整 ceil→floor、CombineMultiplier；文本估算/MaxOutputTokens；退款 SLA；Assets URL TTL/配额边界/guard DELETE；Identity cookie/白名单/验证码/头像/防枚举；审计脱敏与 settings CAS；RouteAttempt CAS；logicalmodel revision/group channel 校验；provider 细节（报告 §2.A.7–9、14–18）。
- 审计 §3 的渠道健康报表/调用日志维度/批量调价已归后续管理面（§1.B），不要塞进本波。

## 需主控/用户拍板

1. Seedance 未知时长/未知分辨率：新仓按蒸馏实现 `15000ms` / `1024x1024`，旧源码对生成时长缺失报错、未知分辨率有官方维度或报错（§2.A.9）。
2. 任务取消拼写：旧 API 是 `cancelled`，新仓是 `canceled`（§2.A.20）。
3. `/api/models` 是否继续免登录并暴露内部 route/channel-model id，还是恢复旧仓按登录用户分组过滤（§2.B）。

## Arch Guard v2 状态

- 规范 `docs/greenfield/06-arch-guards-v2.md` 已定稿，但 Slice 2 对账未通过，按规范本身“Slice 2 全部验收合流后、Slice 3 开工前”生效时机，不应把 v2 硬门禁与业务回补混成一个未验证的大改动。
- 曾启动 `guards-v2` 子代理在隔离 worktree `D:\DevProjects\bashArt-greenfield-guards-v2`（分支 `feat/slice2-w1bc-guards`）实现；该子代理被停止，留下 5 个未提交修改文件（g1/g3/g4/g5/rule），未测试、未合并、不可视为交付。主工作区和 PR #14 未吸收这些半成品。
- 等业务回归修复完成且 Slice 2 真正验收后，再恢复 Guard v2 实现与正反例测试。

## PR #13 / #14

- 两者仍 OPEN、MERGEABLE，但本对账给出的 PR14 业务完整度结论是 **尚未达到可合入/可宣称完成**；需主控/用户决定是否继续回补，或明确把 PR14 重新定为部分交付。
- 未合并任何 PR 到 main，未修改旧仓。
