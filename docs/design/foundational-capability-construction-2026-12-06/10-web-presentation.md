# S9b Web 展示与生命周期施工

> **现状校正（2026-12-11）**：本文是 S9b 施工合同快照，只覆盖前端展示层。当前用户工作台统一 `StudioNavigation`，后台复用 `AdminShell` / `AdminPageFrame`，主题 token 在 `web/src/styles/studio-primitives.css`、`studio-theme.css` 与 `web/src/lib/app-theme.ts`。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 日期：2026-12-06
> 工作树：`F:\Trae projects\open-ai-canvas-pr3`
> 分支 / 基线：`codex/pr3-takeover` / `827416222`
> 上位文档：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 侦察依据：[前端平台](../../foundational-capability-recon-2026-12-06/05-frontend-platform.md)、[资源生命周期](../../foundational-capability-recon-2026-12-06/02-resource-lifecycle.md)、[Agent 与插件](../../foundational-capability-recon-2026-12-06/06-agent-plugin.md)、[codegraph 交叉扫描](../../foundational-capability-recon-2026-12-06/07-codegraph-crosscut.md)
> 状态：规划文档。本轮不修改生产代码，不运行 test/build/lint/浏览器验收。

## 1. 目标与非目标

### 1.1 目标

把 Web 侧重复的“状态到展示”判断收口为可独立测试的纯函数，把网络、缓存、会话刷新等副作用留在 `web/src/services`：

1. `presentGenerationTask()` 统一任务 `status`、`stage`、`resultState`、`outputs`、取消、重试和进度。
2. `presentAgentRun()` 统一 Agent run 的 active、terminal、cleaning、undo、compaction、标签和头像状态。
3. 资源展示统一经过一个 presentation resolver，集中决定 access、variant、cache、fallback 和 credentials。
4. 本机 runtime 的 depth、lineart、pose 三个客户端只抽 transport、session refresh、bounded response、data URL/base64 和输入大小；各自 payload、结果字段、状态字段和错误文案保留。
5. 在 S1/S4/S6 契约尚未冻结时，先做纯前端 adapter 和现有类型收敛，不要求后端先改。

### 1.2 非目标

- 不修改后端、数据库、OpenAPI、任务控制面、计费或资源授权。
- 不实现 feature/scope/error presenter；这部分归 S9a。
- 不修改插件 manifest、plugin host、plugin registry、插件页面或 editor slot 权限；这部分归 S8。
- 不重做 SSE/事件总线，只替换“何时算终态”的本地判断。
- 不重做媒体字节缓存、整文件预取、OSS/CDN 分发策略或资源删除/引用生命周期。
- 不改变页面信息架构、视觉语言或设计 token；只替换状态判断和展示来源。
- 不新增全局 store、React Query 层或“前端大一统框架”。
- 规划阶段不跑测试、构建、lint、浏览器验收；文末命令是后续施工/汇总门禁，不是本轮已通过证据。

### 1.3 落点规则

- 纯展示、纯状态、纯映射：`web/src/lib`。
- 网络、缓存、会话刷新、资源 access、本机 transport：`web/src/services`。
- 页面私有布局、弹窗、样式和交互状态：继续留在页面目录。
- 组件只消费 presenter/resolver 的结果，不自行解释 `status`、`stage`、`cleanupPending` 或资源变体。

## 2. 主要落点与保护路径

### 2.1 本面主要落点

| 面 | 允许写入 |
| --- | --- |
| 任务展示 | `web/src/lib/generation-task-display.ts`；任务中心、工作台、画布任务面板、创建页的展示消费文件 |
| Agent 展示/生命周期 | `web/src/lib/agent/agent-run-presentation.ts`（新增）及 `web/src/lib/agent` 生命周期文件；`web/src/components/agent/agent-panel*.tsx`；`web/src/services/agent/conversation-controller.ts`；`web/src/sdk/agent/client.ts` 和 `web/src/services/api/agent.ts` 中仅终态判断的接线 |
| 资源展示 | `web/src/lib/resource-presentation.ts`（新增）、`web/src/services/resource-presentation.ts`（新增）；`CachedResourceImage`、素材封面、画布媒体节点、任务/工作台/电商缩略图、音视频播放和下载展示消费文件 |
| 本机 runtime | `web/src/services/local-runtime/image-client.ts`（新增）；`web/src/services/depth-runtime.ts`、`lineart-runtime.ts`、`pose-runtime.ts` |

### 2.2 本面禁改

- `web/src/components/auth/**`、`web/src/router.tsx`、导航 feature gate、`web/src/lib/user-scope*`、query key、`web/src/services/api/request.ts`、`error-codes.ts`、`generation-error.ts`：归 S9a。
- `web/src/lib/plugins/**`、`web/src/services/plugin-host.ts`、`web/src/services/plugin-registry.ts`、插件页面和 editor slot：归 S8。
- `web/src/services/api/resources.ts` 的 access 合同、`web/src/services/api/task-center.ts` 的任务类型、`web/src/sdk/agent/contract.ts` 的 Agent 合同：只消费，不在这里改协议；若 S4/S6 需要扩展，由对应面先冻结。
- `backend/**`、`docs/**` 其他文件、根 `README.md`。
- 不修改页面业务写路径：上传、生成、审批、删除、计费、配额、密钥。

