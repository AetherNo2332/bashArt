> **归档头**：原路径 `docs/design/gen2/opt-ledger-2026-12-25/route-auth-triage-2026-12-25.md`；归档日期 2026-12-28；历史分诊过程稿（只读参照）。
> **现行入口**：[`../README.md`](../README.md)（Archive 现行入口索引）；本台账现行结论入口见 [`../../opt-ledger-2026-12-25/README.md`](../../opt-ledger-2026-12-25/README.md)。
> **说明**：正文原样迁移，判断与证据保留当时口径，不作为现行判据。

# 分诊 · 路由→handler→授权候选（G5-OBS-ROUTE-AUTH，2026-12-25）

> **口径**：候选来自 advisory 通道 `G5-OBS-ROUTE-AUTH`（扫描器 `backend/scripts/arch/g5_route_auth.go`；分诊时先只报不判红，分诊完毕后已升硬判 `G5-ROUTE-AUTH` 并注册进 `backend/scripts/arch/rule.go` 的 `rules()`），共 **17 条**。分诊类别三选一：
> - **公共路由**：设计上无需鉴权（匿名可读、回调以签名/一次性状态校验代替会话），应进公共路由白名单（`backend/scripts/arch/route-auth-public.txt`，key + 一行理由，fail-closed）。
> - **误报**：封装或调用路径已鉴权，扫描器未沿调用图/包装识别到，需修扫描器，而不是进白名单。
> - **真缺口**：应鉴权但当前未鉴权。
>
> 分诊方式：只读实读方法体与调用链（含 assembly 真实接线、真实图测试、前端适配器调用），不凭字符串或文件名猜。本轮不改代码、不改其他文档、不做 git 操作。

## 一、17 条候选分诊表

