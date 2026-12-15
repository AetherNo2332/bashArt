# `application/media_errors.go`

> 域：task · 角色：媒体恢复阶段中文标签 · 迁移判断：收敛合并 · 代码量：约 19 行

## 1. 角色（承担什么）

媒体恢复失败阶段的展示标签：`download/upload/local_save/register/local_fallback/offload` 与默认。

## 2. 业务逻辑（可验证的事实）

- 映射：download→“下载结果失败”；upload→“上传 OSS 失败”；local_save→“保存本地文件失败”；register→“登记作品失败”；local_fallback→“本地兜底保存失败”；offload→“同步对象存储失败”；default→“记录恢复信息失败”（`application/media_errors.go:3-20`）。
- 无其他业务规则；stage 是魔法字符串，文案用于 `mediaRecoveryError.Error()`（`media_recovery.go:43-45`）。

## 3. 连接（谁用它 / 它用什么）

上游：`media_recovery.go:44,392`；下游：无。跨域边：无。

## 4. 反思（旧实现的反面教材或可复用内核）

小文件，但反映问题：stage 用字符串、文案硬编码在 task；且把 `upload/local_save` 等 assets 基础设施阶段名暴露到用户文案。绿地用枚举 `MediaStage` + 错误码，由 view/surface 映射文案；assets 的恢复阶段归 assets 域。

## 5. 绿地重写落点（What if rewriting）

并入 `capability/task/execution/internal` 的 `MediaStage` 枚举及其安全文案表（或 assets）；不在 task 留独立文件。最小测试：未知 stage 回默认；文案不含内部路径。

## 6. 证据

`backend/internal/task/application/media_errors.go:3-20`；使用点 `media_recovery.go:43-45,386-403`。
