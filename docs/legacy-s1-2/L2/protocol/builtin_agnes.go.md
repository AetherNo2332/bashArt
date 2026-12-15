# `protocol/builtin_agnes.go`

> 域：protocol · 角色：Agnes 视频内置适配（v2.0 / 2.5 / 2.5 Flash） · 迁移判断：保留并重写 · 代码量：约 304 行

## 1. 角色（承担什么）

Agnes AI 官方异步视频协议的内置适配：请求体构造（两代模型）、分辨率/比例规范化、模式推导、create/poll 解析；是 `Builtins()` 的 13 个内置之一（`builtin.go:83`），承载最多厂商特化规则的一个内置文件。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：Metadata：`agnes-video`，Version `1.2.0`，Capability video，create `POST /v1/videos`，poll `GET /agnesapi?video_id={id}&model_name={model}`；`RequiresPublicMediaURLs=true`（`builtin_agnes.go:13-27`）。
- ✅ 沿用：create 只接受 3 个模型：`agnes-video-v2.0` 走 V2.0 体；`agnes-video-2.5`、`agnes-video-2.5-flash` 走 2.5 体；其余报 `Agnes 不支持模型`（`builtin_agnes.go:47-65`）。
- ✅ 沿用：poll 用 `c.Model`（空则回退 `c.Request.Model`）拼 `model_name`，`OriginPath: true` 表示直接覆盖 Base URL 的 path（`builtin_agnes.go:32-42`；宿主 `generation/protocol_auth.go:100-118` 处理 OriginPath）。
- ✅ 沿用：2.5 模式推导优先级：`Extra.mode` → `Operation`（`reference_to_video`/`audio_to_video`→reference；`image_to_video`→keyframe）→ 媒体形态（有视频/音频/参考图→reference；有首尾帧→keyframe；>2 图→reference；1-2 图→keyframe；否则 text）（`builtin_agnes.go:72-96`）。
- ✅ 沿用 2.5 数值边界：`seconds` 默认 5，**必须 4..12**（`builtin_agnes.go:97-100`）；`size` 规范化：`""/auto/720/720p→720P`、`960/960p→960P`、`2k/1440/1440p→2K`，其余报错（`176-187`）；`aspect_ratio` 允许 `21:9,16:9,4:3,1:1,3:4,9:16`（`×` 归一为 `x`），也接受 `WxH` 且宽高均 >0 ≤1,000,000 时按比例精确相等映射，否则报错（`189-216`）；`n` 固定 1；`seed` 透传 `Extra.seed`（`122-133`）。
- ✅ 沿用：2.5 Flash 专属限制：**size 只能 720P**；参考图 ≤5 张；**不支持参考视频**；2.5 非 Flash 允许 720P/960P/2K（`builtin_agnes.go:109-121`）。
- ✅ 沿用：2.5 三模式互斥：text 不接受任何参考媒体；keyframe 需 1-2 张图、不接受音视频/参考角色图，`first_frame`=有序第一张、可选 `last_frame`=第二张；reference 至少一种媒体、images/audios 直接发、videos 发 `{url}` 对象；首尾帧与角色/视频/音频不能混用（`builtin_agnes.go:134-172, 69-71`）。
- ✅ 沿用：V2.0：不支持参考视频/音频；`Operation==reference_to_video` 或存在 `reference_image` 角色时拒绝（提示改用 2.5）；支持 extra 键 `mode/width/height/num_frames/frame_rate/num_inference_steps/seed/negative_prompt`（`builtin_agnes.go:218-227`）。
- ✅ 沿用：V2.0 `Duration>0` 时：`frame_rate` 默认 24，若 extra 提供 `float64` 且 1..60 或 `int` 且 1..60 则采用；未显式给 `num_frames` 时按 `target=Duration*frameRate`，`frames=((target-1+4)/8)*8+1`（向上取到 8k+1），上限 **441**（`builtin_agnes.go:228-247`）。
- ✅ 沿用：V2.0 图片：1 张→`image`=URL；多张→`extra_body.image` 数组 + `extra_body.mode="keyframes"`，并合并用户 `Extra.extra_body`；无图时透传 `extra_body`（`builtin_agnes.go:248-264`）。
- ✅ 沿用：create 解析取 `video_id/task_id/id`，状态缺省 pending（`267-277`）；poll 解析取 `video_id/task_id/id`（缺省 c.TaskID），状态缺省 processing；失败取 `message/detail/error.{message,detail,code}`，缺省“Agnes 视频生成失败”；成功取 `metadata.url` 或顶层 `url`，没有则报错（`279-304`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：仅 `builtin.go:83` 注册；宿主按 `Registry.Resolve("agnes-video")` 取用；测试 `builtin_test.go:340` 等覆盖 flash 拒绝与分辨率分离。
- 下游：`net/http`、`net/url`、`strconv`、`strings`、`fmt`；复用同包 `jsonSpec`/`mergeExtra`/`compactMap`/`mediaValue(s)`/`firstString`/`defaultInt`/`splitVideoImages`/`orderedFrameImages`/`NormalizeStatus`。
- 跨域边：`channeladmin` 目录会列出该协议；`generation` 执行其 create/poll；`task` 的媒体保存/恢复依赖其返回的公开视频 URL（`RequiresPublicMediaURLs=true` 让宿主先水合为公网 URL，`generation/protocol_request.go:117-119`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 业务精度高：时长、帧率、帧数公式、size/ratio 映射、Flash 限制、模式推导优先级、错误消息都是线上打磨结果，重写时**逐条保留**（PR13 04 §1.3 的 `provider/video` 应作为该协议的归属）。
- 但它把“厂商模型 ID 白名单 + 两代协议分支 + 大量默认/约束”塞进通用 protocol 包，新增 Agnes 版本就要改 protocol；绿地应落到 `capability/provider/video`（或一条 manifest）。
- 可维护性：`buildAgnesV25Body`/`buildAgnesV20Body` 是 100+ 行函数，规则密集但可测；`normalizeAgnesV25Resolution` 把 `auto` 映射到 720P 是事实默认，需保留；`model` 用 `r.Model` 精确匹配（大小写/前缀不宽容），`manifestModelID` 对该适配器不适用——两套模型 ID 语义并存。
- 文档缺口：`AttachDocumentation` 依赖 `docs/agnes-video.md`（存在，4340B）；离线文档与代码规则可能漂移，绿地应让文档/校验同源（manifest/测试）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/provider/video`（Agnes 分支或独立 `video/internal/agnes`）；不属于 `capability/protocol`。
- 保留：上述全部模型白名单、模式推导、数值边界、Flash 限制、V2.0 帧数公式、`OriginPath` poll 形状、`RequiresPublicMediaURLs`。
- 改变：把模型常量与限制表化（便于表驱动测试）；错误文本可保留为可读中文但用哨兵分类；`Extra` 类型化（`AgnesOptions`）避免 `map[string]any`；不依赖 `Metadata.Execution` 等旧投影字段。
- 最小测试点：三模型路由；seconds 4/12/3/13；size 各拼写；ratio 像素等价（如 1920x1080→16:9）与非法；Flash 720P/5 图/无视频；V2.0 num_frames 公式边界（1s@24fps→?、上限 441）；poll 成功/失败/缺 URL；`OriginPath` URL 拼接。

## 6. 证据

- `backend/internal/protocol/builtin_agnes.go:13-45` — Metadata 与 poll。
- `backend/internal/protocol/builtin_agnes.go:47-174` — 2.5 体全部规则。
- `backend/internal/protocol/builtin_agnes.go:176-216` — 分辨率/比例规范化。
- `backend/internal/protocol/builtin_agnes.go:218-265` — V2.0 体与帧数公式。
- `backend/internal/protocol/builtin_agnes.go:267-304` — create/poll 解析。
- 测试：`backend/internal/protocol/builtin_test.go:340-448`（Agnes 系列断言）。
