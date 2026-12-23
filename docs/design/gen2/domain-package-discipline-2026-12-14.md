# 域包与子包纪律：旧实现的错误形态与新实现的目标

> **本文性质**：本文只描述**重写后的目标实现**（greenfield 重写，不是重构）。文中出现的**所有文件路径与行号都是「旧实现证据」**，只用于说明“错在哪、为什么这种错会被结构允许”，**既不是新目录，也不是迁移清单**；与本文冲突的旧代码事实一律按“旧”被否决，不回灌进新实现。

> **标记约定**：`【旧·病灶】` = 旧实现里的错误形态（尽量附文件 + 行号证据）；`【新·目标】` = 重写后应当如何（规则 / 目录 / 接口形态）。规则统一按「旧·病灶 → 新·目标 → 检查」三段排列，扫标题即可分清「这是旧实现的错」还是「这是新实现该做的」。
>
> **时态分隔约定**：**凡同一节内同时出现旧证据与目标，必须用独立小标题（如 `#### 9.1.1 【旧·病灶】…`）或列名/时态说明（如“本表第 2–3 列=目标，第 4 列=旧证据”）分隔时态**；两类内容不得在同一段里并列陈述。

> **文档关系**：① 旧实现的现状与包角色以 `docs/design/architecture-current-state-2026-12-11.md` 为准；② canvas 的目标设计以 `canvas2/` 为准；③ 本文件是**跨域包与包内子包的两级纪律 + 边界判定台账**，只读引用上述两者，不覆盖它们的结论。
>
> **导出预算口径（2026-12-16 统一；2026-12-22 按实现口径拆分，与根 `AGENTS.md §2.1`、`backend/ARCHITECTURE.md` 一致）**：导出面的**种类白名单分两张清单**——**对所有域一致生效**：`api/` 只导出接口/DTO/常量/错误分类（ORM 不外泄）、不变量子包必须存在唯一门面文件、域根 `facade.go` 零分支零状态、目录黑名单、声明单一真源、禁 init/后置注入；**capability 专属（`modules/` 放行）**：`api/` 禁导出函数、门面外禁导出、一条能力轴一个 New / 恰好一个 `New(deps)`、门面零兄弟 import、`api/deps.go` 端口仅组合根引用（放行证据 `backend/scripts/arch/g1_export_surface.go:89` / `:127` / `:145`、`g4_no_global_state.go:50`、`g3_deps_refs.go:53`、`g5_subpackage_discipline.go:214`）；`40/12/10/3/1` 这类**数量只是观测阈值（advisory / 评审触发线），超线只 `arch: observe`、评审需解释"几条不变量/几条能力轴"，不再是能力包的准入硬门、不判红**（§3 R1、§4A.12、§10 的"符号表只作报告"均按此口径）。"第二个导出 interface 通常意味着它既当需求方又当提供方"是 §2.1 的显式举例（性质解释 + "通常意味着"），不是 `≤1 interface` 硬门。

> **路径口径**：本文所有路径均相对 `backend/` 目录，且**一律不写 `internal/` 前缀**。**目标骨架**（重写后）只有五类顶层：`cmd/`、`assembly/`、`modules/`（域包）、`capability/`（能力包）、`foundation/`（纯类型/协议），外加 `migrations/`；**旧实现证据**按包相对路径书写（如 `task/controlplane.go:113`、`handler/routes.go:44`、`cmd/server/bootstrap/host_0.go:234`），仅用于定位旧代码。

> 骨架总览（仅目标，不含旧目录）：
>
> ```text
> backend/
> ├── cmd/server/main.go
> ├── assembly/<feature>.go            # 一用例一文件，私有 deps
> ├── modules/<域>/                     # 域包（business_domain）
> ├── capability/<包>/                  # 能力包（含 tools、skills、eventbus）
> ├── foundation/<包>/                  # 纯类型/协议（含 toolapi）
> └── migrations/
> ```

## 0. 一句话

依赖并集膨胀不是“人不自律”，而是**旧结构允许**：只要存在一个“能装下任何依赖”的对象，它就会在半年内被填满。所以新实现的纪律不能是提醒，必须是**编译期 + 静态检查能不能做**的问题。本文把“能不能”拆成两级同一套判据。

### 0.1 术语表（读前先对齐）

| 术语 | 一句话定义 | 常见用错的样子 |
| --- | --- | --- |
| **域包** | 一组“总是要一起改、且只由一处拥有写入权”的业务能力；对外只承诺 `api/` | 按技术层（handler/service/repository）切包 |
| **子包** | 域包内部的组织单元，只对同域兄弟暴露**一条不变量的操作集**（按能力轴归类，不按方法数判）；只有两种：**不变量子包**（域根平铺）与**适配面子包**（`surface/<消费者>/`） | 一个子包扛两个能力、或子包之间直接互相调实现 |
| **门面** | 对外/对内的唯一入口；域包是 `api/`，子包是 `<sub>.go` 或 `facade.go` | 门面里写业务逻辑、做便利方法 |
| **`api/` 契约面** | 只导出接口 + DTO 值类型 + 常量 + 错误分类的导出包 | 把实体、GORM model、repository 当契约导出 |
| **契约边** | A 只 import B 的 `api/` | A import B 的 `internal/` |
| **注入边** | 装配层把 B 的实现适配成 A 声明的接口，作为构造参数交给 A | 为了让 A 用 B，把 B 的具名对象塞进 A 字段 |
| **实现边** | A 直接 import B 的实现或用 B 的具体类型；**只允许在三个适配落点：`assembly/`、`surface/`、`store/`** | 业务代码里出现 `B.New()` / `*B.Module` |
| **surface（适配面）** | 按“谁在消费”切的子包：`surface/http/`、`surface/agent/`（`tools/` 单步原语适配、`command/` 其上的批量组合编排）；它不是业务语义 | 把业务规则写进 `surface/`，或按技术层切成 `domain/application/adapters/` |
| **store（持久适配）** | 单独一层的持久实现（`store/` + `internal/`），行级中性、只收值与字符串路径 | 把 `store/` 当第四种业务子包，或让业务子包直接 SQL |
| **契约测试（conformance）** | `api/contracttest/Run(t, New)`：只测契约、消费者侧跑、内部改动不用改它 | 用内部测试冒充契约测试 |
| **blast radius** | 改一处时被牵动的"别人的文件数"，是隔离度的**观测度量**；判据是"门面窄、无穿透读耦合"，命中文件数只是证据 | 用“耦合度高”当免责理由 |
| **单轴扩展点** | 可变性只有一根轴（如“上游怎么说话”），一个端口 + N 个已存在的实现 | 多轴并立、运行时动态注册 |
| **台账** | 一张只负责“记账”的表（幂等键、提案版本、审批/撤销窗口），不承担执行 | 把编排逻辑塞进台账，让它兼做控制面 |
| **handler 侧投影/组合** | handler 把多个窄端口拼成一个对外 wire 合同，**不为此新增域包**（原“BFF 组合”的说法改用本词） | 为对外 API 单独养一个“平台域” |
| **装配（assembly）** | 唯一允许“认识全世界”的地方，按用例切文件 | 一个 `Host` 结构体按字段填满所有依赖 |
| **值域子包** | 只拥有类型、枚举与纯函数、零端口的子包（canvas2 的 `node`） | 把共享值对象扔进 `internal/shared` |

## 1. 【旧·病灶】旧实现为什么会必然长出 Host

三处实证，全部取自**旧实现**（行号为 2026-12-14 旧代码基线）。它们不是三个孤立失误，而是同一个结构的三次显形：

| 位置 | 形态 | 规模 |
| --- | --- | --- |
| `cmd/server/bootstrap/host_0.go:234-365` | 结构体字段表（嵌入 + 具名字段 + 函数字段） | 58 个嵌入 `*XxxRuntime` + 约 65 个具名/函数字段，其中 **15 个 `…ForStore func(*repository.Repository)`**（240-337），外加私有 `repo` / `dataDir` / `platform` |
| `canvas/host.go:14-27` | 接口，但一次性打包多种外部能力 | **12 个方法**：加密/解密、资源流、按 range 交付、存储锁、`StructuredQuota`、`CanvasQuotaCheck`、`StructuredReplacementQuota`、删资产、清资产、活动记账、`CanvasCommands() *commands.Service` |
| `ark/service.go:213` | func 字段表（能力内） | **22 个 func 字段**，填充点在 `cmd/server/bootstrap/ark_runtime.go:56`；同形态的还有 `provider/text/runner.go:14` 的 `text.Host`（14 个 func 字段，填充点 `host_1.go:160`） |

生成公式（三处完全同形）——**旧结构为什么必然长出它**：

```
一张无边界的依赖表（struct 字段 / 接口方法 / func 字段）
  + 没有方法集或字段数上限
  + 组合根逐字段手工填充
  + 每次只加“一个很小的东西”，且每次都合理
= 半年后的一张依赖并集表 = god struct
```

关键点：**每一步都是合理决策**。要防的不是“有人乱加”，而是“加一个字段永远没有阻力”。纪律的唯一目标就是**给“加”这件事装上阻力**——让它在编译期或脚本里失败。

`canvas.Host` 更值得看，因为它是**被逼出来的**：域包不许 import `assets` / `repository` / `commands`，于是域包需要又拿不到的外部能力全被打进同一张接口。它最后连签名都漏了 ORM：`CanvasQuotaCheck(userID) (func(*repository.Repository, bool, int64) error, error)` —— **`repository.Repository` 直接出现在域包接口的返回类型里**。这不是疏忽，是“一张表必须装下所有能力”的直接后果。

## 2. 【新·目标】两级同一纪律（对照表）

| 判据 | 域包级（R） | 子包级（S） |
| --- | --- | --- |
| **导出面** | 唯一出口 `api/`：接口 + DTO 值类型 + 常量 + 错误分类，别的一律不导出（R1） | 唯一门面 `xxx.go`：构造函数 + 本不变量的操作集（S1） |
| **消费面** | 需要外部能力 → 自己在 `api/deps.go` 声明端口（R2） | 兄弟能力先分流（§4A.5）：纯值 / 纯函数 / 不需 fake → **门面边**直接 import 兄弟门面；需 fake / 有 IO / 有状态 → 自己 `Deps` 声明一条能力轴的窄接口（**端口边**，S1） |
| **注入方式** | `assembly` 适配后注入，业务代码永不 import 组合根（R2/R3） | 端口边只经 `New(Deps)` 注入；门面边只在 `internal/` 函数内临时 import 兄弟门面；两者都禁止持有兄弟 `*Module` / 具名实例字段（S5） |
| **物理隔离手段** | 跨域 import 只允许指向对方 `api/`；能单独 `go build`（R4） | `<sub>/internal/**` 由 Go 编译器隔离：兄弟包 import 直接编译失败（S2） |
| **共享东西的归口** | 只发**快照/事件 DTO**，禁 `repository.Repository` 与共享 ORM model 当域间载体（R3） | 禁建 `internal/shared`、`common`、`pkg`、`utils`；值对象归 `node`，出域形状归 `api/dto` 别名（S3） |
| **聚合出口** | `api/` 只是别名 + 类型，不含逻辑 | `facade.go` 只许别名 / 聚合嵌入 / 常量 / 单行转发（S4） |
| **薄厚：编排 vs 实现** | 只做语义映射与编排，通用能力全部消费（§3.7）；域内出现“某个能力的实现，或它自己那笔钱怎么算”即越界 | 子包只做它那条不变量的实现，同样不复制兄弟能力与通用能力；跨子包的组合顺序由域内编排声明，不由子包互相调用 |
| **契约测试** | `api/contracttest/Run(t, New)`，消费者侧跑（R5） | 子包单测用 fake `Deps`；DAG 关键子包另加表驱动不变量测试（S6） |
| **blast radius** | 改一个域内部，其他域只应牵动 `api` 变更 | 改一个子包，同域其他子包不应命中（S6）；命中文件数是观测度量，判据是"门面窄、无穿透读耦合" |
| **守卫** | 导出面种类白名单（硬判）、跨域 import 图、单包可构建、deps 引用限制；导出数量只 `arch: observe` | import 矩阵、内脏不可达、门面无逻辑、blast radius = 0 |
| **违规的后果** | 编译失败或 CI 红，不许 baseline 豁免 | 编译失败或 CI 红，不许 baseline 豁免 |

**为什么这张表让重构不出门**：每一行都把“别人能不能碰到我内部”变成一个机器判据。内部怎么搬、怎么拆、怎么换实现，只要出口名不变，外部就编译通过——重构的成本被限制在包内，而不是扩散到调用方。

## 3. 【新·目标】域包级：R1–R6

（R1–R6 即 §3.1–§3.6 的六条检查；§3.7 是随之而来的“薄厚原则”——域包该多薄、能力包该多厚。）

每条统一三小段：**【旧·病灶】→【新·目标】→ 检查**；旧项目没有对应约束时，直接写“旧项目无此约束”。

**R1 导出面白名单。**
*【旧·病灶】*：旧域包把实现类型直接导出——`canvas/host.go:14-27` 的 `CanvasQuotaCheck` 签名里就带着 `func(*repository.Repository, bool, int64) error`；`creationplatform/store/creation_store.go` 与 `application/` 摆在域根，谁都能 import。
*【新·目标】*：每个域包唯一出口是 `api/`，只导出 ①接口 ②DTO 值类型 ③常量 ④错误分类。禁止导出实体、GORM model、repository、内部 struct、跨包可变全局、装配细节。包外可见的名字只有这四类，导出即承诺；搬文件、换实现、拆内部包都不改这些名字 → 调用方零改动。
*检查*：AST 扫 `api/` 顶层导出，**种类白名单硬判**；计数（40/12 等）只作 `arch: observe` 观测、不作闸门——此口径对所有域（能力包与业务域）一致（`go doc -all ./modules/<域>/api` 亦可）。

**R2 消费面：自己声明端口。**
*【旧·病灶】*：旧实现的依赖是“对端暴露的整包能力集合”，于是组合根只能逐字段填满——`cmd/server/bootstrap/host_0.go:234-365`：58 个嵌入 `*XxxRuntime` + 约 65 个具名/函数字段，其中 15 个 `…ForStore func(*repository.Repository)`。
*【新·目标】*：需要外部能力时在 `api/deps.go` 声明接口（一条能力轴一个接口：方法共享同一不变量、同一失败语义与同一类消费者需求），由顶层 `assembly/` 或对端 `surface/` 提供实现；禁止 import 别的域实现、禁止直读对方表/model。依赖是**需求方声明的清单**，不是对端暴露的能力集合；对端换实现、换内部结构都不影响需求方。夹带第二条能力轴或单一消费者的私有语义 → 拆成两个端口。
*检查*：`api/deps.go` 里的接口只允许 `assembly/` 引用；其他域引用即失败。

**R3 共享数据只发 DTO，禁 repository / ORM model。**
*【旧·病灶】*：`repository.Repository` 成了域间载体——`host_0.go:240-337` 那 15 个 `…ForStore` 就是“所有表的 schema 都变成跨域公开 API”的物证。
*【新·目标】*：所有权域单一持有写路径；对外只给只读快照 DTO 或事件 DTO。禁止把 `repository.Repository`、`*gorm.DB`、共享 ORM model 当域间载体。一旦 repo 成为域间参数，可分离性归零。
*检查*：AST 查域包签名里出现 `repository.` / `gorm.` 类型；`api/` 导出类型不得含 ORM tag。

**R4 物理可分离性（验收判据）。**
*【旧·病灶】*：旧实现没有这条判据，于是域包之间随便穿——`creationplatform/store/creation_store.go:10-19` 一个 store 同时 import `task` / `generation` / `logicalmodel` / `provider` / `platform`，`application/application.go:13` 再加一层。
*【新·目标】*：每个域包单独 `go build`、单独 `go test`；理想状态能加 `go.mod` + `replace` 抽成独立 module。**一旦必须 import 另一个域的实现，就是切分错误，不是“耦合度高”。**
*检查*：CI matrix 逐域 `go build ./modules/<x>/...`（不混跑 `./...`）。

**R5 契约测试（conformance）。**
*【旧·病灶】*：旧项目无此约束——没有 `contracttest`，契约变更只能靠消费方测试被动暴露。
*【新·目标】*：位置固定在 `modules/<域>/api/contracttest/`，导出 `Run(t, New)`；消费者在自己单测里调用。只依赖 `api/` 的接口与 DTO，不碰实现。内部实现改动不得要求消费者改测试 → 测试本身成为“出口没有变”的证据。
*检查*：contracttest 目录存在且在消费方单测里被调用；覆盖率按“接口方法数”算，不按行数。

**R6 迁移与表所有权。**
*【旧·病灶】*：同一条不变量两张表——`platform_submissions`（`model/models_creation_platform.go:7-26`）与 `task_idempotency`（`model/models_task.go:140`）各记一份幂等；表随包漂，谁都能建。
*【新·目标】*：schema 归所有权域；别的域不建它的表、不写它的列；迁移按域前缀集中，跨域不建外键，改走 DTO 与事件。表所有权是 R3 的物理落点——没有“共享表”就没有“共享 repository”。
*检查*：迁移文件名前缀 ↔ 域包的映射检查；跨域 FK 出现即失败。

### 3.7 【新·目标】业务域薄、能力包厚——优先消费，不自造

**口径（先把两件事分清）**：

- **能力包**：提供**泛化的单次能力**，以及**这次能力自己的**单价、计价、扣减、退款边界与账本落账。能力包不关心“业务上为什么要跑它”。
- **业务包（域包）**：只保留**编排**——把哪几次能力、按什么顺序、什么条件下组合成一次业务操作；以及领域语义映射（业务对象 → 能力入参）、失败处理与补偿顺序。

