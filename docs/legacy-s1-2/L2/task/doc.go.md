# `doc.go`

> 域：task · 角色：包边界声明 · 迁移判断：收敛合并 · 代码量：约 6 行

## 1. 角色（承担什么）

仅 6 行 package 注释：task 是独立 domain 模块，按迁移评估 Step 0→6 推进；不得 import app/service/handler；`canvas/commands` 与 `generation` 不得反向 import。无运行时代码。

## 2. 业务逻辑（可验证的事实）

- 无独立业务规则；声明依赖方向意图（`doc.go:1-6`）。
- 🛠️ 注释与实际不符：`diagnostic.go:8-9` import `canvas/commands` + `canvas/mediaversions`，`canvasbinding/**` import `canvas/commands` 与 `repository`，`media_assets.go:9` import `gorm.io/gorm`。契约只停留在文档，没有机器门禁。

## 3. 连接（谁用它 / 它用什么）

无运行时连接。读者=维护者；它约束 task 与 app、canvas、generation 的依赖边。

## 4. 反思（旧实现的反面教材或可复用内核）

若注释可信，这是好的边界声明；但旧仓既写“不得反向 import”，又在同包内做反向依赖，说明“口头架构纪律”不足以守边——绿地必须换成 G1–G7 守卫。

## 5. 绿地重写落点（What if rewriting）

不需要迁移该文件；新仓 `capability/task/facade.go`、`module.go` 的包注释承担说明，依赖方向由 `scripts/arch`（G2）机器检查。

## 6. 证据

`backend/internal/task/doc.go:1-6`；反例 `backend/internal/task/diagnostic.go:8-9`、`backend/internal/task/canvasbinding/service.go:10-15`。
