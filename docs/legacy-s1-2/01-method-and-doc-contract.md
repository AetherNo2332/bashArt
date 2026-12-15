# 01 · 方法、证据规则与文档契约

> 本文件是所有 L1/L2 作者的共同施工规范：如何查 codegraph、什么算证据、一级/二级文档各写什么、怎么验收。**先读 00 与圣经，再动笔。**

## 1. 工作规则（硬约束）

1. **只读参考，只写文档**：可写只有 `F:\bashart\docs\legacy-s1-2\` 下本域负责的 L1/L2/清单。不得修改 `F:\bashart\legacy-main`、`D:\DevProjects\pr10-agent-sdk-v2`、`D:\DevProjects\bashArt-greenfield`、`F:\bashart\backend`、任何快照源码或 `.codegraph`。不改圣经快照。
2. **不照抄旧实现**：不贴大段源码进文档；不写“把旧代码搬过来”的建议。文档抓的是**业务事实、不变量、数据语义、权限、失败语义、生命周期**与**架构反思**。必要的短公式/枚举值/常量必须给（它们是业务事实，不是实现搬运）。
3. **事实 / 推断 / 待确认分开写**：每条规则后写证据（`backend/...:line` 或符号名）。没看到的不要编；推断标“推断”，疑点进 ❓。
4. **圣经优先**：`pr13-docs/docs/greenfield/` 与 `docs/distilled/` 已锁定的裁决必须遵守；冲突要显式标 🛠️ 或写入“开放问题”。不能因为旧源码有某行为就建议绿地复现被否决的行为。
5. **范围严格**：L2 只写本域 `_inventory/source-files.tsv` 列出的 414 个非测试 `.go` 文件；边界的相邻包只在 L1 的“连接”节提到。薄文件短写但不为空；不得因“看起来没用”跳过文件。
6. **用中文写叙述**，代码符号/字段/表名保持原文。文件用 UTF-8、LF 或 CRLF 均可（保持一个文件内一致）。

## 2. Codegraph 查询手册（快照工作区）

工作目录（所有 `codegraph` 命令在此执行）：`F:\bashart\.ref-snapshot\pr10-1b8377ae5`

```powershell
Set-Location F:\bashart\.ref-snapshot\pr10-1b8377ae5
codegraph status                                   # 应为 fresh, 4708 files, native semantic
codegraph search "ApplyRetryCap" --mode symbol --limit 6 --json
codegraph search "TaskCreatePerMinute" --mode symbol --limit 8 --json
codegraph search "idempotency_key" --mode text --limit 5 --json
codegraph packet get backend/internal/task/controlplane.go --json --max-snippets 5 --max-symbols 20
codegraph explain backend/internal/task/controlplane.go
codegraph deps backend/internal/task/controlplane.go          # 文件级依赖
codegraph refs backend/internal/task/controlplane.go:463       # 某位置的引用
codegraph callers <symbol-or-file:line>                       # 语义调用者（可能不完整）
codegraph callees <symbol-or-file:line>
```

- **首选 `--mode symbol`**（或 `text`）并带 `--json`；**不要跑无 `mode` 的 hybrid 搜索**（本仓库曾 >3 分钟不返回，必须可取消）。把 JSON `ConvertFrom-Json` 后取 `results[].file / range.start.line / label / kind / score`；`neighbors` 只是启发式，不是证明。
- **codegraph 是入口，不是真相**：native semantic 也会漏边。跨文件 import 要看真实源码（`grep` + `read`）；调用/被调用关系要读到调用点或接口装配点才能写“证实”；写“疑似/推断”并标 ❓。
- `codegraph symbols <name>` 对部分符号返回空，`callers` 也可能因目标解析失败 exit 1；失败就退回 `search --mode symbol` → 读文件 → `refs <file:line>` / grep。**不要因工具失败跳过证据。**
- 代码坐标用相对快照根的路径：`backend/internal/<...>.go:<line>`（可带范围 `:12-34`），行号以快照文件为准。源码快照与 pr10 HEAD 字节相同。
- 允许并提倡用普通文本工具读取（read/grep/Select-String）——快照源码全部可读。一次性看一个大文件时按符号范围分块读，不要只依赖代码图的摘要。

### 2.1 每条 L1/L2 至少回答的“五维静态提取”（圣经 Step 1）

1. **边界条件与纯公式**：上限、TTL、频控阈值、系数、舍入、容差、枚举白名单。
2. **数据含义与状态机**：字段真实语义、合法状态迁移、唯一键、幂等指纹范围。
3. **权限与归属门禁**：Principal 角色、能力上限、授权/校验顺序、脱敏、管理员专属。
4. **定时任务与后台循环**：巡检/清理周期、批大小、租约名与 TTL、退避公式。
5. **失败处理与补偿边界**：超时/失败后的 `refund` vs `uncertain`、防重复扣费、错码、事务边界、哪些失败不回滚。

### 2.2 行为标签（三分法）

在“业务逻辑清单”的条目开头用下列之一：

- `✅ 沿用` — 源码/圣经蒸馏台账/测试明确验证、且没被改判；绿地默认复现，须给证据。
- `🛠️ 改判/退役` — 圣经已拍板要改/删（写新口径与圣经出处），或旧实现的错误（写为何错、新口径）。
- `❓ 待确认` — 旧代码自身矛盾、依赖配置、文档与代码不一致、看不到测试的推断；写明“编码前必须核对什么”。
- `🔁 结构重写` — 行为保留但承载体/接口/并发实现必须换（例如内存锁→DB 租约），可和 ✅/🛠️ 组合写（如 `✅ 沿用 · 🔄 结构重写`）。

> 不确定就写 ❓，**不要把猜测写成事实**；不要因为旧仓没有测试断言就否定行为；区分“源码里确实有这个分支”和“这个分支设计意图是什么”。

## 3. 一级文档（L1）契约 — 域包

**文件**：`L1/<domain>.md`。一个域包一篇（logicalmodel 一篇覆盖 `logicalmodel` + `access/modelaccess`；taskadapters 与 workbench 各自一篇，但可由同一作者写）。建议 180–400 行；要有判断，不是文件清单的复读。

必需结构（标题可用自己的措辞，但内容必须覆盖）：

```markdown
# L1 · <域包名>（<绿地 capability/modules 落点>）