**一句话原则**：域包只做“**领域语义 + 编排**”。凡属通用能力（鉴权、计费、资产、任务、生成、事件、审计、模型目录、幂等、游标、帧编码、价格计算、媒体探测、资源 URL）一律消费能力包的 `api`，**域内不得实现第二份**——包括**不得替某个能力重算它那笔钱**。

**一句话判据**：业务包里出现“**某个能力的实现，或它自己那笔钱怎么算**”，就是越界；出现“**A 之后才能 B、C 失败要退 A**”这类顺序与补偿，就是本分。

**这也是“域包未必要保留 canvas1 原有逻辑”的直接结论**：canvas 里那些“顺手写一遍”的通用能力（计价、资源 URL、幂等键、模型能力判断）不是画布语义，它们属于能力包；域包越薄，能独立构建与独立演进的部分越多，Host 越没有生长空间。

#### 3.7.1 三条机械判据

1. **“第二个域也需要它吗？”** 这条规则/算法如果第二个域也需要 → 它不属于本域，回能力包。
2. **“域内出现下面任一动作 → 立即违规”**：自己算钱（重算某个能力的单价、折扣、总价，或自己落账）、自己判权限（含 owner/tenant 归属）、自己拼资源 URL、自己做幂等键、自己推模型能力。
3. **“`api/deps.go` 里有没有同义接口？”** 若声明的端口与某个能力包 `api` 已提供的接口同义 → 要么**别名到它**，要么**删掉**；不允许两份等价契约并行。

#### 3.7.2 能力包族 × 典型消费方 × 域内禁止自造的类似物

| 能力包（族） | 提供的标准能力 | 典型消费方 | 域内常见的自造形态（反面对照） |
| --- | --- | --- | --- |
| `authz` | 判权限、owner / tenant 归属、target 授权（fail-closed） | canvas / drama / shortplay / ecommerce / workbench | `if user.Role == "admin"`；从请求正文、metadata 或持久化记录反推 owner；自己拼 `OwnerScope` |
| `billing` | 计价规则与唯一账本写（`Quote` / `Charge` / `Refund`） | drama（计价预告）、shortplay、workbench | 域内 `price := tokens * unitPrice`；自己开账本表；自己划退款边界 |
| `assets` + `storage` | 资源 URL 签发、媒体元数据（尺寸/时长/类型）、版本钉住、按 scope（`canvasId` / project / `userId` 等）查询归属（scope 语义由调用处编排） | canvas / shortplay / drama / ecommerce / workbench | 自己拼 `https://…/files/…`；自己探测图片尺寸或视频时长；自己缓存签名 URL；自己写 asset 表 |
| `task` | 幂等键、租约、状态机、重试 / 取消、结果路由 | canvas / drama / shortplay / ecommerce / workbench | 自己的 `op_id` 表；自己的 `lease_id` 心跳；自己的重试计数；自己的 cancel 标记 |
| `generation` | 提交冻结（依据 `logicalmodel` 能力规格）、执行与上游调用；比 canvas 更底层，不与 canvas 直连 | task / worker / drama / shortplay / ecommerce / workbench（经 task 提交） | 自己判“这个模型支不支持 image”；自己冻结请求快照；自己直连 provider |
| `eventbus` | 事件发布 / 订阅、`Event{OwnerScope,Stream,Sequence,Payload}`、游标 | canvas / drama / shortplay / handler 侧 | 自己手搓 SSE 帧；自己维护 `Last-Event-ID` 游标；开一张通知表当总线 |
| `audit` | 审计追加（谁、做什么、结果、耗时） | workbench（`AdminGate`）、admin 面、`platform` 拆出的审计 | 用 `log.Printf` 当审计；自己开 `admin_logs` 表 |
| `logicalmodel` + `provider` | 模型目录、模型能力规格与默认值、渠道清单、协议 adapter 注册表（**模型内容唯一来源**） | generation / task / drama / canvas（选模型） | 自己维护“模型 ID → 渠道 / 价格 / 能力”映射表；自己写第二份渠道清单 |
| `policysettings` | 策略与限额快照（`Get` / `Set` / `Snapshot`） | `platform` 拆出的 policy、channeladmin、各域限额判断 | 自己读 `os.Getenv` 判限额；自己开 `feature_flags` 表 |
| `skills` + `tools` | skill 目录、工具契约与调用、catalog 制品 | agent / 各域 `surface/agent/tools` | 域内自建第二份工具清单；自己按字符串路由工具 |

> **时态说明**：本表**第 2–3 列是目标**（能力包该提供什么、谁该消费），**第 4 列是旧证据**（旧实现里常见的自造形态，作为反面清单）。
> **对齐裁决（2026-12-17）**：消费端优先对齐能力包公开契约（能力包是供多个消费包共同使用的高层基座）；能力不足扩展能力包自己的 `api/` 合同与实现；`assets` 等能力包业务 DTO 留在能力包 `api/`，**不下沉 `foundation/`**；`generation` 不与 canvas 直接相连（canvas 只经 `task` 提交生成任务，`generation` 更底层）。详见 `consumer-capability-alignment-2026-12-17.md`。

用法：写完一个域的新方法，先扫这张表的最后两列——命中任一行就是“第二份实现”，改成 `api/deps.go` 声明端口 + `assembly/` 注入。

#### 3.7.3 重写不复刻 canvas1（明确授权）

- **canvas 只保留 README 已定的首批节点与三个门面（`Read` / `Write` / `Subscribe`）**；`previs` / `director`、行表节点、`agentadapter` 暴露层、`materializer` / `mediaversions` **一律不做**。
- 通用能力**先抽进能力包**，再让 `modules/canvas` 只剩画布语义；顺序反了就会把“第二个实现”一起搬进新仓库。
- **菜单式迁移禁令**：不得因为“canvas1 里有”就默认保留；每一项都要能回答“它属于本域哪条不变量”，答不上就是能力包该收的东西。

#### 3.7.4 域包厚度上限判据

域包代码量应当与其**独特不变量**数量成正比。凡体积来自“通用能力的第二份实现”，即为债：它既不是语义，又把 R1–R6 的可分离性重新绑回外部世界。检查手段：`api/` 方法数 ↔ 域内子包数 ↔ 行数三者对不上时，先查“是不是又写了一遍能力包”——三条数字只是触发排查的观测线索，闸门判据是“体积是否来自通用能力的第二份实现”。

#### 3.7.5 判例：一次业务操作 = 能力 A + 能力 B + 能力 C

> 一次业务操作 = 能力 A + 能力 B + 能力 C。
>
> - **留在业务包**：`A → B → C` 的选择、顺序、并发、前置条件、失败处理与补偿（“C 失败则退 B 与 A”）、业务对象到 A/B/C 入参的映射。
> - **留在能力包**：A 自己怎么算钱、B 自己怎么扣配额、C 自己怎么退款，以及三者各自的账本落账；A/B/C 的实现与泛化规则。
> - **禁止**：业务包自己算总价（总价只能是 `a.Quote() + b.Quote() + c.Quote()` 的**汇总**，不是重算）；自己开账本表；自己实现任一能力的规则；把 A/B/C 的实现复制进来。
> - **跨包一致性边界**：业务包不得把 A/B/C 放进同一个 DB 事务（那要求共享库句柄，正是 R3 禁止的）；跨能力一致性只能靠**补偿 + 幂等键**，补偿顺序由业务包声明，重试与终态由 `task` 负责。

**两条负面信号（命中即查是否越界）**：

1. 域内 `api/deps.go` 出现 `QuoteItem` / `PriceTable` 这类“计价中间层”→ 大概率在自造计价。**唯一例外**：它只是 `billing.api` 已有类型的**别名**（`type QuoteItem = billing.QuoteItem`），此时合法且应写明“别名，不新增语义”。
2. 域的 `api/` 方法签名里出现“金额、单价、折扣、余额”字段 → 计价越界。**金额只能作为能力包返回的值被转手**：域签名可以“返回 `billing.Quote` 的结果”，不能“计算出一个金额”。

**一句话记法**：**顺序与补偿是本分，单价与账本是越界**；把“组合”留给域包，把“这一次多少钱、怎么扣、怎么退”留给能力包。

> 补充（2026-12-14）：**门面 / 通用能力准入判据（可检查）**。一个抽象（能力包、公共门面、导出 interface / DTO）要进入通用层，必须命中下表至少一条准入项；不命中任何准入项、或只服务单一消费者并夹带它的私有语义，一律拒绝。**判据是性质，不是调用方个数**——"已存在多个真实消费方"只是该性质的可检查证据，不是门槛数字。
>
> | 准入项 | 可检查证据 | 结果 |
> | --- | --- | --- |
> | 真实复用且无私有语义 | 当前代码中已有多个不同域 / 子包实际调用，且抽象不携带任一消费方的私有字段或分支（"将来可能"不算） | 准入 |
> | 固有不变式 | 该能力自有、必须单点守护的不变量（幂等键唯一 / 账本单写 / 游标单调） | 准入 |
> | 跨域同构协议 | 同一协议被多个域以相同形状消费（`Envelope` / 帧 / `Event{...}`）——同构本身就是判据 | 准入 |
>
> **拒绝项（命中任一即打回）**：① 不命中任何准入项 → 留在消费者域内；② "先加个门面，以后可能有人用"的预留式抽象；③ **只增不删的抽象**——每次只新增门面 / interface / DTO、从不合并或删除旧门面，导致 `+1` 门面永久滞留。检查：新增门面 / interface / DTO 必须在评审中回答"删掉或合并了哪一个"或"命中哪条准入项"，答不上即拒绝。

## 4. 【新·目标】子包级：S1–S6

> **本章给原则，§4A 给可执行细则**：S1–S6 回答“子包该多窄”，§4A（13 项 + 2 模板）回答“窄到多少、签名长什么样、用什么 AST 检查”。**两者冲突时以 §4A 的具体形态为准。**

### 4.1 【新·目标】域根只允许三类条目（先把形状定死）

域包内部**不再分 `domain/` / `application/` / `adapters/` 三层**，采用 canvas2 已验证的**平铺子包**口径。域根只允许三类条目：

1. **`api/`——契约面**：`contract.go`（接口）/ `deps.go`（自声明端口）/ `dto.go`（值类型）/ `errors.go`（错误分类）/ `contracttest/`（`Run(t, New)`）。
2. **门面与装配**：`facade.go`（只许别名 / 常量 / 单行转发，S4）、`module.go`（`New(deps) (*Module, error)`，域的**唯一**构造函数）。
3. **子包，且只有两种**：
   - **不变量子包**：平铺在域根，名字 = 它拥有的那条不变量（`node` / `slot` / `refs` / `view` / `write` / `read` / `edge` / `submission` …）。每个子包 = `<sub>.go`（构造 + 本不变量的操作集门面）+ `internal/`（一切内脏，含实体与用例）。
   - **适配面子包**：集中在 `surface/<消费者>/`，一个消费者一个目录——`surface/http/`、`surface/agent/{tools,command}/`。持久适配**单独一层** `store/`（带自己的 `internal/`），不当作 `adapters/` 的一种。

4. **域根禁止出现** `domain/`、`application/`、`adapters/`、`ports/`、`shared/`、`common/`、`pkg/`、`utils/`。分层（实体 / 用例）只允许出现在**子包内部的 `internal/`**，不占域级目录。

**理由一句话**：域级三层会把每个业务动作拉成 `domain/ → application/ → adapters/` 四份平行代码，正是 §2 否掉的“按技术层切包”；平铺子包按**不变量**切，canvas2 已经跑通。

```text
modules/<域>/
├── api/                      # contract.go / deps.go / dto.go / errors.go / contracttest/
├── facade.go                 # 只许别名 / 常量 / 单行转发（S4）
├── module.go                 # New(deps) (*Module, error) —— 域的唯一构造函数
├── node/                     # 不变量子包（平铺，名字 = 不变量）
│   ├── node.go               # 构造 + 本不变量的操作集
│   └── internal/…            # 实体、用例、算法全在这里
├── slot/  refs/  view/  write/  read/  edge/  submission/ …
├── store/                    # 持久适配（单独一层，不属于 adapters/）
│   ├── store.go
│   └── internal/…
└── surface/                  # 适配面子包：一消费者一目录
    ├── http/
    └── agent/
        ├── tools/            # 工具通道：单步原语适配（§6.4）
        └── command/          # 命令组合层：建立在 agent 面之上，产出普通 op（§9.4）
```

**判据**：域根新增一个目录时，先回答“它是不变量子包、`store`、还是 `surface/<消费者>`？”三者都不是 → 它不配占域级目录。

**S1 门面只守一条能力轴。**
*【旧·病灶】*：旧实现把"一个接口 = 一份能力清单"，接口就被当成能力并集的容器——`canvas/host.go:14-27` 一个接口 12 个方法，横跨加密、资源交付、配额、资产、记账、反向构造 `commands.Service`；`canvascommand/facade` 的 3 个方法是碰巧长成这样，不是约束。
*【新·目标】*：每个子包一个 `<sub>.go`（或 `api` 内部同义文件）暴露"构造函数 + 本不变量的操作集"。判据是**能力轴**：方法是否共享同一条不变量、同一种失败语义、同一类消费者需求。出现第二条轴、第二种失败语义、第二个 fake 需求，或导出 interface 变成双向（既当需求方又当提供方）→ 拆子包，或把多余方法降为内部实现。方法个数本身不构成违规。
*检查*：AST 按"导出方法与 interface 是否同轴、是否双向、是否出现第二个构造函数"判定；导出符号数只输出报告供评审看趋势，不作失败条件。

**S2 内脏放 `<sub>/internal/**`，由编译器隔离。**
*【旧·病灶】*：旧包把实现摊在域根（`creationplatform/application`、`creationplatform/store`、`creationplatform/model` 平级可见），兄弟包互读，没有编译器隔离。
*【新·目标】*：子包内部包一律放 `modules/canvas/view/internal/…`；Go 规则是“以 `internal` 的父目录为根”，所以只有 `modules/canvas/view/**` 能 import 它，兄弟包 `modules/canvas/write` import 直接编译失败。内脏物理不可达，不需要守卫“记得检查”。
*检查*：编译期本身就是检查；另加 AST 补一条“签名里不出现兄弟 `internal` 类型”。

**S3 禁建 `internal/shared` / `common` / `pkg` / `utils`。**
*【旧·病灶】*：旧的“共享”就是共享 ORM model 与 `repository.Repository`（`host_0.go:240-337` 的 15 个 `…ForStore`），等于用“一张表”代替“一个值对象”。
*【新·目标】*：共享值对象只有两个归口：带画布/业务语义的值 → 值域子包（canvas2 是 `node`）；要出域的形状 → 由拥有它的子包声明 + `api/dto` 别名。
判据：**“有领域语义吗？”有 → 值域子包；“要出域吗？”要 → `api/dto` 别名；两个都不是 → 它只能是某子包的 `internal`，不许共享。**
*检查*：目录名黑名单（大小写与变体一并匹配）。

**S4 `facade.go` 只许别名 / 聚合嵌入 / 常量 / 单行转发。**
*【旧·病灶】*：旧实现的聚合出口与业务逻辑混在一起——`workbench/service.go` 568 行既当门面又跑业务；只有 `internal/service`（全包别名）这一处长对。
*【新·目标】*：与旧项目“`service` 全包只允许别名”同口径：不出现 `if`/`switch`/循环，不持可变状态，不做生命周期与缓存。一个零判断的聚合出口，没有“顺手加便捷方法”的坡道；它的存在只为“消费方认识的名字”，不为新增语义。
*检查*：AST 白名单，出现分支语句或字段声明即失败。

**S5 依赖只经 `New(Deps)` 注入。**
*【旧·病灶】*：旧构造函数直接收具名依赖与库句柄——`workbench/service.go:37`：`New(repo *repository.Repository, admin AdminGate, access ResourceAccessIssuer, features FeatureGate)`。
*【新·目标】*：`Deps` 是该子包自己声明的一组窄接口（一条能力轴一个，写在自己的公开面）。禁止 import 兄弟实现、禁止把 `*view.Assembler` / `*Module` / `*Kernel` 存进字段。需要“读一个节点视图”就声明 `CurrentOutput func(nodeID string) (Media, bool)`，由装配适配——**需求是接口，不是对象**。
*检查*：AST 查子包 struct 字段类型里出现兄弟包具名类型。

**S6 blast radius = 0 + 测试缝合点。**
*【旧·病灶】*：旧项目无此约束——改一个子包会红到同域其他包；`canvascommand` 的 13 处消费面全在 `canvas/**`，正是这种穿层形状的物证。
*【新·目标】*：改一个子包，同域其他子包的文件命中数必须为 0（共享 DTO 变更需显式标注）。测试落在三个位置：子包单测（fake `Deps`，无 DB/HTTP）、纯函数表驱动（如引用归一）、根门面 conformance。这是“门面真的窄”的唯一客观证据。
*检查*：`git diff --name-only` 前缀映射到子包，PR 上跑。

### 4.2 【新·目标】DAG 与禁止边（模板）

用 canvas2 已定的形状当模板（详见 `canvas2/01-module-map.md` §2 与本文 §8）：

```
允许（import 边）：
  view → node, store        slot → node           refs → node, slot
  edge → node, slot         submission → node, view, refs
  write → node, slot, store read → view, submission, edge, store(仅 history)
  facade.go → 各子包（仅别名）

禁止：
  view → write / submission / read          读面不许反向拉写核
  submission → write                        提交视图不触发写
  node → 任何同域子包                       值域一依赖别人就是包内 Host 的种子
  store → 业务子包，也不 → node             行级中性：路径只是字符串
  refs → edge / view / write                一处归一，不许“再读一遍 edge 兜底”
  任意子包 → facade.go；任意子包 → 兄弟 internal；任意子包 → api 内部实现
```

