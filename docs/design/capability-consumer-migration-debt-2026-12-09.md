# 能力包消费者迁移债务登记机制（2026-12-09）

> **现状校正（2026-12-11）**：本文的登记机制（人读统筹 + 三份机器基线互引）仍然有效，但其中与 `internal/app` 相关的计数已过时。
> `app_shrink_baseline.json` 现为 `{"version":2,"target":0,"files":[]}`，不是「589 文件」也不是「624/625」；`internal/app` 目录已删除。
> `internal/service` 已直接别名到域包/能力包门面（16 个文件），不再经 `app` 转发，`CM-MIG-BE-01`（service 别名改指）已随 step 18 完成。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> **性质**：机制设计 + 首批债务登记。**不改生产代码、不改任何基线、不迁消费者、不派发施工**。
> **触发**：用户诉求「建包只是暂时不迁消费者但是需要登记消费者的技术债位置，后续专门做消费者包重构时一次性把所有能力包的消费处全部安排迁移」。补齐 `AGENTS.md` §10.10「侦查调用点并登记迁移债务」目前缺少统一落点的缺口。
> **证据口径**：HEAD `c3ec25c13f9ea6f1e6f03f0f9fc941437cffee5c`（2026-12-08 16:11）。写作期间工作区另有并发 session 的未提交改动（`web/**` event-bus 及其他文件），本文引用的所有消费点文件均不在其写域；取证用 Glob/Grep/Read + 既有审计文档，未修改任何被读文件。**§4 全部条目均为当前快照，需消费者专项批次核对**。
> **上游**：[AGENTS.md §10.10](../../AGENTS.md)（只到包/门面/DTO）、[12-07 能力分包审计](agent-cloudagent-capability-split-audit-2026-12-07.md) §11.7 / §12（F3/F4/F5）、[前端能力包审计](frontend-capability-package-audit-2026-12-08.md) §3 / §5 / §8、[O3 守卫施工文档](o3-capability-dependency-guard-construction-2026-12-08.md)，以及 `capability_dependency_baseline.json` / `app_shrink_baseline.json` / `web/scripts/architecture-baseline.json`。

---

## 0. 结论（先行）

| # | 结论 |
| --- | --- |
| 1 | 建立**双批次契约**：建包批次只做「包 + 门面 + DTO + 债务登记」，消费者迁移专项批次统一排期、按能力包分组、一次性把所有能力包的全部消费处迁到门面。 |
| 2 | 本文 §2 的登记表是**人读的唯一统筹入口**；三份基线是**机器门禁事实源**。两者用 ID 互引，**不复制内容、不重复维护**。 |
| 3 | 首批登记 **22 条**：后端 17 条（接线层 3 组 + O3 基线按来源包聚合 14 组），前端 5 条（配置双真相 2 组 + 公共层反依赖 1 组 + 重复纯规则 2 组）。 |
| 4 | 审计快照与当前 HEAD 存在计数漂移（service 652→621、handler 711→827、O3 46→66、app-shrink 624→589→0、前端 `agentDefinitionId` 7→11），**一律双口径登记、标「待核对」，不擅自改写审计结论**。 |
| 5 | 本文不迁任何消费者；所有坐标标注「当前快照，需消费者专项批次核对」。 |

---

## 1. 机制定义：两个批次的职责边界

### 1.1 建包批次（能力包成型批次）

沿用 `AGENTS.md` §10.10 的交付边界，并**把债务登记升级为强制交付物**：

| 做 | 不做 |
| --- | --- |
| 新建/扩展能力包；定义 DTO、协议、类型、错误与授权语义；把 `app` 实现收为门面或删无调用包装 | 不把 canvas / ecommerce / drama / shortplay / cloud agent 等消费者切到新包 |
| 侦查调用点（grep + `codegraph impact`）并**随包登记消费者债务** | 不替换旧调用点、不端到端打通、不为迁移改造消费者状态机 |
| 登记门面符号、目标导入路径、旧路径类型、批次归属、退出条件 | 不跑未迁移消费者的全量验收 |
| 同批迁移/改写建包搬迁或改契约触及的测试（`AGENTS.md` §10.11） | 把测试留给消费者迁移批次 |

**登记时机**：门面/DTO 落盘即登记，**先登记后合入**。一个建包 PR 若没有对应债务条目，视为交付不完整；波次退出条件仍是「包、门面、DTO/协议成立 + 本批测试同批改完」（`AGENTS.md` §10.10），债务登记是附加的必交物，不把迁移完成度算进建包批次。