## 3. 当前证据与问题定位

行号对应当前基线，施工前以符号名和路径复核。

| 面 | 现状 | 证据 |
| --- | --- | --- |
| 任务展示 | 已有 `generationTaskPhase`、`generationTaskStatusLabel`、`generationTaskShowsProgress` 等零散 presenter，但没有统一输出 `resultState/outputs/terminal/retry`；工作台仍把空进度钳到 4–99% | `web/src/lib/generation-task-display.ts`；`web/src/pages/workbench/workbench-gallery.tsx:198`；`web/src/services/api/task-center.ts:52`；`web/src/services/project-asset-sync.ts:388`；`web/src/services/generation-task-materializer.ts:210` |
| Agent 生命周期 | SSE 客户端把 `cleanupPending` 算作未终态；面板计划条、撤销、上下文压缩却只看 `status` | `web/src/sdk/agent/client.ts:40`；`web/src/services/api/agent.ts:354`；`web/src/components/agent/agent-panel.tsx:334`；`web/src/lib/agent/agent-run-undo.ts:21`；`web/src/lib/agent/context-usage.ts:189`；`web/src/services/agent/conversation-controller.ts:53` |
| 资源展示 | 同一资源存在两条展示路径：一条先 `getResourceAccess`，一条直接拼 `/resources/:id/file?variant=...`；缩略图回退和缓存行为不一致 | `web/src/services/api/resources.ts:609,621`；`web/src/components/cached-resource-image.tsx:68`；`web/src/components/assets/asset-rich-cover.tsx:18`；`web/src/pages/ecommerce/result-gallery.tsx:275` |
| 本机 runtime | depth、lineart、pose 三份 `sourceToDataUrl`、`ensureTransport`、`requestRuntimeResponse`、`bytesToBase64` 结构一致，payload/结果不同 | `web/src/services/depth-runtime.ts:85`；`web/src/services/lineart-runtime.ts:85`；`web/src/services/pose-runtime.ts:87`；`web/src/components/canvas/nodes/media-conversion-node.tsx:194-198` |

## 4. 依赖与接口冻结点

### 4.1 S1：错误/reason/重试

当前 S1 尚未冻结。S9b 不新增错误类型、不解析 `msg`、不复制 reason 注册表。

- `presentGenerationTask()` 只接收可选的 `retryBlocked`、`attentionLabel` 事实；错误文案仍由现有 `generationErrorMessage` 或 S9a 的 `presentApiError()` 提供。
- `canRetry` 只表达生命周期是否允许重试；页面最终按钮 = `canRetry && !retryBlocked`。
- 资源 resolver 只抛出/返回结构化失败，不负责 toast、inline error 或重试按钮文案。
- S1 冻结后，S9b 只替换输入适配，不改 presenter 输出形状。

### 4.2 S4：资源引用/生命周期/representation

当前 S4 尚未冻结。S9b 只消费现有 `getResourceAccess()` 和 `ResourceAccess`：

- 输入：`storageKey`、外部 URL、本地 URL、媒体 kind、展示 intent。
- 输出：`src`、`poster`、`requestedVariant`、`actualVariant`、`delivery`、`fallbackReason`、`cache`、`credentials`。
- 不新增 `first_frame`/`first-frame` 等后端角色词表，不在前端判断资源是否可删、是否已引用、是否已转码。
- 若 S4 后续增加 representation 字段，只在 `web/src/services/resource-presentation.ts` 做适配；页面消费面保持稳定。

### 4.3 S6：Agent 运行时能力

当前 S6 尚未冻结。S9b 只消费现有 `AgentRunSnapshot` 字段：

- `status`、`cleanupPending`、`runtimePhase`、`waitReason`、`contextCompaction`。
- `cleanupPending` 是终态后的持久收尾标记，不是新 status；所有 terminal 判断必须写成 `status 属于终态集合 && !cleanupPending`。
- 不新增 Agent 状态、不改后端 run 状态机、不把 Profile/工具权限搬进前端 presenter。

### 4.4 S9a：feature/scope/error

- S9b 不修改路由、导航、auth、user-scope、query cache 和错误 presenter。
- 任务/Agent 页面的 feature gate 保持原样；presenter 不返回“功能是否开放”。
- 资源 resolver 不处理 401/402/403/409/429 的页面动作；这些仍由 S9a 的错误展示和页面写路径处理。

## 5. 目标合同

### 5.1 任务展示：`presentGenerationTask()`

建议在 `web/src/lib/generation-task-display.ts` 增加一个结构化 presenter，现有 helper 逐步变成它的兼容包装或删除。