> **这张图是“门面边”的允许清单，不是全部同域消费**。白名单内的边 = 允许在 `internal/` 函数内直接 import 兄弟门面（§4A.5 门面边，只触及它的不变量操作、不存字段）；白名单外的兄弟能力不是“不能用”，而是**必须改走端口边**（在自己 `Deps` 声明窄接口，由装配注入）。判断是否要加进这张图，用 §4A.5 的一句话：**“单测里我需要 fake 它吗？”** 需要 → 端口边，不进图；不需要 → 门面边，进图并受 §7 白名单守卫。

**同域邻接表的唯一真源（2026-12-22 收紧）**：本节模板是**形态示例**，不是登记清单。**登记真源是 `backend/scripts/arch/dag.txt`**——守卫按它判定 `internal/` 的门面边是否合法（`backend/scripts/arch/g5_subpackage_discipline.go:363`）。因此：

- **一份邻接表**：同域子包之间的允许边只在 `dag.txt` 登记一次；**包内不得另建一份等价邻接表**（第二份邻接表 = 第二份真源，改一处不会红）。
- **【已落地·提交 `538cf6c85`】**：`dag.txt` 现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已从「`internal/` code」扩到「`internal/` 代码域 + 子包根域」（`backend/scripts/arch/dag.txt:4-8`）——**子包根→兄弟的边现已被硬判**；canvas 域内那份与 `dag.txt` 平行的 `importWhitelist` map **已整块删除**，域内守卫改为读**同一份**仓库级登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红、坏行也判红**。**一个表三个消费者**：仓库级 G5 硬判、仓库级 observe 通道、canvas 域内守卫。**代价（如实登记）**：域内守卫依赖仓库级数据文件 `scripts/arch/dag.txt`，整目录单独外协时须把登记表一并带走。
- **【已落地·提交 `538cf6c85`】**：`AGENTS.md §4.1` 的 canvas DAG 模板与实际 DAG 的对齐已采用「改文档对齐现状 + 指明登记真源」：模板此前缺 `write→refs`、缺 `read→view`，未涵盖 `writeback` / `subscribe` / `resourceref` / `lifecycle` 四个子包——这些形态现已作为 canvas 的**登记边**落在真源里（`backend/scripts/arch/dag.txt:29-62`）。模板**仍是形态示例**，不是登记清单；增删边只改登记表。裁决与落地过程见 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md` §6 T2。

### 4.3 【新·目标】新增子包前的六个问题

1. 它拥有的**不变量**是什么？一句话说不出来 → 不要建。
2. 它的**写路径**唯一吗？两个子包都写同一份数据 → 先合并或先定 owner。
3. 它的公开面是否只守**一条能力轴**？出现第二条轴、第二种失败语义或第二个 fake 需求 → 它其实是两个子包。
4. 它需要的外部能力有几条**能力轴**？>1 条 → 拆成多个 `Deps` 接口，别做成一张表。
5. 它的内脏能不能全部放进**自己的 `internal/`**？不能（需要兄弟可见）→ 你要的是 DTO，不是子包。
6. 改它时**别的子包会红吗**？会 → 说明它现在被穿层消费，先收口再建。

## 4A. 【新·目标】包内实现约束（子包门面化的完整规范）

> **与 §4 的关系**：§4 给原则（S1–S6：门面窄、内脏隔离、值域归口、只经 `New(Deps)`），§4A 给**可执行细则**（13 项 + 2 模板）；**两者冲突时以 §4A 的具体形态为准**——S 系列只说“要窄”，§4A 说“窄到多少、怎么机械检查”。
>
> **2026-12-22 收紧（子包纪律收紧批次）**：§4A.1 扩了「门面纯度」的判定面（从域根 `facade.go` 扩到不变量子包 `<sub>.go`），新增 §4A.13「子包文件级性质判定」（IO 名册硬接线 / SQL 归属 / 生成物标记 / 同域邻接表唯一真源），§4.2 补了同域邻接表的唯一真源口径。完整裁决与迁移批次见 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md`。
>
> 每一项统一写成「**规则 → 为什么（机制） → 检查手段 → 正例签名 / 反例签名**」，目标是**评审时能直接对着代码判对错**，不依赖个人口味。

#### 4A.1 子包门面契约

