# canvas 对接外部能力包：接线缺口与技术债登记

> 定位：从 canvas 视角侦察"如何接线 generation / task / assets / eventbus 等外部能力包"，
> 并把发现的**功能不足**登记为专项债务，供随 PR 提交。
> 范围：**只观察 / 登记，不改任何外部能力包代码，不改 `docs/gen2/` 设计定稿**；
> 外部能力包由远端协作者继续开发，本文件是他们与 canvas 之间的接口待办清单。
> 2026-12-15。证据以当前仓库代码与 `docs/gen2/canvas2/` 定稿为准。
> 2026-12-17 增补 W-07：槽位 `asset` 源归属写期校验依赖 `assets` 归属查询端口；裁决本轮 fail-closed，登记在此。
>
> **2026-12-17 口径修正**（见 `docs/design/gen2/consumer-capability-alignment-2026-12-17.md`）：
> 模型目录、能力规格与默认值事实归 `logicalmodel`（不是 `generation`）；`generation` 不与 canvas 直接相连，canvas 后期只经 `task` 提交生成任务；`assets` 等能力包 DTO 留在能力包 `api/`，不下沉 `foundation/`；`assets` 须提供按 scope（`canvasId` / project / `userId` 等）查询归属的能力，具体 scope 由调用处编排。

---

## 1. 现状结论（先看事实）

| 核查项 | 现状 | 证据 |
| --- | --- | --- |
| 本地 Go 实现 | **只有 `modules/canvas` 一个独立 module**（18 个 `.go` 文件），零第三方依赖 | `find **/*.go` 仅命中 `modules/canvas/**`；`modules/canvas/go.mod`（`module github.com/yyvan/bashcanvas-tmp/modules/canvas`、`go 1.25`）；仓库根无 `go.mod` |
| 外部能力包实体 | generation / task / assets / eventbus / authz **在当前仓库中无目录、无代码** | 顶层仅 `AGENTS.md` / `README.md` / `docs` / `modules` / `scripts` / `web`；无 `capability/` / `assembly/` / `cmd/` |
| canvas 已声明端口 | **3 个**：`Store` / `Authorizer` / `ChangeSink` | `modules/canvas/api/deps.go:31-41,72-92` |
| canvas 冻结门面 | **2 个已实现**（`Read` / `Write`），`Subscribe` 形状已冻结但无实现 | `module.go:14-39`、`facade.go:14-18`、`api/contract.go:91-98` |
| 整条真实链路 | **断**：无落库、无 HTTP 面、无广播、无提交视图、无运行态回写调用方 | `docs/build/recon/2026-12-15-feature-map/13-canvas-gap-vs-gen2.md §1.1/§1.2` |

一句话：**外部能力包尚未落到本地仓库，canvas 目前只是一个可独立编译的域内核；"接线"这件事的两端——canvas 侧端口 + 外部侧实现——当前都只完成了一半不到。**

---

## 2. 接线模型：方向是"反向"的

这是最容易接错的一点，先钉死方向，再谈缺口。按设计定稿，canvas **不调用** generation / task：

- **外部能力 → canvas（注入边）**：canvas 在 `api/deps.go` 声明端口，由 `assembly/` 把外部实现适配后作为 `New(api.Deps)` 参数注入。当前只有 `Store` / `Authorizer` / `ChangeSink` 三个端口进来。
- **generation / task → canvas（契约边）**：它们是 canvas 门面的**消费方**。task 提交链经 canvas 提交视图 / 画布视图读取并回写运行态（`Write.Apply`，`Surface=program`）；`generation` 更底层、不与 canvas 直接相连（由 task / worker 驱动）。
- **没有 `TaskSubmitter` 端口**：生成提交走 `handler → POST /tasks → task → generation`，画布只经 task 提交生成任务，不在提交写路径里，不组装 wire payload。

证据：`docs/gen2/canvas2/01-module-map.md §3/§5`、`05-facades-and-consumers.md §3/§4`、`README.md §5`。

因此"canvas 怎么接线 generation/task"的正确答案是：**canvas 不主动接线它们，而是提供稳定门面让它们来读；canvas 只声明自己需要的少数出向端口，等外部实现注入。**

---

## 3. 债务 / 缺口台账

> 归属方说明：**canvas 内**＝本 PR 可在 `modules/canvas` 内推进；**外部**＝远端协作者的能力包；**合同**＝双方接口形状未定，需先裁决。
> 本文件只登记与跟踪，不替代任何一方的实现。

