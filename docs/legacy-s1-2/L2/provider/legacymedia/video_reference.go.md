# `video_reference.go`

> 域：provider · 角色：Seedance `/videos` 参考素材 URL 选择纯函数 · 迁移判断：收敛合并 · 代码量：约 22 行

## 1. 角色（承担什么）

`SeedanceVideosMediaURL(media)`：为旧 `/videos` 视频接口从 `generation.Media` 中选一个上游可接受的参考素材地址——data URL 优先，其次公网 URL。只有一个函数，被 `transport` 的视频请求构造复用。属于“输入形态校验”纯函数。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：顺序：`media.DataURL` 去空白，若以 `data:` 开头（**大小写敏感**）直接返回；否则取 `media.URL` 去空白，若以 `data:` 开头或 `provider.IsPublicMediaURL`（仅判 `http://`/`https://` 前缀、大小写不敏感）就返回；否则报 `Seedance /videos 参考素材需要公网 URL 或 data URL`（`video_reference.go:11-22`；`provider/media.go:12-16`）。`DataURL` 优先级高于 `URL`。
- ✅ 测试锁定的事实：`DataURL` 为 `" data:video/mp4;base64,eA== "` 时返回去空白后的 data URL；`DataURL="ignored"`、`URL=" https://..."` 回落到 URL 并去空白；`URL="data:audio/mp3;..."` 接受；`URL="HTTP://..."` 接受；`asset://video`、空值、以及 `DATA:video/...`（大写前缀）均拒绝且错误文案固定（`video_reference_test.go:9-34`）。
- ⚠️ 事实：只校验 `data:` 前缀，**不校验 data URL 的 MIME**（`data:text/html,...`、`data:application/...` 也会通过）；不解析/校验 base64；对 http(s) 不做私网/SSRF 校验（仅 scheme）。角色/素材类型（首帧/尾帧/参考/音频）也不在函数内区分。
- ❓ 待确认：视频接口允许的参考素材类型由 `transport/video_request.go:103,114` 调用处决定（分别传视频/音频 `Media`）；但 data URL 的 MIME 白名单、以及“首帧/尾帧当参考”的 GEN-01 语义应由生成侧保证，本函数无法兜底。

## 3. 连接（谁用它 / 它用什么）

- 上游：`transport/video_request.go:103,114` 在构造 Seedance `/videos` 请求时对视频/音频参考素材调用；`transport/video.go` 相关视频路径依赖同一族选项函数。
- 下游：`generation.Media`、`provider.IsPublicMediaURL`（同域）。
- 跨域边：`provider/transport → provider/legacymedia`（同域子包依赖，使 legacymedia 成为 transport 的工具库）；绿地应把该函数放 `provider/video/internal` 或 transport，不留在 `legacymedia`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 反例：`data:` 大小写敏感但 http(s) 大小写不敏感（`provider.IsPublicMediaURL` 先转小写），同一函数两套大小写规则；测试把 `DATA:` 拒绝锁成事实，属于实现细节而非业务规则，绿地应统一按 RFC 大小写不敏感处理并改测试。
- 反例：名字声称选“参考素材”，实际不区分素材类型/角色；`data:` MIME 不校验，可能把文本或错误 MIME 的 data URL 发给上游；http(s) 仅 scheme 检查，若上游要求公网可达，内网地址会漏过（SSRF 由出站/下载层另行负责，但此函数名易误导）。
- 可复用内核：data URL 优先于 URL 的取值顺序；空值/`asset://` 等非 http(s)/data 的显式拒绝；固定中文错误文案；去空白归一。
- 最小测试点：MIME 白名单（video/*、audio/* 按角色）；大小写；空白；asset URL 拒绝；与 transport 的 URL 安全校验分工。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/video/internal`（Seedance 请求素材 URL 选择纯函数）；`data:` MIME 白名单与角色校验由 `generation` 的参考输入契约（`ReferenceInput{Kind,Role}`）先行保证，transport 只做形态校验。
- 必须保留：优先 data URL、回落 URL；拒绝 asset/空；中文错误语义；去空白。
- 必须改变：MIME 与大小写规范化；不把 `generation.Media` 当入参（用适配器自身 `Reference` 类型）；不放在 `legacymedia` 供 transport 反向复用。
- 最小测试点：`data:text/html` 拒绝；`DATA:video/mp4` 接受（新口径需记录）；http(s) 保留；`asset://` 拒绝。

## 6. 证据

- `backend/internal/provider/legacymedia/video_reference.go:11-22` — 函数实现与错误文案。
- `backend/internal/provider/legacymedia/video_reference_test.go:9-34` — 7 个用例锁定大小写/优先级/回落/拒绝。
- `backend/internal/provider/media.go:12-16` — `IsPublicMediaURL` 只判 scheme。
- `backend/internal/provider/transport/video_request.go:103,114` — 调用点（视频/音频参考）。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md §1.4` — GEN-01..03 参考角色与输入解析归 generation。
