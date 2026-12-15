# `capability_argument.go`

> 域：logicalmodel · 角色：能力不匹配错误投影 · 迁移判断：收敛合并 · 代码量：约 21 行

## 1. 角色（承担什么）
把 `MatchCapability` 返回的结构化不匹配原因映射为旧 `kernel` 的模型错误：统一错误码 `ErrCodeModelCapabilityNotSupported`、可读文案与 `capabilityIssues` 明细，并把第一个参数类问题提升为 `field/issue/message`，供前端定位“哪个参数不支持”。同时导出两个标签函数别名。属于错误投影薄壳。

## 2. 业务逻辑（可验证的事实）
- ✅ `CapabilityMismatchError`（`capability_argument.go:5-21`）：
  - 总错误：`kernel.NewModelError(kernel.ErrCodeModelCapabilityNotSupported, "所选模型不支持当前请求")`；
  - `details.capabilityIssues = match.Issues`（完整问题列表）；
  - 遍历 issues，只取第一个 `Kind` 为 `option` 或 `image_parameter` 的项：`field = issue.Name`，若 `field == "vquality"` 改写成 `quality`；`issue = "unsupported_value"`；`message = issue.Reason`。
  - 若问题是 `capability/operation/input` 类型，则不写 `field/issue/message`（仅保留 `capabilityIssues`）。
- 标签：`CapabilityInputLabel` / `CapabilityOptionLabel` 仅转发内部 `capabilityInputLabel/capabilityOptionLabel`（`coverage.go:373-418`）；不属于业务规则。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_router.go:353-356`（目录解析时能力不匹配）、`runtime_pinned.go:93-96`。
- 下游：`internal/kernel`（`NewModelError`、`ErrCodeModelCapabilityNotSupported`）；`CapabilityMatch/Issue` 来自 `types.go`；标签来自 `coverage.go`。
- 跨域边：错误码/字段名是 HTTP 与 `task` 预检可读的契约；绿地应由 `capability/logicalmodel/api` 暴露 typed `CapabilityMismatchError`，`surface/http` 负责映射成 HTTP 错误体。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：错误不只说“不支持”，还带 `field/issue/message` 与完整 issue 列表，前端可精准提示；`vquality → quality` 的兼容映射说明历史字段名迁移。
- 反面：domain 直接依赖 `kernel` 错误构造器与 HTTP 错误码常量，把 transport 语义带进能力层；`vquality` 字符串在业务与错误层同时出现；标签函数导出仅为给旧 handler 用。
- 绿地不能照抄：错误投影不应在 catalog/routing 的 `internal` 里调 `kernel`；应返回 typed `CapabilityIssue`，由 api/surface 决定 HTTP 状态与字段名。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/api`（typed `CapabilityMismatch` 错误含 `Field/Issue/Message`、issues）与 `surface/http` 的错误映射；`catalog/internal` 只返回 `[]Issue`。
- 要保留的语义：完整 issues 列表；首个参数/图片参数问题提升为 field；`vquality` 兼容别名映射；不支持原因不丢失。
- 必须改变的做法：去掉 `kernel` 与导出标签函数；错误文案单点定义。
- 最小测试点：参数越界、未知参数、操作不支持、能力类型不匹配分别断言 error 的 `Field/Issue` 与 issue 列表；无 `option/image_parameter` 问题时 `Field` 为空。

## 6. 证据
- `backend/internal/logicalmodel/capability_argument.go:5-24` — 错误构造与标签转发。
- `backend/internal/logicalmodel/runtime_router.go:341-357` — 调用点（能力不匹配）。
- `backend/internal/logicalmodel/runtime_pinned.go:81-96` — 调用点（pinned 路由解析）。
- `backend/internal/logicalmodel/coverage.go:266-279,373-418` — issue 来源与标签文案。
