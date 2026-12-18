# 02 新仓库现状盘点（反推的基线）

> 目的：给"老项目有什么 → 我们已经有什么 → 还差什么"提供准确基线。只记录事实，不含建议。
> 盘点时间：2026-12-15；依据：仓库实际文件与 `AGENTS.md`、`docs/gen2/`。

## 1. 仓库顶层

```text
F:\Trae projects\bashcanvas-tmp
├── AGENTS.md            施工约定（§1 边界 / §2 目标形状 / §3 R1–R6 / §4 S1–S6 / §5 三种边 / §6 守卫 / §7 前端 / §8 canvas2 / §9 agent / §10 验证纪律）
├── README.md
├── docs/                gen2（设计定稿）+ build（施工计划与侦察）
├── modules/canvas/      唯一已落地的业务域
├── web/                 前端 SPA（Vite + React 19）
└── scripts/
```

**尚不存在**：`cmd/server/`、`assembly/`、`capability/*`、`foundation/*`、`modules/` 下除 canvas 外的任何域、`go.work` / 根 `go.mod`（canvas 是独立 module：`modules/canvas/go.mod`）。

## 2. 后端：modules/canvas（唯一已落地）

| 位置 | 状态 | 事实 |
| --- | --- | --- |
| `api/contract.go` | 已冻结 | `Surface`（user/program/agent 同级）、`FieldOp`（set/unset）、`Cursor`、`Principal{Subject,Scope}`、`Read{Canvas,History}`、`Write{Apply}`、`Subscribe{Changes}`、`Command{CanvasID,Surface,OpID,BaseRevision,Creates,Deletes,FieldWrites}`、`View/NodeView/Receipt/ChangeOp/Conflict/Change/Page/HistoryItem` |
| `api/deps.go` | 已冻结 | 端口：`Store{Snapshot,Commit,Command,History}`、`Authorizer{Authorize(action,target)}`、`ChangeSink{Publish}`；`Deps.Validate()` fail-closed |
| `api/dto.go`、`api/errors.go` | 已有 | DTO 与错误分类 |
| `api/contracttest/{run.go,fake.go}` | 已有 | `Run(t, New)` 契约测试入口 |
| `node/node.go` | **只有 `text` 一种节点** | 声明表 `declarations` 唯一真源；`text` 字段 = `content` + `x/y/width/height/locked/scopeId`；`frame`/`submap` 只在 `containerTypes` 里登记为"可承担归属"，**字段声明尚未补**，因此当前不能被创建 |
| `write/write.go` | 有域内实现 | 写核：声明校验、幂等、LWW、冲突分类（superseded / scope_conflict / pointer_cas） |
| `read/read.go`、`view/view.go` | 有域内实现 | 读门面与视图装配 |
| `store/` | **不存在** | `Store` 端口无实现；`internal/` 下也无持久适配 |
| `surface/http/` | **不存在** | 没有 HTTP 适配，`POST /tasks` 之类均未接 |
| `Subscribe` 实现 | **未实现** | 注释明示"实现随 eventbus 批次接入（ChangeSource 端口本批不声明）" |
| `internal/archguard` | 已有 | 架构守卫测试 |

**结论**：canvas 后端 = 契约 + 写核 + 读面 + 单一节点类型；持久化、HTTP 面、订阅、frame/submap、image/video/audio/convert 节点、slot/refs/edge/submission 子包全部未落地。

## 3. 前端：web/

### 3.1 已落地范围