| # | key | 文件:行 | 分类 | 证据（file:line + 关键代码语义） | 结论 / 白名单行 |
| --- | --- | --- | --- | --- | --- |
| 1 | `route:assembly/slice1.go#/healthz` | `backend/assembly/slice1.go:563` | 公共路由 | `HandleFunc("/healthz", …)` 内联体只写固定 `{"status":"ok","slice":1}`（`:563-567`），无会话解析、无业务读取、无 IO；存活探针。 | 进白名单：存活探针，无会话无业务数据。 |
| 2 | `branch:capability/affiliate/surface/http#Handler.readSettings` | `backend/capability/affiliate/surface/http/handler.go:164` | 公共路由 | GET `/affiliate/settings` 读 policysettings 策略快照；DTO 仅 `{Enabled, Mode, RateBPS}`，无调用者标识（`api/policy.go:55-59`）；handler 不调 `userID`/`adminActor`（`:164-175`）。真实图测试以**匿名**请求断言 200 且返回默认快照（`backend/assembly/affiliate_surface_test.go:54-56`）。 | 进白名单：匿名可读的 affiliate 策略快照（开关/模式/默认比例），不含调用者身份。 |
| 3 | `branch:capability/announcements/surface/http#Handler.publicBanners` | `backend/capability/announcements/surface/http/handler.go:266` | 公共路由 | GET `/banner-announcements` 读 `bannerReader.ActiveBanners`，不调 `userID`/`adminActor`（`:266-277`）；模块注释即「public active banner axis」（`backend/capability/announcements/module.go:111-112`）；前端适配器标注为公开读端点（`web/src/capabilities/announcements/adapter.ts:5`，`ports.ts:87`）。 | 进白名单：首页顶部 active 横幅公共读轴，无调用者标识。 |
| 4 | `branch:capability/identity/surface/http#Handler.publicSettings` | `backend/capability/identity/surface/http/handler.go:182` | 公共路由 | GET `/identity/settings` 投影登录配置；注释明确「No session is resolved: the snapshot is deliberately public」（`:178-181`）；方法体只调 `settingsSource.PublicSettings`（`:182-189`）。 | 进白名单：匿名登录页配置投影（开关/ OAuth 提供商等公共事实），不解析会话。 |
| 5 | `branch:capability/identity/surface/http#Handler.register` | `backend/capability/identity/surface/http/handler.go:191` | 公共路由 | 匿名注册：解码请求体后调 `auth.RegisterVerifiedWithReferral`（`:191-210`，`:204`），成功后签发会话；注册前不存在会话可解析，流程本身就是建会话。 | 进白名单：匿名注册端点，发会话而非要求会话。 |
| 6 | `branch:capability/identity/surface/http#Handler.login` | `backend/capability/identity/surface/http/handler.go:212` | 公共路由 | 凭证登录：`auth.Login` 校验账号密码后签发会话（`:212-225`，`:220`）；登录端点设计上匿名可达。 | 进白名单：匿名凭证登录端点，校验通过后发会话。 |
| 7 | `branch:capability/identity/surface/http#Handler.resetPassword` | `backend/capability/identity/surface/http/handler.go:300` | 公共路由 | 匿名重置：`auth.ResetPassword(target, code, newPassword)` 凭一次性邮件验证码完成（`:300-315`，`:309`）；不解析会话。 | 进白名单：匿名密码重置端点，凭邮件一次性验证码校验。 |
| 8 | `branch:capability/identity/surface/http#Handler.loginWithCode` | `backend/capability/identity/surface/http/handler.go:352` | 公共路由 | 一次性验证码登录：`auth.LoginWithCode(target, channel, code, …)` 成功后发会话（`:352-366`，`:361`）；不解析会话。 | 进白名单：匿名验证码登录端点，凭一次性验证码校验后发会话。 |
| 9 | `branch:capability/identity/surface/http#Handler.completeOAuth` | `backend/capability/identity/surface/http/handler.go:466` | 公共路由（回调，CSRF state 校验） | OAuth 完成端点：进入 `auth.CompleteOAuth` 前先过一次性浏览器绑定 state 校验 `requireOAuthStateCookie`（`:475`；实现 `:516-537`：cookie 必须存在、未过内嵌服务端过期、state 常量时间比较，缺失/过期/不一致一律 fail-closed `ErrDenied` 403）。 | 进白名单：OAuth 回调端点；无会话，改由一次性 state cookie（常量时间比对、fail-closed 403）做 CSRF 绑定。 |
| 10 | `branch:capability/logicalmodel/surface/http#Handler.ServeHTTP` | `backend/capability/logicalmodel/surface/http/handler.go:67` | 公共路由（内联公共读分支） | ServeHTTP 分派三类：① `/api/models`、`/api/models/<code>` 公共目录读（`:69-136`，包文档 :1-3「The public read never requires a principal」）；② `/api/model-defaults` 转 `userDefaults`（`:138`，内部 `principal` 鉴权，见复核项 C）；③ `/admin/*` 在分派前先 `h.authorize`（`:145-149`）。被候选化的是 ① 的内联公共读分支。 | 进白名单：`/api/models`、`/api/models/<code>` 公共模型目录读；`/api/model-defaults` 与 `/admin/*` 不在此分支内。 |
| 11 | `branch:capability/logicalmodel/surface/http#Handler.simulate` | `backend/capability/logicalmodel/surface/http/handler.go:427` | **误报** | `simulate` 是 admin 辅助方法，`actor` 由调用方传入（签名 `:427`）；全仓唯一调用点在 `adminRequest`（`:269`），而 `adminRequest` 只在 ServeHTTP 通过 `h.authorize`（`:145-149`）之后被分派（`:150`）。方法自身不持有会话解析属正常——调用路径已鉴权，扫描器未沿「授权辅助方法 ← 已 gate 的分派方法」闭包识别。 | 不进白名单；建议扫描器补：经已授权 helper 传入的 `actor` 形参视为该方法已被调用方 gate。 |
| 12 | `branch:capability/payment/surface/http#Handler.notify` | `backend/capability/payment/surface/http/handler.go:332` | 公共路由（provider 回调，签名校验） | POST `/payment/notify`：原始字节透传，`X-Pay-Signature` 头装入 `api.Notification.Signature`（`:346-352`）→ `pay.HandleNotify`（`backend/capability/payment/module.go:157-158`）→ `checkout.HandleNotify` → `handleNotify`（`backend/capability/payment/checkout/checkout.go:232-298`）：先 `ValidateNotification`（`:273`），再 `gateway.Parse`（`:276`）在适配器内验签，验签通过后才 `Find` 订单并落账（`:283-297`）。适配器样例 epay：重复/畸形参数、RSA/MD5 签名不符、缺签均返回 `common.SignatureInvalid`（`backend/assembly/paymentproviders/epay/epay.go:327-352`）；`ErrSignatureInvalid` 属不可重试的确定性拒绝（`checkout.go:842`、`checkout/internal/logic.go:247`）。 | 进白名单：支付服务商回调；无会话，签名在网关适配器 `Parse` 内于落账前校验，缺签/伪造 fail-closed 拒绝（`ErrSignatureInvalid`，400，不可重试）。 |
| 13 | `branch:capability/policysettings/surface/http#FeaturesHandler.ServeHTTP` | `backend/capability/policysettings/surface/http/features.go:41` | 公共路由 | GET `/features` 公共可用性投影；`FeaturesDeps` 根本不声明 `Authorize` 端口（`:14-19`，注释「exposes only public-safe availability booleans, never an actor or a secret-bearing setting」）；handler 仅放行 GET，读 `KeyFeatureAvailability` 投影公共安全布尔量（`:41-71`）；路由常量 `featuresRoute = "/features"`（`:12`），`FeaturesRoute()`（`:83`）。 | 进白名单：`/features` 公共功能开关投影（仅公共安全布尔量），无 actor/无密钥。 |
| 14 | `branch:capability/policysettings/surface/http#PublicHandler.readAppearance` | `backend/capability/policysettings/surface/http/public.go:64` | 公共路由 | GET `/public/appearance` 品牌外观投影；`public.go` 包文档即「owns the public ( anonymous ) read axis」（`:1-7`）；方法体只调 `appearance.PublicAppearance`（`:64-71`），无会话端口。 | 进白名单：匿名品牌外观（logo/主题等公共展示）读轴。 |
| 15 | `branch:capability/policysettings/surface/http#PublicHandler.readDrawingEngine` | `backend/capability/policysettings/surface/http/public.go:73` | 公共路由 | GET `/public/drawing-engine` 默认画布引擎；同匿名公共轴（`public.go:1-7`）；方法体只调 `drawingEngine.DrawingEngine`（`:73-80`）。 | 进白名单：匿名默认编辑器引擎读轴。 |
| 16 | `branch:modules/workbench/surface/http#Handler.listTools` | `backend/modules/workbench/surface/http/handler.go:102` | 公共路由 | GET `/api/workbench/tools` 工具目录公共读；不调 `authenticate`（`:102-109`）；模块注释区分「public read axis 用 `ListTools(false)`」与管理员全量 `ListAdminTools`（`backend/modules/workbench/module.go:221-228`）；store 层 `includeDisabled=false` 时只返回 `enabled=true` 行（`store/store.go:67-70`）；真实图测试以**匿名**请求断言 200 且不得泄漏 disabled 工具（`backend/assembly/admin_mounts_test.go:298-312`）。 | 进白名单：公共工具目录只读（仅 enabled 行）；全量/含 disabled 的目录走 `/api/workbench/admin/tools` 管理员轴。 |
| 17 | `branch:modules/workbench/surface/http#Handler.listPresets` | `backend/modules/workbench/surface/http/handler.go:130` | 公共路由 | GET `/api/workbench/tools/{id}/presets` 预设公共读；不调 `authenticate`（`:130-137`）；与 `listTools` 同一公共读轴（`module.go:236-239`）；store 层 `includeDisabled=false` 只返回 enabled 预设（`store/store.go:192-195`）。 | 进白名单：公共预设只读（仅 enabled 行，随所属工具目录）。 |

