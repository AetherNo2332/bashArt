# `shortplay/doc.go`

> 域：taskadapters · 角色：shortplay 适配器包说明/装配指引（历史） · 迁移判断：明确退役 · 代码量：约 42 行

## 1. 角色（承担什么）

纯注释：说明 shortplay 适配器的 authorizer/sink/target/materializer 职责与依赖方向，给出 `cmd/server/task_runtime.go` 装配片段，并记录两笔迁移债 `SHORTPLAY-ADAPTER-02`（legacy 提交未走 `ControlService.Submit`，控制面不拥有 shortplay 租约/幂等）与 `SHORTPLAY-RESULT-01`（app 层 ResultApplier 仍持 extract/image/audio 编排）（`backend/internal/taskadapters/shortplay/doc.go:1-42`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- 无运行时代码。
- 历史事实：grant target 是 shortplay 作品 ID 而非 project ID；legacy 路径在 `app/shortplay_job_recovery.go` 同事务写 binding；`SHORTPLAY-ADAPTER-02` 承认绕过 `ControlService.Submit`（`:26-37`）。
- 🛠️ 退役：PR13 `distilled/04` §三.2；`greenfield/04` §2.1 只保留 workbench/taskcenter/worker 等现存消费域适配，shortplay 不重建。

## 3. 连接（谁用它 / 它用什么）

- 不被 import；说明 `taskadapters/shortplay → task + authz + identity + kernel + model`。
- 涉及 `cmd/server/task_runtime.go`、`app/shortplay_job_recovery.go`、`shortplay` 的 `CreationTxPort`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 又一个“已接 result sink、但提交仍绕过控制面”的域；sink 写得再严，若任务没有绑定，leak 面仍在。
- `SHORTPLAY-RESULT-01` 说明结果编排在 app 层，与 task sink 分属两套逻辑；退役后一并清理。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁文件名/包；shortplay 专属的资产收录与音色样本也不进入 `modules/drama`（PR13 总索引 §三）。
- 教训写入 L1：退役域要连同常量/注册/文档一次删干净，避免“幽灵 consumer”。

## 6. 证据

- `backend/internal/taskadapters/shortplay/doc.go:1-42` — 全文。
- PR13 `docs/distilled/04-drama-workbench-ark-retired.md` §三.2。