| 域 | 状态 | 事实 |
| --- | --- | --- |
| `features/canvas` | **六层齐备、实现度最高** | `ui/` 27 个（canvas-page、viewport、node、node-layer、edge-layer、selection-layer、context-menu、node-panel-overlay、node-prompt-panel、node-field-form、task-panel、zoom-controls、mini-map、grid、top-bar、workspace-panel、conflict-bar、text-node、image-node、resize-handles、node-header、node-status-content、canvas-create-menu、toolbar）；`hooks/` 13 个（viewport、selection、marquee、keyboard、commands、context-menu、alignment、clipboard、node-drag、node-resize、session、conflict-actions、created-node-selection）；`model/` 15 个（store、store-session、store-ui、store-drafts、store-conflicts、commands、document、projection、selectors、registry、field-declarations、conflicts、flight、alignment、geometry、viewport、theme、types、install、draft-export）；`api/`（http-transport）；`messages/`（zh-CN、en-US）；`index.ts` 门面 |
| `app/` | 有装配骨架 | `app.tsx`、`mount.tsx`、`router.tsx`、`routes/canvas-route.tsx`、`layout/app-shell.tsx`、`layout/product-controls.tsx`、`providers/{app-providers,theme-provider,theme-runtime,theme-storage,canvas-session}`、`pages/errors.tsx`、`mock/canvas-fake.ts` |
| `services/` | 2 个 | `api/http.ts`（唯一 http 门面）、`api/canvas.ts`；`storage/{file-download,projection-localforage}.ts` |
| `shared/ui` | 7 个 | button、dialog、dropdown、input、textarea、tooltip、cn |
| `i18n/` | 有内核 | `index.ts`、`react.ts`、`locales.ts`、`generated/registry.ts`、`locales.test.ts` |
| `styles.css` | 有 | 统一 token（light/dark + `--canvas-*`） |
| 守卫 | 有 | `web/scripts/guard.mjs`（21.9KB）、`design-tokens.mjs`、`gen-i18n.mjs`、`size-baseline.mjs`、`fixtures/`；`bun run verify` = i18n:check + typecheck + test + build + guard + size |

### 3.2 依赖（已裁决的栈，已落 package.json）

`@radix-ui/react-{dialog,dropdown-menu,tooltip}`、`@tanstack/react-query 5`、`localforage`、`lucide-react`、`motion 15`、`react 19.3`、`react-router-dom 7`、`zod 4`、`zustand 5`；dev：tailwindcss 4 + @tailwindcss/vite、typescript 7、vite 8、happy-dom、bun（测试）。

**还没有**：`@tanstack/react-table`、`react-hook-form`、`tailwind-merge/cva`（`cn.ts` 自行实现）、tiptap、CodeMirror、ffmpeg/mediapipe、vidstack。

### 3.3 其他 12 个前端域

`features/` 下只有 `canvas`。`creation`、`drama`、`shortplay`、`ecommerce`、`workbench`、`agent`、`assets`、`tasks`、`skills`、`account`、`admin`、`lib`、`stores/` 均不存在。

## 4. 已登记但未解除的缺口（老项目对齐视角）

来自 `docs/build/canvas-frontend-parity-plan-2026-12-14.md` §7：

| ID | 缺什么 | 依赖 |
| --- | --- | --- |
| G-01 | 生成提交（`POST /tasks`）与冻结、fingerprint | task 提交合同 |
| G-02 | 模型目录与能力（比例/时长/数量候选） | logicalmodel / generation |
| G-03 | 任务进度 / 额度 / 取消 | task 查询接口 |
| G-04 | 历史与版本（前端已接 `read.History`，后端端点未接） | history 端点 |
| G-05 | 资产库、素材架、上传、取 Blob | assets 合同 |
| G-06 | 鉴权与路由壳（RequireAuth） | auth |
| G-07 | 分享/协作 | 已裁决不做 |
| G-08 | agent 面、HUD、助手面板 | agent 批次 |
| G-09 | 媒体播放/抽帧/转码 | 依赖准入 |
| G-10 | 富文本 tiptap | 依赖准入 |
| G-11 | 短剧侧栏（设定/分集/成片） | drama 批次 |
| G-12 | 未做节点类型 | 后续批次 |
| G-13 | 6 语言 / 切语言 reload | 不回退（保持 2 语言、无 reload） |
| G-14 | 动效库 | 已解除（motion 已引入） |

## 5. 与本轮测绘的关系

- 本文件的"已有/未有"是第 02 类事实；各域测绘文档（`10`–`16`）回答"老项目有什么"；`20-gap-backlog.md` 把两者对齐成"要做什么、按什么批次、验收信号是什么"。
- 任何"已建"结论以本文件列的**文件存在性**为准；不存在目录不得被当作"部分实现"。