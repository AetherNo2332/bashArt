# `policy.go`

> 域：modelaccess · 角色：存储无关的分组访问视图（可见性/倍率/币种） · 迁移判断：明确退役 · 代码量：约 122 行

## 1. 角色（承担什么）
定义存储无关的 `Override`（单模型倍率/币种覆盖）、`Policy`（分组码、全渠道、渠道列表、分组倍率、USD/CNY 积分比例、覆盖项）、`View`（Policy + `BypassVisibility`）；提供 `AllowsChannel`、`OverrideFor`、`EffectiveMultiplierBPS`、`PointsRate` 与 `combineMultiplierBPS`。注释称“与 legacy 实现相同的 clamp”。**在生产代码中基本未被使用**，是与 `billing.GroupPricing`/`billing.CombineMultiplierBPS` 并行的第二套实现。

## 2. 业务逻辑（可验证的事实）
- ✅ `AllowsChannel`（`policy.go:34-50`）：`BypassVisibility || AllChannels` → true；空 channelID → false；否则在 `ChannelIDs` 中去空白后相等匹配（否否则 false）。nil/未配置 View 拒绝。
- ✅ `OverrideFor(modelKeys...)`（`:52-67`）：按传入模型 key 顺序；每个 key 去空白非空；返回第一个 `ModelKey` 相等（去空白）的 override；空 key 永不匹配。
- ✅ `EffectiveMultiplierBPS`（`:69-83`）：从分组 `RatioBasisPoints` 起；命中 override 且其 `RatioBasisPoints>0` 时 `combineMultiplierBPS(groupRatio, overrideRatio)`；结果夹在 `[1, 1<<40]`（`maxMultiplierBPS`）；`scaleBasisPoints=10000`。
- ✅ `combineMultiplierBPS(values...)`（`:90-110`）：从 10000 起，逐个 `value<=0` 跳过；若 `result > max/value` → 直接返回 max；否则 `result = (result*value + 9999)/10000`（每步向上取整）；最后 clamp `[1,max]`。
- ✅ `PointsRate(currency)`（`:112-132`）：`override, _ := v.OverrideFor()`（**不传 key，只可能匹配空 key；实际上若 override 有空 ModelKey 才命中，正常无）**；`""/CREDITS` → `(10000,true)`；`USD` → override.PointsPerUSD>0 用它，否则 `v.PointsPerUSD` 且须>0；`CNY` 同理；其他 → `(0,false)`。空 currency 视 credits。
- ⚠️ 与 `billing.GroupPricing` 的关系：`groups_read.go:259-275` 的定价走 `billing.GroupPricing`；`modelaccess.View` 的这组方法在仓库生产代码中无调用（测试仅通过 `billing.CombineMultiplierBPS` 别名）。即本文件是**未接线的重复策略**，容易与 billing 的口径漂移。

## 3. 连接（谁用它 / 它用什么）
- 上游：无生产调用（仅同包/测试可能引用）；`SelectionSnapshotAccess` 返回 `GroupAccess` 而非 `View`。属于死路径。
- 下游：无（仅 `strings`）；`maxMultiplierBPS` 与 `billing` 的常量语义相同但各自定义。
- 跨域边：绿地的唯一倍率/币种实现是 `billing`（`GroupPricing`、`CombineMultiplierBPS`）与 `logicalmodel/group`（分组存储/校验）；不需要本文件对应物。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核（作为口径核对）：分组倍率 × 模型覆盖，逐级向上取整，最终 clamp `[1,1<<40]`；credits 固定 10000；USD/CNY 覆盖优先且须为正；非法币种明确 false。这些与 PR13 §1.2 “综合倍率 `[1, 1<<40]`”一致，**但实现应归 billing 单点**。
- 反面 1：同一规则出现两套：`modelaccess.policy.combineMultiplierBPS` 与 `billing.CombineMultiplierBPS` / `billing.GroupPricing`；旧 `cmd/server/bootstrap/legacy_step16_group_fixture_test.go:26` 甚至用 `billing.CombineMultiplierBPS` 作测试别名，说明团队自己也知道两者应同一。绿地不得保留两份。
- 反面 2：`PointsRate` 的 `OverrideFor()` 不传 modelKey，覆盖项的币种设置实际取不到（除非空 key）；这是一个潜在 bug/死分支，若照抄会得到错误币种率。绿地统一由 billing `GroupPricing` 按 modelKeys 应用 override 的币种。
- 反面 3：`Policy`/`View` 是另一套与 `GroupAccess`/`GroupPolicy` 并行的模型，字段重复；`BypassVisibility` 与 admin 布尔也不同名。
- 结论：**明确退役**；不要在新仓恢复 `View`/`Policy`/`Override` 类型；只把上述口径作为 billing 测试断言。

## 5. 绿地重写落点（What if rewriting）
- 落点：无（明确退役）。对应规则落 `capability/billing` 的 group pricing 内部（唯一实现）+ `capability/logicalmodel/group` 的 `GroupPolicy`（数据字段与校验）；`routing` 只消费分组可见性（`AllChannels`/`ChannelIDs`/admin bypass）。
- 要保留的语义：倍率复合向上取整、clamp `[1,1<<40]`、分组倍率范围校验由 group 负责；USD/CNY override 按 modelKeys 优先；credits 10000；未知币种拒绝。
- 必须改变的做法：删除本文件与 `View`；不得让 `logicalmodel` 自算倍率；`PointsRate` 的 key 缺失问题不得复现。
- 最小测试点（billing 侧）：`1.5x × 1.2x` 向上取整；溢出 clamp；override 币种优先；未知币种拒绝；scale 10000。

## 6. 证据
- `backend/internal/access/modelaccess/policy.go:5-32` — Override/Policy/View。
- `backend/internal/access/modelaccess/policy.go:34-67` — AllowsChannel/OverrideFor。
- `backend/internal/access/modelaccess/policy.go:69-132` — 倍率复合与 PointsRate（含 `OverrideFor()` 无 key）。
- `backend/internal/access/modelaccess/groups_read.go:257-275` — 真正定价走 `billing.GroupPricing`。
- `backend/cmd/server/bootstrap/legacy_step16_group_fixture_test.go:26` — 测试用 `billing.CombineMultiplierBPS` 别名。
