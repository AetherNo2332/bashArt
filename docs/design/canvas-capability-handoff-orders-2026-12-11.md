# 画布能力层 / 值域收敛：接手施工单（2026-12-11）

> **口径更新（2026-12-12 画布节点数据模型定稿，优先于下文施工单口径）**：权威真相见 `docs/design/canvas-node-data-model-2026-12-12.md`。本文 §0.1「cutover 后平铺镜像键已删除、`generationSpec` 为单一真相」与 §2 P2「`storedNodeGenerationSpec` 只读 `metadata.generationSpec`」已被取代：设定域改名 `generationSettings`（画布可编辑设定属性，不再是"提交快照合同"），读取走内容域 / 设定域门面、冻结走 `buildGenerationSubmission`；平铺字段（size / quality / audioVoice 等）从**画布存储**移除，wire payload 由冻结函数按需渲染，不是简单删除；暴露面保持扁平业务字段（`prompt` / `ratio`），不出现 `metadata.*` / `generationSpec.options.*` 内部路径。下文表述保留为 2026-12-11 施工历史证据，执行以新数据模型为准。
> **施工状态（2026-12-12 批次6复核）**：上述改名与合并已由批次1–5 落地并 commit，`generationSettings` / `metadata.prompt` / 平铺字段移除均已生效；本块继续作为历史口径提示保留。

> 基线分支：`codex/local-changes-bundle-pr9`，HEAD `ca9e3f5ed`。
> 性质：给接手方的可执行施工单，只列写集、验收与纪律；不派发、不改业务代码。
> 现状权威：`architecture-current-state-2026-12-11.md`；事件层见 `event-layer-contract.md`；节点 spec 缺口论证见 `node-spec-contract-research-2026-12-11.md`。
> 背景：上一批会话因 token 额度用尽中断，工作区留有 294 项未提交改动（+5103/−2454，零 commit、零验收证据）。本单不是在残局上继续堆功能，第一步必须是基线收口。

## 0. 已确认的架构事实（施工前置，勿推翻重查）

### 0.1 三类"值域"的真相源不同

| 类别 | 内容 | 现状真相源 | 获取方式 |
| --- | --- | --- | --- |
| ① 合同骨架 | 字段清单、限制（cutover 后平铺镜像键已删除，`generationSpec` 为单一真相） | 后端 `backend/internal/canvas/contract` → `go generate` → `web/src/lib/canvas/generation-contract.generated.ts`（`Do not edit`） | 编译期固化，已是单一真相 |
| ② 渠道静态值域 | 豆包音色表、OpenAI 音色/格式、速度范围 | 前端硬编码 `web/src/lib/doubao-audio-voices.ts`、`model-capabilities.ts:181-185` | 无，纯写死（P3 要收后端） |
| ③ 用户配置值域 | 每渠道模型实际开放值、价格档 | 后端 DB `ChannelModel.CapabilityConfigJSON` | `wallet.ts` 下发一次进 store，非反复查询（保持不动） |

**裁决**：② 并入 ① 的 codegen 链路。理由：换"零手工抄写 + 前后端不漂移"，代价是供应商更新音色时需 `go generate` + 前端发版；音色表更新频率低，可接受。③ 保持运行期一次拉取，不纳入编译期。

### 0.2 generation 与 canvas 的接通关系

| 层 | 状态 | 关键路径 |
| --- | --- | --- |
| 类型 / 规则层 | 已接通 | `backend/internal/canvas/agentadapter/**` import generation 的 `ModelCapabilityConfig` / `CapabilitySpec` / `OptionConstraint` / `SelectVideoOperation` / `ApplyMediaCatalogDefaults` |
| 执行层 | 已接通（经 task 间接） | canvas task(`canvas_text/image/video/audio`) → `task/application/execution.go:28` `processTask` → `ProcessGeneration` → `bootstrap/step16_task_worker.go:86` `Engine().Execute()` → `generation/engine.go:67` → `RunMode` → `protocol.Registry` → 外部模型协议 |
| 组合根 | 已接线 | `bootstrap/step16_generation_runtime.go:49` 构造 `generation.NewEngine(Deps{...})` |
| 画布字段合同 | 独立于 generation 包 | `canvas/contract/generation.go` + `canvas/capability/generation_sync.go`，经 `canvas/contract/generate/main.go` 单独 codegen TS |

**警告**：canvas 侧并存两套合同——能力参数合同（已归 generation 包）与画布字段合同（仍在 canvas 包、单独 codegen）。改 generation 包 ≠ 改画布合同；P2/P3 动的是后者与二者的接缝，不要误伤执行链。

## 1. 派发纪律（每批次提示词必须原样写入）

1. 每批完成验收后**自行 git add 限定写集 + git commit**（中文 message），报告 commit hash；**默认不 push**。
2. 写集严格限定在本批清单；不得覆盖、回滚、清理非本批产生的变更；禁用 `git reset --hard` / `git checkout --` / 宽范围删除。
3. 遇以下任一情况**停下报告，不扩大写集、不强行提交**：发现未列出的消费者、无法干净分离、契约冲突、前端语义需要裁决。
4. 前端冲突不自行裁决，交用户分析（存在并发 session）。
5. 硬门禁（账号归属、幂等、数据完整性、架构守卫、baseline 只降不升）红则停止；软门禁红必须登记债务 ID、影响与退出阶段。
6. 每批结束跑本批验收命令并记录**真实命令与输出**；专项通过不得宣称全量通过。

