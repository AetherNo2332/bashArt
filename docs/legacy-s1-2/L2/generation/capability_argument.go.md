# `capability_argument.go`

> 域：generation · 角色：能力参数错误（字段 + issue）· 迁移判断：收敛合并 · 代码量：约 21 行（非空）

## 1. 角色（承担什么）

为“模型能力参数不支持”提供带 `Field`/`Issue` 的结构化错误：包装 `kernel.AppError`，保留 cause，供上层（creationplatform/task/前端）定位是哪个入参、哪类问题

## 2. 业务逻辑（可验证的事实）

- ✅ `NewCapabilityArgumentError(field, issue, cause)`：cause 为空时回退“模型能力参数无效”；外层用 `kernel.BadAuthRequest(cause.Error())` 并设置 `Cause`，`Field/Issue` 用于分类（`capability_argument.go:15-21`）。
- ✅ `Unwrap` 返回内层 AppError，支持 `errors.As/Is`（`:5-13`）。
- ✅ 旧调用点统一用 `issue` 枚举：`unsupported_value`、`item_count`、`invalid_combination`、`required`（见 `task_capability_image.go:82,114,122,148,170,200`、`task_capability_video.go:57,63,69,99,113,131,137,143,149,171`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：generation 内的图片/视频校验与 `capability_image_admission` 构造；上层通过 `Field/Issue` 投影错误。
- 下游：`kernel.AppError/BadAuthRequest`。
- 跨域边：能力拒绝错误 → `task`/`logicalmodel` 预检 → API 响应；绿地由 `generation/api` 的 `ErrCapabilityUnsupported` + `Field/Issue` 详情承担。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：把“字段 + issue + 用户消息”分开，避免只给一句不可定位的 400。
- 旧实现把问题挂在 `kernel.AppError` 上，领域包反向依赖旧 kernel；绿地应定义自己的 `api` 错误类型/详情，由 surface 映射 HTTP。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/api`（`CapabilityError{Field, Issue, Message}` + `ErrCapabilityUnsupported`）+ `capability/generation/submission/internal`（纯校验返回）。
- 保留：`Field/Issue` 语义与四类 issue；改变：不再包装 `kernel.AppError`；`required` 等校验必须在 fail-closed 路径上可区分 `Unsupported`/`Unavailable`。
- 最小测试：`errors.Is(err, ErrCapabilityUnsupported)`、`errors.As` 取到 field/issue；未知字段 vs 越界值 issue 不同。

## 6. 证据

- `backend/internal/generation/capability_argument.go:5-21` — 类型与构造。
- `backend/internal/generation/capability_image_admission.go:42-48` — `ImageParameterAdmissionError` 的同类结构化 error（另一份实现，应合并）。
