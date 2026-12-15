# `protocol/manifest_payment_methods.go`

> 域：protocol · 角色：支付插件“可用支付方式目录”校验 · 迁移判断：明确退役 · 代码量：约 23 行

## 1. 角色（承担什么）

`validatePaymentProviderMethods(manifest, provider)`：校验 `ManifestPaymentProvider.Methods` 里每个支付方式的 ID（`ValidPaymentMethodID`）与 Label 非空、方式 ID 不重复，以及 `MethodsField`（若声明）必须指向 `Configuration.Fields` 中的配置字段。被 `manifest.go` 的 payment provider 校验调用。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用（作为旧业务事实）：`Methods` 每项 `ID` 必须通过 `ValidPaymentMethodID`（1..32 位小写字母/数字/`-`/`_`，首字符字母或数字）且 `Label` trim 非空；重复 ID 报错（`manifest_payment_methods.go:8-18`）。
- ✅ 沿用：`MethodsField` 非空时必须存在于 `manifest.Configuration.Fields` 的 `Name` 中，否则报“不是配置字段”（`manifest_payment_methods.go:19-22`；`manifest.go:454-461`）。
- 语义（来自 `types.go`/`manifest.go`）：`Methods` 是渠道内可选支付方式目录（名称+图标）；`MethodsField` 指向保存“已启用方式”的配置字段，值为逗号分隔的方式 ID，可写成 `id:名称` 增加目录外方式；为空时目录中的方式全部启用（`types.go:360-370`）；ID 会原样作为渠道下单参数，宿主据此拒绝任意字符串（`manifest.go:436-438`）。
- 该规则与 AI 协议翻译无关，属支付插件/渠道下单参数安全。

## 3. 连接（谁用它 / 它用什么）

- 上游：`manifest.go:429-431`（`validatePaymentProviderContributions`）。
- 下游：`ValidPaymentMethodID`、`manifestHasConfigField`（同包）；`fmt`、`strings`。
- 跨域边：`payment` 域消费 `ManifestPaymentProvider`（`payment/types.go`、`payment/providers.go:248` 用 `ValidPaymentMethodID` 校验下单 ID）；`plugincenter` 装载支付插件（`reload.go:54-70, 127-174`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 这是 protocol 越界的直接证据：一个做 AI 请求翻译的包在验证“支付方式目录”与下单参数白名单。真正的约束（下单 ID 白名单）应在 `capability/payment` 的收单入口/配置校验，而不是协议清单里。
- 可复用的只有“支付方式 ID 白名单”本身的规则（1..32、小写字母数字开头、`-`/`_` 后续）；绿地支付域若保留支付方式目录，应把此规则放在支付域并配测试。
- 风险：`MethodsField` 指向任意 Configuration 字段，配置值由用户填写、可含任意 `id:名称`；若消费方不再次校验，目录外 ID 会直达下单参数——`ValidPaymentMethodID` 只在 manifest 静态校验时用，运行时对 `MethodsField` 值的校验需在支付域确认（❓ 旧 `payment/providers.go:248` 只是部分）。

## 5. 绿地重写落点（What if rewriting）

- 落点：不落 `capability/protocol`；明确退役本文件。若 W1+ 恢复支付插件/方式目录，迁 `capability/payment`（或 plugin admin）并在收单参数构造处做白名单校验。
- 保留：支付方式 ID 的字符/长度规则与重复校验（迁走后保留语义）。
- 改变：不在协议 manifest 里表达支付方式；`MethodsField` 的运行时取值也需白名单校验（不只是静态字段存在性）。
- 最小测试点（支付域）：合法/非法方式 ID；重复 ID；MethodsField 指向不存在字段；配置值含目录外 `id:名称` 时仍按白名单拒绝非法 ID。

## 6. 证据

- `backend/internal/protocol/manifest_payment_methods.go:8-23` — 全部实现。
- `backend/internal/protocol/manifest.go:429-431` — 调用点。
- `backend/internal/protocol/manifest.go:436-452` — `ValidPaymentMethodID`。
- `backend/internal/protocol/types.go:360-370` — 支付方式目录语义。
- `backend/internal/payment/providers.go:248` — 支付域对方式 ID 的校验。
- `backend/internal/protocol/payment_rpc_test.go` — `TestPaymentProviderMethodsValidation`。
