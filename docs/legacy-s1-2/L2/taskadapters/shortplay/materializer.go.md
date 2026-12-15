# `shortplay/materializer.go`

> 域：taskadapters · 角色：fail-closed 占位 materializer（历史） · 迁移判断：明确退役 · 代码量：约 20 行

## 1. 角色（承担什么）

`PendingMaterializer`：任何 `MaterializeLeased` 恒返回 `ErrMaterializerUnwired`，用于未接通/测试路径，避免丢弃结果却报成功（`backend/internal/taskadapters/shortplay/materializer.go:10-25`）。shortplay 已退役。

## 2. 业务逻辑（可验证的事实——不迁入）

- 无业务规则；仅 fail-closed 占位（`materializer_test.go:TestPendingMaterializerFailsClosed`）。
- 注释称生产应接 `LeaseMaterializer`，占位只留测试与“绝不能报成功”的构造路径（`:10-17`）。
- 🛠️ 退役：shortplay 域不重建；此类占位在绿地以构造期必填依赖替代，不作为生产实现导出。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：测试/夹具；`shortplay/sink.go` 的 `Materializer` 接口。
- 下游：`task.ExecutionLease`。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 值得保留的只有“缺写路径必须报错”的失败语义；不应保留一个可注册到生产 sink 的占位类型。
- 与 drama 同名文件 20 行雷同，进一步证明四域适配器是复制模板。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- `assembly` 对必需端口 nil 直接构造失败；测试用返回错误的 fake 断言即可。

## 6. 证据

- `backend/internal/taskadapters/shortplay/materializer.go:1-26` — 全文。
- `backend/internal/taskadapters/shortplay/materializer_test.go` — fail-closed 断言。