### 1.2 消费者迁移专项批次

| 维度 | 口径 |
| --- | --- |
| 职责 | 唯一允许改消费者的批次：把全部能力包的消费点从旧路径迁到门面，并同步销账、收紧基线。 |
| 分组 | **按能力包分组**（budgets / model-config / task / auth / skills / …），不按文件、不按业务域切组；§4 的聚合维度即分组依据。 |
| 「一次性全迁」的准确含义 | **统一排期、统一清单、统一验收口径**；组内可分片并行施工，但不留「迁一半、下次再迁」的尾巴。禁止把消费者迁移拆回建包批次零敲碎打。 |
| 前置 | 建包批次的门面/DTO 已合入；`codegraph sync` + `impact <symbol>` 重取影响面（前端审计 §8.1 证明纯 grep 会系统性低估间接影响：`resolveModelRequestConfig` 97 符号）。 |
| 完成定义 | 债务表对应条目状态 = `已销账`（带 commit + 日期）**且**关联基线 allowance 在同 PR 删除**且**守卫命令 exit 0。三者缺一不算完成。 |

### 1.3 交接契约（建包 → 专项）

建包批次交付给专项批次的每条记录必须包含 §2 全部必填字段；缺「未迁移消费点」清单或「快照 HEAD」的条目视为无效登记。专项批次接手时先做一次**复核**（坐标是否仍存在、行数是否漂移、门面符号是否已变），复核结果写回 `已复核` 状态再施工。

债务条目状态机：`已登记 → 已复核 → 迁移中 → 已销账`。销账不可删除行，保留历史行以便审计追溯。

---

## 2. 登记表模板与字段规范

### 2.1 统一格式（每条能力包一组，消费点逐条列坐标）

| 债务 ID | 能力包路径 | 门面符号 | 旧路径类型 | 未迁移消费点（`文件:行:符号`） | 目标门面 | 迁移批次归属 | 退出条件 | 关联基线/债务 ID | 状态 | 快照/核对 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `CM-<BE/FE>-<组>-<序号>` | 仓库相对路径 | 真实符号 / `待建：<拟定名>` | 枚举见 §2.2 | 逐条坐标 | 导入路径 + 符号 / Port 注入 | `CM-MIG-<批次>` / `待排期` | 可机器验证的完成定义 | 互引 ID | 四态 | `快照@HEAD` + 注① |

### 2.2 字段规范

| 字段 | 必填 | 规范 | 示例 |
| --- | --- | --- | --- |
| 债务 ID | 是 | `CM-BE-*` / `CM-FE-*`，全表唯一；与既有 `D-FE-*` **交叉引用而非复用** | `CM-FE-budget-01` |
| 能力包路径 | 是 | 后端 `backend/internal/...`，前端 `web/src/...`；尚未成包写「待建（落点已定）」 | `backend/internal/auth/` |
| 门面符号 | 是 | 已存在写真实导出符号；不存在写 `待建：<拟定名>`，**不虚构已存在符号** | `budgetsFromCapabilities` / `clampBudgetRequest` |
| 未迁移消费点 | 是 | 逐条 `路径:行:符号`；同文件多处列多个坐标；聚合项必须写清总数与取证命令，禁止只写「若干」 | `web/src/.../drama.ts:21:budget` |
| 旧路径类型 | 是 | 枚举：`app.X 别名` / `app.X 调用` / `svc.X 巨面` / `硬编码值` / `前端业务 store import` / `能力包→业务域或 repository import` / `旧模块 import` / `装配残留` | `硬编码值` |
| 目标门面 | 是 | 迁移后导入路径 + 符号；Port 型写「Port 接口（待定义）+ `cmd/server` 注入」 | `@/lib/agent/agent-budget` |
| 迁移批次归属 | 是 | 按 §5 的 `CM-MIG-*`；未排期明确写 `待排期` | `CM-MIG-FE-03` |
| 退出条件 | 是 | 消费点清零 + 关联 allowance 删除 + 守卫 exit 0；行为型债务写明产品/联调前置 | `5 处改消费 capabilities.budgets，无硬编码同值` |
| 关联基线/债务 ID | 否 | 只写 ID，不复制 baseline 的 reason / 消费点内容 | `O3:internal/auth/account.go->yingce/backend/internal/repository`、`D-FE-10` |
| 状态 | 是 | `已登记 / 已复核 / 迁移中 / 已销账`；销账必须带 commit + 日期 | `已登记` |
| 快照/核对 | 是 | 取证 HEAD + 复核标记；注① | `快照@HEAD c3ec25c13` |