```ts
export type GenerationTaskLifecycle =
    | "active"
    | "saving"
    | "materializing"
    | "uncertain"
    | "terminal";

export type GenerationMaterializationState =
    | "none"
    | "pending"
    | "materializing"
    | "ready"
    | "failed_retryable"
    | "failed_permanent";

export type GenerationTaskPresentationInput = Pick<
    GenerationTask,
    "status" | "stage" | "mediaStage" | "progress" | "providerRequestId" | "providerCancelStatus"
> &
    Partial<Pick<GenerationTask, "resultState" | "outputs" | "canRecoverMedia" | "errorCode">>;

export type GenerationTaskPresentation = {
    status: TaskStatus;
    lifecycle: GenerationTaskLifecycle;
    phase: GenerationPhase | null;
    isActive: boolean;
    isTerminal: boolean;
    needsAttention: boolean;
    canCancel: boolean;
    canRetry: boolean;
    canRecoverMedia: boolean;
    retryKind: "task" | "media" | null;
    showsProgress: boolean;
    progress: number | null;
    statusLabel: string;
    stageLabel: string;
    deliveryLabel: string;
    attentionLabel: string;
    saving: boolean;
    savingState: GenerationSavingState | null;
    materialization: GenerationMaterializationState;
    outputs: {
        total: number;
        materialized: number;
        pending: number;
        failed: number;
    };
};

export function presentGenerationTask(
    task: GenerationTaskPresentationInput,
    options?: { retryBlocked?: boolean; attentionLabel?: string },
): GenerationTaskPresentation;
```

规则：

1. `status` 保留后端原值；`lifecycle` 才是展示生命周期。
2. `saving` 由 `mediaStage && mediaStage !== "completed"` 决定；保存未完成时不能显示“已完成”。
3. `materialization` 优先读 `resultState`；缺省时用 `outputs` 推导：
   - 有输出且全部有 `materializedAssetId`：`ready`；
   - 有输出且存在未物化项：`materializing`；
   - 输出项有 `materializationErrorCode`：按可重试/永久失败归类；
   - 没有 `resultState` 且没有 `outputs`：`none`，不伪造 ready。
4. `isTerminal` = 后端 status 属于 `succeeded/failed/cancelled`，且 `!saving`，且 `materialization` 不是 `pending/materializing`，且不是 `submission_unknown`。
5. `isActive` = `lifecycle` 为 `active/saving/materializing`；`uncertain` 单独作为需要关注但不可自动重试的状态。
6. `canCancel` 复用现有“上游未提交才可取消”的规则，不把 `providerRequestId`、取消协调状态或 `mediaStage` 误判为可取消。
7. `canRetry` 只在失败/取消的终态、非 uncertain、非 `retryBlocked` 时为真；`retryKind` 区分“重新生成”和“恢复保存/物化”。
8. `showsProgress` 只在上游已写回真实进度、且不处于保存/物化/排队未知/uncertain 时为真；`progress` 为 `null` 时调用方不得显示 0%、4% 或 99%。
9. `phase` 为 `null` 表示终态；非终态使用现有 `GenerationPhase`，并新增 `materializing` 阶段。`GENERATION_PHASE_STEPS` 仍是“排队 / 生成 / 保存”，物化归入保存步骤。
10. `deliveryLabel` 复用 `mediaDeliverySummary` 的语义；`attentionLabel` 只表达生命周期/保存/物化，不替代错误 presenter。

### 5.2 Agent 展示：`presentAgentRun()`

建议新增 `web/src/lib/agent/agent-run-presentation.ts`，所有 Agent 消费面只从这里取终态和标签。

```ts
export type AgentRunPresentation = {
    status: AgentRunSnapshot["status"];
    label: string;
    tone: "idle" | "active" | "waiting" | "cleaning" | "success" | "error" | "muted";
    isActive: boolean;
    isTerminal: boolean;
    isCleaning: boolean;
    canCancel: boolean;
    canUndo: boolean;
    contextCompaction: AgentContextCompactionState | null;
    avatarState: "idle" | "working" | "waiting" | "cleaning" | "done" | "error";
};

export function presentAgentRun(
    run: AgentRunSnapshot | null | undefined,
    options?: { undoableWrites?: boolean },
): AgentRunPresentation;

export function isAgentRunTerminal(run: AgentRunSnapshot | null | undefined): boolean;
```

规则：

1. 终态集合固定为 `completed/failed/cancelled/rejected`。
2. `isTerminal = 终态 && !cleanupPending`；`isCleaning = 终态 && cleanupPending`。
3. `isActive = isCleaning || status 为 queued/running/waiting_approval`。清理未完成时仍算 active，SSE 和队列轮询不能提前停。
4. `canCancel` 只在 queued/running/waiting_approval 且非 cleaning 时为真。
5. `canUndo = isTerminal && options.undoableWrites === true`；撤销按钮不能只看 `status`。
6. `contextCompaction` 在 terminal 或 cleaning 时为 `null`；清理中优先显示“收尾中”，不再显示“压缩上下文”。
7. `label` 顺序：cleaning → 压缩上下文 → 等待审批 → 排队/运行阶段 → 终态文案。
8. `avatarState` 供启动器头像、循环动画和工作消息使用，避免各消费者各自判断“是否还在跑”。

