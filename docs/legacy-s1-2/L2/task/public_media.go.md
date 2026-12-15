# `public_media.go`

> 域：task · 角色：结果媒体链接脱敏 · 迁移判断：保留并重写 · 代码量：约 61 行

## 1. 角色（承担什么）

用户可见任务结果的媒体字段净化：\`PublicTask\` 调用它，防止把任意外部/内联链接原样回显给前端。

## 2. 业务逻辑（可验证的事实）

- ✅ 仅当 `result["mode"]` 为 `image/video/audio` 才处理（`public_media.go:10-27`）。
- ✅ `mediaResultFields` 22 个候选字段（images/image/video/videos/audio/audios/attachments/posterUrl/…/content/cover 等）；命中值若为字符串并以 `https:`/`http:`/`//`/`data:`/`file:`/`blob:` 开头则删除；map 递归、数组逐项；返回 changed（`:8,29-66`）。
- ✅ 全部 strip 后若 JSON 重编码失败返回空串（`:23-26`）。

## 3. 连接（谁用它 / 它用什么）

上游：`public_task.go:19`；下游：无（纯规则）。跨域边：无。

## 4. 反思（旧实现的反面教材或可复用内核）

做得好：用户面结果只允许受管资源引用，不直接把 provider 临时 URL 透出；对 `data:` 也剥，避免大 base64 回显。问题：按“字段名 + 字符串前缀”黑名单剥离，容易漏（新字段/嵌套 key）或误删（用户 prompt 中的 URL 文本）；这是 schema 未结构化的补丁。绿地把结果 `resources[]` 结构化，surface/view 只序列化受管资源 URL（sealed/受控）。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/view/internal`：绿地主路径不再靠黑名单，`ResultJSON` 在写入时即结构化产出仅含 resource 引用；保底净化保留（白名单 key + 受管 URL 校验）作迁移期兼容。最小测试：`data:`/`http://`/`//`/`file:` 被删；`resource:` 保留；非媒体 mode 不动。

## 6. 证据

`backend/internal/task/public_media.go:8,10-66`；调用 `backend/internal/task/public_task.go:19`。