**粒度规则**：一条债务 = 一个能力包 × 一类旧路径。多文件同类消费点合并在同一条内逐行列坐标；跨能力包共用同一坐标时指定主 ID，其余行只写 `关联：<主 ID>`，避免重复计数。

---

## 3. 登记纪律与三份基线的协同

### 3.1 登记纪律

1. **只增不漏**：建包批次每落一个包/门面，必须穷举旧路径消费点并登记；`app.X` / `svc.X` / 硬编码值 / 业务 store import / O3 反向 import 五类都算，不允许「先建包、债务以后再说」。
2. **迁移完成即销账**：销账在同 PR 完成——改消费点、删债务条目标记为 `已销账`、删对应 baseline allowance、跑守卫；不允许「代码已迁、债务表还挂着」或反之。
3. **不虚构坐标**：拿不准的行号标「待核对」；聚合项写清点数与取证命令（如 `grep -o 'app\.' backend/internal/service/*.go | wc -l`）。
4. **快照留痕**：审计文档的历史数字不改写；当前 HEAD 实测值并列登记，差异进入专项批次复核清单。
5. **单一事实源**：坐标/排期/销账只看本表；机器允许名单只看三份基线；审计文档是不可变的历史证据，三方按 ID 互引。

### 3.2 与三份基线的协同（不重复维护）

| 基线 | 机器语义 | 与本表的关系 | 去重/同步规则 |
| --- | --- | --- | --- |
| `backend/internal/architecture/capability_dependency_baseline.json` | O3 AST 守卫的 allowance 清单，HEAD 实测 **66 条**；只减不增 + stale 报错 + `internal/agent/*` 零豁免 | 本表 `CM-BE-*` 的 O3 组按**来源包聚合 14 条**，每条关联一组 baseline ID；baseline 的 `reason` 不复制 | 消一条违例必须同 PR 删对应 allowance，否则 `capability_dependency_stale` 红；删了 allowance 未销账则本表补销账 |
| `backend/internal/architecture/app_shrink_baseline.json` | 文件级冻结清单（12-09 时为 HEAD 实测 **589 文件**，12-07 审计记 624/625；2026-12-11 现为 `target: 0`、`files: []`，即禁止再出现该目录生产文件） | 本表登记**消费点坐标**而非文件清单；只按路径互引，不复制 589 条文件名 | app 文件数下降不作为本表销账依据；本表销账也不自动改 app-shrink（后者靠独立清零波次） |
| `web/scripts/architecture-baseline.json` | 前端 import 规则 allowance，`version=2` 共 **128 条**（额度合计 132，等价旧格式行号条目 132 条）；`lib/services → stores` 冻结 | 本表 `CM-FE-03` 等只登记**消费点 + 对应 baseline ID**（如 `src/lib/agent/model-requirements.ts:@/stores/use-config-store`），不重列 128 条 | 迁完同 PR 删对应 allowance 或下调 `max`；`eslint no-restricted-imports` 绿才算退出 |
| `D-FE-*` / 12-07 审计债务表 | 历史审计条目 | 本表用 `关联 ID` 引用，编号不复用 | 已销账的 `D-FE-15/19` 不重新登记；`D-FE-10/11/12/13/14` 以本表为排期载体 |

**冲突裁决**：基线允许但本表未登记 → 补登记；本表销账但基线未删 → 以基线 stale 红为准，必须补删；基线收紧但本表仍挂账 → 补销账记录。三份基线之间互不复制（O3 管依赖方向、app-shrink 管文件数、前端基线管 import 规则）。

---

## 4. 首批已知消费点清单（当前快照，需消费者专项批次核对）

> 注①：本表所有条目 `快照/核对` 列均为 **`快照@HEAD c3ec25c13` + 注① = 当前快照，需消费者专项批次核对**。行号与计数在迁移前必须用 `grep`/`codegraph impact` 复核；审计文档数字与 HEAD 实测不一致时两者并列，不择一覆盖。

### 4.1 后端：接线层（3 条）