### 5.3 资源展示：resolver

拆成纯计划和副作用执行两段，避免把网络塞进 `lib`。

**纯计划：`web/src/lib/resource-presentation.ts`**

```ts
export type ResourcePresentationIntent =
    | "thumbnail"
    | "preview"
    | "playback"
    | "download"
    | "copy"
    | "browser-process";

export type ResourcePresentationPlan = {
    purpose: "display" | "download" | "copy" | "browser-process";
    variant: "original" | "playback" | "thumbnail";
    fallbackVariants: Array<"original" | "playback" | "thumbnail">;
    cache: "access-descriptor" | "memory-only";
    credentials: "include" | "omit";
    posterVariant?: "thumbnail";
};

export function resourcePresentationPlan(input: {
    intent: ResourcePresentationIntent;
    kind: "image" | "video" | "audio" | "file";
    hasResourceId: boolean;
    hasUrl: boolean;
}): ResourcePresentationPlan;
```

**副作用执行：`web/src/services/resource-presentation.ts`**

```ts
export type ResolvedResourcePresentation = {
    source: "resource" | "external" | "local";
    src: string;
    poster?: string;
    access?: ResourceAccess;
    requestedVariant?: ResourceAccessVariant;
    actualVariant?: ResourceAccessVariant;
    delivery?: ResourceAccess["delivery"];
    cache: { policy: "access-descriptor" | "memory-only"; forceRefresh: boolean };
    credentials: "include" | "omit";
    fallback?: { variant: ResourceAccessVariant; reason: "access_error" | "decode_error" };
    fallbackReason?: string;
};

export async function resolveResourcePresentation(
    input: {
        storageKey?: string;
        url?: string;
        kind: "image" | "video" | "audio" | "file";
        intent: ResourcePresentationIntent;
        forceRefresh?: boolean;
        downloadName?: string;
    },
    signal?: AbortSignal,
): Promise<ResolvedResourcePresentation>;
```

规则：

1. 受管资源统一走 `getResourceAccess()`；resolver 不复制 access 缓存、scope 隔离、批量合并和签名刷新。
2. 外部 URL 和本地 URL 原样返回 `source: "external" | "local"`，不伪造 access，也不附带平台 Cookie。
3. `thumbnail` 失败时只允许一次 `original` 回退；`playback` 以后端返回的 `actualVariant/fallbackReason` 为准，不在前端反复试变体。
4. `cache` 只描述策略；实际缓存仍由 `getResourceAccess()` 的 `resource-access-v1` 和内存缓存负责。
5. `credentials` 按 delivery 决定：`platform-local/platform-proxy` 的字节读取才带 Cookie，CDN/origin 直连不带平台 Cookie。
6. `MediaPreview` 继续是 primitive；不包新框架、不把 `<img>/<video>` 再抽一层。
7. `resourceFileUrl()`、`resolveResourceVariantUrl()` 只保留给稳定身份、上传元数据、同步等非展示路径；展示路径不得直接拼 `/file`。

### 5.4 本机 runtime：共享 image client

建议新增 `web/src/services/local-runtime/image-client.ts`，只抽共同协议，不抽业务结果。

```ts
export function createLocalImageRuntimeClient(options: {
    module: "depth-estimation" | "lineart-estimation" | "pose-estimation";
    codes: {
        unavailable: string;
        invalidInput: string;
        invalidResponse: string;
    };
    messages: {
        unavailable: string;
        invalidInput: string;
        invalidResponse: string;
        inputTooLarge: string;
    };
    maxImageBytes?: number;
    maxResponseBytes?: number;
}): {
    run<T>(path: string, body: unknown, parse: (value: unknown) => T, signal?: AbortSignal): Promise<T>;
    status<T>(path: string, parse: (value: unknown) => T, signal?: AbortSignal): Promise<T>;
    sourceToDataUrl(sourceUrl: string, signal?: AbortSignal): Promise<string>;
};
```

共同部分：

- `ensureTransport()` / `reconnectTransport()` / `requestRuntimeResponse()` 的 session refresh。
- 401、403 + `scope_denied` 的单次刷新，不无限重试。
- `content-length` 和实际字节双重 bounded response。
- `sourceToDataUrl()`、MIME 白名单、12MB 输入大小、data URL/base64 编解码。
- `isRecord()`、`isPositiveInteger()` 等纯校验。

保留在各模块：

