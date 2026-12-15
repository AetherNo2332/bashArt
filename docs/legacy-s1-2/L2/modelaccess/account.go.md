# `account.go`

> 域：modelaccess · 角色：账号事实 → authz principal 的映射 · 迁移判断：收敛合并 · 代码量：约 50 行

## 1. 角色（承担什么）
把持久化账号 `*model.User` 映射成 `authz.UserFacts`：角色只接受 user/admin，状态原样透传（由 authz 拒绝禁用账号），默认能力集 read+write（仅“请求能力”，由 authz.Factory 按角色上限裁剪）；提供 `IsAdmin`（管理员可见性旁路的唯一依据，不信任请求字段）。属于身份/授权策略，不属于模型目录。

## 2. 业务逻辑（可验证的事实）
- ✅ `DefaultCapabilities()`（`account.go:21-23`）：`identity.NewCapabilitySet(Read, Write)`。
- ✅ `AccountFacts(user, capabilities)`（`:28-50`）：
  - `user==nil` 或 `user.ID` 去空白为空 → `ErrAccountRequired`；
  - `user.Role == UserRoleUser → AccountRoleUser`；`== UserRoleAdmin → AccountRoleAdmin`；其他 → `ErrUnsupportedRole`（不静默降级/提升）；
  - `len(capabilities)==0` 时用 `DefaultCapabilities()`（注意：调用方传空集会被替换为默认，而不是“无能力”）；
  - `Status = authz.AccountStatus(user.Status)` **原样透传**，让 authz 统一拒绝禁用账号（不在模型访问层提前过滤）；
  - 返回 `{ID, Role, Status, Capabilities}`。
- ✅ `IsAdmin(user)`（`:54-56`）：非 nil 且 `Role==admin`；注释强调“visibility bypass is derived from this, never from a request field”。

## 3. 连接（谁用它 / 它用什么）
- 上游：`canvas/events.go:36`（构造能力 read 的 `AccountFacts` 以授权事件）；`authz.Factory` 消费 `UserFacts`。
- 下游：`internal/authz`（`AccountRole`、`AccountStatus`、`UserFacts`）、`internal/identity`（`CapabilitySet`、`CapabilityRead/Write`）、`model.User`、`errors`。
- 跨域边：账号/角色/状态的事实 owner 是 `identity`；绿地把此映射放进 `capability/identity`（PrincipalIssuer/TargetAuthorizer 的输入），`group` 只使用“是否管理员”做可见性旁路；不让 `logicalmodel` 自建 principal。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：角色白名单（仅 user/admin，其他报错）；状态透传由 authz 统一拒绝；默认能力仅作请求、最终按角色上限裁剪；`IsAdmin` 不从请求字段推断。
- 反面 1：模型访问包持有账号→权限映射，职责属 `identity`；`logicalmodel` 的分组旁路只应消费 `actor.IsAdmin` 或 identity 注入的 admin 判定，不应 mint principal。
- 反面 2：`len(capabilities)==0 → 默认 read+write` 可能让“显式空能力”被误升级；绿地应区分 nil 与空集（或要求调用方必传）。
- 反面 3：`IsAdmin` 直接看 `model.User.Role` 字符串；绿地在 identity 域内做 typed principal，不在模型域复制角色判断。
- 反面 4：错误是裸 errors，未接 authz 错误分类；绿地在 identity 的 api/errors 统一。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/identity` 内部（`principal`/`scopeauthz` 或 `api.Deps` 的 principal 投影）；`logicalmodel/group` 只接收调用方已认证的 `actor`/`isAdmin` 或 identity 提供的授权结果。
- 要保留的语义：角色仅 user/admin；未知角色拒绝；禁用账号由授权层拒绝；能力请求受角色上限裁剪；管理员旁路仅可见性（价格仍按分组）。
- 必须改变的做法：不放在 modelaccess；不把空集默认成 read+write（需明确）；不在 model 域重复 role 规则。
- 最小测试点：nil/空 ID→ErrAccountRequired；未知角色→ErrUnsupportedRole；禁用状态不被提升；默认能力集；`IsAdmin` 仅 admin。

## 6. 证据
- `backend/internal/access/modelaccess/account.go:12-23` — 错误与默认能力。
- `backend/internal/access/modelaccess/account.go:28-50` — `AccountFacts` 映射与透传。
- `backend/internal/access/modelaccess/account.go:54-56` — `IsAdmin`。
- `backend/internal/canvas/events.go:36` — 唯一调用方。
