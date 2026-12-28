# 粗台账 02 · 隐式不变量·结构类（2026-12-25）

> 范围：隐式不变量·结构类粗记账（字符串键分派、时钟与随机注入、并发与事务边界、授权图路径、注释台账比对），素材为任务方实测给定口径。
> 口径：粗记账；每条 ≤5 行（1 行标题 + 4 行字段）；状态一律 `待分诊`；不含修复方案。

## OPT-I-01 · 字符串键注册/分发表
- 现象：`map[string]` 实测 1505 处 / 246 个生产文件，重点为 value 是 func / 接口的字符串键注册/分发表（按字符串命中分派路由、工具、skill、动作等）。
- 线索：仓库级 AST 统计；既有守卫 G1 导出面、G2 依赖方向不覆盖字符串键分派；既有台账：无直接对应条目（DEBT-CANVAS-AX-02 词表两份属声明真源议题，已结项）。
- 候选扫描方式：AST 枚举 `map[string]` 字面量，按 value 类型（func / interface / 具名接口）筛出分发表候选，再核其 key 是否有声明真源。
- 状态：部分成立
- 分诊：部分成立 — 绝大多数 map[string] 为瞬态值表，真注册表键取自 api/ 常量且 fail-closed；残余是无专用守卫枚举注册表声明真源（含数字修正）（详见 [triage-02-implicit-invariants-structural.md#OPT-I-01](../Archive/opt-ledger-2026-12-25/triage-02-implicit-invariants-structural.md#OPT-I-01)）

## OPT-I-02 · 时钟与随机注入（含 os.Getenv 口径）
- 现象：`time.Now()` 49 处 / 24 文件（logicalmodel/store 8、channeladmin/store 5）；`os.Getenv` 仅 `cmd/server/main.go` 11 处，时钟与随机源未见走注入端口。
- 线索：`backend/scripts/arch/rule.go` 现有守卫无时钟/环境变量注入项；G8 只管定时轮询，不覆盖 `time.Now()` / `getenv`；既有台账：无直接对应条目。
- 候选扫描方式：AST 统计 `time.Now()` / `os.Getenv` / 随机源调用点，按域与 store 分层归集，标出应经 `api/deps.go` 端口注入的候选。
- 状态：部分成立
- 分诊：部分成立 — foundation/clock 与 id 注入端口已落地；残余少量 store 时间戳直写 time.Now()，env 读取仅在装配根（设计口径）（详见 [triage-02-implicit-invariants-structural.md#OPT-I-02](../Archive/opt-ledger-2026-12-25/triage-02-implicit-invariants-structural.md#OPT-I-02)）

## OPT-I-03 · 并发与状态边界（共享可变/后台协程 + 事务边界与成对操作）
- 现象：`sync.(RW)Mutex` 28 处 / 21 文件、`go func` 11 处 / 8 文件；事务边界 `.Atomic` 90 处 / 27 文件，伴 reserve→complete、quote→charge、upload→confirm 等成对动词，配对与并发归属未显式记账。
- 线索：G4 no-global-state 管 init/var/sync.Once/后置注入，不覆盖 Mutex 实例与后台协程；G5-IO-ROSTER 管 IO 能力直连；既有台账：DEBT-CANVAS-AX-01（outputs 并发回写非原子）属同类并发语义，已在 canvas 轴台账。
- 候选扫描方式：AST 枚举 Mutex / `go func` / `.Atomic` 调用点；配对动词按方法名前缀（reserve/complete、quote/charge、upload/confirm）做词表配对与账本落账核对候选。
- 状态：部分成立
- 分诊：部分成立 — 计数复核一致；生产 Mutex/协程均受内聚约束，配对操作归能力包状态机；残余是无守卫枚举 goroutine/Mutex 不变量（详见 [triage-02-implicit-invariants-structural.md#OPT-I-03](../Archive/opt-ledger-2026-12-25/triage-02-implicit-invariants-structural.md#OPT-I-03)）

## OPT-I-04 · 授权图路径
- 现象：303 个 HTTP handler / 28 文件；授权判定应沿 route→handler→authz 图路径核验，而非字符串命中；误报样例：26 个文件不含 `Authorize(` 字样，但抽查有 guard 注入。
- 线索：`surface/http/` 适配面 + `assembly/` 接线；G3 deps 端口引用面不覆盖 handler 级授权路径；既有台账：无直接对应条目。
- 候选扫描方式：从路由注册表出发构图（route→handler→authz 端口/注入），逐边核授权落点；对不含 `Authorize(` 字样的文件回查 assembly 注入与 guard 包装，避免字符串扫描误报。
- 状态：部分成立
- 分诊：部分成立 — 授权机制 fail-closed 已落地（admin 集中闸门 + 注入 Authorizer）；残余是无静态图核验 route→authz 边，字面量扫描不可靠（详见 [triage-02-implicit-invariants-structural.md#OPT-I-04](../Archive/opt-ledger-2026-12-25/triage-02-implicit-invariants-structural.md#OPT-I-04)）；2026-12-28 降回 advisory（仅保留 `G5-OBS-ROUTE-AUTH` 观测通道与 `route-auth-public.txt` 理由台账；原分诊记录见归档文件）；声明式路由表/assembly 薄包装结构改造只记账不施工，记 OPT-I-06

## OPT-I-05 · 注释/台账比对（已知缺口注释）
- 现象：注释/台账比对口径下，已知缺口注释仅 3 文件 4 处；其余缺口尚无注释或台账登记，本条只记命中数，不逐文件取证。
- 线索：`docs/design/gen2/technical-debt-ledger.md` 既有 DEBT-CANVAS-AX-* / D-* 编号空间；本次仅粗记注释侧命中数。
- 候选扫描方式：按注释标记（`//arch:` / 缺口/待补字样）与台账条目做双向比对，列出未登记缺口与未落地注释候选。
- 状态：不成立
- 分诊：不成立 — 未发现真实 TODO/FIXME 缺口注释，已知缺口已分两处台账登记；arch 标注为守卫豁免（详见 [triage-02-implicit-invariants-structural.md#OPT-I-05](../Archive/opt-ledger-2026-12-25/triage-02-implicit-invariants-structural.md#OPT-I-05)）

## OPT-I-06 · 结构改造：声明式路由表 + assembly 薄包装（授权列为声明列，守卫从表派生）
- 现象：路由注册散落在 assembly 各文件的 `out.Routes.Handle(...)` 与各 surface/http 的 `ServeHTTP` 的 switch / `r.URL.Path ==` / `HasPrefix` 分支；当前只能靠守卫静态推导 route→handler→授权原语可达性；公共路由与授权归属没有单一声明面。
- 线索：2026-12-25 曾升硬判 `G5-ROUTE-AUTH`，2026-12-28 降回 advisory（仅保留 `G5-OBS-ROUTE-AUTH` 观测通道与 `route-auth-public.txt` 理由台账）；改造方向是声明式路由表把授权作为声明列（每条 route 声明 auth 策略 user/admin/public + 一行理由）、assembly 改薄包装不再手写 `Routes.Handle` 与逐条 authorize 闭包、守卫改从声明表派生（核声明列与实际 handler 授权一致）。
- 候选扫描方式：统计 assembly 路由注册点与各 surface/http ServeHTTP 分派分支，核每条 route 能否从声明表派生（当前无声明面）。
- 状态：记账/待裁定
