# `ecommerce/doc.go`

> 域：taskadapters · 角色：ecommerce 适配器包说明（历史） · 迁移判断：明确退役 · 代码量：约 33 行

## 1. 角色（承担什么）

纯注释：说明 ecommerce 适配器只做 `ecommerce_project` 授权与结果投递，并记录四笔“已关闭”的迁移债：`ECOMMERCE-ADAPTER-01`（registry/sink 注册）、`ECOMMERCE-ADAPTER-02`（task core 不再读 `metadata.ecommerceProjectId`）、`ECOMMERCE-MATERIALIZER-01`（规划结果 materializer）、`ECOMMERCE-BINDING-01`（planning 提交绑定）（`backend/internal/taskadapters/ecommerce/doc.go:1-33`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- 无运行时代码。
- 历史事实：ecommerce 有 authorizer/sink/binding/planning/runtime 全套；workbench 的 image/video 提交仍走 legacy 路径（`:30-32`）；`metadata.ecommerceProjectId` 曾在 task core 被读取后移到 app 准入（`:18-21`）。
- 🛠️ 退役：PR13 `docs/distilled/04` §三.1 明确不建 ecommerce 任何域/表/字段/适配器；`greenfield/04` §2.2 要求 workbench 彻底清零 `BusinessRef{Application:"ecommerce"}`、`ecommerceProjectId`、`RequireOwnedEcommerceProject`。

## 3. 连接（谁用它 / 它用什么）

- 不被 import；仅记录旧 ecommerce 适配器的依赖方向（`task + authz + identity + ecommerce domain types`）。
- 与 `ecommerce/authorizer.go`、`sink.go`、`planning.go` 的历史装配相关。

## 4. 反思（旧实现的反面教材或可复用内核）

- “adapter 只做授权/投递”的声明被同包 `planning.go`、`runtime.go` 打破（它们做准入编排、任务创建与注册工厂），是旧适配器层夹带业务的典型。
- 四笔迁移债的“关闭”依赖大量 ecommerce 专属代码继续存在；绿地的正确处理是整域退场，而非迁移这些债。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁该文件，不留同名包。
- 需要保留的“历史教训”写入 L1 反例：不要为了适配已退役域而保留 adapter 层符号或条件编译。

## 6. 证据

- `backend/internal/taskadapters/ecommerce/doc.go:1-33` — 全文。
- PR13 `docs/distilled/04-drama-workbench-ark-retired.md` §三.1；`docs/greenfield/04-slice2-w1bc-spec.md` §2.2。
