# `service.go`

> 域：logicalmodel · 角色：bundle 准备、管理保存校验与目录/可用性错误计算 · 迁移判断：保留并重写 · 代码量：约 554 行

## 1. 角色（承担什么）
旧包的“写入侧领域服务”：`PrepareBundle` 校验一次逻辑模型保存请求（字段、价格策略、线路、覆盖度），生成新 revision 与线路（未落库）；提供 `AdminModels/AdminModel` 的只读构建与 `LogicalModelConfigurationError/AvailabilityError` 诊断；`Service` 通过 `Store` 与 `CapabilityPort` 两个接口访问外部。对应绿地 `catalog` 写侧 + 管理读投影的核心。

## 2. 业务逻辑（可验证的事实）
- ✅ 字段校验（`service.go:16,93-125`）：`code` 必须匹配 `^[a-z0-9][a-z0-9._-]{1,79}$`（2–80 位小写字母/数字/点/下划线/连字符）；`name` 去空白后 1–120 rune；`capability` 归一化；创建时分配 `LMODEL` 前缀 ID；更新时模型必须未归档。
- ✅ 能力与默认值（`service.go:146-161`）：`CapabilityPort.NormalizeSpec` 归一能力合同；能力合同的能力类型必须与请求 capability 一致；默认值经 `NormalizeLogicalDefaults` 校验。
- ✅ 价格策略（`service.go:163-215`）：
  - 任一价格字段为负 → 拒绝；
  - `pricePolicy ∈ {channel, unified}`；`channel` 时清空统一价并把 billingMode 固定为 `fixed_request`；
  - `unified` 的 `billingMode ∈ {fixed_request, per_second, token}`；`per_second` 只允许 video/audio；
  - `token`：video 的 input/cached/cacheWrite 必须为 0；每百万 token 价格 `≤ 1_000_000 × model.CreditScale`（即 1,000,000 积分/百万用量）；其余字段 ≥0。
- ✅ 线路构建（`service.go:287-355`）：线路引用的 `ChannelModelID` 去空白后不可为空且不可重复；渠道模型必须存在、能力类型与逻辑模型一致、所属频道必须是系统频道（`AdminSystemChannel`）；启用且 bundle 启用时 `Weight > 0`，任何情况下 `Weight >= 0`。每条线路分配 `ROUTE` 前缀 ID，`Priority` 可任意（含负/0）。
- ✅ 修订生成（`service.go:235-252`）：每次保存都生成新的 `REVISION` ID + 当前时间 + `createdBy`，`capabilitySpec` / `defaultOptions` 序列化为 JSON；不修改旧 revision。版本号的原子分配在存储层完成（见 `repository/logical_models.go:435-468`）。
- ✅ 图片能力对账（`service.go:369-388`）：图片模型若有已启用线路，则用 `ProjectImageSpec(rawSpec, structural)` 得到对账后的能力合同；若对账后仍有 `ImageParameters`，要求 `ValidateProductSpecWithinRoutes(rawSpec, structural)==nil` 才替换 revision 的 spec。
- ✅ 启用校验（`service.go:390-407`）：unified+token 只允许 text/video；启用时至少一条 `Enabled && 渠道模型 Enabled` 的线路；覆盖度必须通过；channel 策略还需 `LogicalModelAvailabilityError` 为空。
- ✅ 管理可用性（`service.go:480-595`）：`adminRoutes` 计算每条线路：`structural = route.Enabled && weight>0 && channelModel.Enabled && 系统渠道存在`；`available = structural && adminBillingAvailable`（unified token 需协议支持、channel 需 `PriceConfigured`）；`ConfigurationError` 仅在覆盖度失败时非空；`AvailabilityError`（仅 channel）在无结算线路或结算线路覆盖不足时非空；`Available = len(settlement)>0 && 两个错误均为空`。
- ✅ 配置诊断顺序：`BuildAdminLogicalModel` 先解码 spec → 构建路由 → 能力预设合并 → 解码默认值 → 投影公开视图 → 计算两个错误；`BuildAdminModels` 对单个模型构建失败时输出一个 `Available:false` 且带 `ConfigurationError` 的管理视图，不拖垮列表（`service.go:451-478`）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_management.go:24-62`（保存/管理员视图）通过 `Runtime.domainService()` 调用；`runtime_bridge.go:71` 构造 `Service`。
- 下游：`Store`（逻辑模型/图/渠道模型/系统渠道/ID 生成）与 `CapabilityPort`（能力归一、解码、渠道能力规格/默认值、图片投影）两个接口；`model`、`generation`、`kernel`。
- 跨域边：`CapabilityPort` 的实现在 `runtime_bridge.go:45-69`，把 `generation` 与 `channeladmin` 能力拼进来；绿地应把该端口换成 `channeladmin/api` + `generation`（或本域能力合同）窄接口。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：保存校验的完整顺序与数值上限（code/name/价格/权重/覆盖度）；“每次保存生成不可变 revision，旧任务不受影响”；admin 对“结构可用 vs 结算可用”的区分（结构可路由 ≠ 能收费）；失败模型隔离展示诊断。
- 反面 1：`Store` 6 方法 + `CapabilityPort` 6 方法，`Service` 直接拼装多渠道/能力域事实，属于“贫血服务 + 宽端口”；`NewService(store, capabilities, clock)` 传 clock 变参是测试后门。
- 反面 2：版本号不在本文件分配，而在 repository 的 SQL 事务；领域服务 `PrepareBundle` 生成 revision 时 `Version=0`，业务不变量“版本单调”实际由存储层保证——绿地必须把它明确为 store 的原子不变量并测试。
- 反面 3：错误全部 `kernel.BadAuthRequest`，没有字段级错误码；`AdminModels` 的 `ConfigurationError` 用中文字符串，不是稳定枚举。
- 反面 4：`reconcileImageSpec` 先用 rawSpec 做覆盖校验、再替换为 reconciled，条件微妙；绿地应把“能力合并后的合同再校验”写成单一纯函数并加回归。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/catalog/internal`（保存校验、revision 生成语义、图片对账、管理可用性诊断）+ `catalog/catalog.go` 门面；`store/` 负责 revision 原子序号、bundle 事务、归档；`surface/http` 负责管理员接口。
- 要保留的语义：上述全部上限与顺序；每次保存产生新 revision；channel/unified 价格清零与 billingMode 归一；线路只允许系统渠道模型；结构可用 vs 结算可用的区分；单模型损坏隔离。
- 必须改变的做法：把 `Store` 拆成 store 内部窄接口；能力/渠道事实经 `api.Deps` 注入；错误 typed；版本原子性归 store 并在真实 SQLite 测试。
- 最小测试点：code/name/负价/价格策略/token 上限；重名线路、非系统渠道、禁用线路权重 0；启用但无结算线路；覆盖度缺口；图片对账；revision 并发保存序号单调（store 测试）。

## 6. 证据
- `backend/internal/logicalmodel/service.go:16,64-125` — code 规则、PrepareBundle 入口、请求校验。
- `backend/internal/logicalmodel/service.go:163-215` — 价格策略与 token 上限。
- `backend/internal/logicalmodel/service.go:287-355` — 线路构建与权重规则。
- `backend/internal/logicalmodel/service.go:369-407` — 图片对账与启用校验。
- `backend/internal/logicalmodel/service.go:451-595` — 管理构建、可用性诊断。
- `backend/internal/repository/logical_models.go:401-468` — bundle 事务与 revision_sequence 原子递增。