## 2. 批次清单

### P0 基线收口（阻塞后续，不改代码）

- **写集**：无（只读验证 + 新建债务登记文档 `docs/design/handoff-debt-register-2026-12-11.md`）。
- **动作**：跑 `web` 的 vue-tsc / 相关专项、`backend` 的 tsc 等价于 `go test ./internal/architecture/...`、`go vet`；把当前 294 项改动的红灯逐条登记（ID / 现象 / 根因归属 / 影响 / 硬软门禁 / 退出阶段）。
- **验收**：真实命令+输出清单；债务登记表；确认哪些是"契约有意变更导致同批测试未改"、哪些是真回归。
- **退出**：无未登记红灯；确认 P1–P3 的起点文件状态。

### P1 节点 spec 投影收口

- **写集**：`backend/internal/canvas/capability/manifest_node_spec.go`（+test）、`web/src/lib/canvas/canvas-node-spec.ts`、`canvas-node-spec.generated.json`、`web/src/constant/canvas.ts`、`web/src/lib/canvas/canvas-reference-fields.ts`、对应 `web/test/*`。
- **验收**：`go test ./internal/canvas/capability/... -count=1`；`bun run capability:check`；generated 与 golden 同源（schemaVersion/hash 一致）；`constant/canvas.ts` 不再重复声明尺寸/标签/连接；guard baseline 只降不升。
- **退出**：小表与全量 golden 同源校验通过，首屏模块图不引入 540KB 全量表。

### P2 生成合同门面收口

- **写集**：`web/src/lib/canvas/generation-contract.ts`、`generation-contract.generated.ts`、`backend/internal/canvas/contract/generation.go`、`contract/typescript.go`、`backend/internal/canvas/agentadapter/canvasruntime/canvas_generation_contract.go`（+test）、`web/test/canvas-capability-accessors-guard.test.ts`、`canvas-facade-field-contract.test.ts`、`generation-contract-option-accessor.test.ts`、`web/scripts/canvas-capability-baseline.json`。
- **验收**：`go test ./internal/canvas/contract/... -count=1`；`bun run capability:check`；contract 一致性用例（目录字段 ↔ TS Options）；死访问器与覆盖缺口收敛，baseline 数字只降不升。
- **注意**：`storedNodeGenerationSpec` 类访问器必须只读 `metadata.generationSpec`，不得按节点类型派生（详见 `node-spec-contract-research-2026-12-11.md` §1.1）。

### P3 值域收后端（按 §0.1 裁决）

- **写集**：`backend/internal/generation/capability_catalog.go`（+test）、`capability_defaults.go`（如需）、`backend/internal/canvas/contract/generation.go` 的 Options 声明、`web/src/lib/canvas/generation-contract.generated.ts`（重生成）、`web/src/lib/model-capabilities.ts`、`web/src/lib/doubao-audio-voices.ts`（迁出后保留 re-export 过渡或直接删除，需确认消费者）、`web/test/model-capabilities.test.ts`、`audio-capability-config.test.ts`。
- **动作**：把 `OPENAI_AUDIO_VOICE_IDS` / `OPENAI_AUDIO_FORMAT_VALUES` / `DOUBAO_AUDIO_FORMAT_VALUES` / `AUDIO_SPEED_LIMITS` / 豆包音色表收进后端目录，由 `go generate` 产出 TS；前端只留消费与 re-export。
- **验收**：前后端值域一致性用例（后端目录值 = 生成 TS 值）；`bun run capability:check`；音色表 label/语言元数据不丢失；`go generate ./internal/canvas/contract` 后 git diff 干净。
- **已裁决（2026-12-11 用户）**：豆包音色表 **value + 展示元数据（label / scene / language）一并收进 codegen 生成物**，不留前端映射表。理由：只收 value 会让前端继续维护 `voiceLabelByValue`（`audio-generation.ts:20`）这份 value→label 映射，等于换个地方抄一遍；整条记录收进去才能真正消除手工镜像。`web/src/lib/doubao-audio-voices.ts` 退化为纯 re-export 或直接删除（P3 agent 核对消费者后决定）。
- **验收补充**：生成物中音色条目必须含 `value/label/scene/language` 四字段；前端下拉框分组与显示名从生成物读取，无本地硬编码映射。

### P4 文档 / CI 脚本（可与主线并行，写集不重叠）

- **写集**：`docs/**`（架构现状、过时叙述校正）、`scripts/go-test-shard.mjs`、`scripts/verification-*.mjs`、`.github/scripts/check-dependency-tests.py`、`AGENTS.md` 规范摘要。
- **验收**：`cd docs && bun run types:check && bun run build`；`node --test scripts/verification-plan.test.mjs`；CI 分片生成结果与实际测试名一致。
- **注意**：本文档站是独立 Next.js 构建，新增页面需同步 `meta.json`；不把长篇说明复制回根 README。

## 3. 批次依赖

```
P0 ──> P1 ──> P2 ──> P3
                └────> P4（写集不重叠，可并行）
```

P1–P3 共享 `web/src/lib/canvas/**` 与 `generation-contract.*`，**必须串行**，不得并行派多个 agent 改同一片前端。

## 4. 交付定义

- 每批：commit hash + 真实验收命令与输出 + 债务登记（若有红灯）。
- 汇总阶段：全量 `go test ./...`、`bun run build`、capability guard、跨账号负例全绿后才可宣称完成；此前均为阶段状态。