> 映射：... ｜ 旧源码：`backend/internal/...`（N 文件 / M 行）｜ 基线：pr10@1b8377ae5 ｜ 圣经：PR13 docs/...

## 0. 结论卡（5–10 行）
- 它是什么（一句话）；不是什么（防误读边界）
- 最重要的 3–6 条业务不变量 / 最危险的旧病 / 第一优先落地切片

## 1. 业务域与边界（Purpose & boundary）
- 为谁解决什么问题；入口（HTTP/worker/被别的包调用）
- 包内子域/子目录的职责分工（领域语言）

## 2. 业务对象、术语与不变量（Domain model）
- 关键类型/表/枚举的真实含义、合法迁移、唯一键、幂等键、单位（微积分/BPS/字节/秒）
- 不变量与硬阈值（列出数值与证据）

## 3. 文件地图（按角色聚类）
- 用表格/列表按“入口/用例编排/不变量/协议翻译/持久化/投影/兼容桥/纯类型”聚类，覆盖全部本域文件；可链接 L2。
- 点出哪些是门面（facade/interface），哪些是内脏，哪些是旧架构病灶（薄壳/生成/兼容）。

## 4. 主要业务流程（编号步骤，至少 2–4 条）
- 每个流程：触发入口 → 授权/校验 → 编排/状态 → 端口/存储 → 结果与失败
- 用文字或 ASCII/mermaid 小图都行；每步带坐标。
- 必须覆盖该域最重要的正常路径 + 至少一条失败/补偿路径。

## 5. 包与包之间的连接（Connections）
- 入边（谁调用、从哪些域进入、经哪个契约/表）
- 出边（依赖哪些包/端口/表/外部 HTTP/SQL 表）
- 数据所有权与跨界载体（别只写 import：写清业务数据依赖）
- 与其他域的时序关系 / 事件 / 共享状态
- 本节要给“可以画进 02-domain-connection-map 的边”。

## 6. 旧实现的架构病灶（反面教材，逐条有证据）
- 例如：域包过大/god service、facade 暴露内部实现、import 方向倒挂、依赖袋 Host、全局 registry、内存态不可多实例、store 直连别域 repo、协议耦合、fail-open、吞错、字符串魔法值、重复模型、贫民式接口穿透...
- 每条：现象 → 证据 → 为什么危险 → 若不改会怎样。**不是所有旧代码都坏；也要写“旧仓里做对了什么”。**

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）
- 新包/子包/端口/表/契约的形状建议（可画目录树）；一域一表 ownership 的归属
- 哪些业务内核必须保留、哪些必须重写/丢弃（引用三分法条目）
- 接入 `assembly` 的方式（窄注入，不做 Host）；与 `api/contracttest` / 真库测试的最小验收
- 推荐实现顺序（切片）与必须回归的用例清单；不能确定的地方列 ❓

