# `ecommerce/authorizer.go`

> 域：taskadapters · 角色：ecommerce 项目的 TargetAuthorizer（历史） · 迁移判断：明确退役 · 代码量：约 120 行

## 1. 角色（承担什么）

旧电商域 `ecommerce_project` 的 `TargetAuthorizer`：查 `EcommerceProject(userID, id)` 归属与用户 active，铸造带 `read/write` 能力的 Grant。属于已拍板彻底退役的 `ecommerce*`（PR13 `docs/distilled/04` §三.1：前后端均不建立 ecommerce 域、表、字段或适配器）。

## 2. 业务逻辑（可验证的事实——仅作历史记录，不迁入）

- 构造：`Repository==nil`→`ErrUnavailable`；TTL 缺省 `24h`（`backend/internal/taskadapters/ecommerce/authorizer.go:50-63`）。
- 判定：ctx 有效；subject/owner 非空；owner=user；capability 非空；target kind=`ecommerce_project` 且 ID 非空；`EcommerceProject(owner.ID,target.ID)` 非空且 `UserID==owner.ID`；`User` active；`principal.Capabilities ∩ {read,write}` 命中请求 capability（`:66-112`）。
- `Epoch=project.Revision`（`<=0`→1）；Grant 过期 `now+24h` 默认（`:98-111`）。
- 与 canvas 类似但**没有** scope/OwnerID 回退；`effectiveOwner` 仍保留 OwnerID 回退（`:118-128`）。
- 🛠️ 整文件退役：PR13 `distilled/04` §三.1 明确“不建立 ecommerce 任何域、表、字段或适配器”；`greenfield/04` §2.1 规定 `taskadapters` 只保留消费域与 task 之间的 TargetAuthorizer/ResultSink 适配集合，不再有 ecommerce 消费者。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`cmd/server/bootstrap/ecommerce_bootstrap.go:21`、`repository/taskstore/runtime.go:17` 的 registry 装配；`ecommerceagent/application/task_binding.go`。
- 历史下游：`identity`、`kernel`、`model.EcommerceProject/User`、`authz`。
- 绿地：无此边；ecommerce 消费者/目标/表全部不存在。

## 4. 反思（旧实现的反面教材或可复用内核）

- 它本身质量尚可（顺序/能力/fail-closed 与 drama 一致），但整个消费者域被裁决退役，**不能因为实现看起来正确就保留**。
- `doc.go` 的“闭环”记录（`ECOMMERCE-ADAPTER-01..`）恰说明旧架构为 retired 域维持了 authorizer + binding + sinking + planning 一整套设施，是“只增不删”的历史包袱。
- 这类重复在 `taskadapters` 里有 4 份；绿地应按 `task` 的 consumer 白名单只注册真实存在的消费域。

## 5. 绿地重写落点（What if rewriting）

- 驳回：不迁任何符号/常量/表；不保留 `ecommerce_project` target kind 与 `ecommerce` consumer。
- 若历史数据需清理，按 PR13 退役裁决另行处理，不通过 `capability/taskadapters` 重建。
- 最小回归（负例）：全仓 grep `ecommerce`/`ecommerceProjectId`/`RequireOwnedEcommerceProject` 为零（`greenfield/04` §2.2 硬门禁）。

## 6. 证据

- `backend/internal/taskadapters/ecommerce/authorizer.go:15-16,66-112` — kind 与授权逻辑。
- `backend/internal/taskadapters/ecommerce/authorizer_test.go` — 9 个测试（历史）。
- PR13 `docs/distilled/04-drama-workbench-ark-retired.md` §三.1；`docs/greenfield/04-slice2-w1bc-spec.md` §2.1–2.2。
