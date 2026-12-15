# `output.go`

> 域：task · 角色：任务读模型投影（列表/摘要） · 迁移判断：保留并重写 · 代码量：约 234 行

## 1. 角色（承担什么）

把 `model.Task` 投影成普通用户可见 `Summary`：不含渠道/供应商配置/受保护输入；把账务订单合成 `Billing` 摘要；给页面恢复用的非敏感 `ClientContext`。

## 2. 业务逻辑（可验证的事实）

- ✅ `BillingSummaryOf`：Amount/Reserved=订单 Amount；Refunded=退款额；只有 `settled` 才填 `Charged`（Actual 指针），其余 nil（`output.go:81-91`）。
- ✅ `SummaryOf`：prompt 截 500 runes；`ProviderCancelError` 走 `SanitizeUserVisibleError`；`CanRecoverMedia = MediaRecoveryJSON!="" && status==failed`；内容审核失败→`errorCode="sensitive_words_detected"`（稳定码）；`Preview*` 来 output_preview（`:17,115-153`）。
- ✅ `ClientContextOf` 只暴露恢复页面所需关联 ID：`create-page`→conversation/message/batch；`workbench` 且 batch 合法→batch；shot+workflowStep→domain project/shot…；chapter 两类 operation；其它只回 nodeId（`:156-221`）。
- ✅ `SanitizeUserVisibleError`：隐藏 `task_xxx` 标识与上游地址（`taskruntime.RedactUpstreamAddress`）（`:239-244`）；`ContentModerationErrorCode="sensitive_words_detected"`（`:17`）。
- ❓ 摘要里仍带 `ProviderRequestID`、`Provider`、`Model`，是否对普通用户全量暴露需核对隐私口径（PublicTask 只清渠道模型字段）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/lifecycle.go` 的 `Task/Tasks` 经 `task.Services`；下游：`assets`、`workbench.ValidTaskBatch`、`task/runtime` 脱敏。跨域边：task 读面 → workbench 批次规则/短剧 metadata 约定（应属消费域）。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：摘要不复用 DB 行，billing 冻结与实收分列、审核错误稳定码、任务 ID/URL 脱敏，是隐私与计费的业务精度。问题：`ClientContextOf` 硬编码 `short-drama-chapter-storyboard`、`chapter_character_breakdown`、workbench 批次规则，把消费域协议塞进 task 通用读模型；`workbench.ValidTaskBatch` 直接 import 消费域（G2 禁止）。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/view`：统一 `Snapshot`（TSK-04）为主，列表 `Summary` 作为其轻量投影；`ClientContext` 改为消费域自持字段/扩展，task 只返回 `metadata` 白名单或 `context` 由消费域解码。`BillingSummary` 并入 `Snapshot.Billing{Status,Amount,Charged,Refunded}`。删除 task → workbench 依赖。

## 6. 证据

`backend/internal/task/output.go:17,81-91,115-221,239-248`；TSK-04 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:103`。