## 8. 开放问题 / 冲突 / legacy-main 对照
- ❓ 列表（要核实的具体行）；圣经 vs 旧码冲突；legacy-main 有/无同语义的差异；证据缺口。
```

写作质量要求：**能回答“为什么需要这个域包、它保什么业务规则、绿色重写时哪些点千万不能丢”**；不能只是把 L2 的标题串起来。每域至少写出 5 条带数字或枚举的硬规则（若有）；不足则注明。

## 4. 二级文档（L2）契约 — 旧源文件

**文件**：`L2/<domain>/<相对旧包路径>.go.md`（`.go.md` 是完整后缀；镜像旧目录层级）。**每个非测试 .go 文件一篇，不得合并多文件到一篇。**

每篇 30–110 行左右（薄文件可 15–30 行，但也必须覆盖下列 6 节）。模板：

```markdown
# `<旧包内相对路径>`

> 域：<domain> · 角色：<一个词/短句> · 迁移判断：<保留并重写 / 收敛合并 / 改判修订 / 明确退役 / 仅作反例> · 代码量：约 N 行

## 1. 角色（承担什么）
2–5 句：这个文件在旧包中的职责、边界、它属于哪一层（入口/编排/策略/端口/适配/持久化/投影/桥/纯类型）。

## 2. 业务逻辑（可验证的事实）
- 逐条列：它做了哪些业务决策/计算/校验/状态迁移；关键数值、枚举、错误、顺序、单位。
- 若其中某规则被圣经改判，写 `🛠️ ...` 并写明圣经出处；不确定写 `❓`。
- 参考行号写在本条末尾或第 6 节。

## 3. 连接（谁用它 / 它用什么）
- 上游：哪个域/文件的哪个符号调用它，或者它是被注入的接口实现。
- 下游：调用的包/端口/表/外部服务；接口契约方向（仅 import 不算业务连接）。
- 跨域边：一句话指出应记入 02 连接图的边（如果有）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 这个文件暴露的旧架构问题（如有）：薄壳、耦合、God 类型、全局状态、重复实现、失败放行、错误吞掉、隐含全局顺序等。
- 若无问题，写明它值得保留的“内核”以及绿地不能照抄的部分（如进程内锁/上下文依赖）。
- 不要泛泛而谈；至少一个具体判断。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/<...>/<子包>/internal` / `capability/.../store` / `surface/http` / 驳回（分类）。写清绿地的哪条规则/纪律相关（如 G1 导出面、G2 import 图、G5 子包纪律）。
- 要保留的语义 / 必须改变的做法 / 最小测试点。
- 若本文件是旧架构特有桥梁（如 runtime_exports、bridge、wire、generated），说明为何在绿地不需要它、旧职责应该并入哪里。

## 6. 证据
- `backend/internal/.../file.go:12-34` — 该范围证明的事实（可多条）。
- 相关调用点/测试：`path:line`。
```

**短写规则**：纯 `doc.go` / 常量 / `errors.go` / 纯类型 wire / 自动聚合的 `runtime_exports.go` 也必须有上述 6 节的内容——可把“业务逻辑”写成一行“无独立业务规则，只有 X”，但仍要写“角色/反思/落点/证据”。**不得出现空文件、占位符、TODO 代替正文**。

### 4.1 文件索引（TSV）

每域产出 `_inventory/<domain>-files.tsv`，UTF-8、Tab 分隔、首行表头：

```tsv
relpath	role	verdict	landing	one_line
```

例：`runtime_model_probe.go` → role=`模型存活探测用例`，verdict=`保留并重写`，landing=`capability/channeladmin/...`，one_line=`探测只读模型可用性，不参与计费；绿地把 probe 延后/隔离`。`verdict` 只取：保留并重写 / 收敛合并 / 改判修订 / 明确退役 / 仅作反例。清单的 `relpath` 必须覆盖 `_inventory/source-files.tsv` 中该域所有行。

## 5. “如果重写”怎么写才算合格（反思框架）

反思不是复述旧代码，也不是喊“解耦”。写之前先问：

1. **删除测试**：删掉这个文件/类型，业务能力会消失，还是只是把复杂度散到别处？（只做转发的薄壳→绿地合并；真不变量→保留并下沉。）
2. **业务 vs 实现**：旧仓哪一段是线上打磨的业务精度（公式、容差、顺序、状态、补偿）必须沿用？哪一段是历史实现（`Host`、全局注册表、`*repository.Repository` 穿透、进程内 map）必须重写成端口/DB/Redis？
3. **边界与所有权**：这条规则该由哪个域拥有？跨域应经 `api`（跨域只能 `→ 对方/api`，G2）、端口由 `assembly` 注入（G3）；不要把业务逻辑写在 `surface/http` 或 `store`。
4. **可测试性**：纯计算应能脱离 DB 在 `<sub>/internal` 测；需要 IO 的经窄端口/真实 SQLite 测。写一个最小断言建议（不是写完整测试）。
5. **圣经检查**：这条结论是否与 `docs/greenfield` 的决策冲突？冲突时不要按旧代码写为“沿用”。

