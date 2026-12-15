# `drama/materializer.go`

> 域：taskadapters · 角色：fail-closed 占位 materializer（PendingMaterializer） · 迁移判断：收敛合并 · 代码量：约 20 行

## 1. 角色（承担什么）

提供一个永不成功的 `PendingMaterializer`：满足 `Materializer` 接口，但任何调用都返回 `ErrMaterializerUnwired`。用于未接通的装配路径/测试夹具，防止“没接 writer 却报成功”或静默丢结果（`backend/internal/taskadapters/drama/materializer.go:10-25`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ErrMaterializerUnwired` 是唯一导出错误；`MaterializeLeased` 忽略 ctx 与 lease，恒返回该错误（`:13-24`）。
- ✅ 设计意图：`PendingMaterializer` 是测试/装配占位，生产必须使用 `LeaseMaterializer`（`doc.go:39-42`；`materializer_test.go:TestPendingMaterializerFailsClosed`）。
- 无其他业务规则、无 IO。

## 3. 连接（谁用它 / 它用什么）

- 上游：测试 `materializer_test.go`；装配期若未注册真实 materializer，可能落到此默认（`doc.go` 说明）。
- 下游：仅 `task.ExecutionLease` 类型。
- 跨域边：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：fail-closed 默认占位比成功空实现安全得多，值得在新测试夹具里保留。
- 病灶：把“未接通”做成可发布到生产接口的实现会掩盖装配遗漏；绿地应让 `assembly` 构造期即拒绝缺失依赖（`New` 返回错误），而不是运行期才报未接。

## 5. 绿地重写落点（What if rewriting）

- 不单独迁；`capability/taskadapters` / `modules/drama` 的构造器对必需端口 nil 直接返回错误。测试可用同名 fake（返回错误）证明失败路径，但不导出到生产 API。
- 保留语义：结果写路径缺失必须报错，不得 no-op 成功。

## 6. 证据

- `backend/internal/taskadapters/drama/materializer.go:10-26` — 全文。
- `backend/internal/taskadapters/drama/materializer_test.go` — fail-closed 断言。
- `backend/internal/taskadapters/drama/doc.go:39-42` — 不得替换为成功桩。