- `/depth-estimation/run`、`/lineart-estimation/run`、`/pose-estimation/run` 路径和 `{ schemaVersion, operation, dataUrl }` payload。
- `parseResult()`：depth/lineart 的 `modelId/device`，pose 的 `backend/personCount/people`。
- `parseStatus()`：各自 module、字段和 `reason`。
- 各模块错误码、错误文案和 `LocalRuntimeStatus` 类型。
- `media-conversion-node.tsx` 的三路选择和结果消费。

不抽：`local-runtime.ts` 的模块清单/状态协议、`local-runtime-session.ts` 的密钥/签名/会话交换、任何 UI 状态机。

## 6. 原子施工切片

### 切片 1：任务 presenter 合同 + 任务中心

**涉及路径**

- `web/src/lib/generation-task-display.ts`
- `web/src/pages/tasks/task-shared.tsx`
- `web/src/pages/tasks/task-list-row.tsx`
- `web/src/pages/tasks/task-grid-card.tsx`
- `web/src/pages/tasks/task-detail-modal.tsx`
- `web/src/pages/admin/logs/logs-page.tsx`（仅把媒体交付摘要改为 presenter 输出）

**改动**

- 新增 `presentGenerationTask()`、生命周期/物化/outputs 类型。
- `generationTaskPhase()`、`generationTaskStatusLabel()`、`generationTaskStageLabel()`、`generationTaskShowsProgress()` 逐步变成 presenter 的包装或内部实现。
- 任务中心的状态胶囊、阶段、进度、取消、重试和媒体交付全部读 presenter。
- `taskAttentionReason()` 仍委托错误 presenter；presenter 只提供生命周期/保存/物化 attention。

**退出条件**

- 任务中心不再直接比较 `status === "succeeded"` 来决定“已完成”，也不再用 `task.progress || 0` 展示假进度。
- `task-detail-modal.tsx` 的“状态/交付/进度/重试”只从 presenter 取。
- `rg` 在任务中心目录中不再出现 `generationTaskShowsProgress(`、`generationTaskStatusLabel(`、`generationTaskStageLabel(` 的直接调用，除非是 presenter 内部兼容层。
- 后续窄检查通过（本轮不执行）：`cd web && bun run build`。

**回退**

- presenter 是新增 API；任务中心按文件回退即可，不影响后端和其他页面。

### 切片 2：工作台、画布、创建页任务消费

**涉及路径**

- `web/src/pages/workbench/workbench-gallery.tsx`
- `web/src/pages/workbench/workbench-batches.ts`
- `web/src/components/canvas/canvas-active-task-panel.tsx`
- `web/src/components/canvas/canvas-workspace-task-list-item.tsx`
- `web/src/components/canvas/canvas-script-node.tsx`
- `web/src/components/canvas/canvas-node-status-content.tsx`
- `web/src/pages/canvas/canvas-project-status-dialogs.tsx`
- `web/src/pages/create/creation-workspace-messages.tsx`
- `web/src/components/ai/generation-phase-steps.tsx`（只补 `materializing` 步骤映射）

**改动**

- 工作台 `ProgressTile` 删除 `Math.max(4, Math.min(99, ...))`，改用 `showsProgress/progress`；无真实进度时显示阶段文案，不显示假百分比。
- `FailedTile`、批次菜单、取消和重试统一用 `canCancel/canRetry/retryKind`。
- 画布活动面板、工作区任务列表、脚本节点、状态弹窗统一读 presenter 的 `statusLabel/stageLabel/phase/progress`。
- 创建页把 `{ status, stage, mediaStage, progress }` 适配为 `GenerationTaskPresentationInput`，复用同一阶段/提示/步骤。
- `GenerationPhaseSteps` 接受 `materializing`，归入保存步骤；终态不渲染步骤条。

**退出条件**

- `rg "Math.max\\(4, Math.min\\(99" web/src` 为 0。
- 工作台、画布任务面板、创建页不再各自维护 `status/stage` 标签表。
- 取消按钮只在 `canCancel` 为真时出现；重试按钮区分 task/media，不再只看 `failed`。

**回退**

- 每个页面文件独立回退；presenter 保留，不会造成跨页编译失败。

### 切片 3：Agent run 生命周期

**涉及路径**

- `web/src/lib/agent/agent-run-presentation.ts`（新增）
- `web/src/lib/agent/agent-run-undo.ts`
- `web/src/lib/agent/context-usage.ts`
- `web/src/lib/agent/run-state.ts`
- `web/src/lib/agent/conversation-events.ts`
- `web/src/components/agent/agent-panel.tsx`
- `web/src/components/agent/agent-panel-controls.tsx`
- `web/src/components/agent/use-agent-conversation.ts`
- `web/src/services/agent/conversation-controller.ts`
- `web/src/sdk/agent/client.ts`（仅终态判断）
- `web/src/services/api/agent.ts`（仅终态判断）
- `web/src/lib/canvas/agent-run-state.ts`、`web/src/lib/canvas/agent-run-undo.ts`、`web/src/lib/canvas/cloud-agent-events.ts`（旧桥接）