| ID | 能力包路径 | 门面符号 | 旧路径类型 | 未迁移消费点 | 目标门面 | 批次 | 退出条件 | 关联 | 状态 | 快照 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `CM-BE-00` | `backend/internal/app/` | `待建：<cmd/server 装配入口>` | 装配残留 | `app/service.go:254:newService`；`app/canvas_command_runtime.go:19:CanvasCommandServices`；`app/generation_engine.go:8:GenerationEngine`（12-07 审计 §11.7 `app/service.go:254-291`、`canvas_task_submitter.go:77`） | `cmd/server`（`task_runtime.go:17-55` / `:136` 范式） | `CM-MIG-BE-00`（前置） | 内部装配上移，app 不再承载组合根；facade 守卫绿 | §12 F3/F4 | 已登记 | 注① |
| `CM-BE-01` | `backend/internal/service/`（22 文件） | `service.Alias*`（现为 app 别名，目标域包符号待核对） | `app.X 别名` | 12-07 审计 §11.7：22 文件 / 841 行 / **652** 处 `app.`；HEAD 实测：22 文件 / 852 行 / **621** 处 `app.`。代表坐标 `aliases_types.go:10:AgentAvatarBundleManifest`、`:11:AgentAvatarBundleImport`；`aliases_consts.go:14-15:WorkbenchKindImage/Video`；`aliases_funcs.go`、`aliases_agent.go`（26 处）。取证：`grep -o 'app\.' backend/internal/service/*.go \| wc -l` | 业务/能力域包门面，业务包直接 import（12-07 审计 §11.6、§12 F4） | `CM-MIG-BE-01` | 652/621 处归零，service 别名改指域包或删除 | §11.7 第 3 步 | 已登记 | 注① |
| `CM-BE-02` | `backend/internal/handler/` | `待建：<按能力的窄端口>` | `svc.X 巨面` | 12-07 审计 §11.7：**711** 处 `svc.X`；HEAD 实测 **827** 处。代表坐标 `handler/routes.go:40:SubmitTask`、`:62:AdminTextReplayStats`、`:86:CreateTimelineTranscriptionTask`；`handler/internal_agent.go`、`handler/agent.go`、`handler/user_data.go`（38 处）。取证：`grep -o 'svc\.' backend/internal/handler/*.go \| wc -l` | 按能力依赖的窄端口（`service/aliases_types.go:317` 巨面拆除） | `CM-MIG-BE-02` | 711/827 处归零，`handler → app/repository/database` 既有禁令绿 | §11.7 第 2 步 | 已登记 | 注① |

### 4.2 后端：O3 基线反向依赖（按来源包聚合 14 条，共 66 条 allowance）

> 聚合口径：读取 `backend/internal/architecture/capability_dependency_baseline.json`（`version: 1`，HEAD 实测 **66** 条）。baseline ID 只到**文件级**，行号未记录，统一标「待核对」。目标分布：repository 43 / canvas/commands 9 / platform 8 / canvas/mediaversions 3 / creationplatform 2 / canvascommand/execute 1。
> **快照差异**：O3 施工文档 §4 记录「已知 46 条（ark 7、task 39、logicalmodel 1）」，当前 HEAD 为 66 条且 **ark 0 条、logicalmodel 0 条**；差异需专项批次核对，不据此推断 ark 已清零。

