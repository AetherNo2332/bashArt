# `groups_validation.go`

> 域：modelaccess · 角色：用户分组请求校验、覆盖项归一与审计元数据 · 迁移判断：保留并重写 · 代码量：约 110 行

## 1. 角色（承担什么）
`applyUserGroupRequest(group, req)`：校验并写入分组可编辑字段（名称/说明/徽章/排序/倍率/币种积分比例；不写 Code），校验渠道绑定并返回去重排序后的 `channelIDs`；`normalizeUserGroupOverrides`：校验、去重、排序、跳过全零的模型覆盖项；`userGroupAuditMetadata`：生成审计 JSON。纯校验规则（除渠道存在性需查 store）。

## 2. 业务逻辑（可验证的事实）
- ✅ 字段上限（`groups_validation.go:11-37`）：
  - `Name` 去空白：非空且 ≤80 rune；
  - `Description` 去空白：≤500 rune；
  - `BadgeLabel` 去空白：≤16 rune；
  - `BadgeStyle` 小写去空白：空或 `none` → `none`；`vip`/`svip` 允许；其他 → “徽章样式无效”；
  - `RatioBasisPoints`：`(0, 1_000_000]`，否则“分组倍率必须在 0.0001-100 之间”；
  - `PointsPerUSD/CNY`：各自 `0..1_000_000×CreditScale`，否则“货币兑换积分比例必须在 0 至 100 万积分之间”。
- ✅ 渠道（`:46-59`）：`AllChannels=true` → 不校验也不保存绑定（`channelIDs=[]`）；否则 `kernel.UniqueNonEmpty(req.ChannelIDs)` 去重去空；非空时 `SystemChannelsByIDs(ids, true)`（含禁用）查库，返回数量必须等于请求数量（否则“分组绑定的系统渠道不存在或已删除”）；结果排序后返回。**禁用渠道也算存在**（`includeDisabled=true`），可被绑定（是否生效由渠道自身启用决定）。
- ✅ 覆盖项归一（`:73-101`）：
  - 总数 ≤500，否则“单个分组最多配置 500 个模型倍率”；
  - 每个 `ModelKey` 去空白、去 `models/` 前缀；空或 >120 rune → 拒绝；
  - 重复 key → “模型 X 重复配置了倍率”；
  - `RatioBasisPoints`：`0..1_000_000`（0 表示沿用分组默认）；
  - 币种积分：`0..1_000_000×CreditScale`；
  - 三项全 0 的项被跳过；
  - 结果按 `ModelKey` 升序排序。
- ✅ 写回（`:60-69`）：`Name/Description/BadgeLabel/BadgeStyle/SortOrder/RatioBasisPoints/PointsPerUSD/PointsPerCNY/AllChannels/ModelOverridesJSON`（序列化后的归一覆盖项）；Code 不在本函数写（创建时由 admin 设置，更新时禁止改）。
- ✅ 审计元数据（`:103-114`）：`{code, ratioBasisPoints, pointsPerUsdMicrocredits, pointsPerCnyMicrocredits, allChannels, channelIds, badgeStyle}`；序列化失败忽略（raw=nil）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`groups_admin.go:70,98`（Create/Update）；渠道存在性查 `GroupStore.SystemChannelsByIDs`。
- 下游：`kernel.BadAuthRequest`、`kernel.UniqueNonEmpty`、`model.UserGroup`/`UserGroupModelOverride`、`logging` 无。
- 跨域边：约束与 `channeladmin` 的渠道存在性；审计元数据给 `audit`；绿地校验应在 `group/internal` 纯函数（渠道存在性经端口），不依赖 `kernel`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：全部数值/字符上限与错误文案（80/500/16/none|vip|svip/(0,1000000]/0..1e6 credits/500 overrides/120 rune/models 前缀/重复拒绝/全零跳过/排序）；禁用渠道可绑定（存在性判断）；覆盖项 0 表示沿用默认。这些是线上精度，必须保留并测试。
- 反面 1：校验函数同时写 `group` 字段（`group.Name = ...`），校验与变更耦合；绿地让 `Validate(req) (Normalized, error)` 纯函数，再由用例赋值。
- 反面 2：错误用 `kernel.BadAuthRequest` 与中文字符串拼接（包含模型 key），无字段级错误码；绿地 typed validation error（field/code）。
- 反面 3：`userGroupAuditMetadata` 忽略序列化错误（不可能失败但语义含糊）。
- 反面 4：渠道绑定仅检查“存在/未删”，不检查渠道是否启用/是否属于用户渠道——旧语义只允许系统渠道（`SystemChannelsByIDs`），符合分组只绑定系统渠道；绿地保留该约束并文档化。
- 边界注意：`RatioBasisPoints=0` 在分组层被拒（必须 >0），但在模型覆盖项允许 0（沿用分组）；两者不同，不能统一。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/group/internal/validate.go`（纯校验 + 归一，返回 typed `GroupInput` 与 field errors）；渠道存在性由 `group` 经窄端口 `SystemChannelChecker`（或 `channeladmin/api.Directory`）校验；审计 metadata 由 `module.go`/surface 生成。
- 要保留的语义：所有上限/枚举/归一（models 前缀、排序、去重、全零跳过）；分组倍率 >0 而覆盖项可为 0；AllChannels 忽略绑定；禁用渠道可绑定；错误文案可读（surface 投影）。
- 必须改变的做法：校验不写结构体；不返回 `kernel` 错误；审计 JSON 失败应可观测（序列化类型固定可保证不失败）。
- 最小测试点：表驱动每项上限边界（80/81、500/501、16/17、0/1_000_000/1_000_001）；badge 枚举；覆盖项重复/空 key/长 key/全零/排序/models 前缀；渠道不存在/含禁用/去重排序；AllChannels 清空。

## 6. 证据
- `backend/internal/access/modelaccess/groups_validation.go:11-71` — 字段/渠道/覆盖校验与写回。
- `backend/internal/access/modelaccess/groups_validation.go:73-101` — 覆盖项归一细节。
- `backend/internal/access/modelaccess/groups_validation.go:103-114` — 审计元数据。
- `backend/internal/access/modelaccess/groups_read.go:13-20` — 上限常量来源。