要引用的新仓守则（见 `greenfield/backend/ARCHITECTURE.md` 与 `docs/design/gen2/domain-package-discipline-2026-12-14.md`）：

- 五层骨架：`cmd/server` → `assembly` → `capability/*` / `modules/*` → `foundation/*`；迁移 `migrations/` 是唯一建表源。
- G1 导出面（api ≤40 符号 / ≤12 interface / 禁导出函数；子包根 ≤10 符号 / ≤3 导出方法 / ≤1 interface / 恰一 `New`）；G2 import 图（跨域只准对方 `api`；`capability/` 不 import `modules/`；`foundation/` 只 stdlib+foundation）；G3 `api/deps.go` 只能 assembly/module.go/本包 api 引；G4 无全局状态（禁 init、包级 var 只允许 Err*、禁 sync.Once、禁后置注入、依赖袋 ≤4 个 func 字段）；G5 子包纪律（`internal/` 禁 `database/sql`、`net/http` 等；不变量子包必须有 `<sub>_test.go`；struct 字段禁引兄弟具名类型）；G6 migration ownership；G7 逐包独立 build + race。
- 新包形态：`capability/<domain>/{api,module.go,facade.go,<sub>/<sub>.go,<sub>/internal/,store/,surface/http/}`；`modules/<domain>` 同理。纯公式放 `<sub>/internal`，有 IO 的经 `Deps` / 窄端口，多实例可变态落 DB/Redis。
- 新仓已用 `api.Deps` 窄接口、`assembly` 注入端口；不发明第二套 `Host`/注册表/全局可变态。
- 参考但不代替裁决：`greenfield/docs/design/gen2/domain-package-discipline-2026-12-14.md` 的 R1–R6、S1–S6 与 §4A 细则。

## 6. 别人的边界 / 交叉引用

- 你只写本域文件；发现其他域的问题写进你的 L1“开放问题/连接”，**不要替对方改文档**（可以在最终回报里告诉主控）。
- 跨域连接是双向的：从你的 L1 第 5 节写清“我方调用谁 / 谁调用我方 / 共享的表”。主控会用这些汇到 `02-domain-connection-map.md`。
- 文档内提及文件用 Markdown 相对链接；提及源码证据用代码坐标（不是超链接到本机绝对路径）。引用圣经用 `PR13 docs/greenfield/04-slice2-w1bc-spec.md §...` 或 `PR13 docs/distilled/02-task-generation-models.md:...`。
- **重要**：不要创建其他不在本域范围的文档/enrich 圣经/改 README/改 00/01/02/03；主控负责这些。若你认为模板缺东西，在回报里说。

## 7. 验收（每域完成时自检）

```powershell
$d='F:\bashart\docs\legacy-s1-2'
# 1) 每个范围文件都有且只有一个 L2 文档
$rows = Import-Csv "$d\_inventory\source-files.tsv" -Delimiter "`t" | Where-Object domain -eq '<domain>'
$rows | ForEach-Object { $p = Join-Path "$d\L2" (($_.domain + '/' + $_.relpath) -replace '/', '\') + '.md'; if(-not (Test-Path -LiteralPath $p)){ "MISSING $p" } }
# 2) 无空文档
Get-ChildItem "$d\L2\<domain>" -Recurse -Filter '*.md' | Where-Object {$_.Length -lt 300} | Select-Object FullName,Length
# 3) L1 存在且含关键节
Select-String -LiteralPath "$d\L1\<domain>.md" -Pattern '业务|连接|反思|绿地|证据'
# 4) 未改动只读仓：三处 git status 应干净
git -C F:\bashart\legacy-main status --short
git -C D:\DevProjects\pr10-agent-sdk-v2 status --short
git -C D:\DevProjects\bashArt-greenfield status --short
```

- 每个域 `_inventory/<domain>-files.tsv` 必须存在，行数 = 该域文件数 + 1（表头），`relpath` 集合 = `source-files.tsv` 该域集合。
- 不要运行 `go test`/`go build` 等（此轮不改代码，也不必编译旧仓）；仅文档。
- 完成后向主控回报：文件数、L1 路径、3–6 条最关键的“旧业务必须保留”结论及坐标、3–5 条“旧架构反例”、❓冲突/证据缺口、任何工具或范围异常。