**改动**

- 新增 `presentAgentRun()` / `isAgentRunTerminal()`；所有终态集合只保留这一处。
- `sdk/agent/client.ts` 和 `services/api/agent.ts` 的 SSE `isTerminal` 改为 cleanup-aware；清理未完成时继续读事件。
- `agent-panel.tsx` 的 `statusLabel`、`runRunning`、计划条 `planTerminal`、撤销、上下文环、头像状态改用 presenter。
- `conversation-events.ts` 的 `planTerminal` 改用 `isTerminal`；清理未完成时不能提前标记“本轮已结束”。
- `agent-run-undo.ts` 只在 `isTerminal` 时提供撤销；`context-usage.ts` 的 `run_status` 清理压缩状态也使用 cleanup-aware terminal。
- `conversation-controller.ts` 的 `activeRun` 改用 `isActive`，确保 cleaning 仍触发重连/队列轮询。
- 旧 `lib/canvas` reducer/undo 先接同一终态 helper；旧云 Agent 历史链仍有消费者时保留桥接，不强行删除。

**退出条件**

- `rg "const TERMINAL = new Set" web/src` 只允许出现在 `agent-run-presentation.ts`（或完全无本地集合）。
- 面板、撤销、上下文压缩、SSE、控制器对 `cleanupPending` 的结论一致。
- `cleanupPending=true` 时：计划条不标结束、撤销不出现、压缩状态不清空、头像/循环仍显示收尾。
- `cleanupPending=false` 的终态才允许显示“已完成/失败/已停止/已拒绝”的最终动作。

**回退**

- presenter 是新增纯函数；各消费文件可独立回退。
- 旧 `lib/canvas` 桥接保留，不影响旧历史链回退。

### 切片 4：资源 presentation 计划 + 图片/缩略图消费

**涉及路径**

- `web/src/lib/resource-presentation.ts`（新增）
- `web/src/services/resource-presentation.ts`（新增）
- `web/src/components/cached-resource-image.tsx`
- `web/src/components/assets/asset-rich-cover.tsx`
- `web/src/components/canvas/canvas-node-media-content.tsx`（图片路径）
- `web/src/components/canvas/canvas-character-reference-node.tsx`
- `web/src/components/canvas/canvas-shortplay-asset-node.tsx`
- `web/src/components/canvas/character-media-library.tsx`（封面）
- `web/src/services/api/workbench.ts`（缩略图/预览）
- `web/src/pages/ecommerce/result-gallery.tsx`
- `web/src/pages/ecommerce/output-gallery.tsx`
- `web/src/pages/ecommerce/task-queue.tsx`
- `web/src/pages/ecommerce/project-history.tsx`
- `web/src/pages/ecommerce/agent-feed.tsx`
- `web/src/pages/ecommerce/index.tsx`（仅 preview 行）
- `web/src/pages/ecommerce/result-canvas.tsx`（仅缩略图 `<img>`）

**改动**

- 新增纯计划：intent/kind/hasResourceId/hasUrl → purpose/variant/fallback/cache/credentials。
- 新增 resolver：受管资源调用 `getResourceAccess()`；外部/本地 URL 直接返回；thumbnail 失败只回退一次 original。
- `CachedResourceImage` 删除手写 access + thumbnail/original 两段 fallback，改调 resolver；保留视口懒加载、decode 和组件级 fallback。
- `CharacterAssetCover` 删除自己的 `useResourceDisplayUrl` 双请求，改用 resolver。
- 电商缩略图不再直接 `resolveResourceVariantUrl(..., "thumbnail")`，改为 resolver 结果；无资源 ID 时保留 dataUrl/预览 URL。
- 画布图片节点保留 `useNodeResourceUrl` 的 identity、scope、eager/lazy 逻辑，只把 access/fallback 部分换成 resolver。

**退出条件**

- 上述图片/缩略图展示文件不再直接调用 `resolveResourceVariantUrl()`。
- 缩略图失败回退 original 的规则只在 resolver 中实现；组件不再各写一份。
- `MediaPreview` 未被包新组件；`resourceFileUrl()` 只出现在稳定身份、上传元数据或非展示路径。

**回退**

- resolver 新增；每个消费文件独立迁移。未迁移文件继续使用旧 helper，不阻断构建。

### 切片 5：资源播放/下载消费与旧展示路径退场

**涉及路径**

- `web/src/components/canvas/canvas-node-media-content.tsx`（视频/音频播放）
- `web/src/services/canvas-audio-playback.ts`
- `web/src/components/canvas/character-media-library.tsx`（试听）
- `web/src/components/canvas/canvas-character-reference-modal.tsx`（试听）
- `web/src/pages/projects/studio/cast-voice.tsx`
- `web/src/pages/projects/drama-shared.tsx`
- `web/src/services/browser-download.ts`
- `web/src/services/file-storage.ts`、`web/src/services/image-storage.ts`（仅展示解析入口）

