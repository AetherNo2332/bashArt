# `protocol/expression_operators.go`

> 域：protocol · 角色：表达式扩展算子（动态 $ref、$urlEncode、$randomInt） · 迁移判断：改判修订 · 代码量：约 67 行

## 1. 角色（承担什么）

`expression.go` 的算子分派兜底：`evaluateManifestRef` 支持含 `{{}}` 的动态路径；`evaluateManifestExtraOperator` 提供 `$urlEncode`、`$randomInt`；另拆出函数避免继续增大主 switch。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`evaluateManifestRef(operand, env)`：operand 必须是 string，否则报 `$ref requires a string path`；路径含 `{{` 时先 `interpolateManifestString`，插值后 trim 为空返回 nil；再 `manifestPathValue(env, path)`。用于访问以动态 taskId 为顶层键的响应（如 ComfyUI `/history`）（`expression_operators.go:10-24`）。
- ✅ 沿用：`$urlEncode`：求值后 `url.QueryEscape(manifestString(value))`；注释说明上游文件名含空格/中文/括号时拼查询串必须转义（`expression_operators.go:29-36`）。
- ✅ 沿用：`$randomInt([min,max])`：必须 2 元素数组；求值后 `int64(manifestInt(...))`；若 high<low 交换；low==high 返回 low；否则 `low + rand.Int64N(high-low+1)`（闭区间）（`expression_operators.go:37-66`）。
- ✅ 沿用：未知算子报 `unsupported manifest operator %q`（`expression_operators.go:41-43`）。
- ❓ `$randomInt` 使用 `math/rand/v2` 全局源，结果不可复现、不可注入；对“每次请求换随机种子”的上游（如某些生图接口）是现实需求，但让 manifest 求值失去纯函数性；快照/重放/审计时同一个任务重放请求会产生不同 body（推断）。
- ❓ 动态 `$ref` 依赖 `interpolateManifestString`：若 taskId/响应键包含 `{{...}}` 可能触发二次插值或死循环（见 L2 `expression.go`）；taskId 来自上游，不可信。

## 3. 连接（谁用它 / 它用什么）

- 上游：`expression.go:437` 的 default 分支调用 `evaluateManifestExtraOperator`；`$ref` 在 `expression.go:71-72`。
- 下游：`fmt`、`math/rand/v2`、`net/url`、`strings`；同包 `evaluateManifestValue`、`manifestPathValue`、`interpolateManifestString`、`manifestInt`、`manifestString`。
- 跨域边：纯内部；随 manifest 引擎。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`$urlEncode` 是真实兼容点（中文/空格文件名）；动态 `$ref` 对 ComfyUI 类“以 taskId 为 key 的 history”必要。
- 问题一：`$randomInt` 把非确定性带进“纯翻译层”，是 manifest 引擎最不像“声明式”的地方；若保留应把随机源做成注入依赖（`Rand func() int64`）并支持 seed 以重放。
- 问题二：`$ref` 的路径插值会把环境值当模板再解析，属于“数据当代码”的边界；应只做一次替换，且对路径表达式来源做白名单（只允许 `taskId` 等宿主键）。
- 拆分出发点是减小主文件体积，但把同类语义散在两文件（`evaluateManifestRef` 在主 switch、扩展在另一文件），读时需要两边跳。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol/manifest/internal` 若保留扩展算子；否则 provider 专用请求构造（如 ComfyUI）直接写代码 adapter，更直观。
- 保留：`$urlEncode` 语义；`$randomInt` 的闭区间与交换规则；`$ref` 动态路径能力（如仍支持旧 manifest）。
- 改变：随机源注入/可复现；`$ref` 插值单遍 + 上限；未知算子错误已 fail-closed（保持）；把扩展算子并回算子目录文档。
- 最小测试点：`$ref` 动态路径（含 `{{taskId}}`）；空插值→nil；非 string 操作数报错；`$urlEncode` 中文/空格；`$randomInt` 边界（相等、反序、范围）；未知算子报错。

## 6. 证据

- `backend/internal/protocol/expression_operators.go:10-44` — `$ref` 与扩展分派。
- `backend/internal/protocol/expression_operators.go:46-67` — `$randomInt`。
- `backend/internal/protocol/expression.go:71-72, 437` — 调用点。
- `backend/internal/protocol/expression_test.go` — `TestEvaluateManifestRefExpandsPlaceholdersInPath`、`TestEvaluateManifestURLEscape`、`TestEvaluateManifestRandomIntStaysInRange`。