| ID | 能力包路径 | 门面符号 | 旧路径类型 | 未迁移消费点（baseline ID 去前缀 `yingce/backend/internal/`） | 目标门面 | 批次 | 退出条件 | 关联 | 状态 | 快照 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `CM-BE-03` | `backend/internal/auth/` | `待建：<auth Port>` | 能力包→repository import | **7 条**：`internal/auth/{account,auth,avatar,email_admin,host,password_reset,verification}.go->.../repository` | Port 接口 + `cmd/server` 注入 | `CM-MIG-BE-02b` | 7 条 allowance 删除，guard exit 0 | O3×7 | 已登记 | 注① |
| `CM-BE-04` | `backend/internal/channeladmin/` | `待建：<channel Port>` | 能力包→repository/platform import | **8 条**：`channels.go->platform/repository`、`models.go->repository`、`presentation.go->repository`、`service.go->platform/repository`、`types.go->platform/repository` | Port + 常量/能力下沉 `protocol` | `CM-MIG-BE-02b` | 8 条清零 | O3×8 | 已登记 | 注① |
| `CM-BE-05` | `backend/internal/skills/` | `待建：<skill Port>` | 能力包→repository import | **7 条**：`service.go`、`skill_curation.go`、`skill_curation_roots.go`、`skill_packages_import.go`、`skills.go`、`skills_admin.go`、`skills_agent.go` → `repository` | Port + `cmd/server` 注入 | `CM-MIG-BE-02b` | 7 条清零 | O3×7 | 已登记 | 注① |
| `CM-BE-06` | `backend/internal/task/`（含 `canvasbinding/`、`runtime/`） | `待建：<TaskStore / ArtifactSink Port>` | 能力包→业务域/repository import | **30 条**：`task/{admission,controlplane,diagnostic,idempotency,lifecycle_rules,media_assets,persist,quota,retry,worker_policy}.go`、`task/runtime/terminal.go`、`task/canvasbinding/{active_target,contracts,emotion_context,materialization_status,previs,service,structured}.go`、`task/canvasbinding/generate/main.go` → `repository` 13 / `canvas/commands` 9 / `platform` 4 / `canvas/mediaversions` 3 / `creationplatform` 1 | `TaskStore` / `ArtifactSink` 接口；`canvasbinding` 迁 `taskadapters/canvas` | `CM-MIG-BE-02a`（专题 D0） | 30 条清零；`task` 核心零 `business_domain` import | O3×30、T1B | 已登记 | 注① |
| `CM-BE-07` | `backend/internal/poselibrary/` | `待建：<pose Port>` | 能力包→repository import | **3 条**：`{admin,catalog,service}.go->repository` | Port 注入 | `CM-MIG-BE-02b` | 3 条清零 | O3×3 | 已登记 | 注① |
| `CM-BE-08` | `backend/internal/workbench/` | `待建：<workbench Port>` | 能力包→repository/业务域 import | **3 条**：`{seed,service}.go->repository`、`tasks.go->creationplatform` | Port 注入 + 业务规则回域 | `CM-MIG-BE-02b` | 3 条清零 | O3×3 | 已登记 | 注① |
| `CM-BE-09` | `backend/internal/agentreceipt/` | `待建：<receipt Port>` | agent→business_domain import | **1 条**：`internal/agentreceipt/canvasnew.go->.../canvascommand/execute` | 域包调用回注 / 事件出口 | `CM-MIG-BE-02c` | 1 条清零；`agent` 目录零豁免保持 | O3×1 | 已登记 | 注① |
| `CM-BE-10` | `backend/internal/generation/` | `待建：<纯规则落点>` | 能力包→business_domain import | **1 条**：`types.go->platform` | 纯规则下沉 `protocol`/`generation` | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |
| `CM-BE-11` | `backend/internal/inspirations/` | `待建：<inspiration Port>` | 能力包→repository import | **1 条**：`service.go->repository` | Port 注入 | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |
| `CM-BE-12` | `backend/internal/prompts/` | `待建：<prompt Port>` | 能力包→repository import | **1 条**：`service.go->repository` | Port 注入 | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |
| `CM-BE-13` | `backend/internal/sms/` | `待建：<sms Port>` | 能力包→repository import | **1 条**：`service.go->repository` | Port 注入 | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |
| `CM-BE-14` | `backend/internal/systeminfo/` | `待建：<systeminfo Port>` | 能力包→repository import | **1 条**：`types.go->repository` | Port 注入 / 类型归 `protocol` | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |
| `CM-BE-15` | `backend/internal/taskadapters/` | `待建：<adapter 边界>` | 能力包→repository import | **1 条**：`canvas/authorizer.go->repository` | 由对应业务域 / `cmd/server` 装配注入 | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |
| `CM-BE-16` | `backend/internal/taskcenter/` | `待建：<taskcenter Port>` | 能力包→repository import | **1 条**：`service.go->repository` | Port 注入 | `CM-MIG-BE-02c` | 1 条清零 | O3×1 | 已登记 | 注① |

**计账校验**：7+8+7+30+3+3+1+1+1+1+1+1+1+1 = **66**，与 baseline 条数一致。

### 4.3 前端：配置双真相、公共层反依赖与重复规则（5 条）

