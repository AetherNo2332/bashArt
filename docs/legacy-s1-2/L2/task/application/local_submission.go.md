# `application/local_submission.go`

> 域：task · 角色：本地任务（时间线转写/渲染）提交 · 迁移判断：改判修订 · 代码量：约 40 行

## 1. 角色（承担什么）

本地执行任务的提交入口：timeline 转写/渲染由本地 worker 执行，不经过 provider 路由与计费；但必须仍过 draining、输入校验与 CommitTask 的配额/控制规则。

## 2. 业务逻辑（可验证的事实）

- ✅ 仅 `TaskTypeTimelineRender` / `TaskTypeTimelineTranscription`，否则 400“本地任务类型无效”（`application/local_submission.go:22-26`）。
- ✅ ctx nil/已取消→ErrUnavailable/err；Draining→503；`decodeObject(intent.Input)` 校验 JSON wire（`:16-33`）。
- ✅ 建 task：ID=NewID，Status=queued，Stage=等待队列调度，Progress=5，原始 `intent.Input` 字节保真入 `InputJSON`（不归一）；`WorkbenchKind=a.WorkbenchKind`；`Preparation!=nil` 则只 return 不落库；否则 `CommitTask(t,nil,nil,a)`（无订单/无 PlatformSubmission）→publicTask（`:34-41`）。
- 🛠️ 新仓 W1 只做 workbench 图片/视频闭环，timeline 两类型不在 `capability/task` 默认类型表（新仓 `api.Intent.Capability` 无 timeline）；Slice 2 不启用该分支，待 timeline 域落地再按同一 `SubmitForPrincipal` 显式接。

## 3. 连接（谁用它 / 它用什么）

上游：timeline 域调用（相邻）；下游：`CommitTask`→createWithinQuota→store（无 billing：CreateAdmittedTask(order=nil)）。跨域边：task intake ← timeline 消费域。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：明确“本地任务绕过路由/计费但不绕过配额/事务/控制”；原始输入字节保真（不归一）。问题：与普通创建是两条 `CommitTask` 路径（一条有订单/授权封顶，一条 nil），且只靠 type 白名单保证；旧 `model.TaskTypeTimeline*` 用字符串常量跨域。

## 5. 绿地重写落点（What if rewriting）

若 timeline 进入新仓：在 `intake` 用显式 `Preparer` 返回 `ChargeMicrocredits=0` 的 Prepared（本地任务无报价），由同一 `SubmitForPrincipal` 提交；仍需绑定/target/consumer 与幂等；纯本地类型可在 generation 规格中标注 no-billing。Slice 2 先不实现并登记 ❓。

## 6. 证据

`backend/internal/task/application/local_submission.go:12-42`；新仓 `capability/task/intake/intake.go` 正价校验（`ChargeMicrocredits<=0` 会拒）表明当前不含本地任务。
