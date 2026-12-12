# T8-penguin-canvas 设计借鉴专项调研（2026-12-09）

> **现状校正（2026-12-11）**：本文是历史快照，保留当日判断与实测数字，不随代码漂移回改。
> 已过时：文中对 `internal/app` 与 `cloud_agent_*` 的引用；`internal/app` 已删除。
> 仍有效：① 值得借鉴 / ② 已具备 / ③ 不适用 的三分裁决框架。
> 权威：`architecture-current-state-2026-12-11.md`（前端分层 §7、过时叙述 §9）；事件层以 `event-layer-contract.md` 为准。

> 调研目标：判断开源项目 `T8mars/T8-penguin-canvas` 是否还有值得影策 / open-ai-canvas 学习的设计，并按「① 值得借鉴 / ② 我们已具备 / ③ 不适用或叙事陷阱」逐项裁决。
> 方法：GitHub Tree API 拉取 `main` 全树（4506 blob，`truncated=false`），用 raw / contents API 读取候选源码；下文上游证据均给 `raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/<path>#L<line>` 链接，本项目证据给工作区相对 `file:line`。**只调研，未改任何生产 / 测试代码，未改其他 md，未 commit/push。**
> 边界：调研对象是开源仓库源码（React 19 + Vite + xyflow 12 + Electron + Tailwind），**不是线上 zzai 的 rsbuild 站点**；不把线上行为当仓库源码事实。仓库内 `nginx.conf` / Docker 配置不作为本项目生产依据，应用层与部署层建议分开写，不推断部署方细节。

## 0. 与已有 7 份 md 的边界（不重复建议）

以下结论已落档，本轮一律视为基线：

| 已有文档 | 已覆盖结论 |
| --- | --- |
| `docs/design/frontend-canvas-load-perf-2026-12-09.md:86-93` | i18n 按语言 chunk（348 → ≤61 KB gzip）、`project.tsx` 38 个 modal 懒加载（主块 -255 KB gzip）、`INEFFECTIVE_DYNAMIC_IMPORT` 清零。 |
| `docs/design/i18n-on-demand-resources-plan-2026-12-09.md:46-58,118-128` | 启动期 await 单语言、`fallbackLng:false`、`hasResourceBundle` 守卫、按语言聚合而非按 area 拆。 |
| `docs/design/canvas-project-lazy-split-plan-2026-12-09.md:209-235` | `preloadableLazy` + `state &&` gate + Suspense 只包 modal。 |
| `docs/design/frontend-pseudo-static-and-load-opt-research-2026-12-09.md:20-29,85-96` | 伪静态 / SSR / 预渲染裁决；hash 资源长缓存属部署层；资源恢复仅覆盖 JS chunk。 |
| `docs/design/frontend-load-opt-remaining-2026-12-09.md:20-30` | R1 预取错配、R2 入口串行、R3 hydrate 全有全无、R4 CSS 关键路径、R5 图片并发 4、R6 Agent 视频头像。 |
| `docs/design/canvas-pan-perf-root-cause-2026-12-09.md:10-13,65-79` | pan 帧无 React setState；预算 / LOD 生效于提交帧，**交互帧缺降级**；小地图 O(N) 与 Leafer 提交重绘是主因。 |
| `docs/design/canvas-final-performance-architecture.md:7-25`、`docs/design/canvas-perf-opportunities-recon.md:23-31` | 资源身份 / 访问描述 / poster-first / 三层 LOD 已是既定架构，轮询与差量提交已独立立项。 |

---

## 1. 一句话结论 + 三分法总表

**结论：上游真正补齐我们空白的不是“再拆一个包”，而是运行时降级（性能档位 + 冷热节点壳 + 媒体分级队列）与几项低成本治理门禁；它的节点注册表主体、事件总线、i18n 按功能域组织我们都已有等价或更强实现，Electron / 重度主题 / RunningHub-ComfyUI 深度绑定则明确不适用。**