| ID | 能力包路径 | 门面符号 | 旧路径类型 | 未迁移消费点 | 目标门面 | 批次 | 退出条件 | 关联 | 状态 | 快照 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `CM-FE-01` | `web/src/lib/agent/agent-budget.ts`（已落 DTO） | `budgetsFromCapabilities` / `clampBudgetRequest` / `budgetDefaults` / `hasBudgets` | 硬编码值 | **5 文件 6 坐标**：`components/agent/agent-panel.tsx:271:useState(20)`、`:860:setMaxCredits(value ?? 20)`；`components/canvas/agent/canvas-agent-adapter.tsx:155:maxCredits ?? 200`（另 `:157-158` generation 上限）；`services/agent/adapters/drama.ts:21:budget`；`services/agent/adapters/platform.ts:12:budget`；`services/api/drama-agent.ts:20:budget`。审计 §3.1 记 5 处，HEAD 实测坐标如上 | `@/lib/agent/agent-budget` + `capabilities.budgets` | `CM-MIG-FE-03`（B8） | 5 处改消费服务端下发、无硬编码同值；前置：`AgentPanelConfig` 补 `budgets` 字段、`agentPanelConfigWithCapabilities`（`panel-capabilities.ts:10,20`）透传；运行时行为变更需产品确认 + 后端联调 | D-FE-10（未销账） | 已登记 | 注① |
| `CM-FE-02` | `web/src/services/agent/panel-capabilities.ts` / `sdk/agent/contract.ts` | `agentPanelConfigWithCapabilities`（`:20` 已有 overlay） | 硬编码值 | 审计 §3.2 记 **7 处**；HEAD grep 得 **11 处**字面量：`services/agent/configs/{canvas,drama,platform}.ts:6`、`services/agent/platform-context.ts:8`、`services/agent/drama-agent-context.ts:25`、`pages/canvas/project.tsx:508,511`、`pages/canvas/use-agent-director-launch.ts:46`、`pages/projects/detail.tsx:108,122,125`（多出 `:108`，计数口径待核对） | 服务端下发 `capabilities.agentDefinitionId`，仅保留降级兜底 | `CM-MIG-FE-03`（B8） | 硬编码字面量改消费下发；配置 fallback 仅作降级 | D-FE-11（未销账） | 已登记 | 注① |
| `CM-FE-03` | `web/src/lib/model-config/`（已落） | `logicalModelIDForConfig` / `resolveModelRequestConfig`（store 零逻辑 re-export，`use-config-store.ts:16,57,72`） | 前端业务 store import | `web/src/lib/agent/model-requirements.ts:3:logicalModelIDForConfig`；`web/src/services/api/generation-task.ts:14:logicalModelIDForConfig, resolveModelRequestConfig`；前端基线另有 132 条同类 allowance（如 `agent-media-approval.ts:2`、`art-critique/pipeline.ts:2`）。审计 §8.1：`codegraph impact` 实测 `resolveModelRequestConfig` **97 符号** | `@/lib/model-config` | `CM-MIG-FE-04`（B10/B12） | 两处改直连 `lib/model-config`；对应 baseline allowance 删除；施工前 `codegraph impact` 复核全量调用点 | D-FE-12 / D-FE-18（未销账）、前端基线×2 | 已登记 | 注① |
| `CM-FE-04` | `web/src/lib/generation-consumption/`（B9 已落） | generation 终态判定 / `effectKey` 去重符号（待核对） | 旧模块 import + 手写重复 | `services/canvas-generation-consumer.ts:216,349:generationEffectKeys`（审计 §7）；`pages/ecommerce/task-queue.tsx:11`、`pages/tasks/task-shared.tsx:19,42`、`pages/workbench/workbench-batches.ts:36`（审计 §7，行号待核对） | `@/lib/generation-consumption` | `CM-MIG-FE-04` | 5 处统一消费门面，手写 `Array.from(new Set(...))` 清零 | D-FE-13（未销账） | 已登记 | 注① |
| `CM-FE-05` | `web/src/lib/attachment/preflight.ts`（待建/待核对） | `checkAgentAttachmentFiles` / `agentAttachmentFileKey`（待核对导出面） | 旧模块 import | `components/agent/agent-panel.tsx:27:checkAgentAttachmentFiles`、`:480`；`components/canvas/use-agent-composer-attachments.ts:3:agentAttachmentFileKey, checkAgentAttachmentFiles`、`:63`、`:71`（HEAD 实测坐标） | `@/lib/attachment/preflight`，mention token 保留各域 | `CM-MIG-FE-04` | 核心两函数收口；canvas 66 行画布专属逻辑不搬 | D-FE-14（未销账） | 已登记 | 注① |

