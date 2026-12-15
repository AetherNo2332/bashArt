# `shortplay/creation.go`

> 域：taskadapters · 角色：shortplay 提交事务端口与 effect 类型（历史） · 迁移判断：明确退役 · 代码量：约 11 行

## 1. 角色（承担什么）

纯类型文件：定义 `CreationTxPort`（在 task 创建事务内可执行的四项短剧写操作）与 `TaskCreatedEffect func(CreationTxPort, *model.Task) error`。顺序 1 个 interface 4 个方法、无实现（`backend/internal/taskadapters/shortplay/creation.go:5-14`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- 无独立规则，只有接口形状：`CreateTaskControlBinding`、`LinkShortplayJobTaskIfEmpty(jobID, taskID, payloadJSON)`、`UpdateShortplayAssetImageStatus(shortplayID, assetID, status)`、`UpdateShortplayAssetAudioStatus(...)`（`:7-12`）。
- 说明 shortplay 提交需要与任务创建同事务：写绑定、绑定 job→task（仅当为空）、更新图片/音频资产状态。
- 🛠️ 退役：shortplay 域不重建（`distilled/04` §三.2）；其独有的资产收录/音色样本也不迁入 drama。

## 3. 连接（谁用它 / 它用什么）

- 上游：`shortplay/admission.go`、`shortplay/creation_host.go`、`repository/taskstore/shortplay_tx.go`。
- 下游：`model.TaskControlBinding`、`model.Task`。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 接口暴露“业务 job 表 + 资产状态”给 task 创建事务 effect，说明 substep 的跨表写入全部挤在提交事务里；绿地即使有类似需求也应通过消费域的 store 事务方法封装，而非向 task 暴露原始表写操作。
- 纯类型文件本身无 bug，但完全服务于退役域，不应迁移。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 教训：task 控制面不得为某个消费域定义包含该域私有表写入的 tx 端口；保持控制面只拥有 tasks/bindings/idempotency。

## 6. 证据

- `backend/internal/taskadapters/shortplay/creation.go:5-14` — 全文。
- `backend/internal/taskadapters/shortplay/admission.go:30-38` — 使用方。
