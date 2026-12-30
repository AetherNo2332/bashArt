> **归档头**：原路径 `docs/design/gen2/opt-ledger-2026-12-25/triage-02-implicit-invariants-structural.md`；归档日期 2026-12-28；历史分诊过程稿（只读参照）。
> **现行入口**：[`../README.md`](../README.md)（Archive 现行入口索引）；本台账现行结论入口见 [`../../opt-ledger-2026-12-25/README.md`](../../opt-ledger-2026-12-25/README.md)。
> **说明**：正文原样迁移，判断与证据保留当时口径，不作为现行判据。

# 分诊 02 · 隐式不变量·结构类（2026-12-25）

> 输入：02-implicit-invariants-structural.md（OPT-I-01…05）。结论四选一：真问题 / 部分成立 / 不成立 / 需裁定；证据为只读实读。

## OPT-I-01 · 字符串键注册/分发表
- 结论：部分成立
- 依据：修正：原记 `map[string]` 1505 处 → 实读生产非测试 .go 1409 处 / 246 文件（文件数一致，命中数偏少）。抽样核对后绝大多数 map[string] 是瞬态数据（options/headers/seen 集合/事实字典），不是按键分派的注册分发表；真正的注册表键均取自所属 `api/` 常量、查不到即 fail-closed（payment 渠道工厂、存储驱动白名单）。既有守卫已覆盖高危词表：审计词表 G5-AUDIT-VOCAB、策略键 G5-PS-KEY-SOURCE、前端声明镜像 declaration-mirror / handwritten-limit-mirror。限定条件：仅「value 为 func/接口、按键分派」的注册表需核声明真源，瞬态值表不属本条；残余盲区是无专用守卫枚举全部注册表并校验键可回溯到声明常量。
- 证据：`backend/scripts/arch/rule.go:83`（G5-AUDIT-VOCAB）；`backend/scripts/arch/rule.go:80`（G5-PS-KEY-SOURCE）；`backend/assembly/payment_gateway.go:118-124`；`backend/assembly/slice1.go:902-909`；`web/scripts/guard.mjs:2230-2256`
- 影响面：backend/assembly 接线、capability 注册表；前端 features/capabilities 声明镜像
- 建议归属：守卫脚本（arch 观测枚举）+ 各注册表所属能力包
- 优先级：P2

## OPT-I-02 · 时钟与随机注入（含 os.Getenv 口径）
- 结论：部分成立
- 依据：既有注入机制已落地——`foundation/clock.NowFunc` 端口、`foundation/id` 同时注入 Now 与 Rand，124 个生产文件携带注入 now func 端口。残余直接 `time.Now()` 49 处 / 24 文件（与台账一致），其中大部分是 infra 传输 deadline/令牌时间戳/装配内耗时测量，不属业务时钟；真正旁路注入的是 logicalmodel/store 8 处、channeladmin/store 5 处等 CreatedAt/UpdatedAt 直写。`os.Getenv` 实读仅 `cmd/server/main.go` 14 处调用（policysettings 两处为注释提及，非代码）；装配根读环境变量是设计口径，能力/模块生产代码无 env 读取。随机源均 crypto/rand，经 id.Gen 注入。限定条件：仅业务域时间戳写入需走注入端口；infra deadline 与根配置读取不在范围。
- 证据：`backend/foundation/clock/clock.go:11-17`；`backend/foundation/id/id.go:19-22`；`backend/capability/logicalmodel/store/store.go:221,235,418,424,512,522,632,641`；`backend/cmd/server/main.go:51,134,617`；`backend/scripts/arch/rule.go:89`（G8 只管轮询，不覆盖 time.Now/getenv）
- 影响面：capability/logicalmodel、channeladmin、billing 等 store 时间戳写入；cmd/server 配置读取
- 建议归属：各 store 所属能力包 + foundation/clock 口径
- 优先级：P2