**关联但不重复登记**：`D-FE-9`（`agent-chat-ui.tsx:51-61` 死导出，P1 收口）、`D-FE-15/19`（已销账）、`D-FE-16`（撤销条目）、`D-FE-17/20`（scope 治理前置，待 scope 注入缝落地后再建本表条目）。

---

## 5. 消费者迁移专项批次组织建议

### 5.1 分组与顺序

| 批次 | 覆盖债务 ID | 内容 | 前置 |
| --- | --- | --- | --- |
| `CM-MIG-BE-00` | `CM-BE-00` | `cmd/server` 直装域服务与 sink，消除 app 内部装配 | 无（可最先） |
| `CM-MIG-BE-01` | `CM-BE-01` | service 别名改指域包 / 删薄层 | `BE-00` |
| `CM-MIG-BE-02` | `CM-BE-02` | handler 换窄端口 | `BE-01` |
| `CM-MIG-BE-02a` | `CM-BE-06` | task 家族 Port 化，`canvasbinding` 归 `taskadapters/canvas`（专题 D0） | O3 守卫在岗 |
| `CM-MIG-BE-02b` | `CM-BE-03/04/05/07/08` | auth / channeladmin / skills / poselibrary / workbench 的 repository→Port 注入 | `02a` 范式稳定 |
| `CM-MIG-BE-02c` | `CM-BE-09..16` | 8 个单包小切（含 `agent` 目录零豁免校验） | 可与 `02b` 并行 |
| `CM-MIG-FE-03` | `CM-FE-01/02` | budgets + `agentDefinitionId` 改消费下发（B8） | 产品裁决 + 后端联调；DTO overlay 补齐 |
| `CM-MIG-FE-04` | `CM-FE-03/04/05` | model-config 直连、generation 门面、attachment preflight 收口 | `codegraph sync` + `impact` 复核；eslint 守卫在岗 |

排序原则：先**能解开后续阻塞的组合根/端口**（BE-00→01→02、task 家族），再做同构批量（BE-02b/02c）；前端把**行为变更型**（B8）与**纯重构型**（FE-04）分开，前者需裁决，后者可并行。

### 5.2 每批验收（三项同时满足）

1. **债务表清零**：本批覆盖的所有 `CM-*` 条目状态 = `已销账`，且记录 commit + 日期 + 复核人；未清零项必须写明阻塞原因并留在表内。
2. **架构守卫绿**：后端 `go run ./cmd/check-architecture-baseline --base origin/main` exit 0（O3 allowance 同步删除、无 stale）；app-shrink 无新增文件；前端 lint 架构规则绿、对应 `web/scripts/architecture-baseline.json` allowance 删除。
3. **影响面复核留痕**：迁移前 `codegraph impact <symbol>` 输出与本表消费点清单对账，差异补登记后再迁；禁止按 grep 结果直接施工。

### 5.3 一次性全迁的操作纪律

- **统一清单**：专项批次启动时以本文 §4 为基线，先全量复核生成"最终消费点清单"，之后只允许因代码漂移增删，不允许分批遗漏。
- **不留过渡桥**：如必须临时双路径，必须在本表登记桥接条目 ID、版本、删除批次与退出条件；专项批次结束前所有桥必须清零。
- **写域互斥并行**：按能力包分片时写域不得重叠；共享门面/DTO 或共享 baseline 文件的分片严格串行，由负责人统一改共享文件（`AGENTS.md:311`）。
- **不改建包产物形态**：迁移期发现门面/DTO 不够用，先在建包批次补门面并更新本表 `门面符号`，再迁消费者；不在消费者侧另造一条真相。
- **销账与收紧同 PR**：代码迁移、债务表销账、baseline allowance 删除必须原子化，避免守卫 stale 或账实不符。

---

## 6. 边界声明

1. 本文是**机制与登记**，不迁消费者、不改代码、不改三份基线、不改 `AGENTS.md` 与任何既有审计文档。
2. 唯一新建文件为本文；`web/**` 并发未提交改动未被触碰。
3. 所有证据坐标以 **HEAD `c3ec25c13f9ea6f1e6f03f0f9fc941437cffee5c`** 为准，均为**当前快照，需消费者专项批次核对**；审计快照数字与实测不一致处已并列标注，未择一覆盖。
4. baseline ID 只到文件级，行号缺失处标「待核对」；未建成的门面符号标 `待建`，不虚构已存在符号。
5. 本文不授权通用事件总线施工（12-07 审计 §12.5 仍为未建、未授权），不把 `lib/canvas` 业务域当能力包。
