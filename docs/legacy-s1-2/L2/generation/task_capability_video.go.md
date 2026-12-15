# `task_capability_video.go`

> 域：generation · 角色：视频任务的能力准入（引用/时长/比例/分辨率/操作）· 迁移判断：保留并重写 · 代码量：约 94 行（非空）

## 1. 角色（承担什么）

对视频任务输入做能力准入：提示词长度、参考素材数量/字节/时长、Volcengine 全模态引用组合、时长/比例/分辨率是否在 profile 内、生成操作是否被支持；并在唯一分辨率时固定 `VQuality`。

## 2. 业务逻辑（可验证的事实）

- ✅ `ApplyFixedVideoResolution`：profile 只声明 1 个分辨率时，把 `VQuality` 设为该声明写法（`:11-25`）。
- ✅ `ValidateVideoTask`：profile 为 nil → 报“当前视频模型能力参数无效”（**这里 fail-closed**，与 `task_capability.go:518` 的 caller 放行形成对比）；提示词 runes ≤ `PromptMaxChars`；引用数量→媒体上限→选项（`:27-51`）。
- ✅ 引用数量：图片/视频/音频分别 ≤ Max；**火山方舟视频协议** 若有音频但无图片且无视频 → 拒“全模态参考不支持纯音频或文本+音频”；图片数 < `MinImages` → 拒（`:53-75`）。
- ✅ 媒体上限：图片字节；视频字节与时长（`DurationMs > MaxVideoDuration*1000`）；音频字节与时长（`:77-123`）。
- ✅ 选项：`videoSeconds` 必须能解析为整数且在时长声明内（range 步长/enum）；`Size` 非空必须满足比例（1% 容差/别名）；`VQuality` 非自动时必须在分辨率声明内；操作：`metadata.videoEditOperation` 优先，否则有参考图→`image_to_video`、否则 `DefaultOperation`；必须在 `Operations` 内（`:125-177`）。
- ❓ 操作默认推导仍是“有图→image_to_video”，**不带角色**：首帧/尾帧与普通参考图不区分——正是 GEN-01 要改判的旧口径（PR13 `creationplatform-decommission` §3.2）。绿地改用 `DeriveVideoOperation(refs, allowed)`。
- ❓ 选项校验只在显式 `Size` 非空时查比例；空比例交给默认值回填；`VQuality` 为自动值时放行；需确保默认值回填发生在校验前。

## 3. 连接（谁用它 / 它用什么）

- 上游：`task_capability.go:311-342`（管理视频）、`:538-546`（自定义视频）。
- 下游：`capability_rules`（时长/比例/自动判定）、`types.VideoResolutionNameRequest`、`kernel`、`model`。
- 跨域边：视频任务预检 → generation 视频准入 → 归一输入；操作/时长同时被 `logicalmodel` 报价（选项）与 `provider` 请求使用；绿地操作推导归 `capability/generation/operation`，准入归 `submission`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：引用计数/字节/时长、火山纯音频组合拒绝、时长/比例/分辨率/操作校验、固定单分辨率自动填——都是必须保留的边界。
- 反例：**操作推导不看角色**（`:153-167`），首尾帧被判成 `image_to_video` 或 `reference_to_video` 与 CP/画布语义分叉，GEN-01 明确改判；绿地必须用 `ReferenceInput{Kind,Role,ID}` 与 `DeriveVideoOperation`，未知/不允许操作返回错误。
- 反例：操作默认推导内嵌在准入里，与 `media_operation.SelectVideoOperation`、CP `DeriveVideoOperation`、workbench 各一份（三处漂移）——绿地唯一来源。
- 反例：`ValidateVideoTask` 的 nil 判拒，但 caller 在自定义路径提前放行，实际 fail-open；说明校验函数自身正确不代表边界安全。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission`（`ValidateVideoRequest`/`Freeze`）+ `capability/generation/operation`（GEN-01 角色感知推导，取代本文件的操作分支）。
- 保留：阈值、火山组合拒绝、时长/比例/分辨率校验、单分辨率固定。
- 改变：操作由 `DeriveVideoOperation` 推导；缺 profile 一律拒绝；错误带 field/issue；不依赖 `model` 协议枚举（由 profile 声明“纯音频不支持”等约束）。
- 最小测试：纯音频 Ark 拒绝；MinImages 不足拒；时长步长/枚举；比例 1% 边界；首帧+尾帧→`image_to_video`；参考图无角色→`reference_to_video`；不被允许的操作拒。

## 6. 证据

- `backend/internal/generation/task_capability_video.go:11-51` — 固定分辨率与入口。
- `backend/internal/generation/task_capability_video.go:53-123` — 引用数量/介质。
- `backend/internal/generation/task_capability_video.go:125-177` — 选项与操作推导（角色盲区）。
