# `admission.go`

> 域：task · 角色：功能开关准入判定 · 迁移判断：改判修订 · 代码量：约 38 行

## 1. 角色（承担什么）

纯判定文件，不是持久化；`AdmissionHost` 只有一个 `RequireFeature(name) error`。把工作台归属、请求 `mode`、任务类型统一映射成 `FeatureVideoWorkbench` / `FeatureImageWorkbench`。

## 2. 业务逻辑（可验证的事实）

- ✅ `IsVideoTaskType`：`canvas_video` 或 `video_` 前缀（`admission.go:17-19`）。
- ✅ `RequireGenerationFeatures`：`workbenchKind` 为空先由 `WorkbenchKind(input, taskType)` 推导；`!ownedEcommerce && workbenchKind==""` 直接放行；视频（前缀 / `mode=video` / 视频工作台）要 `FeatureVideoWorkbench`；图片（`canvas_image` / `mode=image` / 图片工作台）要 `FeatureImageWorkbench`（`admission.go:25-42`）。
- 🛠️ `ownedEcommerce` 入参与旁路随 `ecommerce` 整体退役（PR13 README §三、`creationplatform-decommission…:542`）；旧注释已自述 task 核心不再读 `metadata.ecommerceProjectId`（`admission.go:21-24`），但参数仍在，属于过渡半成品。
- ❓ 无 workbenchKind 的 `video_*`/`canvas_image` 在旧逻辑里会因 `workbenchKind==""` 绕过功能开关（如果 ownedEcommerce 为 false）；绿地编码前确认这类入口是否已绝迹，否则应 fail-closed。

## 3. 连接（谁用它 / 它用什么）

上游：旧 `Creator.prepareInput` 调 `host.RequireFeatures`（`creation.go:109`），由 `application/creation_preflight.go:18-24` 适配。下游：`platform.FeatureVideoWorkbench/FeatureImageWorkbench` 与 `RequireFeature` 实现（组合根）。跨域边：task intake → policysettings/feature gate（经注入端口，不直接调平台）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：`ownedEcommerce` 把业务归属塞进通用准入，使 task 核心知道电商；`!ownedEcommerce && workbenchKind==""` 是默认放行分支，缺 metadata 时可能绕过功能开关。内核：把开关映射到“视频/图片工作台”业务语义而非原始请求字段，可保留为纯表。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake/internal/features.go` 的纯映射 + intake 注入的窄 `FeatureGate`（assembly 接 policysettings）。删 `ownedEcommerce` 参数与 ecommerce 分支；缺 workbenchKind 时按 capability 本身判定 gate。最小断言：`video_*` 无 workbenchKind 也必须问 FeatureVideoWorkbench；`canvas_image` 问 image gate。

## 6. 证据

`backend/internal/task/admission.go:17-42`（前缀/gate 映射）；调用点 `backend/internal/task/creation.go:109`、`backend/internal/task/application/creation_preflight.go:18-24`；退役依据 PR13 `docs/greenfield/05-gen2-impact-and-legacy-distillation.md:28` 与 README §三。