**改动**

- 播放统一请求 `playback`，以后端 `actualVariant` 为准；副本未就绪时按 `fallbackReason` 显示原件，不伪装副本。
- 音视频过期恢复只允许一次 force refresh；失败可见，不自动整文件预取。
- 下载/复制走 resolver 的 `download/copy` intent；不再由页面拼 `?variant=` 或直接使用 `resolveResourceVariantUrl`。
- `browser-download.ts` 的 credentials 由 resolver 输出决定；CDN/origin 不带平台 Cookie。
- 旧 `resolveResourceVariantUrl()`、`playbackVariantUrl()` 在展示调用清零后标记 deprecated；若仍有稳定身份/兼容消费者，保留但不再新增调用。

**退出条件**

- `rg "resolveResourceVariantUrl\\(|playbackVariantUrl\\(" web/src/pages web/src/components` 的展示调用为 0，例外只允许稳定身份/兼容桥接并在文档登记。
- 播放路径不再各自判断 thumbnail/original/playback 回退。
- 下载、复制、播放的 credentials 和 cache 语义由 resolver 统一。

**回退**

- 按消费文件回退；旧 helper 在切片完成前不删除。

### 切片 6：本机 runtime 共享 image client

**涉及路径**

- `web/src/services/local-runtime/image-client.ts`（新增）
- `web/src/services/depth-runtime.ts`
- `web/src/services/lineart-runtime.ts`
- `web/src/services/pose-runtime.ts`
- `web/src/components/canvas/nodes/media-conversion-node.tsx`（仅在类型/import 需要时）

**改动**

- 新增共享 client，封装 transport、session refresh、bounded response、data URL/base64、输入大小和通用 envelope 校验。
- depth 先迁移；lineart/pose 复用同一 client。各自保留路径、operation、payload、`parseResult`、`parseStatus`、结果类型和错误文案。
- `LocalRuntimeClientError`、`LocalRuntimeTransport`、`LocalRuntimeSessionClient` 不改协议。
- 响应上限按实际字节执行，不再只依赖 `content-length`；输入仍限制 12MB。

**退出条件**

- 三个模块不再出现 `ensureTransport`、`reconnectTransport`、`requestRuntimeResponse`、`parseJsonResponse`、`boundedText`、`sourceToDataUrl`、`bytesToBase64`、`bytesFromBase64`、`isSessionRefreshError`、`shouldRefreshSession` 的重复实现。
- 三个模块仍各自导出 `runLocal*`、`readLocal*Status`、结果类型和状态类型；`media-conversion-node.tsx` 调用面不变。
- 不改变 `/depth-estimation/*`、`/lineart-estimation/*`、`/pose-estimation/*` 路径和 payload。

**回退**

- 按模块回退；共享 client 未被引用时可删除。没有后端或协议变更。

## 7. 消费者迁移顺序与旧路径删除

### 7.1 顺序

1. 任务中心（只读展示）→ 工作台 → 画布任务面板/状态弹窗 → 创建页。
2. Agent 公共面板/控制器/SSE → 撤销/上下文 → 旧 `lib/canvas` 桥接。
3. 资源图片/缩略图 → 素材封面 → 电商缩略图 → 画布图片节点。
4. 资源播放 → 音频试听 → 下载/复制。
5. 本机 runtime：depth → lineart → pose。

先迁移只读展示，再迁移带取消/重试/播放副作用的路径；先迁移单文件消费，再删除旧 helper。

### 7.2 删除条件

- 任务：`rg` 确认任务中心、工作台、画布、创建页不再直接调用旧的 `generationTaskStatusLabel/StageLabel/ShowsProgress`；旧函数要么删除，要么只保留 presenter 内部实现。
- Agent：`rg "cleanupPending"` 只出现在 presenter、状态 reducer、事件/快照数据接线和必要的 lease/queue 逻辑；不再出现 `TERMINAL.has(run.status)` 这类本地集合。
- 资源：展示路径不再调用 `resolveResourceVariantUrl`/`playbackVariantUrl`；`resourceFileUrl` 只用于稳定身份、上传元数据、同步和兼容桥接。
- Runtime：三个模块不再包含共享 transport/base64/data URL 函数；共享 client 是唯一实现。

### 7.3 不删除的内容

- `MediaPreview`、`CachedResourceImage` 的图片 decode/视口/加载态。
- `getResourceAccess()` 的 access 缓存、批量、scope 隔离和签名刷新。
- `resourceFileUrl()` 作为稳定 `/file` 身份入口；只禁止它在展示路径承担分发决策。
- 旧 `lib/canvas` 云 Agent 历史桥接，直到其真实消费者迁移完成。
- 任何后端、插件、feature/scope/error presenter 文件。

## 8. 门禁与窄检查

### 8.1 硬门禁

