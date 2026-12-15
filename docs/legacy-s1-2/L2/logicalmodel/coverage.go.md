# `coverage.go`

> 域：logicalmodel · 角色：能力合同覆盖度校验与意图匹配 · 迁移判断：保留并重写 · 代码量：约 383 行

## 1. 角色（承担什么）
校验“前台模型声明的能力范围”是否被启用线路完整覆盖，并判定一次生成意图（能力/操作/素材数量/参数）是否被某份能力合同支持。它是目录可用性、管理员保存校验、任务选路三处共用的纯规则内核。

## 2. 业务逻辑（可验证的事实）
- ✅ `ValidateProductSpecWithinRoutes(product, routeSpecs)`（`coverage.go:14-32`）依次校验：
  1. 每条线路的能力类型必须与产品能力归一化后相同（`coverage.go:34-42`）；
  2. 产品 `Operations` 每项至少被一条线路支持；线路 `Operations` 为空表示不限制操作；产品未声明操作时，至少要有一条不限制操作的线路（`coverage.go:44-75`）；
  3. 每个 `Inputs` 约束必须被线路约束的并集**连续覆盖**（`input` 区间逐点找最长覆盖，任何缺口失败，`coverage.go:77-95`）；
  4. 每个 `Options` 约束：无线路声明该参数 → 失败；任一线路含 `*` 通配 → 通过；有 `Values` 则逐值判断被支持；纯区间则连续/离散覆盖（`coverage.go:99-244`）。
- ✅ 数值细节：浮点比较容差 `1e-9`；离散区间点数 `floor((max-min)/step+1e-9)+1 ≤ 10000` 时逐点校验，超过则退化为区间包含 + 步长兼容判断（`(candidate.Min-route.Min)/route.Step` 与 `candidate.Step/route.Step` 均近似整数，`coverage.go:154-196`）；连续区间用“并集推进”直到覆盖到最大值（`coverage.go:216-235`）。
- ✅ `MatchCapability(spec, intent)`（`coverage.go:266-279`）检查五类并汇总 `Reasons`/`Issues`：
  1. 图片参数：若合同声明 `ImageParameters`，把 `Required` 全部置 false 后解析请求值；`size` 命中预设时移除 `size` 参数再校验；违规记 `kind=image_parameter`（`coverage.go:283-302`）；
  2. 能力类型归一化后必须相等；
  3. 操作：非空且合同声明操作时必须在白名单内（空合同=不限制）；
  4. 输入：负数量报错；未声明输入但数量>0 报错；已声明必须在 `[Min,Max]`；合同声明的最小数量也检查（`coverage.go:328-354`）；
  5. 参数：名字先按能力 canonical 化；`InactiveCapabilityOptionValue` 的值直接跳过（如 auto/any 不作为不支持）；未声明参数报错；`MatchOptionConstraint` 失败报“超出支持范围”（`coverage.go:356-371`）。
- ✅ 文案标签为固定中文映射（size/quality/…; image/video/audio/mask），错误消息是业务可读文本的一部分。

## 3. 连接（谁用它 / 它用什么）
- 上游：`catalog.go`（可用性/意图匹配）、`service.go:390-407,577-595`（保存与可用性）、`runtime_router.go:407-409`（线路匹配）、`runtime_attempts.go:223-226,519-524`（切线与归档重试）、`runtime_pinned.go:93-96`、`runtime_management.go:168-179`（仿真）；`drama` 直接调用 `logicalmodel.MatchCapability`。
- 下游：`generation`（`NormalizeCapability`、`ContainsNormalized`、`MatchOptionConstraint`、`CapabilityImageSizePresetMatches`、`NormalizedScalar` 等）、`protocol.ImageParameter`、`kernel.BadAuthRequest`。
- 跨域边：能力合同由 `generation`/`logicalmodel` 共享；绿地应把“合同覆盖/意图匹配”落为 `logicalmodel/catalog/internal` 纯函数，`generation` 只提供规格模型，不重复实现判定。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：区间并集覆盖与离散/连续分治是此处最值得保留的精度；逐值的 `*` 通配与 `InactiveCapabilityOptionValue` 的“auto/any 不当作不支持”也很关键，直接决定模型会不会被误判不可用。
- 反面 1：大量规则依赖 `generation` 的全局约定（归一化、匹配、预设），`logicalmodel` 与 `generation` 形成双向知识耦合；绿地应有单份 `CapabilitySpec` 规则归属，另一个域经 `api` 读结果。
- 反面 2：`MatchCapability` 的 `Issues` 用 `Kind` 字符串（`image_parameter/option/input/...`）与中文 `Reason` 混作业务与展示；绿地应 typed kind + 结构化参数，文案由 surface。
- 反面 3：覆盖度失败一律 `kernel.BadAuthRequest`，没有稳定错误码；管理端只能用中文串展示。
- 删掉本文件业务会消失：没有它就无法阻止“前台声明的参数没有线路能承接”，必须保留且补测试。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/catalog/internal/coverage.go`（覆盖度）与 `routing/internal/match.go`（意图匹配）；`catalog/catalog.go` 暴露 `ValidateCoverage`，`routing` 暴露 `Match`，`api` 定义 typed `CapabilityIssue`。
- 要保留的语义：五类检查顺序与 issue 汇总；区间并集覆盖（含 1e-9 容差、10000 点阈值）；通配/auto-any 特例；图片预设短路；输入数量上下限。
- 必须改变的做法：抛出 typed 错误而非 `kernel`；不导出标签 helper；把 `CapabilitySpec` 归属与 `generation` 对齐，避免两份定义/转换。
- 最小测试点：区间有缺口/恰好连续；步长不兼容；>10000 离散区间；`*` 通配加预设施加；`1.5k` 分辨率别名；负数输入；未声明参数；`auto`/`any`。

## 6. 证据
- `backend/internal/logicalmodel/coverage.go:14-75` — 总校验、能力/操作覆盖。
- `backend/internal/logicalmodel/coverage.go:77-244` — 输入与选项覆盖（区间并集、离散/连续）。
- `backend/internal/logicalmodel/coverage.go:266-371` — `MatchCapability` 五类检查。
- `backend/internal/logicalmodel/coverage.go:373-419` — 中文标签映射。
- `backend/internal/logicalmodel/runtime_legacy_rules_test.go`（测试函数 `TestValidateProductSpecWithinRoutes*`、`TestMatchCapability*`）— 现有边界断言。
