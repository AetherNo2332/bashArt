# `protocol/expression.go`

> 域：protocol · 角色：manifest 表达式求值器（无代码执行的受限 DSL） · 迁移判断：改判修订 · 代码量：约 661 行

## 1. 角色（承担什么）

声明式协议的“表达式引擎”：对 JSON 值递归求值——标量/数组/对象原样或递归、`${path}` 引用、单 key `$operator` 算子分派；运算符从 `$ref/$literal/$coalesce` 到字符串/数组变换、条件、算术、比较；另含路径取值、插值、真值/字符串/数字转换等基础函数。注释明确：不运行插件代码、不暴露宿主对象（`expression.go:12-14`）。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：求值规则：nil/bool/数字原样；字符串 `${path}`（trim 后以 `${` 开头、`}` 结尾）→ `manifestPathValue(env, 内层)`；数组递归并**丢弃 nil 结果**；map 若恰好单 key 且以 `$` 开头 → 算子；否则递归对象并丢弃 nil 值；其它类型经 JSON round-trip 后递归（`expression.go:15-67`）。
- ✅ 沿用：核心算子（`expression.go:69-439`）：`$ref`（读 env 路径，可含 `{{}}` 先插值，见 `expression_operators.go`）、`$literal`（原样）、`$coalesce`/`$default`（数组第一个非空）、`$concat`（字符串拼接）、`$concatArrays`、`$map`/`$filter`（`from`/`as` 默认 `item`/`in` 或 `where`；子环境加 `<alias>` 与 `<alias>Index`）、`$indexObject`（`from/as/prefix`，可选 `max` 截断，跳过空值）、`$first/$last`、`$at`（越界→nil）、`$len`（数组/map 长度或 rune 数）、`$split`（分隔符不能为空）、`$if`（condition/then/else）、`$switch`（cases[].when/then，否则 default）、`$omitEmpty`、`$lower/$upper/$trim/$toString/$toInt/$toFloat/$toBool/$dataMime/$dataPayload/$json`、`$merge`、`$sortByOrder`（按 `order` 稳定排序）、`$add/$multiply/$divide/$min/$max`、`$ceilStep([value,step])`（step 必须 >0，向上取到 step 倍数）、`$eq/$ne/$gt/$gte/$lt/$lte/$in/$and/$or/$not`。
- ✅ 沿用：算术：`$divide` 必须恰好 2 操作数、分母为 0 报错；`$min/$max` 初值 ±Inf；结果若 `math.Trunc==自身` 转 int，否则 float64（`expression.go:364-430, 656-661`）。
- ✅ 沿用：比较：`$eq/$ne` 用 JSON 序列化字符串比较（类型敏感：`1` vs `1.0` vs `"1"` 不同）；`$gt/...` 用 `manifestFloat`（字符串可解析为数字）；`$in` 逐项 JSON 相等；`$and/$or` 对数组各项 truthy 折叠（`expression.go:441-497`）。
- ✅ 沿用：真值：nil/false/空串/`"false"/"0"/"no"/"null"`/数值 0/空数组/空 map 为假，其余真（含非空字符串、非零数字、`"[]"` 等）；`manifestString`：nil→""，数字去尾零，bool→"true"/"false"，对象/数组→JSON；`manifestFloatValue`：数字/数字字符串；`manifestInt` 截断（`expression.go:576-661`）。
- ✅ 沿用：`interpolateManifestString`：循环找 `{{path}}` 并替换为 `manifestString(env[path])`；找不到结束标记则原样返回（`expression.go:499-514`）。
- ✅ 沿用：`manifestPathValue`：`.` 分隔（去首尾点）；map 按键、数组按非负数字索引，越界/类型不符→nil；空路径返回根（`expression.go:516-536`）。
- ✅ 沿用：`cloneManifestEnv` 浅拷贝 env 供 `$map/$filter/$indexObject` 子作用域（`expression.go:538-544`）；`manifestArray` 对标量包成单元素数组（`expression.go:546-554`）；`manifestObject` 非 map 返回 nil。
- ❓ 安全性：不执行代码、只读 env，这是正确的沙箱方向；但**无递归深度、节点数、字符串/数组长度、`$map/$filter` 迭代上限**。manifest 包上限 512 KiB，但 URL/响应可到 64 MiB，恶意/失控表达式可造成 CPU/内存放大（推断，需按实际入口评估）。
- ❓ `interpolateManifestString` 无迭代上限：若替换结果仍含 `{{...}}`（自引用或值里带模板），可能死循环；见 L2 `manifest_request.go`。
- ❓ `${path}` 只在整串以 `${` 开头、`}` 结尾时识别；混合文本需用 `$concat` 或 `{{}}`；两套语法并存。
- ❓ `$toInt` 用 `int(float64)` 截断，超大值/NaN 时行为未定义/不显式报错；`$randomInt` 不在本文件但同属表达式体系（见 `expression_operators.go`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest_request.go:31, 51, 81, 95, 112, 128, 132, 136`（body/path/headers/query/files/contentType 求值）、`manifest_adapter.go:415`（validations）、`manifest_adapter.go:338-384`（响应模板/usage/queueAhead）、`manifest_adapter.go:428-452`（响应媒体）；`expression_operators.go` 注册额外算子。
- 下游：`encoding/json`、`fmt`、`math`、`sort`、`strconv`、`strings`。
- 跨域边：纯内部；随 manifest 引擎保留/收敛。

## 4. 反思（旧实现的反面教材或可复用内核）

- 优点：白名单算子 + 纯 JSON 输入输出，不 eval、不读宿主对象，思路是正确的“安全受限 DSL”；`$map/$filter/$if/$merge` 能覆盖大量上游 body 构造，支持 70+ 官方 manifest 包。
- 过重：661 行 30+ 算子 + 67 行扩展 + 旧 `fields` transform 管道 + `{{}}` 插值 = 一套图灵完备度不低的小语言，但没有语法文档/类型系统/调试器；对每个 manifest 作者和后续维护者都是隐形成本。绿地已落成 `{{var}}` 单层模板（`manifest/internal/manifest.go:285-367`），证明 04 §1.3 不要求这套算子。
- 健壮性缺口：无深度/规模预算；响应侧求值错误被 `manifest_adapter` 吞掉（`manifest_adapter.go:430-433, 448-451, 381-383`），导致“表达式写错”表现为空值/无结果而非明确错误；`$randomInt` 使同一请求不可复现，且用 `math/rand/v2` 全局源，测试只能验证范围。
- 类型语义隐晦：`$eq` JSON 文本比较（`1`≠`1.0`）、数值比较把字符串转数字、truthy 对字符串 `"false"`/`"0"` 特殊处理——对 manifest 作者不直观；旧 `fields` transform（`omit_auto` 认 `auto/default`）与新算子两套语义。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/manifest/internal`（当前绿地模板：只有 `{{var}}` 替换 + 固定响应路径 + `statusMap`）。若确认 W1 不需要旧 70+ manifest 的完整表达式能力，**不迁移**这套算子；若需要，作为独立、可测试、带预算的解释器子系统，不混在 adapter 里。
- 保留（若保留 DSL）：纯 JSON 输入输出；`$ref` 只读 env；丢弃 nil 的数组/对象语义；`$ceilStep`/`$divide` 的硬校验；`$map/$filter` 的 alias/Index 约定；`interpolateManifestString` → 改为单遍 + 长度上限。
- 必须改变：加入深度/节点数/输出大小/迭代次数上限（fail-closed 错误）；响应求值错误不再静默；`$randomInt` 改为注入随机源（可复现测试）或删除；统一一种模板/引用语法；对 `$eq`/truthy 的隐式转换写进契约并测试。
- 最小测试点：每个算子至少 1 正 1 负；嵌套深度上限；自引用插值拒绝；除零/负 step/类型不匹配报错；`$map/$filter` 别名与索引；数字精度（int64 边界）；`$sortByOrder` 稳定；未知 `$operator` 报错。

## 6. 证据

- `backend/internal/protocol/expression.go:15-67` — 求值主循环。
- `backend/internal/protocol/expression.go:69-439` — 算子集合。
- `backend/internal/protocol/expression.go:441-536` — 比较/插值/路径。
- `backend/internal/protocol/expression.go:576-661` — 真值/字符串/数值转换。
- `backend/internal/protocol/manifest_adapter.go:426-453` — 响应求值错误被吞。
- `backend/internal/protocol/expression_test.go` — 8 个表达式测试。
- 绿地对照：`capability/protocol/manifest/internal/manifest.go:330-367`（模板展开）。
