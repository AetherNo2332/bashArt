# `shortplay/authorizer.go`

> 域：taskadapters · 角色：shortplay 作品的 TargetAuthorizer（历史） · 迁移判断：明确退役 · 代码量：约 120 行

## 1. 角色（承担什么）

`shortplay` 目标（作品 ID）的 `authz.TargetAuthorizer`：查 `ShortplayByID` 归属与用户 active，铸造 read/write 能力 Grant。已随 shortplay 域退役。

## 2. 业务逻辑（可验证的事实——不迁入）

- 构造：`Repository==nil`→`ErrUnavailable`；TTL 缺省 `24h`（`backend/internal/taskadapters/shortplay/authorizer.go:51-64`）。
- 判定：ctx 有效；subject/owner 非空；owner=user；capability 非空；target kind=`shortplay` 且 ID 非空；`ShortplayByID(target.ID)` 非空，`row.ID==target.ID` 且 `row.UserID==owner.ID`；`User` active；`principal.Capabilities ∩ {read,write}` 命中（`:67-100`）。
- `Epoch` 固定 `1`（不随作品版本变化）；`ExpiresAt=now+TTL`（`:99-107`）。
- `effectiveOwner` 保留 OwnerID 回退（`:121-131`）；`currentTime` 处理 now 为 nil（`:110-115`）。
- 🛠️ 退役：PR13 `distilled/04` §三.2；shortplay 目标/表/适配器都不建立。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`cmd/server/bootstrap/task_consumers.go:10`、`repository/taskstore/runtime.go:18` 装配；`support_runtime.go:21`。
- 历史下游：`identity`、`kernel`、`model.Shortplay/User`、`authz`。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 与 canvas/drama/ecommerce 同构；本域 `Epoch` 恒 1，说明“epoch 版本围栏”并非全消费域都真正落地——绿地若要统一授权语义，应明确哪些资源有版本锚。
- 整个 shortplay 域的 task 接入（authorizer/binding/creation/sink/materializer）是一套完整但已裁决退役的设施，不应以“已适配 task”为由保留。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁；不留 `shortplay` target kind / consumer 常量。
- 记录教训：退役域若还在 task 注册表/装配中，会成为永远无法删除的依赖面。

## 6. 证据

- `backend/internal/taskadapters/shortplay/authorizer.go:15-16,67-107` — kind 与授权。
- `backend/internal/taskadapters/shortplay/authorizer_test.go` — 9 个测试（历史）。
- PR13 `docs/distilled/04-drama-workbench-ark-retired.md` §三.2。