## 二、公共路由白名单草稿

> 待落地到 `backend/scripts/arch/route-auth-public.txt`（一行一条：`key` + 空格 + 一行理由）。key 与上表完全一致；理由一句话说明为何公共，回调类注明签名/状态校验位置。

```text
route:assembly/slice1.go#/healthz 存活探针：内联体只写固定 {"status":"ok","slice":1}，无会话解析、无业务读取与 IO
branch:capability/affiliate/surface/http#Handler.readSettings 匿名可读的 affiliate 策略快照（enabled/mode/rate_bps），DTO 不含调用者身份；真实图测试断言匿名 200（affiliate_surface_test.go:54-56）
branch:capability/announcements/surface/http#Handler.publicBanners 首页 active 横幅公共读轴（ActiveBanners），无调用者标识；前端适配器标注公开读端点
branch:capability/identity/surface/http#Handler.publicSettings 匿名登录页配置投影（PublicSettings），方法体不解析会话（handler.go:178-181）
branch:capability/identity/surface/http#Handler.register 匿名注册端点；RegisterVerifiedWithReferral 校验通过后签发会话，注册前无会话可要求
branch:capability/identity/surface/http#Handler.login 匿名凭证登录端点；auth.Login 校验通过后签发会话
branch:capability/identity/surface/http#Handler.resetPassword 匿名密码重置端点；凭邮件一次性验证码（ResetPassword）校验，不解析会话
branch:capability/identity/surface/http#Handler.loginWithCode 匿名验证码登录端点；LoginWithCode 凭一次性验证码校验后签发会话
branch:capability/identity/surface/http#Handler.completeOAuth OAuth 完成回调；无会话，由一次性浏览器绑定 state cookie 校验（requireOAuthStateCookie handler.go:516-537，常量时间比对，缺失/过期/不一致 fail-closed 403）
branch:capability/logicalmodel/surface/http#Handler.ServeHTTP 内联公共读分支：/api/models 与 /api/models/<code> 公共模型目录读（包文档声明公共读不要求 principal）；/api/model-defaults 与 /admin/* 不在该分支
branch:capability/payment/surface/http#Handler.notify 支付服务商回调；无会话，X-Pay-Signature 在网关适配器 Parse 内于订单查询与落账前验签，缺签/伪造 fail-closed ErrSignatureInvalid（400，不可重试）
branch:capability/policysettings/surface/http#FeaturesHandler.ServeHTTP /features 公共功能开关投影；FeaturesDeps 无 Authorize 端口，仅投影公共安全布尔量，无 actor/无密钥
branch:capability/policysettings/surface/http#PublicHandler.readAppearance 匿名品牌外观公共读轴（PublicAppearance），无会话端口
branch:capability/policysettings/surface/http#PublicHandler.readDrawingEngine 匿名默认画布引擎公共读轴（DrawingEngine），无会话端口
branch:modules/workbench/surface/http#Handler.listTools 公共工具目录只读（仅 enabled 行）；含 disabled 的全量目录走 /api/workbench/admin/tools 管理员轴；匿名 200 已由真实图测试断言
branch:modules/workbench/surface/http#Handler.listPresets 公共预设只读（仅 enabled 行，随所属工具目录），与 listTools 同一公共读轴
```