| ID | 功能不足 | 归属方 | 证据 | 不补的后果 | 退出条件 |
| --- | --- | --- | --- | --- | --- |
| **W-01** | `Store` / `Authorizer` / `ChangeSink` 三个端口无任何实现方，本地仓库无 `assembly/` 与 `cmd/server/` | 外部 + 装配 | `api/deps.go:88-92`、`module.go:23-39` 要求三端口非空；仓库无 `assembly/` / `store/` | `canvas.New` 只能被测试 fake 满足，无法真启动；保存 / 重开 / 历史全无 | 外部提供 `store` / `authz` / `eventbus` 适配器，`assembly/` 完成注入；契约测试跑通 |
| **W-02** | `ModelCatalog` 端口未声明（设计稿要求，供提交前能力校验） | 合同 + canvas 内 | `01-module-map.md §3` 列为出向端口；当前 `deps.go` 无此接口；`README.md:29` 明示"合同未定形，预留即空包" | 无法经端口探测模型能力，canvas 无法在提交前做能力约束 | `logicalmodel` 给出 `Capabilities(ctx, modelID)`/发布能力规格稳定签名 → canvas 在 `api/deps.go` 补端口 + `contracttest` fake |
| **W-03** | `AssetResolver` 端口未声明（设计稿要求，供资产引用解析） | 合同 + canvas 内 | 同上；`05-facades-and-consumers.md §3` | 槽位 / `@` 的资产解析无出向通道（与设计稿 `AssetResolver` 计划冲突） | 外部 assets 给出 `Resolve(ctx, AssetRef)` 签名 → canvas 补端口与 fake |
| **W-04** | `ChangeSource` 端口未声明，`Subscribe.Changes` 无实现 | 外部 + canvas 内 | `api/contract.go:91-98` 明示"本批不声明、不实现"；`module.go:13` | 无实时唤醒 / 断线续读；`revision` 的"零事件≠追平"无 head 可比 | 外部 eventbus 给出帧 / 游标合同 → canvas 声明 `ChangeSource` 并实现订阅门面 |
| **W-05** | `submission` 子包不存在，canvas 的"提交读出口"未实现 | canvas 内 + 外部 | 无 `modules/canvas/submission/`；`13-canvas-gap-vs-gen2.md` A5；前端生成按钮 disabled（G-01） | task 提交链拿不到 `{ 内容草稿, 设定, ref1..N }`，生成链路从画布这一端就断了（canvas 不直接连 generation） | canvas 实现 `submission` 视图（依赖 `refs`）；task 提交链经只读视图冻结/提交（task 驱动 generation）；两端契约测试通过 |
| **W-06** | `Surface=program` 回写通道缺实际调用方；`outputs[]` / `currentOutputId` 形状未裁决（R1） | 合同 + 外部 | `node.go` 已声明 runtime 字段、`SurfaceProgram` 已冻结、写核按 `Writers` 校验（`write.go:212,260`）；无 task 侧回写调用；`13-canvas-gap-vs-gen2.md` A4 / R1 未裁决 | 生成完成后节点停在"生成中"，结果无处回填；形状不定则 program 写入会被 `invalid_command` 拒 | R1 裁决 `outputs[]` / `currentOutputId` 形状 → task 实现回写调用（`Surface=program`）→ 端到端回填通过 |
| **W-07** | 槽位 `asset` 源归属写期校验缺 `assets` 归属查询端口（2026-12-17 裁决：本轮 fail-closed） | 外部 + 合同 + canvas 内 | `docs/design/gen2/canvas-reference-constraint-module-2026-12-17.md` §5.5 / §10-3 / §4.2；`docs/design/gen2/canvas2/03-asset-bindings.md` §6；`modules/canvas/api/deps.go` 尚无资产归属端口；关联 W-03 | 编辑期 `asset` 源槽位写入一律被拒（`invalid_command`），只剩 `node`/`literal` 源；资产绑定不可用，但不越权、不假成功 | 归属查询合同落在 `assets`（按 scope 查归属，scope 语义由 canvas 编排处传）→ canvas 在 `api/deps.go` 声明窄端口（一条能力轴）+ `assembly/` 注入 + `contracttest` fake 正/负例 → 声明 `Sources` 加入 `asset` 并放开写入；在此之前保持 fail-closed |

---

## 4. 有意未建（不是债，避免误登记）

以下属于 `AGENTS.md` 合规的"不预留空包"，**不进债务台账**，等外部合同到手再一次性做对：

- 不建 `TaskSubmitter` 端口：提交归 task，画布不进写路径（`01-module-map.md §3`）。
- 不建 `surface/agent/`：agent 面只冻结 `Surface=agent` 形状（`05 §5`）。
- 不声明空的 `ModelCatalog` / `AssetResolver` / `ChangeSource` 接口占位：合同未定形时预留即空包，登记为 W-02/03/04 的"合同"依赖，而非在 `deps.go` 里写空壳。

---

## 5. 边界纪律（本次侦察严格遵守）

1. 只改 / 只新增 `docs/build/` 下的登记文档；**未碰** `modules/canvas/**` 任何代码。
2. **未碰** `docs/gen2/**` 设计定稿、`AGENTS.md` 等共享文件。
3. **未碰**任何外部能力包（当前仓库也不存在）。
4. 本文件是跟踪清单，每条债务的"归属方"明确区分 canvas 内 / 外部 / 合同，避免把外部包的缺口算到 canvas PR 头上。

---

## 6. 证据索引

- `modules/canvas/api/deps.go:31-41,72-107` — 三个已声明端口 + fail-closed `Validate`
- `modules/canvas/api/contract.go:75-98` — `Read` / `Write` / `Subscribe` 门面形状，`Subscribe` 注明不实现
- `modules/canvas/module.go:14-39`、`facade.go:14-18` — 唯一构造入口与门面别名
- `modules/canvas/go.mod`、`find **/*.go` — 仓库唯一的 Go module
- `docs/gen2/canvas2/01-module-map.md §3/§5` — 5 个设计端口、无 `TaskSubmitter`、外部关系
- `docs/gen2/canvas2/05-facades-and-consumers.md §3/§4` — 端口边界、生成提交反向读取
- `docs/gen2/canvas2/README.md §5`、`modules/canvas/README.md:29` — 外部端口暂不声明的理由
- `docs/build/recon/2026-12-15-feature-map/13-canvas-gap-vs-gen2.md §1.1/§1.2/A4/A5/R1` — 链路断点与未裁决项