| # | 候选设计 | 归类 | 理由 | 证据 |
| --- | --- | --- | --- | --- |
| 1 | `auto/balanced/performance` 性能档位 + 自动决策原因 + 用户手动回退 | **① 值得借鉴** | 我们偏构建期拆包，缺“按图规模/设备运行时降级 + 可见原因”的用户可控层。 | [performance.ts#L14-L29](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/performance.ts#L14-L29)、[canvasPerformance.ts#L24-L56](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/canvasPerformance.ts#L24-L56) |
| 2 | 屏外节点 `cold` 壳：裁展示 DOM 但保留 Handle / hooks，pinned 运行节点强制 hot | **① 值得借鉴** | 与 pan 文档 R6「交互帧无降级」互补，不卸载节点、不破坏连线身份。 | [Canvas.tsx#L1782-L1793](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/Canvas.tsx#L1782-L1793)、[VideoNode.tsx#L2923-L2936](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/nodes/VideoNode.tsx#L2923-L2936)、[canvasPerformance.ts#L82-L88](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/canvasPerformance.ts#L82-L88) |
| 3 | 媒体按类型并发队列（图 4 / 视频 1 / 音频 1）+ 30s 槽位超时 + 交互优先抢占 | **① 值得借鉴** | 我们有图片并发 4 与 blob 16 的不一致（R5），但没有分类型配额、超时释放与 `request()` 抢占。 | [mediaLoadScheduler.ts#L1-L9](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/mediaLoadScheduler.ts#L1-L9)、[mediaLoadScheduler.ts#L133-L166](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/mediaLoadScheduler.ts#L133-L166) |
| 4 | 屏外 autoplay 视频自动暂停、回视恢复播放 | **① 值得借鉴** | 我们画布节点视频 `autoPlay` 直接挂载；R6 只覆盖 Agent 头像视频，未覆盖画布节点。 | [LazyVideo.tsx#L72-L90](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/LazyVideo.tsx#L72-L90)、[canvas-node-media-content.tsx:191-205](../../web/src/components/canvas/canvas-node-media-content.tsx) |
| 5 | i18n 硬编码可见中文基线门禁 + 编译期 `t()` key/placeholder 校验 + 运行时可见审计 | **① 值得借鉴** | 我们已有 6 语言 key 对齐测试，但没有“源码里漏走 `t()` 的中文文案”门禁。 | [check-i18n.ts#L33-L59](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/scripts/check-i18n.ts#L33-L59)、[check-i18n.ts#L98-L145](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/scripts/check-i18n.ts#L98-L145)、[visibleAudit.ts#L71-L141](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/visibleAudit.ts#L71-L141) |
| 6 | 前后端共享 `canvasNodeSchema.json` 作为节点元数据 / 端口 / 可执行 / 可生成单一权威 | **① 有限借鉴** | 我们 `node-registry` 已很强，但缺“同一份机器可读契约贯通 Agent 生成白名单与后端”。 | [nodeRegistry.ts#L1-L3](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/nodeRegistry.ts#L1-L3)、[executableNodeTypes.ts#L1-L7](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/executableNodeTypes.ts#L1-L7)、[portTypes.ts#L1-L24](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/portTypes.ts#L1-L24) |
| 7 | 跨端 capability surface：能力 id → Agent tool / CLI / UI action + 审批档 + digest + CI 同步检查 | **① 有限借鉴（二期）** | 我们没有生成式跨端能力清单；但其 CLI 维度对我们无效，只取治理骨架即可。 | [creator-agent-capability-surfaces.json#L1](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/generated/creator-agent-capability-surfaces.json#L1)、[generated-capability-coverage.md#L5-L18](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/.agents/skills/zhenzhen-canvas/references/generated-capability-coverage.md#L5-L18)、[quality.yml#L20-L24](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/.github/workflows/quality.yml#L20-L24) |
| 8 | 保存冲突显式四选一 UI（重试 / 下载本地副本 / 保留本地合并 / 采用服务端）+ 二次确认 | **① UX 子集借鉴** | 我们的自动 rebase 与恢复日志更强，但用户可见的“导出本地副本 / 明确选边”较弱。 | [CanvasSaveConflictNotice.tsx#L5-L21](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/CanvasSaveConflictNotice.tsx#L5-L21)、[canvas-save-conflict-20261019.md#L11-L20](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/docs/canvas-save-conflict-20261019.md#L11-L20) |
| 9 | `SmartImage` 缩略图 → 原图失败回退、`data-full-src` 保留 | **② 已具备** | 我们有 poster-first、资源访问描述、缓存图片组件与 fallback，语义等价。 | [SmartImage.tsx#L21-L43](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/SmartImage.tsx#L21-L43)、`docs/design/canvas-final-performance-architecture.md:47-80` |
| 10 | i18n 按功能域 namespace / catalog（common、canvas、nodes…） | **② 已具备（正交维度）** | 我们已有 10 个 area catalog，且额外做了按语言 chunk；上游只有 2 语言且静态内联。 | [i18n/index.ts#L37-L46](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/index.ts#L37-L46)、[resources.ts#L24-L41](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/resources.ts#L24-L41)、`docs/design/i18n-on-demand-resources-plan-2026-12-09.md:130-144` |
| 11 | `runBus` execution token / 完成令牌匹配 / 跨画布隔离 | **② 已具备等价** | 我们有事件总线 scope+epoch+dedup、Agent `expectedRunId`、生成 effect key 幂等。 | [runBus.ts#L5-L17](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/runBus.ts#L5-L17)、[runBus.ts#L87-L108](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/runBus.ts#L87-L108)、`web/src/services/event-bus/index.ts:29-71`、`web/src/sdk/agent/contract.ts:36-42` |
| 12 | `groupBus` 用 `ts` 请求字段做节点组命令 | **③ 不适用** | 比我们事件总线的 eventId/cursor/replay 更弱，且会产生同毫秒冲突；无引入理由。 | [groupBus.ts#L3-L7](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/groupBus.ts#L3-L7)、[groupBus.ts#L29-L38](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/groupBus.ts#L29-L38) |
| 13 | `NodeDomLanguageBoundary` 用 MutationObserver 直接改写 DOM 文本/属性做翻译 | **③ 不适用** | 历史遗留兼容层，存在 WeakMap 陈旧源、observer 回环与表单/用户内容误伤风险；我们应坚持源码级 `t()` + 门禁。 | [NodeDomLanguageBoundary.tsx#L94-L138](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/NodeDomLanguageBoundary.tsx#L94-L138) |
| 14 | Vite `manualChunks` 只拆 react-vendor / xyflow；入口静态 import App + i18n | **③ 不适用（我们更优）** | 我们有 strictExecutionOrder、4 组 vendor、`includeDependenciesRecursively:false`、动态入口 + i18nReady gate。 | [vite.config.ts#L192-L203](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/vite.config.ts#L192-L203)、[main.tsx#L1-L31](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/main.tsx#L1-L31)、`web/vite.config.ts:47-87`、`web/src/main.tsx:10-24` |
| 15 | GenerationHistoryRecovery：上传本地历史文件找回素材 | **③ 不适用** | 依赖桌面端本地文件 / 导出历史语义；我们的恢复走后端任务终态与云端账本。 | [GenerationHistoryRecovery.tsx#L19-L63](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/GenerationHistoryRecovery.tsx#L19-L63)、`web/src/services/creation-text-task-recovery.ts:10-36` |
| 16 | 离线启动日志 IPC 导出、Electron 自动更新 / Native 保存框 | **③ 不适用** | 桌面专属；我们已有前端 `startup.*` 诊断事件，不需要引入 IPC。 | [startup-diagnostics.md#L5-L15](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/docs/startup-diagnostics.md#L5-L15)、`web/src/components/auth/auth-session-hydrator.tsx:16-49` |

---

## 2. 逐维度详述

### 2.1 性能与降级体系（最有价值维度）

**上游做法（有证据）**

- 档位状态持久化：`mode: 'auto' | 'balanced' | 'performance'`，`partialize` 只存 mode，`merge` 做归一化，并提供 `restoreVisuals()` 一键恢复画面（[performance.ts#L14-L29](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/performance.ts#L14-L29)）。
- 自动决策是纯函数：节点 ≥500 / 连线 ≥700、重媒体 ≥30、`hardwareConcurrency ≤4 && nodeCount ≥96`、`deviceMemory ≤4 && nodeCount ≥72`、`prefers-reduced-motion` 都会落到 `performance`；返回 `reason` 与 `reasonLabel` 供 UI 解释（[canvasPerformance.ts#L24-L56](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/canvasPerformance.ts#L24-L56)）。
- UI 把「当前生效档 + 为什么」直接显示在画布工具条，并允许手动选档 / 恢复视觉（[CanvasPerformanceControl.tsx#L13-L25](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/CanvasPerformanceControl.tsx#L13-L25)、[CanvasPerformanceControl.tsx#L72-L106](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/CanvasPerformanceControl.tsx#L72-L106)）。
- 接入点：`Canvas.tsx` 用 nodes/edges 数量、重媒体估算与设备信息算 decision；仅在 `performance` 时安装节点可见性 observer；把轻量边 renderer 换进 ReactFlow；把 `data-canvas-performance*` 写到画布壳用于诊断（[Canvas.tsx#L14255-L14279](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/Canvas.tsx#L14255-L14279)、[Canvas.tsx#L14417-L14418](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/Canvas.tsx#L14417-L14418)、[Canvas.tsx#L14921-L14923](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/Canvas.tsx#L14921-L14923)）。
- 节点壳：wrapper 监听 `t8:canvas-node-temperature` 事件，屏外 `cold`，选中 / focus / running / queued / error 强制 `hot`（[Canvas.tsx#L1770-L1793](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/Canvas.tsx#L1770-L1793)、[canvasPerformance.ts#L82-L88](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/canvasPerformance.ts#L82-L88)）；`cold` 分支只渲染标题 + Handle 的轻量壳（[VideoNode.tsx#L2923-L2936](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/nodes/VideoNode.tsx#L2923-L2936)）。测试明确断言「不 removeChild / 不卸载节点」（[canvasPerformance.test.ts#L85-L113](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/tests/canvasPerformance.test.ts#L85-L113)）。
- 媒体：共享 IntersectionObserver（`rootMargin: 0px`）+ 分类型队列 + 30 秒槽位超时；`request()` 可抢占排队项；`LazyAudio` / `LazyVideo` 在 pointer/focus/Enter 时主动申请槽位（[mediaLoadScheduler.ts#L3-L9](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/utils/mediaLoadScheduler.ts#L3-L9)、[LazyAudio.tsx#L67-L95](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/LazyAudio.tsx#L67-L95)）。视频离开视口自动暂停、回到视口且仍有播放意图才恢复（[LazyVideo.tsx#L72-L90](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/LazyVideo.tsx#L72-L90)）。

**与我们的差异和裁决**

| 面 | 上游 | 我们 | 裁决 |
| --- | --- | --- | --- |
| 构建期拆包 | 简单 `manualChunks` | 4 组 vendor + strictExecutionOrder + 关递归合并（`web/vite.config.ts:47-87`） | ② 我们更优，不借鉴。 |
| 节点 LOD | hot/cold 两态 + 性能模式触发 | `shell/preview/full` 三态 + 缩放滞回 + 空间索引预算（`web/src/lib/canvas/canvas-node-lod.ts:1-12`、`web/src/pages/canvas/use-canvas-render-model.ts:211-228`） | ② 主体已具备。 |
| 运行时降级 | 图规模 / 设备 / reduced-motion 自动切档，用户可覆盖 | 预算只在提交帧生效；pan 预览帧无降级（`canvas-pan-perf-root-cause-2026-12-09.md:65-79`） | **① 明确空白，值得借鉴。** |
| 媒体并发 | 图 4 / 视频 1 / 音频 1，带超时和抢占 | 图 4 与 blob 16 不一致（`frontend-load-opt-remaining-2026-12-09.md:25`） | **① 部分借鉴，不改 rootMargin 与缓存上限。** |
| 视频播放 | 离屏暂停 | 画布节点 `autoPlay`（`canvas-node-media-content.tsx:191-205`） | **① 借鉴意图状态机。** |

**若借鉴的切入点 / 代价**

1. 先在 `web/src/lib/canvas/canvas-node-lod.ts` 增加「forceMode + pinned」入参，不改现有缩放滞回；只给 Video / Audio / 3D / Drawing 四类重节点加 cold 分支。收益：大画布提交帧与内存下降；代价：每个重节点多一条分支，需保留 Handle 与 hooks，禁止卸载。
2. 用我们自己的指标做自动档位（节点/连线/媒体数 + `navigator.hardwareConcurrency`/`deviceMemory` + `prefers-reduced-motion`），**不要照搬 500/700 阈值**；先用 100/500/1000 节点梯度 A/B（pan 文档 E1,E2,E5）。
3. 媒体队列优先做「视频 1 / 音频 1」配额与 30 秒槽位释放；图片并发先保持 4，待 R5 实测再调。`request()` 抢占只用于用户点击/键盘，不做 hover 全量抢占。
4. 止损：一旦出现连线端点丢失、运行中节点被冷化、离屏视频回来不播，立即回退到 `balanced`；把 decision 写到 DOM dataset，便于按档位二分排查。

**不适用部分**：上游 `Canvas.tsx:14283-14289` 的 `isSlamdunk/isSoccer/isDragonBall/isTetris` 主题分支与性能耦合（重装饰边动画），我们不能照搬这种“主题 × 性能”网状判断。

---

### 2.2 节点 / 扩展架构

**上游**：`src/config/nodeRegistry.ts` 顶部直接 `import canvasNodeSchema.json`（后端 shared 目录），把 schema 中的 `types` 映射成 UI `NodeMeta`，并用 `nodeLabelKey/nodeDescriptionKey` 绑定 i18n（[nodeRegistry.ts#L1-L3](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/nodeRegistry.ts#L1-L3)、[nodeRegistry.ts#L36-L57](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/nodeRegistry.ts#L36-L57)）；`executableNodeTypes.ts` 从同一 manifest 过滤 `executable`，供执行计划使用（[executableNodeTypes.ts#L1-L7](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/executableNodeTypes.ts#L1-L7)）；`portTypes.ts` 定义端口 kind / resolver，schema 缺失时 `unresolvedConnectionPorts()` 失败关闭（[portTypes.ts#L1-L24](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/portTypes.ts#L1-L24)、[portTypes.ts#L187-L191](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/config/portTypes.ts#L187-L191)）。

**我们**：`CanvasNodeDefinition` 集中 label/icon/尺寸/资源 kind/生成模式/输入限制，并支持插件贡献（[web/src/lib/canvas/node-registry/node-definition.ts:14-62](../../web/src/lib/canvas/node-registry/node-definition.ts)）；连线策略按节点输入类型与模型容量校验（[web/src/lib/canvas/canvas-connection-policy.ts:13-70](../../web/src/lib/canvas/canvas-connection-policy.ts)）。**注册表主体已具备，避免重复建议。**

**裁决：① 有限借鉴。** 真正缺的不是 UI 注册表，而是「机器可读的节点能力权威」：如果后续 Agent 生成节点继续扩张，可生成一份 `{type, category, executable, generatable, ports, labelKey}` manifest，由前端注册表、连线策略、Agent 生成白名单共同消费，并用 CI 检查“新增节点未登记”。代价：生成器 + 契约版本 + 迁移现有 20 个内置类型；当前不是瓶颈，列为条件性项而非立即施工。

---

### 2.3 生成任务与总线

**上游**：`runBus` 用 `canvasId + 节点 id` 组成执行键，避免两个画布同名 Story #1 串锁；每次触发签发 `executionToken`，只有当前 token 的 `markDone` 被接受，`cancelAll` 广播 `cancelSeq/cancelTargets`（[runBus.ts#L5-L17](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/runBus.ts#L5-L17)、[runBus.ts#L34-L57](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/runBus.ts#L34-L57)、[runBus.ts#L87-L108](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/runBus.ts#L87-L108)）。`assertNodeAuthorizedByRunContext` 在签发令牌前做授权校验（[runBus.ts#L170-L174](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/runBus.ts#L170-L174)）。

**我们**：事件总线已有 scope（user/domain/id/epoch）、dedup、cursor 与 replay（[web/src/services/event-bus/index.ts:29-71](../../web/src/services/event-bus/index.ts)）；Agent 消息带 `expectedRunId`（[web/src/sdk/agent/contract.ts:36-42](../../web/src/sdk/agent/contract.ts)）；生成效果用 `generationEffectKeys` 做幂等投影（[web/src/lib/generation-consumption/dedupe.ts:1-17](../../web/src/lib/generation-consumption/dedupe.ts)）。**裁决：② 已具备，不需要再引一个 zustand 总线。**

`groupBus` 只是 `{executeReq, ts}` 的轻量请求槽（[groupBus.ts#L3-L7](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/groupBus.ts#L3-L7)、[groupBus.ts#L29-L38](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/stores/groupBus.ts#L29-L38)）。**裁决：③ 不适用**——它没有 eventId、重放与 epoch 防护，引入只会降低确定性。

---

### 2.4 i18n 组织维度

**上游**：`init` 用 `defaultNS:'common'`，namespace 列表按功能域划分（[i18n/index.ts#L37-L46](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/index.ts#L37-L46)）；`resources.ts` 把 magi2 / nov21 / canvasSave / agentTools 等按功能域 catalog 聚合（[resources.ts#L24-L41](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/resources.ts#L24-L41)）；只有 zh-CN / en-US 两语言且静态内联。我们按语言分 chunk + 10 个 area catalog（[i18n-on-demand-resources-plan-2026-12-09.md:130-144](../../docs/design/i18n-on-demand-resources-plan-2026-12-09.md)）。**裁决：② 正交维度且我们覆盖更广，不作为新机会。**

**真正可学的是门禁（①）**：`scripts/check-i18n.ts` 做三件事——flatten 双语言 key、比对 placeholder；扫描源码里 `useTranslation()` 的 `t('key')` 是否真实存在；用正则抓 JSX 文本 / `title|placeholder|aria-label` 中的硬编码中文，与 `scripts/i18n-visible-string-baseline.json` 比对，新增即失败（[check-i18n.ts#L33-L59](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/scripts/check-i18n.ts#L33-L59)、[check-i18n.ts#L98-L145](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/scripts/check-i18n.ts#L98-L145)），并在 CI `npm run i18n:check`（[quality.yml#L20-L24](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/.github/workflows/quality.yml#L20-L24)）。我们有 6 语言 key 对齐测试（`web/test/i18n-catalogs.test.ts`），但缺“漏走 `t()` 的中文”这一层。

`pseudoLocalize()` 把 ASCII 加变音符与 `～～` 填充，用来暴露裁切（[pseudo.ts#L7-L14](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/pseudo.ts#L7-L14)）；`visibleAudit` 在 `?i18nAudit=1` 时用 TreeWalker 扫可见 CJK 文本并发布快照（[visibleAudit.ts#L71-L141](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/visibleAudit.ts#L71-L141)）。**裁决：① 可借鉴为开发期诊断，不进生产路径**；`NodeDomLanguageBoundary`（**③ 不适用**）是给历史遗留节点做 DOM 改写的兼容层，我们不应复制。

---

### 2.5 Agent / Skills 能力组装

**上游**：V2 把 skill 选择约束成 `id + taskId + packageDigest(sha256) + title + version`，`referenceOnly` 由兼容性推导（[creatorAgentV2.ts#L6-L18](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/services/creatorAgentV2.ts#L6-L18)、[creatorSkillComposer.ts#L9-L29](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/services/creatorSkillComposer.ts#L9-L29)），并有独立 `preflight` 接口（[creatorAgentV2.ts#L453-L465](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/services/creatorAgentV2.ts#L453-L465)）。生成物 `creator-agent-capability-surfaces.json` 带 `sourceDigest / capabilityGraphDigest / counts`，每个能力声明 `approval / requiredScopes / supports(plan,preview,apply,run,verify) / agentTool / cliOperation / uiAction`；覆盖报告给出 39/39 handler、85 节点、公开能力缺口 0（[capability-surfaces.json#L1](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/generated/creator-agent-capability-surfaces.json#L1)、[generated-capability-coverage.md#L5-L18](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/.agents/skills/zhenzhen-canvas/references/generated-capability-coverage.md#L5-L18)），CI 用 `feature-sync:check` 防漂移（[quality.yml#L21](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/.github/workflows/quality.yml#L21)）。

**我们**：`AgentRunRequest` 带 `skillIds / taskProfile / idempotencyKey`，`AgentRunSkill` 带 `version/hash`（[web/src/sdk/agent/contract.ts:7-24,51-60](../../web/src/sdk/agent/contract.ts)），后端已有大量 tool schema 契约测试；但没有“一个能力 id 同时映射到 Agent 工具与 UI 动作并生成覆盖回执”的清单。

**裁决：① 有限借鉴。** 只取两件轻量物：① skill 绑定的 `packageDigest` 与 `referenceOnly` 语义，避免“同名 skill 内容变了仍复用”；② 生成式能力清单（去掉 CLI 列）作为我们 6 handler + role contracts 的覆盖回执，CI 校验“新增 handler 未声明即失败”。代价：生成器 + 回执版本化 + 一次全量登记；不建议照搬 CreatorAgent 的 6 阶段创作流水线与 39 能力运营体系。

---

### 2.6 保存冲突与离线恢复

**上游**：把冲突定义为「保存序号冲突」而非软件版本；只对明确 `revision_conflict` 取权威文档做三方合并，每画布最多两次自动恢复、单次权威 GET 5 秒截止；持续争抢 / 无基线 / 身份替换时不盲写，交给用户显式选择（[canvas-save-conflict-20261019.md#L5-L20](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/docs/canvas-save-conflict-20261019.md#L5-L20)）。UI 提供重试、导出本地副本、保留本地并合并、采用服务端四个动作，后两者二次确认，且用 `flight` ref 防重复提交（[CanvasSaveConflictNotice.tsx#L5-L21](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/CanvasSaveConflictNotice.tsx#L5-L21)、[CanvasSaveConflictNotice.tsx#L23-L40](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/CanvasSaveConflictNotice.tsx#L23-L40)）。`GenerationHistoryRecovery` 逐文件 AbortController + 300s deadline + 终态失败即停 + duplicate 计数（[GenerationHistoryRecovery.tsx#L19-L63](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/GenerationHistoryRecovery.tsx#L19-L63)）。

**我们**：`submitCanvasMutation` 对明确 `canvas_field_conflict` 做有界重放与基线重修（[web/src/services/user-data-sync.ts:1411-1463](../../web/src/services/user-data-sync.ts)），保留同步恢复副本（`:1494-1508`），但 UI 只有 `errorKind: "conflict"` 状态投影（`web/src/pages/canvas/canvas-sync-status.tsx:27-32,98-102`）。**裁决：① 只借鉴 UX 子集**——在现有冲突态补「下载未保存本地副本」与「沿用服务端版本（二次确认）」入口；算法层不照搬，我们的 rebase / epoch / mutationId 更完整。`GenerationHistoryRecovery` 的本地文件上传找回属桌面语义，**③ 不适用**。

---

### 2.7 构建分包

上游 `vite.config.ts` 仅 `manualChunks: { 'react-vendor', 'xyflow' }`（[vite.config.ts#L192-L203](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/vite.config.ts#L192-L203)），入口静态 import App/i18n/CSS（[main.tsx#L1-L31](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/main.tsx#L1-L31)）；我们有 4 组 vendor、`entriesAware`、`strictExecutionOrder`、`includeDependenciesRecursively:false`（`web/vite.config.ts:47-87`）和动态入口 + `await i18nReady`（`web/src/main.tsx:10-24`）。**裁决：③ 不适用，我们更优；反向建议是「不要为了学上游而简化我们的配置」。** 部署层建议（hash 长缓存 / br/gzip / HTML no-cache）已由 `frontend-pseudo-static-and-load-opt-research-2026-12-09.md:98-112` 给出，本轮不重复，也不根据上游仓库推断其线上部署。

---

### 2.8 明确不建议照搬的项

| 项 | 上游证据 | 为什么不适用 |
| --- | --- | --- |
| Electron 桌面端：自动更新、原生保存框、IPC 启动日志、VPN/TUN 网络接管 | [README.md#L13](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/README.md#L13)、[startup-diagnostics.md#L5-L15](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/docs/startup-diagnostics.md#L5-L15) | 我们是浏览器工作台；已有前端 `startup.*` 诊断事件（`auth-session-hydrator.tsx:16-49`），引入 IPC 只增加攻击面。 |
| 强识别主题矩阵（灌篮高手 / 龙珠 / 圣斗士 / 俄罗斯方块 / 牧场物语 / 庭院守卫） | [README.md#L206](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/README.md#L206)、[README.md#L230-L233](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/README.md#L230-L233)、[Canvas.tsx#L14283-L14289](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/Canvas.tsx#L14283-L14289) | 每套主题覆盖顶栏/侧栏/节点/连线/MiniMap，并与性能分支耦合；我们没有这类产品诉求，且与品牌中性首屏约定冲突。 |
| RunningHub / ComfyUI / FAL / 本机 Photoshop-UXP 深度绑定 | [README.md#L91](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/README.md#L91)、[README.md#L117](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/README.md#L117)、[README.md#L233](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/README.md#L233) | 是上游产品供应链与本地桥接，不是通用画布架构；照搬会带来重复扣费、代理与凭据治理负担。 |
| 桌面离线文件找回 / 启动日志导出 / CLI 全家桶 | [GenerationHistoryRecovery.tsx#L19-L63](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/components/GenerationHistoryRecovery.tsx#L19-L63)、[quality.yml#L21](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/.github/workflows/quality.yml#L21) | 运行载体与交付形态不同；只保留“有界重试 + 终态即停”的通用原则。 |
| DOM MutationObserver 翻译层 | [NodeDomLanguageBoundary.tsx#L94-L138](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/src/i18n/NodeDomLanguageBoundary.tsx#L94-L138) |  observer 回环、WeakMap 源值陈旧、表单/用户内容误伤；我们用源码级 `t()` + 门禁。 |
| 把上游协作代理文档当我们的部署配置 | [collaboration-public-deployment.md#L1-L19](https://raw.githubusercontent.com/T8mars/T8-penguin-canvas/main/docs/collaboration-public-deployment.md#L1-L19) | 那是上游网关的 HTTPS/可信代理约束；本项目仓库无部署方配置证据，只可列部署方能力清单，不能反推。 |

---

## 3. ROI 排序：可直接落地的 Top 3

> 只列「应用层可直接落地」；条件性二期项见第 4 节。收益均为定性判断，施工前需按既有口径实测。

| 排名 | 项 | 收益 | 代价 / 风险 | 最小验收 |
| --- | --- | --- | --- | --- |
| 1 | **运行时性能档位 + 冷热节点壳 + 轻量边**（§2.1 #1/#2） | 直接命中 pan 文档 R6「交互帧无降级」；大画布提交帧与内存下降；用户可理解“为什么变简陋”。 | 中：需给 4 类重节点加 cold 分支并统一 pinned 规则；视觉降级争议。 | 100/500/1000 节点梯度下帧时 p95、Leafer forceRender 次数、节点 Handle 存活、运行中节点不冷化。 |
| 2 | **i18n 硬编码中文基线门禁**（§2.4） | 低投入补上 6 语言下“漏走 `t()`”的真实缺口；`fallbackLng:false` 下避免 key 字符串与中文混排。 | 低：基线文件随开发增加；用户内容 / provider 内容需 skip 选择器。 | CI 注入一处硬编码中文能失败；现有 `i18n-catalogs.test.ts` 仍全绿。 |
| 3 | **媒体分类型队列 + 槽位超时 + 交互优先 + 离屏视频暂停**（§2.1 #3/#4） | 视频/音频不再与图片抢带宽；弱网卡槽可释放；用户点击能立即抢占。 | 中：播放意图状态机；需保证超时只释放槽位、不 abort 在途请求。 | 12/24 图并发 P75、视频离屏后请求停止与回视恢复、无重复 play。 |

**条件性二期（不进 Top 3）**：前后端共享节点能力 manifest（§2.2，需先确认 Agent 生成扩张计划）；跨端 capability 覆盖回执（§2.5，去掉 CLI 列后再评估）；保存冲突 UX 四选一（§2.6，只需补两个按钮）。

---

## 4. 风险与止损

| 风险 | 触发信号 | 止损 |
| --- | --- | --- |
| 性能档位阈值来自不同节点模型 | 正常规模画布被误判 `performance`，视觉降级投诉 | 阈值只作初始启发式，先用我们自己的节点/媒体计数重新标定；保留手动 `balanced`。 |
| 冷壳破坏连线身份或运行中节点 | 连线端点消失、running 节点壳化、3D renderer 未 dispose | pinned 规则优先于 temperature；禁止卸载节点；A/B 回退到现有 LOD。 |
| 媒体队列抢占抵消拆包收益 | hover 预取大量触发 `request()` | 只给 pointerdown / focus / Enter 抢占；保留现有 240px rootMargin 与 48 张/1600 万像素缓存上限。 |
| i18n 门禁误报 | 用户内容 / provider 输出 / 诊断文案被判为硬编码 | 复用上游 skip 选择器思路（`data-user-content` / `data-provider-content` / `data-runtime-diagnostic`），只拦源码字面量，不扫运行时 DOM 到生产。 |
| 能力清单 / manifest 变成第二套真相源 | 生成器与手写注册表漂移 | 生成物只读、CI `--check`，不手工编辑；无明确收益即停。 |
| 概念误读 | 有人把「上游 Vite 仓库」当作 zzai rsbuild 线上行为 | 引用本文证据口径：只谈开源仓库源码；线上部署层另立专项。 |

---

## 5. 收口

- **可直接落地**：Top 3 三项，均是应用层改动，不涉及部署层，不与已落档的 i18n / canvas 拆包 / 伪静态裁决重复。
- **仅作参考**：共享节点 manifest、capability 覆盖回执、保存冲突 UX；在三期前不进入施工序列。
- **不适用**：Electron 桌面、主题矩阵、RunningHub/ComfyUI 绑定、DOM 翻译层、上游 Vite 简化配置、桌面离线恢复、按上游协作代理反推部署。
- 本轮未执行 `vite build`，未改任何文件除本文；临时抓取文件全部清理，工作区其余并发改动保持原状。