## 三、复核项（扫描器未报，但需确认是否漏报）

### A. identity `beginOAuth` / `requestCode` / `verifyEmail` 是否确实要求会话（扫描器判 reach=true）

- **`verifyEmail`（`handler.go:282-298`）：确实要求会话。** 方法体第一步 `h.principal(r)`（`:283`）解析会话，失败直接返回；之后才 `VerifyEmail(principal.UserID, principal.SessionID, …)`（`:293`）。扫描器 reach=true 正确，**非缺口、非漏报**。
- **`beginOAuth`（`handler.go:433-464`）：不要求会话。** `ResolveSession`（`:452`）仅在存在会话 cookie 时用于把流程绑定到已登录账号（重认证场景）；匿名发起 OAuth 登录是允许的（注释 :447-450：「An absent or stale cookie simply starts an anonymous login」）。扫描器 reach=true 来自条件分支内的 `ResolveSession` 调用，**属于对「可选重认证绑定」的过度判定，不是真缺口**；该方法当前未进入候选清单。
- **`requestCode`（`handler.go:317-350`）：按目的分流，不是统一要求会话。** `change_email`、或带会话 cookie 的 `verify_email` 走 `h.principal` 分支（`:331-343`，`RequestAccountCode`）；其余（匿名预注册验证码）走 `RequestCode`（`:344`）。两条轴在同一方法内，属设计内分流，**非缺口**；扫描器若后续按方法整体判 reach 需注意该混合形态。

### B. logicalmodel `simulate` 是否只从已 `authorize` 的 `adminRequest` 调用

- **是。** `simulate`（`handler.go:427-438`）全仓唯一调用点是 `adminRequest`（`:269`）；`adminRequest` 只在 ServeHTTP 完成 `h.authorize`（`:145-149`）之后被分派（`:150`）。`actor` 形参由已授权路径传入。属**调用方 gate 的辅助方法 → 误报**（见候选 11），不是真缺口。

### C. logicalmodel ServeHTTP 的 `/api/model-defaults` 是否确实经 `userDefaults → principal` 鉴权

- **是。** `/api/model-defaults` 分派到 `h.userDefaults`（`handler.go:138`）；`userDefaults` 先检查 `h.principal`/`h.defaults` 非空，再 `h.principal(r)`（`:193-201`），principal 为空/错误一律 401 `logicalmodel.unauthenticated`。GET 解析与 PUT 写入都在该 principal 之下（`:202-232`）。扫描器对该路径未报候选正确。

### D. workbench `listTools` / `listPresets` 是否设计为公共只读目录

