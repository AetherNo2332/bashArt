# `resource_placeholders.go`

> 域：generation · 角色：资源占位 `resource:` 的授权校验与水合替换 · 迁移判断：保留并重写 · 代码量：约 164 行（非空）

## 1. 角色（承担什么）

处理协议请求 JSON 里的图片资源占位（`resource:<storageKey>`）：只允许引用当前账号已获准的图片；`hydrate=false` 时校验结构（图片引用必须在清单内、禁止内嵌 base64），`hydrate=true` 时把占位替换为已读取的 dataURL/URL，并把 Claude `type=url` 源转成 base64 信封、Gemini `fileData` 转 `inlineData`。返回值是内存副本，注释强调不得写回 `Task.InputJSON`（`:15-16`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 输入 `images []ResourcePlaceholderReference{StorageKey, DataURL, URL}`；每个 `StorageKey` 必须以 `resource:` 开头，否则“规划图片必须引用当前账号资源”（`resource_placeholders.go:30-34`）。
- ✅ `hydrate=true`：值取 `DataURL` 优先、否则 `URL`，都空→“规划图片尚未读取成功”；快速路径：序列化后不含 `"resource:` 直接返回原值（`:21-29,35-41`）。
- ✅ 遍历 JSON：字符串以 `resource:` 开头→必须在映射内（否则“模型协议引用了未获准的图片”）；`hydrate=false` 时对 `image_url`/`input_image`/`image(source.type=url)`/`fileData.fileUri` 检查引用在清单内；`inlineData` 直接拒绝（“不能持久化内嵌数据”）（`:52-106`）。
- ✅ `hydrate=true`：`{type:"url", url:"resource:..."}` → `{type:"base64", media_type, data}`；`fileData.fileUri` → 删除 fileData、写 `inlineData{mimeType,data}`；dataURL 必须是 `data:` + `;base64,` + `image/`（`SplitResourceImageDataURL`），否则“需要可读取的图片数据”（`:107-136,159-168`）。
- ✅ 仅识别 `image/` MIME 的 dataURL；非图片/非法 dataURL 拒绝。
- ❓ 对 `hydrate=false` 的检查只覆盖几种已知信封（OpenAI/Claude/Gemini 图片形状），其他任意字符串若不以 `resource:` 开头就不校验——资源占位只能防“引用了未获准的 resource:”，不能防普通外链 URL；绿地应明确允许的外部 URL 策略。

## 3. 连接（谁用它 / 它用什么）

- 上游：`agent_placeholders.go:23`（把 `AgentRequests` 经此解析）；`creationplatform/application/application_projection.go:46`（`hydrate=false` 校验）；`provider/text`（hydrate=true 替换后发上游）。
- 下游：仅 `kernel`、stdlib。
- 跨域边：assets/identity 的账号资源所有权 → generation 占位解析 → provider 请求信封；绿地：资源授权校验应归 `capability/generation/submission`（preflight，需 assets 的 `ResourceManager` 端口）或 `capability/task`，信封转换归 `capability/provider`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：占位白名单（必须 `resource:` + 在清单内）、不持久化内嵌数据、水合结果不写回任务输入、不同协议信封的显式转换。
- 反例：**JSON 任意深度遍历替换**（`visit`）会碰到任何字符串值，规则是隐式的（只有 `resource:` 前缀才校验）；授权逻辑埋在一个“顺手做信封转换”的函数里，职责混杂。
- 反例：协议形状（OpenAI/Claude/Gemini）硬编码在 generation 的文件里；绿地应让 provider adapter 负责信封转换，generation 只负责“资源占位→已授权引用”的语义校验。
- 反例：错误文案暴露“规划图片”这类上游业务术语；绿地改为通用 `reference_not_authorized`。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（引用解析/授权：`ParseTaskReferences` + 对 assets 的可用性校验，需注入窄端口）+ `capability/provider`（协议信封转换）。`reference` 子包可承担角色/占位解析。
- 保留：`resource:` 白名单、清单外拒绝、禁内嵌、dataURL 仅 image、hydrate 不写回。
- 改变：不硬编码协议信封；不任意遍历 JSON；资源所有权经 `assets.api` 校验（不靠调用方传全量清单）；错误结构化。
- 最小测试：`resource:` 不在清单→拒；非 `resource:` 的字符串不臆断；`hydrate=false` 含 `inlineData`→拒；`hydrate=true` 缺 data→拒；Claude/Gemini 转换（迁移到 provider 测）。

## 6. 证据

- `backend/internal/generation/resource_placeholders.go:15-43` — 入口与清单校验。
- `backend/internal/generation/resource_placeholders.go:52-136` — JSON 遍历/水合/信封转换。
- `backend/internal/generation/resource_placeholders.go:159-168` — dataURL 拆分。
- 调用：`backend/internal/generation/agent_placeholders.go:23`、`backend/internal/creationplatform/application/application_projection.go:46`。
