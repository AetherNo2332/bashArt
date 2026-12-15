# `features.go`

> 域：workbench · 角色：workbench 自持的目录功能开关门（FeatureGate） · 迁移判断：改判修订 · 代码量：约 13 行

## 1. 角色（承担什么）

定义 `FeatureGate` 接口（`RequireWorkbenchFeature(kind)`）、函数适配器 `FeatureGateFunc`，以及 `Service.requireCatalogFeature(kind)`：`features==nil`→503 `"工作台功能开关未配置"`；否则调 gate（`backend/internal/workbench/features.go:5-18`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 目录读（`PublicTools`）必须先过 feature gate 再读 repo：`PublicTools` 先 `validKind`、再 `requireCatalogFeature`、再 `repo.WorkbenchTools`（`service.go:145-152`；测试 `features_test.go:TestPublicToolsRequiresFeatureBeforeReadingCatalog`）。
- ✅ 非法 kind 在访问 gate 之前就被拒绝（`features_test.go:39-52`）。
- ✅ 缺 gate 即拒绝（`features.go:13-17`），不是默认放开。
- 🛠️ 绿地方向：PR13 `distilled/04` §三.4 与 `greenfield/04` §2.2 明确 `modules/workbench/governance` 只消费 `audit/assets/policysettings` 端口，**禁止自持 `AdminGate`/`ResourceAccessIssuer`/`FeatureGate` 实现**。本文件把开关判定做成 workbench 自己的接口 + `Service` 持有，属于旧病灶。

## 3. 连接（谁用它 / 它用什么）

- 上游：`service.go` 的 `PublicTools` 调用；生产装配 `cmd/server/domain_routes.go:136-142` 用 `workbench.FeatureGateFunc` 把 `kind` 映射到 `platform.FeatureImageWorkbench`/`FeatureVideoWorkbench` 并调 `runtime.RequireFeature`。
- 下游：旧 `platform` feature 开关/`kernel` 错误（503）。
- 跨域边：`workbench 公开目录读 → policysettings/feature 开关`；绿地把该边收进 governance 的 `FeatureGate` 端口，由 assembly 适配 `policysettings.api`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：目录读取先判定功能开放，再读数据库；非法 kind 先拒绝；缺开关配置 fail-closed。
- 病灶：workbench 自持 gate 接口、Service 持有并可选传参（`New(..., features ...FeatureGate)` 变参），让“有没有 gate”取决于装配者；`FeatureGateFunc` 把开关 key 映射藏在 cmd 装配；`ecommerceFeatureRoutes` 测试说明开关与 ecommerce 曾互相纠缠。绿地按 PR13 把开关端口收敛到 governance，由 `policysettings.api.Store` 提供，不自立接口实现。

## 5. 绿地重写落点（What if rewriting）

- 落点：`modules/workbench/governance` 消费 `api.FeatureGate`（`Enabled(ctx,key)(bool,error)`），`assembly` 用 `policysettings` 实现；删本文件的 `FeatureGate`/`FeatureGateFunc`/`requireCatalogFeature`。
- 保留：公开目录读先过开关、非法类型先拒绝、缺设置即拒绝（`greenfield/04` §2.2 的 `api/deps.go` 注释也要求 missing setting fail-closed）。
- 改变：开关 key 由 `policysettings` 定义（如 `workbench.image`/`workbench.video`，具体名待定 ❓）；开关判定归 governance 的 `CheckCatalogVisible` 之类方法；`Service` 不再自己持 gate 实现。
- 最小测试：image/video 分别映射到正确 key；未配置/读取失败→拒绝；非法 kind 不触发开关读取；gate 拒绝时不读目录。

## 6. 证据

- `backend/internal/workbench/features.go:5-18` — 全文。
- `backend/internal/workbench/features_test.go:20-52` — 开关先于读取、非法 kind、缺 gate。
- `backend/cmd/server/domain_routes.go:136-142` — 生产注入映射。
- PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.2；`docs/distilled/04-drama-workbench-ark-retired.md` §三.4。
