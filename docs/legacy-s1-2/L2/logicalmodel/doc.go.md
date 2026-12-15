# `doc.go`

> 域：logicalmodel · 角色：包边界声明 · 迁移判断：收敛合并 · 代码量：约 6 行

## 1. 角色（承担什么）
这是旧 `logicalmodel` 的包注释：声明它拥有纯逻辑模型目录、路由、覆盖度、报价与价格投影规则，同时明确非目标——不处理 HTTP、不做事务扣费/建单、不直连数据库、不调供应商、不做 task/canvas/drama 编排。它属于“领域边界宣言”，没有可执行逻辑。

## 2. 业务逻辑（可验证的事实）
- 非目标清单是理解全包的关键：`HTTP handling`、`transactional credit deduction or order creation`、`direct database access`、`provider calls`、`task/canvas/drama orchestration` 均被声明为不归本包。
- ✅ 这套边界划分本身成立：目录/能力覆盖、可见性、路由与价格档选择是逻辑模型域的职责，应在绿地保留为域内不变量，而不是散到 handler 或 repository。
- 🛠️ 但旧源码并未守住该声明：同包的 `runtime_*` 文件实际创建 `BillingOrder`、改 `Task` 路由、写审计、解密任务输入、读 `api_call_logs` 并持有进程内缓存（见 `runtime_billing_orders.go:130-176`、`runtime_attempts.go:336-353`、`runtime_catalog.go:34-68`、`runtime_availability.go:24`）。
- ❓ “纯逻辑”与“有 IO 的运行时”被装进同一个 Go package，导致包注释只是愿望；绿地需要靠子包与 import 纪律落实它，而不是靠注释。

## 3. 连接（谁用它 / 它用什么）
- 上游：无（包文档不被调用）。
- 下游：无。
- 跨域边：这条声明就是绿地 `capability/logicalmodel` 的职责边界来源；连接面应记录“本域只对外提供目录/路由/分组/尝试语义，扣费由 `billing.Quoter`、渠道事实由 `channeladmin`、任务控制由 `task` 负责”。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取之处：把“模型目录/路由不是计费、不是任务编排”写在包首，业务边界意识清楚。
- 反面教材：声明与实现不一致。3,000+ 行的 `runtime_*` 把一个本应纯净的 capability 包变成了带 Host 依赖、进程内缓存、Raw JSON 桥、订单写入的“大运行时”。绿地若照抄包结构，会直接违反 G1/G2/G4（子包导出面、跨域只走 api、禁全局/后置注入）。
- 删除测试：删掉本文件业务能力不消失，但删掉它表达的分层判断会让绿地再次把计费与路由揉在一起。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/` 下按不变量拆 `catalog/`、`routing/`、`group/`、`attempts/` 四个平铺子包，各自有 `<sub>.go` 门面与 `internal/`；IO 落 `store/`，对外只暴露 `surface/http` 与 `api/`。
- 要保留的语义：目录/路由/覆盖度是纯规则，可脱离 DB 做表驱动测试；不变量子包 `internal/` 不 import `database/sql`、`net/http`、`log`。
- 必须改变的做法：不再有单个 `logicalmodel` 包承载运行时依赖袋；跨域依赖全部经 `api.Deps` 窄接口由 `assembly` 注入（G3）。
- 最小测试点：G2 import 图断言 `catalog/`、`routing/` 的 `internal/` 不 import `billing`/`task`/`channeladmin` 具体实现，只依赖本域类型。

## 6. 证据
- `backend/internal/logicalmodel/doc.go:1-6` — 包边界声明与非目标清单。
- `backend/internal/logicalmodel/runtime_billing_orders.go:130-176` — 实际创建计费订单（与“不建单”冲突）。
- `backend/internal/logicalmodel/runtime_attempts.go:336-353` — 实际改任务路由与输入（与“不做 task 编排”冲突）。
- `backend/internal/logicalmodel/runtime_ports.go:29-83,124-162` — 30 方法 StorePort 与 18 字段依赖袋。