- **规则**：一个子包一个门面文件 `<sub>.go`。门面导出白名单只有四类：**唯一构造函数（`New`）**、**本不变量的操作集**、**必要的导出值类型**（入参/出参）、**本子包作为提供方的那一个 interface**。其余一律进 `internal/`。判据是能力轴：门面只守一条不变量、一种失败语义；需要别人提供的东西一律走 `Deps`，不在门面里再声明一份"我要什么"的接口。
- **为什么**：门面窄的物理含义是"它只能承接一条不变量"——轴一混，方法就变成能力并集入口，`canvas.Host` 就是这么长到 12 个方法的。导出 interface 若同时是"我提供"和"我需要"，双向依赖立刻成环。方法个数只是轴是否混了的表象，不是判据本身。
- **检查**：AST 查四件事：① 是否出现第二个构造函数；② 导出方法与 interface 是否同轴（跨轴签名、跨域具名类型、单一消费者私有语义即跨轴）；③ 导出 interface 是否与本包 `T` 双向并存；④ 门面内是否出现分支、可变状态或业务规则。导出符号数只输出报告，不作失败条件。
- **门面纯度的判定面（2026-12-22 收紧）**：第 ④ 项的纯度判定必须**同时**覆盖两类门面——域根 `facade.go` 与不变量子包的 `<sub>.go`。**现状缺口**：当前守卫的纯度判定只对 `facade.go` 生效（`backend/scripts/arch/g5_subpackage_discipline.go:63` 的条件是 `sf.Name == "facade.go"`），不变量子包的 `<sub>.go` 里的分支**不在守卫视野内**；`<sub>.go` 目前只被检查「零兄弟 import」与「门面外禁导出函数」。**裁决**：该缺口按 observe 通道先量化命中面，清零后转硬判（迁移批次见 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md` §3.3）。**2026-12-22 落实**：observe 通道已实现并接入（id `backend/scripts/arch/g5_observe_advisory.go:54`，判定 `:125`），**判据统一为「词表口径」**（`g5_observe_advisory.go:27-33`：同一 union 的并列词项算一条轴，**文件内部的引用连通性不是判据**；**放置位置不是判据**，`g5_observe_advisory.go:45-48`）；转硬判的时点由命中面清零决定。
- **「未导出」不等于「无职责」（2026-12-22 收紧）**：一个子包只允许**一个**门面文件；**第二个根级 `.go` 文件即使全部声明未导出，也仍然承担了职责**，仍应被记入该子包（判据是职责归属，不是导出与否）。现状缺口：当前守卫对非门面文件只拦「导出函数」（`backend/scripts/arch/g5_subpackage_discipline.go:229-236`，且**仅 capability 生效**），未导出声明不受检；同口径补齐前先走 observe 通道。**2026-12-22 落实**：observe 通道已实现并接入（id `backend/scripts/arch/g5_observe_advisory.go:58`，判定 `:268`），但**判据是「轴归属」而非「有没有声明」**——子包根有第二个文件本身不违规，多轴才被记为候选。
- **正例**
  ```go
  // modules/canvas/node/node.go
  package node

  type Deps struct{ Clock func() time.Time }   // 子包自己声明的窄依赖
  type T struct{ deps Deps }

  func New(deps Deps) (*T, error)              // 唯一构造函数
  func (t *T) Field(f Field) Value             // 同一不变量：字段声明查表
  func (t *T) Reconcile(v Value) Value         // 同一不变量：字段值归一
  ```
- **反例**
  ```go
  func New() *T                                 // 无 Deps，隐式全局
  func NewWithClock(c Clock) *T                 // 第二构造函数
  func (t *T) ApplyMedia(...)                   // 媒体一条轴
  func (t *T) ApplyText(...)                    // 文本第二条轴
  func (t *T) ApplyLayout(...)                  // 布局第三条轴 → 一个门面装了三份能力
  type Reader interface{ ... }                  // 与 T 并存 → 既提供又消费，双向成环
  ```

#### 4A.2 构造函数纪律

- **规则**：`New(deps Deps) (*T, error)` 是**唯一**构造入口。`Deps` 必须是**该子包自己声明**的一组窄接口（每个 interface 只含一条外部能力轴）或函数值，字段数与"它真正需要的外部能力条数"相等。禁止依赖袋、禁止变参依赖、禁止可选依赖。（**守卫侧口径**：`New` 签名与变参检查是 **capability 专属硬判**〔`backend/scripts/arch/g4_no_global_state.go:50` 的 `strict` 闸门〕；**func 字段依赖袋只作 observe、不判红**〔`backend/scripts/arch/g4_no_global_state.go:109`〕——本条是**设计纪律**，不是机器闸门。）
- **为什么**：`Deps` 是“需求清单”，一旦允许变参/可选，依赖就重新变成一个可无限扩容的袋子——旧实现的 `New(repo, admin, access, features)` 就是这么长出来的。判据是"这个字段对应哪一条外部能力"，不是"字段有几个"。
- **检查**：AST 查 `New` 参数：只允许 1 个参数且类型为本包 `Deps`；`Deps` 字段类型不得是 `*repository.Repository`、`*gorm.DB`、兄弟包具名类型；单个 interface 内方法必须共享同一外部能力（夹带第二条能力轴或对端私有类型即失败）；禁止 `...` 与 `Option` 类型出现在 `New` 签名。
- **正例**
  ```go
  type Deps struct {
      Load   func(path string) (Raw, error)  // 1 方法函数值
      Commit func(w FieldWrite) error
  }
  func New(deps Deps) (*T, error)
  ```
- **反例**
  ```go
  func New(repo *repository.Repository, admin AdminGate, access AccessIssuer, features FeatureGate) *T
  func New(opts ...Option) *T
  func New(deps Deps, optionalCache ...Cache) *T
  ```

#### 4A.3 禁止的具体形态（清单式，好检查）

- **规则**：子包里出现下列任一形态即违规：① `func` 字段依赖表（把多个外部能力堆进一个并列字段结构）；② `Option` 函数用于**注入依赖**（只允许用于可选行为，如日志格式）；③ `init()` 里注册；④ 包级可变变量（`var registry = map[...]`）；⑤ `sync.Once` 全局单例；⑥ `SetXxx()` 后置注入；⑦ 把依赖塞进 `context.Context`。
- **为什么**：这七种形态的共同效果是**让“依赖”绕过构造函数**——编译器不再能回答“这个子包需要什么”，装配期也就无法拒绝一个装满的袋子。
- **检查**：AST 黑名单（`init`、包级 `var` 非 const、`sync.Once`、`Option` 出现在 `New` 参数、`Set[A-Z]` 导出方法、`context.WithValue` 携带自定义 key 类型）。
- **正例**
  ```go
  type Deps struct{ Now func() time.Time }
  func New(deps Deps) (*T, error) { return &T{deps: deps}, nil }
  ```
- **反例**
  ```go
  var defaultT *T                                  // 包级可变
  var once sync.Once                               // 全局单例
  func init() { Register("node", builder) }        // init 注册
  func (t *T) SetClock(c Clock)                    // 后置注入
  type ctxKey struct{}                             // 依赖走 context
  ```

#### 4A.4 值类型归属

- **规则**：子包的入参/出参类型**归它自己**（定义在 `<sub>.go` 或 `internal/types.go` 并导出）。跨子包共享的值类型只有两个来源：`api/dto.go`，或某个“值域子包”（如 `node`）。**任何子包 `internal/` 里的类型不得出现在兄弟包的导出签名里**。
- **为什么**：`internal` 的语义是“只有我和我的父目录能看见”。一旦兄弟包的签名里出现它，Go 编译会失败；能编译通过说明有人已经把 `internal` 类型提升成公开类型，等于把内脏变成了契约。
- **检查**：AST 扫每个子包的导出签名，解析类型所属包路径；命中 `…/<sibling>/internal/…` → 失败。运行 `go build` 也会在跨包使用时直接报错（双保险）。
- **正例**
  ```go
  // modules/canvas/slot/slot.go —— 入参类型归 slot 自己
  type FieldWrite struct{ Key, Value string }
  func (t *T) Validate(w FieldWrite) error
  ```
- **反例**
  ```go
  // modules/canvas/view/view.go —— 签名里出现兄弟包的 internal 类型
  func (t *T) Apply(w slotinternal.FieldWrite) error   // slot/internal 的类型跑到 view 的公开面
  ```

#### 4A.5 子包间调用规则：门面边 vs 端口边

- **规则（先分流）**：同域子包需要兄弟能力时，只问一句——**"单测里我需要伪造它吗？"**，据此二选一，**不搞全禁，也不搞全注入**：
  - **门面边（直接 import）**：不需 fake（纯值类型、纯函数、确定性无状态门面）→ 在 `internal/` 实现里 import 兄弟门面 `<sub>.go`，只触及它那条不变量的操作，**只在函数内临时使用**。例：`refs → node`、`edge → node`、`submission → refs.Resolve`（均在 §4.2 DAG 白名单内）。
  - **端口边（注入）**：需 fake（有 IO、有状态、有生命周期、需注入失败路径、存在多实现）→ 在自己 `Deps` 声明一条能力轴的窄接口或函数值，由装配注入。例：`write` / `view → store`（经 `Commit` 端口）。
- **规则（三条禁令，两种边都成立）**：禁止类型断言穿透（`x.(*other.T)`）、禁止引用兄弟子包 `internal` 数据、**禁止把兄弟实例存成字段**——两种边下 `T` 的字段都只能是 `Deps` 与不可变引用，门面边只在函数内临时使用兄弟门面。
- **规则（分层粒度）**：① **门面文件 `<sub>.go`** 零兄弟 import，只做"校验 deps + 转发"（§4A.T1）；② **`internal/` 实现**按 §4.2 DAG 白名单在函数内临时 import 兄弟门面；③ **状态层**任何位置都不持有兄弟实例字段。三层同时成立——"门面不 import 兄弟"与"DAG 允许 `view → node`"是两层粒度，不冲突。
- **为什么（成本）**：门面边的边际成本约 1–2 处（import + 调用 + 白名单一行），端口边约 4 处（对方接口 + `Deps` 字段 + 装配适配 + 测试 fake）。纯值 / 纯函数是子包间依赖的大头（§8：`node` 零端口、`edge` 纯函数），包成端口**解耦收益为零、样板成本 100%**。全注入省的是"改的时候"，但那份保障已由 §7 的邻接表白名单 + blast radius 守卫覆盖；需 fake 的依赖不注入就得自搭测试环境，端口边更省。**判断标准只有一个：我要伪造它吗？**
- **为什么（纪律）**：全注入会撞 §4A.1"门面只守一条能力轴"（逼子包同时当 provider 与 consumer → 成环）与 §4A.2"`Deps` 字段数 = 真实外部能力条数"（塞进纯值类型 → 退化成可无限扩容的依赖袋）。三条禁令对应三种"半依赖"：断言是运行期耦合，`internal` 是编译期穿透，字段是生命期耦合；任一条成立，`blast radius = 0` 立刻失效。
- **检查**：AST 查 `.(*` 目标是否兄弟包、struct 字段是否兄弟包具名类型、import 是否越出白名单矩阵；另查门面文件 `<sub>.go` 是否出现兄弟 import（出现即失败）、`Deps` 字段是否为兄弟包纯值类型（命中即提示改走门面边）。
- **正例（两种边并存）**
  ```go
  // 门面边：node.Ref 是零端口值类型，直接 import，不进 Deps
  import "…/modules/canvas/node"
  func (t *T) Project(ids []string) []node.Ref { … node.Normalize(id) … }   // 函数内临时使用

  // 端口边：store 有 IO，单测必须 fake → 进 Deps
  type Deps struct{ Commit func(w FieldWrite) error }
  ```
- **反例**
  ```go
  type T struct{ refs *refs.T }                    // 字段持有兄弟实例（两种边都禁）
  func (t *T) Build(v any) { r := v.(*refs.T) }    // 类型断言穿透
  func (t *T) Raw(internal.Row) Row                // 兄弟 internal 类型进出
  type Deps struct{ Ref node.Ref }                 // 纯值类型也包成端口 → 改走门面边
  ```

#### 4A.6 状态与并发

- **规则**：子包**不得缓存跨请求状态**（唯一例外：显式声明为缓存子包并自带失效策略）。`T` 的所有字段必须在 `New` 内完成初始化，且只能是**不可变引用**（函数值、接口、纯数据）。默认约定：**`T` 的方法可被并发调用**；需要可变状态时，只能在方法内建局部值，或显式声明“非并发安全”并在文档与构造注释里写明。
- **为什么**：跨请求缓存是“域内 Host”的另一种形态——它不必认识谁，只要持有状态，就要求生命周期、失效、锁，最后长成一个隐形的服务容器。
- **检查**：AST 查 `T` 的字段是否在方法内被赋值（`t.x = …` 除 `New` 外出现即失败）；查 `sync.Mutex`/`atomic` 字段是否在非缓存子包出现；文档检查：非并发安全的 `T` 必须在 `New` 上方有一行注释声明。
- **正例**
  ```go
  type T struct{ deps Deps }                          // 只有不可变引用
  func (t *T) Apply(c Command) (Receipt, error) {     // 局部变量完成可变部分
      st := newState(t.deps)
      return st.run(c)
  }
  ```
- **反例**
  ```go
  type T struct{ mu sync.Mutex; last Receipt }        // 跨请求可变状态
  func (t *T) Apply(c Command) (Receipt, error) { t.last = r; … }  // 方法内改字段
  ```

#### 4A.7 错误契约

- **规则**：每个子包声明自己的错误分类（放 `api/errors.go`，或子包内 `var ErrXxx = …`），**对外只返回分类化错误**；底层 SQL / 上游 provider 的错误必须 `fmt.Errorf("%w: …", ErrXxx)` **wrap + classify** 后再返回。调用方只用 `errors.Is(err, …)` 判类型，不解析字符串。
- **为什么**：原样外泄的底层错误会把“这次失败是不是可以重试”变成调用方的猜测，也会把 SQL 表名、上游 URL 写进对外错误里（§3 安全边界）。
- **检查**：AST 查子包导出方法的 `error` 返回值路径，是否出现直接 `return err`（未 wrap）；grep `err.Error() ==` / `strings.Contains(err.Error()` 判类型即失败；`api/errors.go` 必须存在且被 `errors.Is` 使用。
- **正例**
  ```go
  var ErrConflict = errors.New("canvas: version conflict")   // 分类
  func (t *T) Apply(c Command) (Receipt, error) {
      if err := t.deps.Commit(p); err != nil { return Receipt{}, fmt.Errorf("%w: %v", ErrConflict, err) }
      return r, nil
  }
  // 调用方：if errors.Is(err, canvasapi.ErrConflict) { … }
  ```
- **反例**
  ```go
  func (t *T) Apply(c Command) (Receipt, error) { return r, err }   // 原样外泄 SQL 错误
  if strings.Contains(err.Error(), "UNIQUE") { … }                  // 解析字符串判类型
  ```

#### 4A.8 事务边界

- **规则**：**只有 `store/` 与显式声明了 tx 端口的子包能开事务**；业务子包不得出现 `Begin` / `Commit` / `Rollback` / `db.Transaction(...)`。写法固定为「**一次业务操作 = 一个 tx + N 次能力调用**」：tx 由 `store` 或声明了 `Commit func(func(Tx) error) error` 端口的子包提供，业务子包只把“要写的几个值”凑好交给它。
- **为什么**：谁开事务，谁就要求拿到库句柄；域内一旦有人 `Begin`，`*repository.Repository` 就必须重新流进域内，R3 立刻失效。
- **检查**：AST 查 `Begin`/`Commit`/`Rollback`/`Transaction(` 出现在非 `store/` 包即失败；查业务子包的 `Deps` 里是否出现 `*gorm.DB`。
- **正例**
  ```go
  // Tx 由 store 的 tx 端口定义（store/api 或 store 导出的值类型），业务子包只声明“我要原子执行”
  type Deps struct{ Atomic func(fn func(Tx) error) error }
  func (t *T) Apply(c Command) (Receipt, error) {
      var out Receipt
      err := t.deps.Atomic(func(tx Tx) error { out = stage(tx, c); return nil })  // 不自己 Begin
      return out, err
  }
  ```
- **反例**
  ```go
  func (t *T) Apply(c Command) (Receipt, error) {
      tx := t.deps.DB.Begin()        // 业务子包自己开事务
      defer tx.Rollback()
      …
  }
  ```

#### 4A.9 日志 / 审计 / 指标

- **规则**：子包**不直接** `log.Printf` / `fmt.Println`；统一经 `Deps` 注入的 logger 端口（`Log(level, event string, fields map[string]string)`）。**审计不走 logger**，经 `audit` 能力包的端口。日志字段用**固定键名**（`domain` / `sub` / `op` / `owner_scope` / `result` / `dur_ms`），禁止把自由文本当检索键；禁止把密钥、URL、Cookie 写进日志。
- **为什么**：日志是“谁都能写、谁都不负责”的通道，一旦放开，审计与可观测就分成两套口径，出了事对不上账；自由文本当键则让检索在半年后必然失效。
- **检查**：AST 黑名单（`log.` / `fmt.Print` 出现在非 `surface/`、非 `store/` 的子包即失败）；grep 日志调用是否含固定键名集合外的自定义键；`audit` 相关调用必须走 `audit.api`。
- **正例**
  ```go
  t.deps.Log(Info, "apply", map[string]string{"op": "field_write", "owner_scope": s, "result": "ok", "dur_ms": d})
  t.deps.Audit.Append(auditapi.Entry{Actor: p, Action: "canvas.field_write", Target: id})   // 审计经能力包
  ```
- **反例**
  ```go
  log.Printf("user %s wrote canvas %s fields: %v", user, id, err)   // 直连 log + 自由文本
  fmt.Println("audit:", action)                                // 用打印代替审计
  ```

#### 4A.10 配置读取

- **规则**：子包**不读环境变量、不读文件、不连远端取配置**；配置在**装配层**读出后经 `Deps` 注入。子包**不缓存配置快照**，唯一例外是显式声明为 `policysettings` 快照消费者（此时快照由能力包负责刷新语义）。
- **为什么**：读配置是“隐式依赖”——它不进构造签名，却让同一份代码在不同环境有不同行为，测试也就无法用 fake `Deps` 覆盖。
- **检查**：AST 黑名单（`os.Getenv` / `os.ReadFile` / `viper.` / `flag.` 出现在 `modules/`、`capability/` 即失败）；配置类字段必须来自 `Deps`。
- **正例**
  ```go
  type Deps struct{ Limit func(scope string) (int, bool) }   // 限额来自 policysettings 端口
  ```
- **反例**
  ```go
  lim, _ := strconv.Atoi(os.Getenv("CANVAS_MAX_NODES"))      // 子包读 env
  ```

#### 4A.11 测试约束

- **规则**：每个 **capability** 子包必须有 `<sub>_test.go`（**capability 专属硬判**：`backend/scripts/arch/g5_subpackage_discipline.go:94` 的 `!isCapability` 闸门；`modules/` 侧**不强制**该文件名，测试要求见根 `AGENTS.md §10`「测试是交付的一部分」），且**只用 fake `Deps`**（不触 DB / HTTP / 网络 / 文件系统）。`internal/` 里的算法必须有**表驱动**用例。每个子包至少要有一条“**不变量用例**”（用一句话命名：`TestApply_RejectsStaleVersion`）。**禁止用 `t.Skip` 逃过门禁**——跳过的用例必须登记为债务条目（§10）。
- **为什么**：fake `Deps` 能写出来，本身就证明这个子包没有偷偷拿库句柄或全局；写不出来就说明依赖还没收窄。
- **检查**：CI 检查每个子包目录存在 `_test.go`；`go vet` + 自定义 AST 查测试里是否出现 `sql.Open` / `httptest` / `net.`；`t.Skip` 计数与债务表条数一致。
- **正例**
  ```go
  func TestApply_RejectsStaleVersion(t *testing.T) {   // 不变量用例，一句话说清守什么
      for _, tc := range cases { t.Run(tc.name, func(t *testing.T){ … }) }  // 表驱动
  }
  // fake Deps：Load 返回内存值，Commit 记录调用次数，零 IO
  ```
- **反例**
  ```go
  func TestApply(t *testing.T) { t.Skip("需要数据库") }        // 跳过门禁
  db, _ := sql.Open("sqlite", ":memory:")                       // 触 DB
  ```

#### 4A.12 导出面的判定与观测

- **规则**：导出面只服务本子包那条不变量——导出方法与 interface 必须同轴、单向、只有一个构造入口。出现**跨轴导出**（媒体 / 文本 / 布局这类不同能力各占一组方法）、**双向 interface**（既当需求方又当提供方）、**第二份通用能力实现**时，先拆子包或回流能力包。
- **为什么**：导出面是"这个包能不能顺手承接第二个能力"的物理边界。旧实现的 Host 就是从"一个方法不多"一步步加出来的，真正让它长大的是"没有轴"，不是"没有上限"。
- **检查**：`scripts/arch/export-surface.mjs` 输出每个子包的导出符号表，并判定轴一致性、双向性、构造函数唯一性；导出符号数只进报告（评审看趋势），不作失败条件。
- **正例**
  ```text
  node: 导出 T / New / Field / Defaults / Reconcile —— 全部落在"字段声明与归一"这一条不变量上
  ```
- **反例**
  ```text
  write: 同时导出 ApplyMedia / ApplyText / ApplyLayout
         → 媒体 / 文本 / 布局是三条能力轴，判为第二份实现，回能力包或拆子包
  ```

#### 4A.13 子包文件级性质判定（2026-12-22 收紧）

本项把「子包里哪些东西不许出现」落成**性质判据 + 机械检查**，并明确**每条是硬判还是 observe**。规则注册表是唯一真源（`backend/scripts/arch/rule.go:59` 的 `rules()`），本节**不复制规则 id 清单**，只给出性质与落点指针。

**硬判（命中即红，零豁免）**：

| 性质判据 | 作用对象 | 落点指针 |
| --- | --- | --- |
| **IO 能力名册必须真正参与判定**——名册上的能力只能经注入端口到达，不得被 `internal/` 直接 import；**已登记的 DAG 边不能授权一个 IO 能力** | `internal/` 文件 | `backend/scripts/arch/g5_subpackage_props.go:39`；名册本体 `backend/scripts/arch/g5_subpackage_discipline.go:36` |
| **子包根不得持有 HTTP 传输**——唯一豁免是传输中立的 `http.SameSite*` 值引用（按选择器判定，不按路径或文件名） | 不变量子包根文件 | `backend/scripts/arch/g5_subpackage_props.go:86`、豁免判定 `:113` |
| **裸 SQL 只能住在 `store/`**——不变量层经 `Deps` 收值，不携带语句 | 除 `store/` / `surface/` / `migrations/` / 生成器目录外的生产文件 | `backend/scripts/arch/g5_subpackage_props.go:159`、作用域 `:181` |
| **生成物必须声明它的生成器**——命名像生成物却没有 `// Code generated … DO NOT EDIT.` 标记，即「手写的第二份生成真源」 | 文件名为 `generated.go` / `*_gen.go` / `zz_generated*` 的文件 | `backend/scripts/arch/g5_subpackage_props.go:218`、标记正则 `:204` |

**IO 名册是硬接线，不是「登记即生效」（2026-12-22 口径修正）**：§7.1 第 5 步原写作「名册是显式清单……新增 IO 门面必须同步登记，否则守卫在 step 5 漏判」——这句只描述了**名册内容**的要求，没说**名册有没有接进判定**。现状：名册的读取点已从「零调用点」变为硬接线（`backend/scripts/arch/g5_subpackage_props.go:74`），`internal/` 直接 import 名册上的能力即红。**因此新增 IO 门面必须同步登记名册，否则守卫确实漏判**——但漏判的是**新增项**，不是整个名册。

**observe（只报不拦，措辞一律用「候选」）**——**2026-12-22 已全部接入并随每次守卫运行**（id 唯一真源是 `backend/scripts/arch/g5_observe_advisory.go:53-60` 的常量块，入口 `backend/scripts/arch/main.go:70`；**判据统一为「词表口径」**，见 `g5_observe_advisory.go:27-33`：同一 union 的并列词项（`Domain` / `Kind` / `Control` / `OptionsSource` / `RefKind`）**算一条轴**，只有承载**多于一条互不相同的业务能力轴**（各有独立失败语义 / 独立生命周期 / 独立具名状态字段）才报，**文件内部的引用连通性不是判据**；**放置位置不是判据**，见 `g5_observe_advisory.go:45-48`）：

| 性质判据 | 作用对象 | 现状缺口 |
| --- | --- | --- |
| **子包门面轴归属**——`<sub>.go` 只承载一条能力轴，且门面不持有具名状态字段 | 不变量子包根文件 | 纯度**硬判**当前只对 `facade.go` 生效（`backend/scripts/arch/g5_subpackage_discipline.go:63`），不变量子包 `<sub>.go` 里的分支与状态字段不在硬判视野内；**observe 已接入**（id `g5_observe_advisory.go:54`，判定 `:125`）；**命中面 78 条**（2026-12-22 实跑） |
| **域根 `module.go` 轴归属** | 域根 `module.go` | 属域根第三类条目，不在 `facade.go` 纯度判定范围内；**observe 已接入**（id `g5_observe_advisory.go:55`，判定 `:167`）；**命中面 0 条**——这是「判据窄 + 作用域窄」的正常结果，不是坏掉的规则（作用域只有域根 `module.go`，而域根只声明 Deps / handle 记录、永不含词表） |
| **一文件多能力轴候选**（**词表口径**：同一 union 的并列词项（`Domain` / `Kind` / `Control` / `OptionsSource` / `RefKind`）**算一条轴**；只有承载**多于一条互不相同的业务能力轴**（各有独立失败语义 / 独立生命周期 / 独立具名状态字段）才报——**文件内部的引用连通性不是判据**，词表与它描述的记录形状是两个词表而非两个轴） | 域内生产文件（按**角色**分区：门面 / 子包其余文件 / 域根 `module.go` / 其余生产文件，**同一文件只由一条轴规则报告**） | 硬判尚未建立；**observe 已接入**（id `g5_observe_advisory.go:56`，判定 `:199`）；**命中面 3 条**（2026-12-22 实跑）：`backend/capability/logicalmodel/api/contract.go`、`backend/modules/canvas/api/contract.go`、`backend/modules/canvas/api/errors.go` |
| **域根多余根级文件**——域根只允许 `api/` + `facade.go` + `module.go` | 域根 `*.go` | 命中面（统计）：`backend/capability/agentgateway/` 根级 5 个生产文件（且该域无 `api/`、无 `facade.go`、无 `module.go`）、`backend/capability/identity/` 根级 2 个、`backend/capability/policysettings/` 根级 1 个、`backend/modules/drama/` 根级 3 个；**observe 已接入**（id `g5_observe_advisory.go:57`，判定 `:234`）；**命中面 11 条**（2026-12-22 实跑，与本行清单一致） |
| **一文件多轴（子包根第二门面文件）**——子包根里非 `<sub>.go` 的生产文件只承载一条轴；**判据是轴归属，不是「有没有声明」** | 不变量子包根生产文件 | 硬判尚未建立；当前只拦非门面文件的「导出函数」（`backend/scripts/arch/g5_subpackage_discipline.go:229-236`，且仅 capability 生效）；**observe 已接入**（id `g5_observe_advisory.go:58`，判定 `:268`）；**命中面 0 条**——这是「判据窄 + 作用域窄」的正常结果，不是坏掉的规则（作用域排除门面文件，当前唯一混两词表的生产文件恰好是门面，改由 `SUB-FACADE` 报） |
| **同域 DAG 边未登记** | 同域兄弟 import 边 | 登记真源 `backend/scripts/arch/dag.txt`；**已落地（提交 `538cf6c85`）**——该表现登记 25 条同域边（`identity` 与 `billing` 各 1 条 + `canvas` 23 条），表头作用域已扩到「`internal/` 代码域 + 子包根域」，**子包根→兄弟的边已被硬判**；canvas 域内的平行邻接表已整块删除，域内守卫改读同一份登记表（`backend/modules/canvas/internal/archguard/archguard_test.go:35`），**缺失即 fail-closed 判红**；**observe 已接入**（id `g5_observe_advisory.go:59`，判定 `:361` / `:374`）；命中面统计（2026-12-22 实跑）为 17 条 |

**元测试纪律（2026-12-22 收紧）**：注册表里新增的硬判规则，**必须**自带一条「写错即红、删掉即绿」的夹具，否则 `backend/scripts/arch/g5_subpackage_props_test.go:172` 的 `TestHardRules_EveryHardRuleHasFixture` 失败；该测试同时反向检查「有夹具但未注册」的规则 id（`:188`）。**规则清单不得在文档或测试里手写第二份。**

**迁移批次与前置裁决**见 `docs/design/gen2/subpackage-discipline-tightening-2026-12-22.md` §6（`capability/agentgateway` 归属 / `AGENTS.md §4.1` DAG 模板对齐 / `modules/` 侧 23 个子包补 `internal/` 骨架 / 同域邻接表唯一真源）。

#### 4A.T1 子包文件模板（可直接复制）

```text
modules/<域>/<sub>/
├── <sub>.go            # 门面：包声明 + Deps + T + New + 本不变量的操作集（唯一对外面）
└── internal/
    ├── types.go        # 内部实体与中间结构（不出包）
    ├── logic.go        # 算法/状态机主体，全部小写、纯函数优先
    └── logic_test.go   # 表驱动用例（内部算法必须有）
```

`<sub>.go` 骨架：

```go
package <sub>

import (
    "errors"
    "fmt"
)

// 入参/出参值类型归本子包自己（4A.4）；它们必须是可被装配层构造的普通类型。
type FieldWrite struct{ Path string; Value string }
type Result struct{ Path string; Applied bool }

// Deps 是本子包自己声明的窄依赖：每个接口只含一条外部能力轴、字段数 = 真实需要的外部能力条数。
// 关键：Deps 的字段类型只用普通类型或本子包导出的值类型，绝不用 internal/ 里的类型——否则装配层无法实现。
type Deps struct {
    Load   func(path string) (FieldWrite, error) // 1 方法函数值即可
    Commit func(w FieldWrite) error
}

// T 的所有字段在 New 内初始化，且均为不可变引用；方法默认可并发调用。
type T struct{ deps Deps }

var ErrInvalid = errors.New("<域>: invalid <sub> input") // 错误分类（也可以放 api/errors.go）

func New(deps Deps) (*T, error) {
    if deps.Load == nil || deps.Commit == nil {
        return nil, fmt.Errorf("%w: missing deps", ErrInvalid) // 装配期就失败，不留到运行期
    }
    return &T{deps: deps}, nil
}

// 导出方法 1：入口（门面只校验 + 转发，算法在 internal/logic.go）
func (t *T) Apply(w FieldWrite) (Result, error) { return internal.Run(t.deps.Load, t.deps.Commit, w) }

// 导出方法 2（可选）：只读视图
func (t *T) View(w FieldWrite) (Result, bool) { return internal.Project(w) }

// 导出方法同属一条不变量（字段写入这条轴）；出现第二条能力轴就拆子包。
```

三条硬约束（写模板时就要满足）：① `New` 只有一个参数且为本包 `Deps`；② 门面里**不出现算法**（算法一律 `internal/logic.go`），门面只做“校验 deps + 转发”；③ 门面文件不 import 兄弟子包——兄弟能力按 §4A.5 分流：需 fake 的加进 `Deps`（端口边），不需 fake 的在 `internal/` 实现里走门面边（直接 import 兄弟门面）。门面层零兄弟 import 与 `internal/` 层按 DAG 消费兄弟门面，是两层粒度，不冲突。

#### 4A.T2 契约测试模板（`api/contracttest`）

```go
// modules/<域>/api/contracttest/contracttest.go
package contracttest

import (
    "context"
    "errors"
    "testing"

    "<module>/modules/<域>/api"
)

// fakeDeps 定义在本文件：返回一份内存版 api.Deps（零 IO、零 DB），
// 它同时是“契约只依赖 api/”的证明——若 api.Deps 里出现库句柄，这里就写不出来。

// Run 由消费者在自己单测里调用：Run(t, func(deps api.Deps) (api.Domain, error) { return canvas.New(deps) })
func Run(t *testing.T, newDomain func(api.Deps) (api.Domain, error)) {
    t.Helper()

    t.Run("submit_returns_receipt", func(t *testing.T) {
        d, err := newDomain(fakeDeps(t))          // 只用 api.Deps 的 fake，不碰实现
        if err != nil { t.Fatalf("new: %v", err) }
        got, err := d.Submit(context.Background(), api.SubmitRequest{ /* 最小合法入参 */ })
        if err != nil { t.Fatalf("submit: %v", err) }
        if got.ID == "" { t.Fatalf("empty receipt id") }
    })

    t.Run("submit_rejects_stale_version", func(t *testing.T) {   // 关键负例，不是 happy path
        d, _ := newDomain(fakeDeps(t))
        _, err := d.Submit(context.Background(), api.SubmitRequest{Version: -1})
        if !errors.Is(err, api.ErrConflict) { t.Fatalf("want ErrConflict, got %v", err) }
    })
}
```

消费者侧调用（在自己单测里，一行）：

```go
func TestCanvasContract(t *testing.T) { contracttest.Run(t, canvas.New) }
```

**约定**：① 契约测试**只依赖 `api/`**（接口 + DTO + 错误分类），不 import 实现、不连 DB；② **内部重写不得改契约测试**——`contracttest` 改动只能来自“契约本身变了”，任何为了迁就内部实现的修改都视为契约被偷偷改掉；③ 覆盖按“接口方法数”算（每个方法至少 1 正例 + 1 关键负例），不按行数；④ 消费者的 conformance 用例必须在 CI 里跑，不能只留在本地。

## 5. 【新·目标】三种边：只有三个实现边落点

| 边 | 定义 | 长什么样 | 允许去哪 |
| --- | --- | --- | --- |
| **契约边** | A 只 import B 的契约包 | `import "…/modules/B/api"` | **跨域唯一合法边**；同域子包之间不走契约边，走 §4A.5 的门面边 / 端口边 |
| **注入边** | 组装层把“B 的实现”适配成“A 声明的接口”，再作为构造参数交给 A | `assembly/` 里 `a := NewA(BAdapter{b})` | 只在顶层 `assembly/`，或本域 `surface/`、`store/` |
| **实现边** | A 直接 import B 的实现或用 B 的具体类型 | `import "…/B/internal/…"`、`B.New()`、`*B.Module` | **只有三个合法落点**：顶层 `assembly/`、本域 `surface/`、本域 `store/` |

一句话记忆：**契约边是“我要什么”，注入边是“谁来满足”，实现边是“我知道你是谁”**。前两个都能拆，第三个拆不动——所以实现边不许出现在任何业务代码里，只许出现在适配层。适配层只有三种落点：`assembly/`（跨域装配，按用例一文件）、`surface/`（对外表面，一消费者一目录：`http/`、`agent/{tools,command}/`）、`store/`（持久适配，单独一层）。**不设 `adapters/` 大杂烩目录**：一旦有“什么都往里塞”的适配目录，它半年后就会长成第四种 Host。

**这三边只管跨域**。同一域内的子包之间另走 §4A.5 的**门面边 / 端口边**：门面边是受限 import（不是契约边，因为它 import 的是兄弟门面 `<sub>.go` 而非 `api/`），端口边经 `New(Deps)` 注入。两者都禁止出现在门面文件、禁止持有兄弟实例字段、禁止碰兄弟 `internal/`。域间不许直接 import 实现、域内允许有限 import 门面——这不是双重标准：域间要独立构建（R4），域内由 `internal/` 编译器隔离 + DAG 白名单兜底。

> 补充（2026-12-14）：**端口 / adapters 接线只统一字节布局，失败语义留在调用点**。接线只统一传输与字节格式（`Envelope`、帧边界、序列化），不统一会改变控制流的失败语义：不同领域的"不可解析 / 不支持 / 已失效"必须各自保留语义，不得为"统一"把领域差异吞掉。
>
> | 位置 | 做法 | 判定 |
> | --- | --- | --- |
> | 正例 | `Envelope{Header, Payload}` / 帧格式跨 adapter 共用；解码只产出 `Envelope`，"不可解析 / 不支持 / 已失效"由各域 adapter 映射到本域 `ErrUnparsable` / `ErrUnsupported` / `ErrExpired`，调用点按领域决定重试 / 降级 / 终止 | 准入 |
> | 反例 | 端口统一返回单一 `ErrInvalid`，各域三类失败被压成同一错误码，调用点无法区分重试与终止 | 拒绝 |
>
> 检查：字节类型（`Envelope` / 帧）可跨 adapter 共用；错误类型与失败分支不得随字节布局上提到通用层，必须留在各域调用点。

*【旧·病灶】*：旧实现里“实现边”到处都在——域包直接 import 对端 `repository` / ORM model（`host_0.go:240-337`），`internal/assembly` 只是名义上的一处装配，而 `adapters/` 与各域 `application/` 之间互相穿透，于是“谁认识谁”没有边界可言。

## 6. 【新·目标】合法的扩展点

### 6.1 【新·目标】单轴 / 多轴判据

一个扩展点合法，当且仅当同时满足：

1. **只有一根可变轴**：能一句话说出“可变性在哪”，且这句话里不含第二个维度（例如“上游怎么说话”，而不是“上游怎么说话 + 谁能看 + 算谁的钱”）。
2. **每个实现内部拥有这条轴的全部差异**：payload 形状、鉴权 header、响应解包、流式状态机都在 adapter 文件里。
3. **对外只有一个端口 + DTO**，参数与返回值是本域自有类型。
4. **注册显式枚举、编译期可见、类型受限**（静态类型只有一种，`Register` 一行 / 声明式 manifest JSON）。
5. **多个真实实现已存在**：不是“预留可能永远不来的第三方”，而是**第一天就有多个真实实现**；实现个数只是这条性质的可检查证据，不作拆或留的门槛。
6. **新增一个实现 = 一个目录里加一个文件 + 注册表一行**，永不需要改组合根、永不需要宿主对象暴露能力。

### 6.2 【旧·病灶】Provider 适配：旧实现里恰好长对的一处（参照用）

*这是旧实现里少数“恰好长对”的位置，作为参照保留——不是病灶。* 同类的未收口处（前端 provider 分派 ≥3 处）才是病灶。

- 后端：`protocol/registry.go`（`Registry{id→Adapter}`，`Register`/`manifest`）、`builtin.go`（5 个 adapter 字面量）、`protocol/adapter.go:7`（5 方法 + `AgentAdapter`/`ResultAdapter`/`MediaUploadAdapter` 独立 facet + 能力探测）。
- 前端：`channel-transport.ts` 是唯一 HTTP 边界，`custom-channel-relay.ts` 负责自定义渠道中转；`image/video/audio.ts` 按 `apiFormat` 分派（旧实现约 12 处分支、`lib/model-config/channels.ts` 还维护 interfaceType→baseURL 表 → **这是待收口的单轴实现，不是合法形状的完成态**）。

**【新·目标】本节结论**：后端那套“单端口 + N adapter + 显式注册表”直接沿用为 `capability/protocol` 的形状；前端必须用同一个“单端口 + N adapter + 显式表”收口（旧实现“新增 provider 要改 ≥3 处”即是未收口的证据）。

### 6.3 【新·目标】事件总线（能力包，合法）

**为什么它满足“第二个真实消费者已出现”**（下面这张表是**旧实现侧的消费者证据**，属 `【旧·病灶】` 的观察，不是新实现的形状）：

| 消费方 | 证据 |
| --- | --- |
| 画布变更 | `canvas/commands/events_public.go`、`canvas/eventsync_adapter.go` |
| Agent 唤醒 / 运行态 | `handler/agent_wake_stream.go`、`handler/agent.go` |
| 短剧 / 电商侧流 | `handler/drama_routes.go`、`handler/ecommerce_skill_catalog_routes.go` |
| 中转与通用 SSE | `handler/relay_sse.go`、`handler/routes.go` |
| 前端订阅 | `web/src/services/event-bus/*`（frame / sse-parser / sse-transport / ws-transport）、`web/src/lib/event-sync` |

> **时态说明**：**上表是旧证据**（证明“消费者已存在、且各自手搓”），**下面的代码块与禁止项是目标**（新实现应有的 `Publish` / `Subscribe` 形状）。

**形状（能力包标准件）**：

```go
// eventbus/api
type Event struct {
    OwnerScope string    // 谁拥有的数据：发布域写入，订阅方只读
    Stream     string    // 命名流，编译期常量，不是任意 topic 字符串
    Sequence   int64     // 单调、只前进
    Payload    DTO       // 类型化事件载荷（发布域拥有的 DTO）
}

Publish(ctx context.Context, e Event) error
Subscribe(ctx context.Context, stream Stream, from Cursor) (<chan Event, error)   // 游标：单调、只前进、缺口显式报错
```

分层：`eventbus/api`（契约 + 类型）；`eventbus/internal/log`（持久追加、游标推进、锁内 CAS、缺口报错）；`eventbus/surface/sse/`（只做帧编码，不做业务判断）。前端对应 `frame`（字节布局）+ `sse-transport`（传输），与后端同口径。

**禁止项（出现任一即不再是能力包）**：

1. **任意 topic 字符串路由**（`Publish(topic string, payload any)`）——路由变字符串，总线就必须认识所有域的命名。
2. **无类型 payload**（`map[string]any`、`json.RawMessage` 当唯一形态）——消费方开始猜字段名，等于跨域读别人的内部。
3. **跨域扇出编排**（总线决定“A 事件要触发 B、C 动作”）——那已经是工作流引擎。
4. **把命令/调用当消息走总线**（事件只做通知与观察，**不承担命令派发**）——一旦承担，总线会需要权限、幂等、回滚，等于第二个 task。
5. **工作流 / 重试语义**（重投、退避、补偿进总线）——那是 `task` 控制面的职责。

**它为什么不会长成 Host**：发布方在自己的 `api/deps.go` 里声明 `ChangeSink`（canvas2 已如此，见 `canvas2/05-facades-and-consumers.md` §3），由 assembly 把 eventbus 适配注入；**eventbus 不得 import 任何业务域**，业务域也不得 import eventbus 实现（只许契约）；事件负载永远是发布域拥有的 DTO。三条合起来的效果：总线只认识“不透明的事件”，不认识任何域的内部——它没有能力去当宿主。

**反面提醒（层分得细 ≠ 接得对）**：`eventbus/frame` 现有“伪消费者”——`application/zip` 下载路径只借 `Flush()` 当 flusher（`AGENTS.md §11.6`）。这说明判据不能只看“有没有人 import”，要看“它被用来做什么”。`ReplayWindow` 是进程内内存态，多实例接入会产生错误的“我这里有历史”，属**不接入清单**。

### 6.4 【新·目标】工具如何进入 agent（契约面设计）

> 编号说明：§6.3 已被"事件总线"占用；按"只追加、不动既有章节"的要求，本节追加为 §6.4，位于 §6 末尾、§7 之前。

**【旧·病灶】**：旧实现没有“工具归属包”这一层——工具落在 `internal/tools`（平台通用）与各域 `application/` 的手写分支里，域自己的工具没有一个统一的对外落点；`agent` 侧还要替域记路由与审计。本节给的是重写后的落点。

**一句话**：工具契约是 `foundation/toolapi` 的纯类型，工具实现归归属包的 `modules/<域>/surface/agent/tools/`，skill 归 `capability/skills`，`agent` 只做路由与审计。装配清单是唯一入口，CI 制品是唯一校验；四个位置互不 import 对方的实现，于是"新增一个域"= 装配清单加一行 + 一个 `surface/agent/tools/` 目录，agent 零改动。

> **交叉引用**：**工具不是 agent 进入域包的唯一通道。** canvas 侧另有建立在 agent 操作面之上的命令组合层（批量编排，`surface/agent/command/`），它把一次声明式命令拆成普通 op、经同一写路径 `Write.Apply` 下发；方向与边界见 §9.4「待裁定 / 暂缓」。本节只讲 tool 通道。

#### 6.4.1 三个平面（谁负责、边界在哪）

| 平面 | 负责 | 边界（不许做什么） |
| --- | --- | --- |
| **装配平面** | `assembly/agent.go` 以显式清单合成 catalog：`providers := []toolapi.Provider{ platform.New(...), canvasTools.New(...), ... }` | 不用 `init()`、不用进程级可变注册表、不做目录/插件扫描；新增归属包 = 清单加一行 |
| **执行平面** | worker 只带 run 租约回调后端 `/internal-agent`；`agent` 按工具名找到 provider（路由 + 审计）；**实际执行、身份校验、配额扣减、写路径全在拥有该工具的包内** | worker 不实现任何工具、不持有 DB 与域凭据；agent 不做身份判定、不扣配额、不写业务数据 |
| **契约 / 校验平面** | 工具 catalog 与 schema 导出为 `agent/harness/` 制品，CI 比对；skill 声明的工具名在装配期解析存在性 | 名字漂移不允许留到运行期 404；不允许用 schema 文本或描述在运行期决定路由 |

#### 6.4.2 目录骨架

```text
foundation/toolapi/                # 纯类型 + 错误分类，零实现、零业务 import
    spec.go        # Spec：全限定名、版本、surface、scope、schema、写标记、审批形状、成本提示
    call.go        # Call / Result / RunRef / PrincipalView / Content / CostRecord（JSON 可编码值类型）
    provider.go    # Provider 接口：Tools() []Spec + Invoke(ctx, Call) (Result, error)
    errors.go      # ErrorClass：Invalid / Denied / Unavailable / RateLimited / Internal
    wire.go        # /internal-agent 请求-应答帧编解码，backend 与 worker 同口径

capability/tools/                  # 平台通用工具：时间、搜索、文件/工作区、HTTP、memory
    tools.go       # Tools() []toolapi.Spec（平台通用清单）
    internal/…     # 各工具实现：只依赖能力包端口，不认识任何业务域

capability/skills/                 # skill 定义、版本、发布、按 run 解析、allowlist 校验、模型能力要求
    …              # 域包不拥有 skill；skill 与 tool 只以全限定名字符串交互

modules/<域>/surface/agent/tools/  # 工具归属包的适配面：单步原语（与 command/ 上下组合，互不 import）
    tools.go       # Tools() []toolapi.Spec + Invoke(ctx, Call) (Result, error)
    internal/…     # schema 生成 + 各工具 handler；可 import 本域实现，不 import 兄弟域

agent/                             # 第三根：路由表 + 审计 + 能力快照 + run 生命期；不含任何工具实现
assembly/agent.go                  # 唯一装配清单（顶层 `assembly/`，按用例一文件）
```

为什么这样切：契约放 `foundation/toolapi` 是因为**域包不能 import agent，agent 又必须路由到域**，契约一旦放 `agent/api` 立刻成环；放在无业务语义的 foundation 后，两侧都只依赖"协议"，agent 不必认识任何域。工具放 `surface/agent/tools/` 而不放 `api/`，是因为 `api/` 是业务契约（换工具实现不该要求消费者改测试），工具是它之上的适配面；`surface/` 本来就是三个实现边落点之一（§5），与 `store/`、`assembly/` 并列。

#### 6.4.3 契约形状

```go
// package toolapi —— foundation，无业务语义
type Name string // `<domain>.<resource>.<verb>`，如 canvas.node.write

type Approval uint8 // None / Always / ByPolicy；只声明形状，判定在归属包或 policy 快照

type Spec struct {
    Name         Name
    Version      int
    Surfaces     []string          // 允许并入的 run surface；空 = 平台通用
    Scopes       []string          // 例 "canvas.write"、"asset.read"
    InputSchema  json.RawMessage
    OutputSchema json.RawMessage
    Write        bool
    Approval     Approval
    Cost         CostHint          // 只做提示，不参与计费判定
}

type CostHint struct { Unit string; PerCall int64; Note string }

type RunRef struct { RunID, LeaseID, Surface, ScopeID string }

type PrincipalView struct { UserID, TenantID string; Roles []string } // 由 auth 铸造，toolapi 只承载

type Call struct {
    Name    Name
    Run     RunRef
    Caller  PrincipalView
    Args    json.RawMessage
    IdemKey string                // 写工具必填，归属包用它做幂等
}

type Content struct { Kind string; Text string; Ref string } // text / json / media 引用
type CostRecord struct { Unit string; Amount int64; Ledger string }
type Result struct { Content []Content; Cost []CostRecord }

type ErrorClass uint8 // Invalid / Denied / Unavailable / RateLimited / Internal
type Error struct { Class ErrorClass; Message string; Retryable bool }

type Provider interface {
    Tools() []Spec
    Invoke(ctx context.Context, call Call) (Result, error)
}
```

约定：`PrincipalView` 只是**转发载体**——agent 不许从密码、请求正文或 run 元数据反推 owner，只转发 auth 铸造的那一份；归属包在 `Invoke` 里仍要按自己的 owner/租约/scope 规则 fail-closed 复核（可见性 ≠ 授权）。

#### 6.4.4 路由契约与 run 级 catalog

- agent 侧只有一张**装配期构建、之后只读**的路由表 `map[toolapi.Name]toolapi.Provider`；`Invoke` 未命中一律返回 `Unavailable`，不做模糊匹配、不看 schema 文本。
- 审计固定记：工具名、run、surface、结果分类、耗时；`Args` 只按脱敏规则入日志，不做语义解释。
- **一次 run 的可见工具 = 平台通用 ∪ 本次 run 提交时声明的目标 surface**，装配期做并集，"canvas 的 tool = 平台通用 + canvas 自己的"是并集结果，**不在 canvas 内部再建第二份 catalog**。
- surface 只决定"能不能看见"，不决定"能不能改"；写工具的权限判定仍在归属包的 `Invoke` 内。

#### 6.4.5 工具归属与进入方式

（下表"归属包"包括 capability 与 business_domain；"域"在这里指"工具归属包"，不要求它是 business_domain。）

| 工具类别 | 归属包 | 工具落点（`surface/agent/tools`） | 并入哪些 surface |
| --- | --- | --- | --- |
| 平台通用（时间、搜索、文件/工作区、HTTP、memory） | `capability/tools` | 装配清单常驻（`Surfaces` 为空） | 全部 |
| 画布节点（读、写、批量、布局、资产绑定） | `canvas` | `modules/canvas/surface/agent/tools` | canvas；shortplay/drama 需要读面时显式登记 |
| 短剧 | `shortplay` | `modules/shortplay/surface/agent/tools` | shortplay |
| 电商 | `ecommerce` | `modules/ecommerce/surface/agent/tools` | ecommerce |
| 剧集 | `drama` | `modules/drama/surface/agent/tools` | drama |
| 资产 / 媒体 | `assets` | `capability/assets/surface/agent/tools` | 读工具并入 canvas/ecommerce/drama；写工具只给声明了资产写 scope 的 surface |
| 任务 | `task` | `capability/task/surface/agent/tools` | 全部（查询/取消类），提交类只给有派发权限的 surface |
| 生成 | `generation` | `capability/generation/surface/agent/tools` | canvas / shortplay / ecommerce / drama |

能力包与域包同形：`modules/<域>/surface/agent/tools/` ≡ `capability/<包>/surface/agent/tools/`，区别只在顶层目录（是否有业务所有权）。`tools/` 是单步原语适配，`command/` 是其上的批量组合编排；二者同属 `surface/agent/` 适配面、互不 import，`command/` 不持有第二条写路径、不进 `api/` 白名单（§9.4）。

#### 6.4.6 计费归属

LLM 上游 token 由 `agent` 记（它持有上游连接与用量）；工具产生的资源成本由**归属包提供金额与归属信息**，**落账动作在 `billing`**——归属包不写账本、不开账本表，只交“这次调用花了多少、算谁的”。两者写同一账本 API，彼此不互相调用。归属包不在 `Result.Cost` 里替别人记账，`CostHint` 也不参与计费判定。

#### 6.4.7 校验与制品

- `scripts/export-agent-tool-schema` 从装配清单导出 catalog → `agent/harness/TOOL_SCHEMA.json`；CI 测试逐字节比对（现有形状可沿用：离线 `ToolCatalog()` 不建 Host、不开 repository，只编译 schema）。新增/改名/改 schema 必须同批更新制品。
- skill 声明的工具名在装配期逐个解析；未知名直接构建失败，不进运行期。
- `SchemaVersion` 只在破坏性变更（改名、删字段、语义变化）时 bump，纯新增不 bump。

#### 6.4.8 禁止项（出现任一，"工具进 agent"这条设计即失效）

1. 运行时动态注册：`init()`、可写全局 map、目录/插件扫描。
2. 工具实现在 `agent` 包内（agent 只路由、审计、持有能力快照）。
3. 归属包的 `api/` 导出工具类型、工具名或 `surface/agent/tools` 的构造依赖。
4. skill 通过 import 域代码"发现"工具；skill 只认全限定名字符串。
5. worker 直连归属包、DB 或域凭据，绕过 `/internal-agent` 与 agent 路由。
6. catalog 落在进程级可变结构；装配清单之外再加任何"补注册"入口。
7. `agent`（含 registry）反向 import 任何业务域或 `surface/agent/tools`。
8. 在归属包内部建第二份 catalog 或自行算"平台 ∪ 本包"并集（并集只在装配期发生）。

## 7. 【新·目标】退化检测（全部脚本化，新实现第一天无 baseline）

*【旧·病灶】*：旧实现把退化写成了合法数字——架构守卫的 baseline（`architecture/baseline.json`、`capability_dependency_baseline.json` 等）只减不增，等于给病灶发了长期执照。新实现不继承任何 baseline。

| 指标 | 阈值 | 手段 |
| --- | --- | --- |
| 导出面形态 | 导出方法与 interface 同轴、单向、唯一构造入口；**跨轴导出、双向 interface、第二份通用能力实现即失败**（§4A.12） | AST 判轴一致性与双向性（`scripts/arch/export-surface.mjs`）；符号表只作报告，不作闸门 |
| 子包依赖表形态 | `New` 只有 1 个参数且为本包 `Deps`、禁变参/可选依赖（**capability 专属**：`backend/scripts/arch/g4_no_global_state.go:50` 的 `strict` 闸门）；`Deps` 每 interface 只含一条外部能力轴；**func 字段依赖袋只作 observe、不判红**（`backend/scripts/arch/g4_no_global_state.go:109`）；禁 `init` / `Set*` 后置注入 / 依赖入 `context`（**所有域**）（§4A.2–§4A.3） | AST 查 `New` 签名 + `Deps` 字段类型 + 黑名单（`init` / 包级可变 `var` / `sync.Once` / `Set*` 后置注入 / 依赖入 `context`）；函数字段袋只进 observe 报告 |
| **同域子包 import 白名单** | 子包 `internal/` 只能 import §4.2 DAG 白名单内的兄弟门面；**门面文件 `<sub>.go` 零兄弟 import**（**capability 专属**：`backend/scripts/arch/g5_subpackage_discipline.go:214`；`modules/` 放行，子包门面可按 DAG 组合兄弟）；禁 import 兄弟 `internal/`（编译期已拦，AST 兜底） | AST 扫每个子包 import 边 + 门面文件 import；越出白名单矩阵、或（capability 侧）门面文件出现兄弟 import → 失败 |
| **门面边 / 端口边分流** | `Deps` 字段若为兄弟包**纯值类型**（struct / alias，非 interface / 非 func）→ 应改走门面边直接 import；`T` 字段若为兄弟包具名类型 → 两种边都禁；**IO 能力名册**（真源 `backend/scripts/arch/g5_subpackage_discipline.go:36` 的 `ioRoster()`，共 11 个：`store` / `billing` / `assets` / `task` / `generation` / `audit` / `eventbus` / `policysettings` / `identity` / `db` / `sql`；**`payment` / `mail` / `provider` / `protocol` / `storagequota` / `channeladmin` / `announcements` / `logicalmodel` / `affiliate` 等当前不在名册**，其直连 IO 只由 DAG 白名单兜底）在 `internal/` 被直接 import 调用而非经 `Deps` → 失败 | AST 解析 `Deps` / `T` 字段类型所属包与种类；维护 IO 能力名册，扫 `internal/` 的 import + 调用形态；命中即报错并提示应改用的边 |
| **子包文件级性质判定**（§4A.13，2026-12-22） | ① 不变量子包根持 HTTP 传输（唯一豁免：传输中立的 `http.SameSite*` 值引用）；② SQL **语句字面量**出现在 `store/` 之外（`import "database/sql"` 之外的第二条路径，走 `foundation/sqldb` + `tx.Tx` 也拦）；③ 命名像生成物却没有 `// Code generated … DO NOT EDIT.` 标记 | AST + 文本扫描；落点见 `backend/scripts/arch/g5_subpackage_props.go`（`rule.go` 注册表内三条独立规则） |
| **同域邻接表唯一真源**（§4.2，2026-12-22） | 同域兄弟边在 `backend/scripts/arch/dag.txt` 之外再登记一份等价邻接表 → 第二份真源 | 包内邻接表与 `dag.txt` 双向比对；**登记真源只有 `dag.txt` 一处** |
| **门面纯度判定面**（§4A.1 / §4A.13，2026-12-22） | 不变量子包 `<sub>.go` 承载多条能力轴或持有具名状态字段；域根 `module.go` 承载多条能力轴 | **observe 通道（已接入）**：硬判仍只对 `facade.go` 生效（`backend/scripts/arch/g5_subpackage_discipline.go:63`）；observe 落点 `g5_observe_advisory.go:54` / `:55`（判定 `:125` / `:167`），先量化命中面再转硬判 |
| 跨域 import 图 | 只允许 `A → B/api`；禁 `A → B` 的任何非 `api/` 子包（含 `B/internal`、`B/store`、`B/node`） | `go list -f '{{.ImportPath}} {{join .Imports " "}}' ./modules/... ./capability/...` → 邻接表白名单 |
| blast radius | **通用判据（适用于域内任一子包的 PR）**：命中兄弟子包 = 0；命中 `api/` = 需标注。canvas 的具体口径：改 `modules/canvas/view/` 时，`git diff` **不得命中 `view/` 之外任何子包（含 `write/`、`submission/`、`read/`）**；**唯一例外**是 `api/` 下 DTO 的变更，且必须在 PR 说明里显式标注“契约变更，消费方需同步”。否则视为“读面被写核拉动”，退回重切 | `git diff --name-only` 前缀映射到“域根条目名”（`node/`、`store/`、`surface/http/` …） |
| 单包可构建 | 每域独立 job `go build && go test ./modules/<x>/...`；能力包同理 `./capability/<x>/...` | CI matrix，不跑 `./...` |
| deps 引用限制 | `api/deps.go` 接口只允许 `assembly/` 引用 | AST 引用方路径检查 |
| 前端 feature 入口 | 只允许 `import "@/features/x"`（`index.ts`），禁 `@/features/x/internal/*` | eslint `no-restricted-imports` |
| 目录黑名单 | 域根无 `domain/` / `application/` / `adapters/` / `ports/` / `shared/` / `common/` / `pkg/` / `utils/`；子包内无 `internal/shared` / `common` / `pkg` / `utils`。**后端递归任意深度**（`backend/scripts/arch/g5_subpackage_discipline.go:149` 的 `g5BlacklistDirs`）；**前端锚点 = 真实域根 / 包根**【已裁决·A】（实现提交 `da8a38987`）：同一份 8 名声明（`web/scripts/guard.mjs:1941` 的 `FORBIDDEN_DIRS`）——**【已取代·2026-12-23】8 名全部 `scope: 'any'`**（域根 + 子包内任意深度都判，提交 `eba2b3ab6`；原 `root` 档 / `any` 档的两档划分**已消解**），递归 walk 见 `:2049` 的 `walkForbiddenDirs`；**锚点集合** = `features/<x>/`（业务域层）+ `capabilities/<x>/`（能力包层）+ **显式登记的** `app/auth-scene/`（§7.12），域根集合**声明驱动**（标了 `role: 'domain-root-parent'` 的层，其每个一级子目录各算一个域根 / 包根，**扫描派生、不硬编码名字清单**；声明在 `web/scripts/guard.mjs:1970` 的 `SRC_LAYERS`，派生在 `:2029-2044`）；**架构自身登记的分层位置不按目录名判红**（`shared/` / `services/` / `lib/` / `foundation/` / `i18n/` / `styles/` / `app/` 含 `app/adapters/` / `capabilities/`）；**新增硬门**：`web/src/` 下一级目录须属于已登记的分层清单（`app` / `capabilities` / `features` / `foundation` / `i18n` / `lib` / `services` / `shared` / `styles`——**`contracts` 已删除登记**），清单外即红（清单与锚点集合同源派生自 `SRC_LAYERS`，不手抄两份；硬门在 `web/scripts/guard.mjs:2000-2013`），**【已取代·2026-12-23】`web/src/contracts/` 的【待裁定】登记已删除**（提交 `8086195f5`）：该目录若被重建由 `G41` **直接判红、无豁免**；`G41a`（待裁定层 observe）**机制保留**（`:2015-2026`），当前清单无待裁定层故不触发；**零业务代码迁移、零 import 改写**；`features/<x>/model/ports` 的 depth≥2 形态缺口**扩锚点解决不了**，仍归 D-TIGHT-09 另裁（原记的 `model/{ports,adapters}` 一侧中，**`adapters` 一侧已消名**为不变量目录 `model/run-request/`，提交 `3240c816b`；**`ports` 一侧亦已消名**为能力轴声明面 `model/axes/`，提交 `eba2b3ab6`——该侧**已消解**，见 `docs/design/gen2/open-decisions-2026-12-23.md` 的 OD-2026-12-23-03）；**「8 名任意深度全禁」候选口径已裁决并落地**（提交 `eba2b3ab6`；现行口径见根 `AGENTS.md §6`「目录黑名单（前端）」行） | 目录扫描，按“域根条目分类”判（`api/` / `facade.go` / `module.go` / 不变量子包 / `store/` / `surface/<消费者>`），字符串黑名单只做兜底 |

#### 7.1 守卫怎么判 import（门面边）与 `Deps`（端口边）：给 greenfield 的判定手册

> 本节是【新·目标】。目的：新实现第一天就没有存量约束人肉把关，必须让**守卫替人回答**“这里该直接 import 兄弟门面，还是该声明 Deps 端口”。§7 表里两条新守卫（同域 import 白名单 / 门面边-端口边分流）的判定逻辑在此展开。

**判定顺序（守卫按此顺序跑，命中即停）**：

| 序 | 检查对象 | 命中条件 | 判定 |
| --- | --- | --- | --- |
| 1 | `T` 的 struct 字段 | 字段类型是兄弟包的具名类型（`*refs.T` / `node.Value` 等值类型也算） | **失败**：两种边都禁持有；改函数内临时用或注入窄接口（§4A.5） |
| 2 | 门面文件 `<sub>.go` | 出现任何兄弟包 import | **失败**：门面只校验 deps + 转发，兄弟能力下沉到 `internal/` 或进 `Deps`（§4A.T1） |
| 3 | `Deps` 字段类型 | 是兄弟包的纯值类型（struct / alias，非 interface / 非 func） | **失败**：纯值直接 import 兄弟门面即可，不该包成端口（§4A.4 / §4A.5） |
| 4 | `internal/` 里的 import + 调用 | import 的是兄弟门面，且该兄弟**不在 IO 能力名册**，且 import 边在 §4.2 DAG 白名单内 | **通过（门面边）**：允许函数内临时用，只触及该兄弟门面的不变量操作 |
| 5 | `internal/` 里的 import + 调用 | import 的是兄弟门面，但该兄弟**在 IO 能力名册**（`store` / `billing` / `assets` / `task` / `generation` / `audit` / `eventbus` 等碰库、网络、账本、上游者），或该兄弟**不在 DAG 白名单内** | **失败**：改走端口边——自己 `Deps` 声明窄接口，装配注入（§4A.5） |
| 6 | `internal/` 实现 | 用类型断言 `x.(*other.T)` 拿兄弟实例、或 import 兄弟 `internal/` | **失败**：运行期 / 编译期穿透，两种边都禁（§4A.5） |

**口诀（给写代码的人，不用记表格）**：

> **“要不要在单测里伪造它？”** 要 → 端口边，进 `Deps`；不要 → 门面边，直接 import 兄弟门面。
> 再叠三条硬红线：**门面不 import 兄弟、字段不持有兄弟、内脏（`internal/`）不外露**。

**为什么需要名册而不是让人自觉**：greenfield 没有 baseline，但“import 一个兄弟门面”在编译期永远成功——编译器分不清“读一个纯值”和“直接落一次账”。IO 能力名册把后者从“靠人记得”变成“守卫拦下”：名册是显式清单（与 §6.2 的 adapter 注册表、§6.4 的 catalog 制品同口径），新增 IO 门面必须同步登记，否则守卫在 step 5 漏判。名册随能力包清单维护，不进 baseline（§7 开头：新实现无豁免）。

**第一天就要有的守卫产物**（与 §10 一致）：① 一份 IO 能力名册（文本/manifest，按能力包门面列举）；② step 1–6 的 AST 检查脚本，挂 CI；③ 每个子包至少一条门面边用例 + 一条端口边 fake `Deps` 用例，证明两种边都能写、且写错会红。`t.Skip` 跳过即按 §4A.11 登记债务，不许静默放行。

**第一天不许有 baseline 豁免**：greenfield 没有存量，也就没有理由往 baseline 加数字；阈值只能通过显式 PR 修改，并写明“为什么这个数字必须变大”。做不到的写成债务条目（ID / 证据路径 / 根因 / 临时方案 / 硬或软门禁 / 退出条件 / 负责人），不用“以后会重构”。

## 8. canvas1 的病灶 vs canvas2 的目标（纪律视角映射）

**【旧·病灶】**：canvas1 除了画布语义，还带着 `previs` / `director`、行表节点、`agentadapter` 暴露层、`materializer` / `mediaversions`，以及一个 12 方法的 `Host`（`canvas/host.go:14-27`）和一条 `Host.CanvasCommands()` 回环。这些**重写一律不做**（授权见 §3.7.3）。

**【新·目标】**：canvas2 只保留 README 已定的首批节点与三个门面（`Read` / `Write` / `Subscribe`），内部按九个不变量子包 + `store/` + `surface/` 组织。设计本体见 `canvas2/01-module-map.md` 与 `canvas2/05-facades-and-consumers.md`，此处只做**纪律视角**的映射，不复制全文。

**目标目录**（按 §4.1 的平铺口径）：

```text
modules/canvas/
├── api/            # contract.go / deps.go / dto.go / errors.go / contracttest/
├── facade.go       # Read / Write / Subscribe 三个门面的聚合出口（仅别名）
├── module.go       # New(deps) (*Module, error)
├── node/  slot/  refs/  view/  edge/  submission/      # 不变量子包（平铺）
├── write/  read/                                        # 写核 / 读面
├── store/          # 持久适配（单独一层）
└── surface/
    ├── http/
    └── agent/
        ├── tools/    # 工具通道（§6.4）
        └── command/  # 命令组合层：建立在 agent 面之上，产出普通 op（形态待定型，§9.4）
```

| 子包 | S1 公开面 | S2 内脏 | 它证明的是 |
| --- | --- | --- | --- |
| `node` | `Field` / `Defaults` / `Reconcile` | `internal/codec` | S3：值域唯一归口（零依赖、零端口），所以“共享”不需要新目录 |
| `store` | `Driver` + `Commit` | `internal/tx` | R3/S5：行级中性，只收字符串路径与值，从不认识业务类型 |
| `slot` | `Validate` | `internal/alias` | S1：一个方法守住一条不变量（四字段 + 写入期校验） |
| `view` | `New` + `Canvas` | `internal/{assemble,geometry,version}` | S6：改它不许牵动 `write` |
| `refs` | `New` + `Resolve` | `internal/{order,dedupe,trace}` | S1 + 表驱动测试：单一归一站，`Trace` 出不去 |
| `edge` | `Project` | —（纯函数） | S1：一个纯函数就是全部公开面 |
| `submission` | `New` + `View` | `internal/assemble` | 硬约束 5：只能经 `refs` 拿引用，不自己再解析 |
| `write` | `New` + `Apply` | `internal/{idem,cas,fieldwrite,slots}` | R1：`Command`/`Receipt`/`SlotWrite` 只在它的公开面 |
| `read` | `New` + `Canvas` + `History` | `internal/history` | 归属规则：`history` 归读面，`write` 不长读方法 |

> **【旧·病灶】以下三条是旧实现诊断（参照用），不是目标形态**——它们只回答“旧实现里哪几处偶然长对了、还差什么”，新实现的子包一律按 §4A 的规范重写。

仓库里已经“偶然长对”了三处，可作为落地前的现成参照：

- **`canvascommand`**：`plan` / `execute` / `gate` / `facade` 四个子包 + 一个只声明接口的 `ports.go`，自述“命令的计划/编排/门面层”。它的公开面已经长成 **S1** 的形状（`facade` 3 方法 + `Container` 12 个窄端口），S2 / S3 / S4 需逐条核对、S6（blast radius）未验证；**归属与形态待用户定型**（方向：agent 操作面**之上**的命令组合层——不是域内更内层组件、也不是第二条写通道；运行时编排归 agent 侧，canvas 域内只留声明形状），本稿不落设计（见 §9.4）。
  消费面实测：**13 处，全在 `canvas/**`**（`agentadapter/{canvasruntime,mediaflow,runops}`）+ **1 处 `agentreceipt`**（`canvasnew.go` 只借 `execute.Receipt` 类型），包外业务域 0 处。
  脚注：`codegraph` 报的“`Plan` 有 121 个调用方”是**按同名符号聚合**造成的误读——`provider/text/wire.go`、`drama/estimate.go` 里是自己定义的 `Plan` 字段/类型，并不 import `canvascommand`。
- **`taskadapters`**（旧实现诊断；**2026-12-17 已改判撤销顶层包，见 §9.2 第 3 条**）：`canvas` / `drama` / `ecommerce` / `media` / `shortplay` / `taskcenter` / `terminal` / `worker` / `workergrant` 九个适配器子包，共用 `task` 的契约——当时视为“一个契约 + N 个 adapter”的样板（与 §6.2 的 Provider 同构）。
- **`eventbus`**：`contract` / `frame` / `transport` / `bus` 四层切分方向是对的，但 `frame` 出现伪消费者（`application/zip` 借 `Flush()`），说明“层切得对”仍要配“接入清单”审查（§6.3）。

## 9. 边界判定台账：旧 → 新

### 9.1 总表（新归属 + 旧实现的错误形态）

调研手段：`codegraph status`（索引 6,808 文件 / 116,812 节点）+ `codegraph explore`/`callers` 定向 + `go list` 核对 import 边 + `Grep`/`Select-String` 核对行号。**只给“大致分法”，不逐文件枚举。**

> **口径警告**：`codegraph` 的 callers 计数**按符号名聚合**，同名符号会串号——本轮 `Plan` 就把 `canvascommand` 的 13 处虚报成 121 处。凡涉及“调用方数量”的结论，一律以 import 边（`Grep`/`go list`）为准，不以 `codegraph callers` 的数字为准。

> **`pricing` 一词的两义（读表前先分清）**：能力包行里的 `pricing`（如 `billing` 的 `Quote`）是“**它自己那笔钱**”，合法；**域包行里的计价子包一律不保留**（`ecommerce` 的 `pricing` 已按 §3.7.5 删除，改为 `basket` 映射子包）。

| 功能面 | 归哪个包（角色） | `api/` 应导出的 3 类接口 | 内部子包建议（名字 · 一行签名 · 不变量） | 主要依赖边 | 旧实现的错误形态（一句话） |
| --- | --- | --- | --- | --- | --- |
| 任务与运行态 | `task`（capability·全局控制面） | `Submit`/`Query`/`Cancel` + `Run` 契约 + 事件 DTO | `lease`（`Lease(fn)` 租约与续约）、`state`（`Transit(cur,next)` 状态机唯一边）、`idem`（`Claim(opID)` 幂等）、`route`（`Sink(target,result)` 幂等回写）、`admission`（`Admit(req)` 准入） | → `authz`/`billing`/`generation` 只经端口；消费者经 `TargetAuthorizer`/`ResultSink` | 状态机 / 租约 / 重试 / 幂等被各包各写一份；`creationplatform` 自带 runtime 与两张台账 |
| 画布 | `canvas`（business_domain） | 用 canvas2 已定 `Read`/`Write`/`Subscribe`，不重复设计 | `node`/`store`/`slot`/`view`/`refs`/`edge`/`submission`/`write`/`read`（见 §8） | 只经 `api/deps.go` 五端口 | `canvas/host.go:14-27` 的 12 方法 Host + `Host.CanvasCommands()` 回环（canvas1 的错误形态见 §8） |
| 项目 | `project`（business_domain） | `List`/`Read`/`Scope` | `catalog`（`List(scope)` 项目与画布索引）、`ownership`（`Owner(canvasID)` 归属判定）、`canvaslink`（`Links(id)` 只读关联） | → `canvas.api`（只读视图） | 归属与索引判断留在 handler，域内自己不判 owner |
| 短剧 | `shortplay`（business_domain） | `Read`/`Submit`/`ApplyResult` | `episodes`（`Load(id)` 集数树）、`extract`（`Apply(src)` 抽取应用）、`jobs`（`State(id)` 作业态）、`assets`（`Bind` 资产契约）、`settings`（`Defaults` 口径） | → `task.api`、`assets.api`、`canvas.api`（写回面） | 集数树与写回逻辑散在 handler，域里只剩转发 |
| 剧集编排 | `drama`（business_domain） | `EpisodeRead`/`ApplyAction`/`Job` | `episodes`、`cast`（`Looks(id)` 角色造型）、`segments`（`Plan(ep)` 分段配比）、`dispatch`（`Submit(seg)` 派发）、`estimate`（`Map(seg) []billing.QuoteItem`：片段 → 计费项的映射 + 编排，**不自己算价**，金额由 `billing.api` 返回） | → `task.api`、`billing.api`、`generation.api` | 自己算价（`estimate` 的 `Quote(seg)`） |
| 电商（目录/知识/技能） | `ecommercecatalog` + `ecommerceknowledge` + `ecommerceskills` → **建议合并为一个 `ecommerce` 域** | `Catalog` / `Knowledge` / `SkillCatalog` / `Basket` | `products`（`Get(sku)`）、`basket`（`Map(cart) []billing.QuoteItem`：购物车 → 计费项集合的**映射子包**，金额一律由 `billing.api` 返回）、`knowledge`（`Search(q)`）、`skills`（`Catalog()` 只读清单） | → `assets.api`、`generation.api`、`billing.api`；不 import `drama`/`shortplay` | 自造计价 `pricing`（`Quote(cart)`）+ agent 侧单独成包 |
| 电商 Agent | `ecommerceagent` → **建议降为 `ecommerce` 的 `surface/agent/` 适配**（不再单独成包） | 不再单独出 `api/` | —（适配面不需要子包纪律） | 只经 `agent`/`task` 的契约 | 单独成包并对外出 `api/` |
| 工作台（图片 / 视频 toolbox） | `workbench`（**产品域 / business_domain**，不是通用框架） | `Catalog` / `SubmitBatch` / `Gallery` | `catalog`（工具目录：kind / 分类 / 名称 + `InputContract`+`ReferenceSlot`（slot key、媒体类型、必填、上限）、`surfaces`、推荐序、样例）、`batch`（批次 ID + 序号：同批同序重投回原任务、改内容报冲突）、`views`（画廊分组 / 项目视图）、`governance`（**声明端口 + 消费** `audit` / `assets` / `policysettings`：管理员判定、资源访问签发、工具开关都是端口调用，**不自持 gate 实现**） | 现状**直接持有 `*repository.Repository` + 三个 gate 依赖**（又一个局部依赖袋）；重写形态 `modules/workbench/` + `store/` + `surface/{http,agent}`，gate 只留 `api/deps.go` 的端口声明 | 自持 gate 实现 + 直接持有 `*repository.Repository`（`service.go:31-37`） |
| 平台治理 | `platform` → **建议拆三**：`features`、`worker`、`policy`（审计并入 `audit`） | 不作为域包出 `api/` | `features`（`Resolve(flag)` 特性开关）；`worker`（`Runtime()` 调度/协调）；`policy`（`Limits(scope)` 运行时限额） | `platform/host.go` 现有 3 方法（`RequireAdmin`/`AppendAudit`/`ChannelConcurrencyLimit`）应拆到 `audit`/`authz`/`channeladmin` | 3 个方法横跨授权 / 审计 / 渠道并发，长成治理壳 |
| 创作受理（跨应用提交合同） | `creationplatform`（**判定：拆**，见 §9.3） | 撤销后不单独出 `api/`；`/platform/v1` 若必须保留，降为 handler 侧投影/组合 | （旧）含 quote/snapshot/event page 搬运清单，见 9.1.1 | 现状向 `task`/`generation`/`logicalmodel`/`provider`/`platform`/canvas 命令一齐伸（§9.3.1）；撤销后这些边全部消失 | 自带 runtime + store + `/platform/v1`；同一幂等不变量两张表 |
| 画布命令协议 | `canvascommand`（**状态=待定型**；定位已定：**agent 操作面之上的命令组合层**——批量命令拆成普通 op、经同一写路径下发，不是域内更内层组件、不是第二条旁路通道；声明形状可落 `modules/canvas/surface/agent/command/`，不是域包、不是能力包、不进 `api/` 白名单；见 §9.4，不算结论） | 现状 `Plan`/`Execute`/`Approve` 别名到 `facade`；定型后进 `surface/agent/command/`，不进 `api/` | —（方案待用户定型，本稿不落具体设计） | 现状消费面 **13 处全在 `canvas/**`** + 1 处 `agentreceipt`（§8 脚注）；`Host.CanvasCommands()` 这条回环随定型一并裁定 | 不拥有表却被当横向协议用；`Host.CanvasCommands()` 反向构造 `commands.Service` |
| Agent worker 与其适配 | `agent`（第三根）+ `agentcontext`/`agentmemory`/`agentprofiles`/`agentreceipt`（capability） | `Run`/`Tool`/`Approval` 契约 | 按 `agent` 根 `ports.go` 既有 45 子包收口；`canvas/agentadapter/*` 属**适配面**，应移到 `modules/canvas/surface/agent/` | 只经 `/internal-agent` HTTP 契约 + `eventbus/api` | 适配器混在 `canvas/agentadapter`；`agent` 根 `ports.go` 45 子包 |
| 身份 / 授权 / 登录 | `auth`/`identity`/`authz`/`access`/`emailidentity`/`sms`（capability） | `Principal` 铸造、`CanWrite`/`Can`、会话与验证码 | `auth`: `session`/`token`；`authz`: `grant`/`target`；`identity`: 纯类型（无子包） | 单向被消费；`authz` 不 import 任何业务域 | 授权判定散落到各域：自己判 role、自己拼 `OwnerScope` |
| 计费与支付 | `billing`/`payment`/`referral`（capability） | `Charge`/`Refund`/`Quote`、`ValidatePublicBaseURL` | `pricing`（`Quote(sel)`）、`ledger`（`Post(entry)` 唯一账本写）、`refund`（`Boundary(task)` 退款边界） | `task` 调 `billing`（经端口），不反向 | 计价被各域各写一份（drama / ecommerce） |
| 资产与媒体 | `assets`/`storage`/`transcode`/`poselibrary`/`inspirations`（capability） | `Resolve`/`Register`/`URL` | `registry`（`Register(asset)`）、`url`（`FileURL()` 单一签名）、`versions`（`Pin(v)` 版本钉住） | → `storage`；`assets` 不 import 业务域 | 资源 URL 自拼、媒体元数据自探测 |
| 生成与协议 | `generation`/`protocol`/`provider`/`providercatalog`/`logicalmodel`/`channeladmin`/`outbound`/`prompts`（capability） | `Execute`/`Capabilities`/`Adapter` 注册表 | `generation`: `capability`/`submission`(冻结)/`engine`；`protocol`: `adapter`/`registry`/`manifest`；`provider`: `text`/`image`/`video`/`audio`/`transport` | `generation` → `protocol`；`provider` 实现 `protocol.Adapter` | 前端 provider 分派 ≥3 处（`image/video/audio.ts` 的 `apiFormat` 分支） |
| 事件与同步 | `eventbus`/`eventsync`/`correlation`（capability） | `Publish`/`Subscribe` + `Event`/`Cursor` | `log`（`Append` 持久追加 + 游标）、`gaps`（`Check` 缺口显式报错）；`surface/sse/` 只做帧 | 业务域只 import `eventbus/api`；`eventbus` 不 import 任何业务域（§6.3） | 各端点各自手搓 SSE 帧与游标 |
| 技能与工具合同 | `skills`/`tools`（capability） | `Catalog`/`Invoke` + 工具 schema | `catalog`（`List(scope)`）、`schema`（`Export()` 与 `agent/harness/` 制品比对） | `agent` → `skills.api` | 工具清单在 agent 侧，域工具没有统一落点 |
| 策略与配置 | `policysettings`/`config`/`appearance`（capability） | `Get`/`Set`/`Snapshot` | `snapshot`（`Load()` 只读快照）、`effective`（`Resolve(scope)` 合并顺序唯一） | 只被读；反向无依赖 | 限额读 env、特性开关散在各域 |

#### 9.1.1 【旧·病灶】旧实现证据（表后附注，全部是旧事实）

**§9.1 三处按 §3.7.5 判例修订的说明**：`ecommerce` 的 `pricing`（`Quote(cart)`）、`drama` 的 `estimate`（`Quote(seg)`）、`workbench` 的 `governance`（自带 gate 实现）在**旧实现**里就是“域内自算价 / 自持 gate”，**重写不再保留**——计价与 gate 一律消费 `billing` / `audit` / `assets` / `policysettings` 的 `api`，域里只留映射与编排。三行按判例修订后，域内不再出现“某个能力的实现”或“它自己那笔钱怎么算”。

**`workbench` 旧实现证据（重写后不自持 gate）**：以下全是**旧实现的证据**，只说明病灶长在哪；重写后 `workbench` 只保留 `api/deps.go` 的端口声明（`audit` / `assets` / `policysettings`），不持有 gate 实现。证据：`workbench/service.go:21`（`AdminGate`）、`:26`（`ResourceAccessIssuer`）、`:31`（`repo     *repository.Repository`）、`:32-34`（`admin` / `access` / `features` 三个 gate 字段）、`:37`（`New(repo, admin, access, features)` 签名）；`workbench/features.go:5`（`FeatureGate`）；`workbench/tasks.go`（445 行：批次 ID + 序号、同批同序重投回原任务、改内容报冲突）；`workbench/project_views.go`、`workbench/catalog_views.go`（画廊分组 / 项目视图）；`workbench/seed/catalog.json`（工具目录样例数据，约 34KB）、`workbench/seed.go:39`（种子导入走 `repo.Transaction`）。**结论**：它是**产品域**，不是“通用框架”；批次台账语义本来就在这里，因此 §9.3.4 的批量提案落点只指向 `workbench`，不引入任何虚拟的 `production` 域。

### 9.2 【新·目标】边界含糊包的处理判断

1. **`platform` → 应拆**。`host.go` 只有 3 个方法却横跨授权、审计、渠道并发：这 3 个能力各有明确归属（`authz` / `audit` / `channeladmin`），留在 platform 只会让 platform 变成“什么都插一手”的治理壳。拆后 `features`/`worker`/`policy` 各自成 capability，`platform` 本身可以消失。
2. **`ecommerce*` 四包 → 合一域 + 降一个**。`ecommercecatalog`（商品/定价）、`ecommerceknowledge`（知识）、`ecommerceskills`（技能清单）共享同一份数据所有权与同一条变更节奏，是“80% 一起改”的典型；`ecommerceagent` 是 agent 侧适配，应降为 `ecommerce` 的 `surface/agent/` 适配，不再单独出 `api/`。
3. **`taskadapters` → 保留，但不是域包**（**2026-12-17 改判：撤销顶层 `capability/taskadapters`，见下方「改判」**）。它是“一个 task 契约 + N 个 adapter”的合法多实现结构（与 §6.1 判据 6 同形），应显式登记为“适配器集合”，其子包不需要对外 `api/`，只实现 `task` 的 `TargetAuthorizer` / `ResultSink`。

   **改判（2026-12-17，用户批准的 R02a）**：撤销顶层 `capability/taskadapters`，**不建兼容层、不建 `task/adapters` 目录**。原“适配器集合”里实际只住着两件属于 `task` 能力自身不变量的适配：目标授权协调与结果投递路由——它们不是多个业务域的 adapter，而是 task 对外端口在本能力内的唯一实现。新目标：①目标授权协调移入 `task/authorization`（`authorization.New(authorization.Deps{Targets, Resolver, Now})`），Identity 继续做实际授权与 Grant 签发，业务域经 `TargetResolver` 解析 owner/epoch，提交与取消共用同一授权语义，Task 不依赖业务模块；②`SinkRouter` 与 `assembly.taskSinkTable` 收敛到 `task/delivery` 的唯一 `*delivery.Router`（零值可用，`Register`/`Deliver` 并发安全，构造后注册对已注入的 Task 模块立即可见，缺失/重复注册显式失败），assembly 只负责注册和注入，业务方处理回写，不复制注册表。理由：同一 task 端口在 `taskadapters` 与 `assembly` 两处各有一份，且它只服务 task 自身语义，不符合通用层准入的“同协议多域消费”；把它挪进 `task` 子包后组合根仍只做装配，无第二份 task 语义。被放弃的目标：把 `taskadapters` 作为独立“适配器集合”长期保留、允许业务适配器目录继续增长。回到旧选项的条件：不恢复；若将来出现真正的“同一 task 契约被多个独立业务能力以不同实现方式适配”的场景，应作为新的子包在能力归属判定中单独申报，而不是恢复兼容目录。
4. **`creationplatform` → 拆**。它不是一个能力，而是两块台账 + 一套自带 generation runtime + 一个 HTTP 面；拆法与归位见 **§9.3**。
5. **`canvascommand` → 本节不判定**。归属与形态**待用户定型**，方向见 §9.4；本稿不落具体设计，也不在正文给候选方案。

**按 §3.7 复核后的结论（只加复核判定，不改上文结论）**：`platform` 拆三 —— **仍成立**（3 个方法各自对应通用能力 `authz` / `audit` / `channeladmin`，没有领域语义）；`ecommerce*` 合一 + `ecommerceagent` 降为 `surface/agent/` —— **仍成立**（商品/知识/skill 清单是同一份目录语义，agent 侧只是适配面）；`creationplatform` 拆 —— **仍成立**（它复制的正是 `billing` 的 `Quote`、`task` 的幂等键、`logicalmodel`+`generation` 的模型能力，§3.7.1 判据 2 的“自己算钱 / 自己做幂等键 / 自己推模型能力”三条全中）；`taskadapters` 保留为适配集合 —— **2026-12-17 改判为撤销顶层包**（授权协调归 `task/authorization`、投递路由归 `task/delivery`，见 §9.2 第 3 条「改判」）。**需调整的**：`workbench` 的定位在此原则下更清楚——它拥有独特的批次/目录/视图语义（薄），而 `AdminGate` 审计、资源访问签发必须消费 `audit` / `assets`，不是自己实现。

### 9.3 【新·目标】creationplatform 判定：拆

> **【旧·病灶】9.3.1–9.3.3 三节全是旧实现证据**（规模、两张表、四条真实路径），只用于支撑 9.3.4 的**判定**；它们**不是**新实现的目标形态——目标形态见 9.3.4 的归位表。

#### 9.3.1 它实际是什么（规模、层次、表、对外面）

| 维度 | 现状 | 证据（文件:行） |
| --- | --- | --- |
| 规模 | 6,846 行（含测试），生产约 4.5k | `creationplatform/**` |
| 编排层 | `Service.Submit` / `Service.Quote` / `Service.ModelCatalog`，外加 `PrepareSubmission` | `application/generation_runtime.go:72`；`application/generation_runtime_rules.go:132`；`application/model_catalog.go`（96 行） |
| 自带 generation runtime | 提交前规则 248 行 + runtime 190 行 + catalog 96 行：**它自己就在做“生成前校验/快照/模型可选集”** | `application/generation_runtime_rules.go`（248 行）、`application/generation_runtime.go`（190 行） |
| 自带持久层 | `store/creation_store.go` 295 行（域内自持 store，非 `adapters/`） | `store/creation_store.go:10-19` |
| 两张表 | `platform_submissions`、`creation_submissions` | `model/models_creation_platform.go:7-26`；`model/models_creation.go:27-47` |
| HTTP 面 | `/platform/v1`（生成 / 提交 / 回放 / 快照） | `handler/creation_platform.go:17-20,44,56,74,86,99,117-120,137` |
| 依赖方向（向上） | 同时 import `task`、`generation`、`logicalmodel`、`provider`、`platform`、canvas 命令、`repository` | `application/application.go:13`；`application/generation_contract.go:6`；`generation_runtime_rules.go:7,10`；`facts.go:17,19`；`store/creation_store.go:10-19` |

一条读法：**一个包同时往下自持 store 与两张表、往上借六个包的实现、对外还开一个 HTTP 面**——它不是“一条规则、多消费方”的能力包形状，而是“带库 + 带 HTTP + 带编排”的平台壳。

#### 9.3.2 它真正拥有的两个不变量（都是台账）

1. **`platform_submissions`：跨应用提交幂等台账。** 守的不变量是“同一 `op_id` 重放只产生一次副作用”。行由 `canvas/platform_submission.go:15` 构造，写入发生在 `task/task.go:166`——**在 task 的同一个事务里插**。
   关键证据：`task` 自己已有同一条不变量，且已闭环——`task/controlplane.go:113-114` 在同事务里 authorize + 幂等 + 落库，幂等键表见 `model/models_task.go:140`（`task_idempotency`）。
   **同一个不变量在两处各有一张表，是拆分的第一条理由**：它应当只有一张表、一个写路径。
2. **`creation_submissions`：批量提案台账。** 守的不变量是“一次批量提案的版本、报价签名与撤销点”。字段见 `model/models_creation.go:27-47`。
   这是**产品语义**（一次生产提案的生命周期），不是生成协议、也不是任务状态机——它属于产品域，不属于“受理合同”。

**它没有的不变量**：`Quote` 是 `billing` 的计价规则、`ModelCatalog` 是 `logicalmodel`+`generation` 的模型可选集、`snapshot`/event page 是 `task` 的运行态读面、replay 是 task 幂等键的读面。这四样都是**别人的不变量在它这里被复制了一份**（§9.3.1 的“向上 import 六个包”就是物理证据）。

#### 9.3.3 四条真实提交路径（现状）

| # | 路径 | 入口 | 中间包 | 落点 | 现网状态 |
| --- | --- | --- | --- | --- | --- |
| 1 | `POST /api/tasks` → task 控制面 | `handler/routes.go:44` | `handlerBoundaryAdapter.SubmitTaskRaw`（`cmd/server/handler_boundary.go:49`）→ `Host.TaskApplication.SubmitTask` | `task/controlplane.go:113-114`（同事务 authorize + 幂等 + 落库，键表 `model/models_task.go:140`） | **唯一现网主链，不经 creationplatform** |
| 2 | `/platform/v1/generations` | `handler/creation_platform.go:17-20,44` | `cp.Service.Submit`（`gateway.go:24`）→ `PrepareSubmission`（`generation_runtime_rules.go:132` → `generation_runtime.go:72`） | 自持 runtime + `platform_submissions` | **前端零调用**（`web/src/sdk/creation-platform/*` 无任何 import） |
| 3 | canvas 借 `cpapp` 编排 | — | `canvas/application/task_admission.go:5-9` 直接 import `cpapp` + `task` | 台账行 `canvas/platform_submission.go:15` 构造 → `task/task.go:166` 在 task 事务内插入 | 活路径，但**实质已落到 task** |
| 4 | 短剧 / 电商只借纯函数与类型 | — | `drama/platform_submission.go:7,15` 借 `cp.BusinessRef`；`shortplay/service_image.go:229,256` 借 `cp.DeriveImageOperation` | 无表、无 runtime、无 HTTP | 借用面**只需 DTO 与纯函数** |

四条路径的结论：**真正的写入只有一个落点（task 事务）；creationplatform 只在 #2 是“主”，而 #2 没有前端消费者；#3 已经借 task 落库；#4 只需要类型。** 一个包对三条活路径都没有不可替代的贡献。

#### 9.3.4 结论：**拆**，三块归位

| 块 | 归位 | 依据 |
| --- | --- | --- |
| 幂等台账（`platform_submissions`） | **`task`**，在既有幂等键上**加列**，不新增能力 | 同一不变量已在 `task/controlplane.go:113-114` + `task_idempotency`（`model/models_task.go:140`）闭环；§4.3 问题 2“写路径唯一” |
| `Quote` / `snapshot` / event page / `ModelCatalog` | `Quote` → `billing.api`（**域只提供归属与计费项，金额由 `billing` 计算**）；snapshot / event page → `task.api`（**读面只做转手与投影，不自算、不自存**）；`ModelCatalog` → `logicalmodel` + `generation.api`（`generation/engine.go:68`、`generation/deps.go:115` 已是现成入口） | 各自都是别人的不变量，本包只是复制 |
| 批量提案 + 报价签名 + 审批撤销（`creation_submissions`） | **`workbench`**（产品域；批次 ID + 序号台账已在 `workbench/tasks.go`） | 产品语义，不是协议语义；§4.3 问题 1“一句话说出不变量”。**钱 / 配额不在此落点**：实际扣费只经 `billing.api` 记账，`workbench` 不自己计价（否则又长第二份 `Quote`） |
| `/platform/v1` | 若必须保留 → **降为 handler 侧投影/组合**（§0.1 术语），把多端口拼成一条 wire 合同，不养域包 | 对外合同需求 ≠ 需要一层域包 |

**硬门禁（不可让渡）**：撤销的收益来自“task 只多一列”。**一旦把 `Quote` 或 `ModelCatalog` 也搬进 `task`，task 立刻变成能力并集（能力 + 计价 + 模型目录），从控制面变成新的 Host**——这条与 §3 R2、§6.1 判据 6 同级，触及即判定方案错误，不进入实现。

#### 9.3.5 代价（四条）

1. **表迁移 + 幂等语义合并**：`platform_submissions` 并入 task 幂等键，要回答“合并后 `op_id` 与 scope 谁是唯一键”，并写迁移 + 回滚脚本。项目未上线（`AGENTS.md` §1），无生产数据，成本主要在判定口径而非数据量。
2. **wire 冻结**：`/platform/v1` 的 URL 语义若曾对外，撤域等于换主；需 handler 侧投影保 URL 与响应形状不变，否则要同步 `openapi.yaml` 与 `openapi-route-baseline.txt`。
3. **canvas 必须先有替代路径**：`canvas/application/task_admission.go:5-9` 直连 `cpapp`，撤销前必须让它只走 `task.api` + `generation.api`；否则 canvas 无法提交，等于制造环或再造一个“穿门面”的调用。
4. **`creation_submissions` 的两处写入要一次搬**：`canvas/platform_submission.go:15` 与 `task/task.go:166` 的插入必须同一批 PR 搬完，不能分两次——分两次就是两份真相（`AGENTS.md` §10 反模式“先迁后补”）。

#### 9.3.6 存疑（两条，未拍板）

- **`/platform/v1` 是否对外承诺过**：若从未对外（无 SDK、无文档、无第三方调用），可直接删 handler 而不建投影层，代价 2 消失。
- **`creation_submissions` 的 Run 在 handler 里找不到入口**：`handler/creation_platform.go` 只有 submit / quote / replay / snapshot 路由，未见批量提案 Run 的入口。**若无入口**，这一块不是“迁产品域”而是“从来没有被使用”，结论可升级为**撤销 + 只搬幂等列**（`Quote`/`ModelCatalog` 同样按上表归还，不往 `workbench` 迁）。

### 9.4 待裁定 / 暂缓（不硬凑）

- **`canvascommand`（状态：待定型——定位已定，落点与运行时归属未落）**
  - 三个门面（`Read` / `Write` / `Subscribe`）是**业务契约面**；`Surface=agent` 只是 `Write.Command` 上的来源维度，不构成第四个门面。
  - **op 是画布后端唯一操作单位**：一次意图 = 一条 `Command` = 一次 `Write.Apply`。`user`（前端）/ `program`（回写）/ `agent` 三个操作面**同级**映射到同一 op 形状——同一写路径、同一字段声明校验、同一回执与冲突语义；不同级的只是各面声明的可写字段、词汇表来源与 agent 审批环节。
  - 定位：canvascommand 是**agent 操作面之上的命令组合层**（composition layer above the agent surface）。它把一次声明式批量命令拆成一条或多条普通 op，经 `Surface=agent` 走**同一条**写路径下发；**不是域内比 tools 更靠内的组件，也不是与 tools 并列的第二条旁路通道**。
  - 分层：`tools/` 是单步原语适配；`command/` 是其上的批量编排。**plan / execute / gate 的运行时状态、审批闸门与断线恢复调度归 agent 侧**，不留在 canvas 域；域内只保留命令词汇、字段白名单与 `Command` 形状的对应关系。
  - 落点：声明形状可落 `modules/canvas/surface/agent/command/`，与 `tools/` 同属适配面、互不 import；若后续裁定批量词汇也归 agent 侧，则域内不建该目录。它**不是域包、不是能力包、不进 `api/` 导出白名单、不持有命令台账表**。
  - **待定型的内容**：命令词汇表、审批 gate 的判定归属、运行时编排的具体目录，以及"哪些操作只走 tool、哪些走组合命令"的重叠边界。
  - 约束：本稿**不落具体设计、不改代码**；**不在 R1–R6 / S1–S6 里为它开写路径例外**——它是组合层，纪律只要求它不破坏两级边界，不给它补条款。
- `inspirations`、`poselibrary`、`jianying` 归属：像素材类 capability，也可能该并进 `assets` / `workbench`，需要一次数据所有权核对再定。
- `timeline` / `durablejob` / `retrypolicy` 与 `task` 的关系：若它们是 task 的租约与重试的公共实现，应作为 `task/internal/*` 或独立 capability，不宜与 `task` 平级。
- ~~`drama` 与 `shortplay` 是否应共享一个 `episodes` 域~~ **已关闭（2026-12-21）：shortplay 已退役，统一由 drama 承担，共享 episodes 问题不适用**（见 `debt-rulings-2026-12-21.md` §5）。
- `creationplatform` 两条存疑（`/platform/v1` 是否对外承诺；`creation_submissions` 的 Run 入口是否存在）见 §9.3.6。

## 10. 新实现第一天做 / 不做 与债务口径

**与旧项目无关**：旧项目里已有的能力、目录、测试、部署一律**不作为“已做”抵扣**；本节只回答“从零开始的第一天要写什么”。

**【新·目标】新实现第一天就做**：域包 `api/` 四类导出、`api/deps.go` 端口、`api/contracttest`、域内子包门面（S1–S6）、四种守卫脚本（§7）、`assembly/` 按用例切文件、`modules/<域>/{facade.go,module.go}`。

**【新·目标】新实现第一天不做**（即旧实现里必须消失的那些东西）：跨域 `shared` 包、**通用消息中间件 / 多轴插件框架**（事件总线仍作为**单轴能力包**合法，§6.3；协议适配亦合法，§6.2）、运行时动态注册、域根再加 `domain/` / `application/` / `adapters/` 这类技术分层目录（§4.1）、为未出现的消费者预留端口、为旧字段写兼容层（项目未上线 cutover）。

> **【旧·病灶】下面几条是旧实现的交付事实**（`platform` 三个方法横跨授权 / 审计 / 渠道并发三条能力轴、`creationplatform` 双表双写、`canvascommand` 的编排状态留在域内并靠 `Host.CanvasCommands()` 反向构造 `commands.Service`、前端 provider 分派散在 3 处以上），登记为**软门禁债务**；新实现不继承它们，只把它们当作“不许再长出来”的对照。

**债务口径**：每条债务必须有 ID、证据路径、根因、归属、影响路径、临时方案、硬/软门禁、退出条件、负责人。硬门禁（安全边界、owner 归属、跨账号隔离、幂等、租约、计费退款、数据完整性、密钥脱敏）触及即必须绿，不得用 skip 或放宽断言转绿；旧实现遗留的 `platform` 三轴混装、`creationplatform` 的幂等台账双表双写（§9.3.2）、`canvascommand` 编排状态留在域内（§9.4，退出条件：运行时编排移出域包、域内只留声明形状）、前端 provider 分派未收口，以及**任何域内出现 §3.7.2 表里的“第二份通用能力实现”**，都应作为**软门禁债务**登记，而不是“以后重构”。