1. 任务终态不能由裸 `status === "succeeded"` 单独决定；保存/物化未完成时不能显示“已完成”。
2. 进度无真实值时不得显示 0%、4% 或 99%；工作台不得再钳制假进度。
3. Agent 所有终态判断必须 cleanup-aware；`cleanupPending=true` 时不得提前结束计划条、出现撤销或清空压缩状态。
4. 资源展示不得在页面/组件直接拼 `/resources/:id/file` 或 `?variant=`；受管资源展示必须经过 resolver。
5. 本机 runtime 三个模块不得保留 transport/session refresh/bounded/base64/data URL 的重复实现。
6. 不新增 `localStorage`、access 缓存、query key 或全局 store；不把签名 URL 写入持久存储。
7. 不修改后端、插件、S9a 的 feature/scope/error 文件。

### 8.2 软门禁

- 旧 `lib/canvas` Agent reducer/undo 在桥接期可以保留，但必须使用同一终态 helper。
- 非展示的稳定 `resourceFileUrl` 调用可以保留，但要有明确身份/同步理由。
- 页面私有文案可以暂时保留，但状态/阶段/进度/重试结论必须来自 presenter。

### 8.3 后续窄检查命令（本轮不执行）

```powershell
cd web
bun run build
./node_modules/.bin/prettier --check src/lib/generation-task-display.ts src/lib/agent/agent-run-presentation.ts src/lib/resource-presentation.ts src/services/resource-presentation.ts src/services/local-runtime/image-client.ts
```

计划中的专项测试（若切片新增测试文件）：

```powershell
cd web
bun test src/lib/generation-task-display.test.ts src/lib/agent/agent-run-presentation.test.ts src/services/resource-presentation.test.ts src/services/local-runtime/image-client.test.ts
```

静态守卫（施工后执行，命中应为 0 或有登记例外）：

```powershell
rg -n "Math\.max\(4, Math\.min\(99" web/src
rg -n "const TERMINAL = new Set" web/src
rg -n "resolveResourceVariantUrl\(|playbackVariantUrl\(" web/src/pages web/src/components
rg -n "requestRuntimeResponse|ensureTransport|bytesToBase64|sourceToDataUrl" web/src/services/depth-runtime.ts web/src/services/lineart-runtime.ts web/src/services/pose-runtime.ts
```

本轮只写规划文档，以上命令均未运行，不能记为通过。

## 9. 交接点与冲突规避

| 面 | 交接内容 | 本面不做什么 |
| --- | --- | --- |
| S1 API 错误/reason/重试 | 任务 presenter 接收 `retryBlocked/attentionLabel`；资源 resolver 只抛结构化失败 | 不新增错误类型、不解析 `msg`、不复制 reason 注册表 |
| S4 资源引用/生命周期 | 只消费 `getResourceAccess()` 和 `ResourceAccess`；需要新 representation 字段时在 service 适配 | 不判断资源引用、删除、角色词表、转码或配额 |
| S6 Agent 运行时 | 只消费 `AgentRunSnapshot` 的 status/cleanupPending/runtimePhase/contextCompaction | 不新增 Agent 状态、不改 Profile/工具权限/后端状态机 |
| S9a Web 能力与 scope | 页面 feature gate、auth、user-scope、query cache、error presenter 保持原样 | 不修改 `components/auth`、`router.tsx`、`user-scope*`、`request.ts`、`error-codes.ts`、`generation-error.ts` |
| S8 插件权限 | 插件宿主和 editor slot 不动；资源 resolver 暂不接入插件内置编辑器 | 不修改 `lib/plugins/**`、`plugin-host.ts`、plugin registry/pages |
| S10 薄工具 | 不共享 Go helper、分页、随机 ID | 不新增通用 utils |

### 9.1 冲突规避

- 本面只改“展示/生命周期”消费，不顺手重构页面布局、样式、路由或写路径。
- S9a/S8 已落地后再做 S9b；S9b 只改展示调用点，不覆盖对方变更。
- `resources.ts`、`task-center.ts`、`agent/contract.ts` 作为合同文件，默认只读；若确需扩展，先在对应面冻结并由该面修改。
- 串行施工时，任务、Agent、资源、runtime 四组切片仍按路径分批；不要在同一工作区同时跑两份全量脚本。

## 10. 汇总阶段责任

- 全量 `bun run test`、`bun run build`、Chrome E2E、真实浏览器验收由汇总阶段统一调度；本面 worker 只跑自己切片的窄检查。
- 汇总阶段核对：任务/Agent/资源/runtime 四组旧路径是否清零；硬门禁是否仍被绕过；软门禁债务是否有退出条件。
- 若 S1/S4/S6 在本面施工后冻结，汇总阶段只允许改 adapter 和 presenter 输入，不允许把后端协议重新塞回页面。
- 交付说明必须列出实际执行过的命令和结果；未执行的检查明确写“未运行”，不把静态阅读或 `git diff` 写成验证通过。