## OPT-I-03 · 并发与状态边界（共享可变/后台协程 + 事务边界与成对操作）
- 结论：部分成立
- 依据：计数复核与台账一致：Mutex 28 处 / 21 文件、`go func` 11 处 / 8 文件、`.Atomic` 90 处 / 27 文件。生产 Mutex 均保护进程内缓存/限流器/订阅表；后台协程归 ctx 生命周期（eventbus 订阅清理 goroutine 随 ctx.Done 退出）。成对操作（reserve→complete、quote→charge、upload→confirm）由对应能力包状态机与账本收口：billing order 状态机、storagequota 预约、assets 上传生命周期、task claim/complete；契约测试钉住链路。G4 确实不覆盖 Mutex 实例与后台协程（g4 仅管 init/var/sync.Once/后置注入）。残余盲区：无守卫/台账逐条枚举 goroutine 生命周期与 Mutex 不变量，配对归属靠能力包内聚而非显式登记。已知具体并发缺陷已记 DEBT-CANVAS-AX-01（canvas outputs 非原子回写），不重复记账。
- 证据：`backend/scripts/arch/g4_no_global_state.go:114-123`；`backend/capability/eventbus/bus/bus.go:72-83`；`docs/design/gen2/technical-debt-ledger.md:17-29`；`backend/scripts/arch/rule.go:75`（G5-IO-ROSTER）
- 影响面：capability 并发缓存/限流器、assembly 后台任务、canvas 回写
- 建议归属：守卫脚本（观测枚举）+ 对应能力包；canvas 并发缺陷归 canvas 轴
- 优先级：P2

## OPT-I-04 · 授权图路径
- 结论：部分成立
- 依据：授权机制已设计落地且 fail-closed：admin 面经 `assembly/admin_auth.go` 集中闸门（adminActor，nil identity 拒绝）；业务面经注入的 identity Authorizer 端口做 owner/target 授权，handler 只做认证解析。字面量扫描 `Authorize(` 本身不可靠：36 个 surface/http 生产文件中 24 个无该字面量，其中部分经封装 helper（authorizeOwnerTarget）或注入端口完成授权，台账自注「抽查有 guard 注入」即误报。无静态守卫沿 route→handler→authz 图核验每条写路由的授权边（G3 只管 deps 端口引用面；前端 G43 只管路由模板唯一）。限定条件：核验须从路由注册表构图，不能按字面量命中；残余是图路径级授权覆盖无静态证明。
- 证据：`backend/assembly/admin_auth.go:24-46`；`backend/assembly/agentworker_execution.go:395-405`；`backend/scripts/arch/rule.go:65`（G3）；`web/scripts/guard.mjs:1531-1536`（G43）
- 影响面：全部 surface/http 适配面 + assembly 接线；identity Authorizer 端口
- 建议归属：守卫脚本（route→authz 边核验）+ identity/assembly
- 优先级：P1

## OPT-I-05 · 注释/台账比对（已知缺口注释）
- 结论：不成立
- 依据：实读未发现任何真实 TODO/FIXME/HACK 缺口注释（39 处字符串命中均为 Xxx/toDomain/todo UI 态等子串误报）。已知缺口按设计分两处登记：canvas 轴 DEBT-CANVAS-AX-* 在 technical-debt-ledger.md，管理员面 DEBT-ADMIN-* 在 admin-rulings §7。`//arch:allow-dialect-branch:` 3 处（identity/payment/project store）是 G5-dialect 守卫的显式豁免标注，不是未登记缺口。注释侧不存在待补台账的缺口集；本条「只记命中数、不逐文件取证」的证据强度不足以判为问题。
- 证据：`docs/design/gen2/technical-debt-ledger.md:17`；`docs/design/gen2/admin-rulings-2026-12-24.md:336-347`；`backend/capability/identity/store/store.go:167`
- 影响面：—
- 建议归属：—
- 优先级：—