- **是。** 两端点均不调 `authenticate`（`handler.go:102-109`、`:130-137`）；模块注释明确「public read axis 保持 `ListTools(false)`」，管理员全量走带 `RequireAdmin` 的 `ListAdminTools`（`module.go:221-234`）；store 层 `includeDisabled=false` 过滤仅 enabled 行（`store.go:67-70`、`:192-195`）；`listTools` 匿名 200 由真实图测试断言且不得泄漏 disabled 行（`admin_mounts_test.go:298-312`）。属**公共路由**（候选 16/17），不是漏报。遗留观察：预设 DTO 含 `prompt_template`，随公共目录对外；如产品后续要求预设模板仅登录可见，应作为新需求收紧后端，当前设计口径为公共。

### E. affiliate `readSettings` 是否公共站点设置读

- **是。** 端点读 policysettings 三键快照 `{enabled, mode, rate_bps}`（`api/policy.go:55-59`；装配读键 `assembly/affiliate.go:97-129`），无调用者标识；匿名请求 200 由真实图测试断言（`affiliate_surface_test.go:54-56`）。属**公共路由**（候选 2）。

### F. announcements `publicBanners` 是否公共

- **是。** `ActiveBanners` 为公开 active 横幅轴（`module.go:111-112`；store `store.go:428-429`「public active axis」），前端在首页布局消费（`web/src/app/layout/announcements-runtime.test.ts:197-216`；适配器 `adapter.ts:5`）。属**公共路由**（候选 3）。

### G. policysettings `FeaturesHandler.ServeHTTP` 的内联分支对应哪些公共路由

- 仅 **`GET /features`**（`features.go:41-47`；路由常量 `featuresRoute = "/features"` `:12`，导出 `FeaturesRoute()` `:83`）。非 GET 返回 405；handler 内无第二分支、无其他公共路由。`FeaturesDeps` 不声明 `Authorize` 端口（`:14-19`）。属**公共路由**（候选 13）。其余匿名读轴在 `PublicHandler`：`/public/appearance`、`/public/drawing-engine`（候选 14/15）。

### H. payment notifier 的签名校验链

- 链：`Handler.notify`（`handler.go:332-358`）→ `Module.HandleNotify`（`module.go:157-158`）→ `checkout.HandleNotify`（`checkout.go:232-267`）→ `handleNotify`（`checkout.go:272-298`）。顺序：`ValidateNotification`（`:273`，体积/标识校验）→ `gateway.Parse`（`:276`，**适配器内验签**）→ `ValidateParsed`（`:280`）→ `Find` 订单（`:283`）→ 才进入 `credit`/`close` 落账（`:290-297`）。验签发生在任何订单读取与账本写入之前。
- 适配器验签样例：epay `Parse`（`paymentproviders/epay/epay.go:327-352`）校验参数唯一性、pid、RSA2/MD5 签名常量时间比对，缺签/伪造返回 `common.SignatureInvalid`；其他渠道（xunhupay、alipay、wechat、zhifufm）同形态，测试钉住坏签返回 `ErrSignatureInvalid`（如 `epay_test.go:154,167,190`）。
- 失败语义：`ErrSignatureInvalid` 属确定性拒绝、不可重试（`checkout.go:842`；`checkout/internal/logic.go:247`），不会进通知重试队列。**结论：公共回调 + 签名校验，非缺口**（候选 12）。

### I. workbench 其它分支（submit / saveTool / …）是否都经 `authenticate`

- **是。** 认证辅助 `authenticate`（`handler.go:254-261`）解析 `h.principal`，空 principal fail-closed 401。已核对的分派点：`listAdminTools` `:115`、`submit` `:140`、`listTasks` `:161`、`saveTool`（POST/PUT）` :191`、`deleteTool` `:211`、`savePreset`（POST/PUT）` :223`、`deletePreset` `:243`，全部先过 `authenticate`。ServeHTTP 其余分支即公共的 `listTools`/`listPresets`（候选 16/17）。未发现漏报的未鉴权写分支。

## 四、汇总

- **分类计数**：公共路由 **16**；误报 **1**；真缺口 **0**。
- **真缺口清单**：空。
- **白名单草稿条数**：16（见第二节代码块；候选 11 为误报，不进白名单）。
- **待扫描器侧跟进（不进白名单）**：候选 11 这类「已 gate 的分派方法把授权 actor 传入辅助方法」的形态，建议 `g5_route_auth.go` 在调用图闭包中识别「经已授权 helper 传入的 actor 形参」，避免误报；identity `requestCode` 的混合会话轴（A）后续若整体判 reach 需按分支区分。
