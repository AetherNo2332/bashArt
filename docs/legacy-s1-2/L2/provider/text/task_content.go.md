# `text/task_content.go`

> 域：provider · 角色：三协议消息/内容块构造（历史、图片、视频、dataURL） · 迁移判断：保留并重写 · 代码量：约 129 行

## 1. 角色（承担什么）

把协议中立的 `generation.Input`（Prompt、SystemPrompt、TextHistory、ReferenceImages、ReferenceVideos）转成各协议的消息/内容形状：Claude 的 `content` blocks、Responses 的 `input`、Chat Completions 的 `content`；并做历史消息清洗、系统提示合并、dataURL 拆分、按协议拒绝视频。

## 2. 业务逻辑（可验证的事实）

- ✅ **历史清洗** `ValidatedTextHistory`：role 去空白转小写；仅保留 `user`/`assistant` 且 `content` 非空（trim 后）的消息，其余静默丢弃；输出 `{role, content}`（`task_content.go:69-80`）。
- ✅ **Claude** `ClaudeTextContent`：有 `ReferenceVideos` 直接报错“Claude 文本接口不支持参考视频…”；无图 → 返回纯 `Prompt` 字符串；有图 → `[{type:"text",text:Prompt}, ...]`，图片经 `Host.ImageInputURL`：`data:` 前缀必须能被 `SplitDataURL` 解析成 base64，否则报“Claude 参考图片 data URL 无效”，块为 `{type:"image", source:{type:"base64", media_type, data}}`；非 data → `{type:"image", source:{type:"url", url}}`（`task_content.go:9-34`）。
- ✅ `SplitDataURL`：需 `data:` 前缀、含 `,`、header 以 `;base64` 结尾、payload 非空；返回 `(mime, payload, ok)`（`task_content.go:36-49`）。注意它不校验 `image/` 类型。
- ✅ **Responses** `TextResponseInput`：若**无历史、无图、无视频** → 返回 `withSystemPrompt(config, prompt)` 的字符串（system 与 prompt 用 `"\n\n"` 拼接）；否则返回 messages：可选 system、清洗后的历史、末条 user 的 `TextResponseContent` 数组（`task_content.go:51-67,123-129`）。
  - `TextResponseContent`：`input_text` prompt；图片 `{type:"input_image", image_url}`；视频 `{type:"input_video", video_url}`；URL 由 `Host.ImageInputURL`/`VideoInputURL` 提供（`task_content.go:82-99`）。
- ✅ **Chat Completions** `TextChatContent`：无图无视频 → 纯 `Prompt` 字符串；否则 `[{type:"text",text}, ...]`，图片 `{type:"image_url", image_url:{url}}`，视频 `{type:"video_url", video_url:{url}}`（`task_content.go:101-121`）。
- ❓ `Host.ImageInputURL`/`VideoInputURL` 是否可能产生 dataURL、何时内联/上传，在 bootstrap Host；本文件只负责形状。
- ❓ `TextResponseInput` 的“纯字符串 vs messages”分支取决于是否有历史/媒体，意味着系统提示在两种请求形状下位置不同（字符串拼接 vs system role），需测试锁定。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task.go:28,50,70,93` 调用 `TextResponseInput` / `TextChatContent` / `ClaudeTextContent`；`ValidatedTextHistory` 也被 `task.go:69,90` 直接使用。
- 下游：`runner.go` 的 `Host.ImageInputURL`/`Host.VideoInputURL`；`generation.Input`、`generation.TextMessage`、`generation.Config` 类型。
- 跨域边：`task → provider/text`（内容投影）；`provider/text → generation`（输入类型）；媒体地址解析由 bootstrap 注入（`Host`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用内核：历史仅允许 user/assistant 且空内容丢弃；Claude 无视频时显式失败而非静默丢弃（注释明确写了“静默丢弃会让模型在没看到视频时照样作答”，`task_content.go:10`）；Claude `data:` 图片必须校验并转 base64 source。
- 反例：三种协议的内容块形状/系统提示位置散落于同文件 if/else；`SplitDataURL` 不校验 MIME 前缀且 `data:` 的 `,` 索引边界只做 `> len("data:")`；`String` vs blocks 两态由数据是否存在隐式决定。
- 反例：图片/视频 URL 由 `Host` 回调提供，内容构造与媒体上传/签名/压缩耦合在 bootstrap；本文件难以独立单测。

## 5. 绿地重写落点（What if rewriting）

- 落点：三个协议子包各自的 `content` 映射（`capability/provider/text` 内按 wire 分文件/子包，经 `internal` 共享历史清洗）；`generation.Input` 不再被 provider 直接 import，改用 provider 自己的输入 DTO（字段对齐即可）。
- 必须改变：按协议能力声明拒绝不支持内容（如 Claude 无视频）；dataURL 解析与 MIME 校验放共用 `internal` 并覆盖非法输入；系统提示位置作为协议构造常量/表，不做隐式两态。
- 最小测试点：表驱动（system 空/非空 × 历史空/非空 × 图/视频/无）覆盖三协议；非法 dataURL、`data:image/png;base64,`（空 payload）、非 image MIME 的行为；Claude 视频报错。

## 6. 证据

- `backend/internal/provider/text/task_content.go:9-49` — Claude 内容、dataURL 拆分。
- `backend/internal/provider/text/task_content.go:51-80` — Responses input 两态、历史清洗。
- `backend/internal/provider/text/task_content.go:82-129` — Responses/Chat 内容块与系统提示拼接。
- `backend/internal/provider/text/task.go:28,50,70,93-97` — 调用点。
