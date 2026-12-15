# `capability_normalize_spec.go`

> 域：generation · 角色：`CapabilitySpec` 的编解码/校验/归一 · 迁移判断：保留并重写 · 代码量：约 111 行（非空）

## 1. 角色（承担什么）

把持久化的能力规格 JSON 解码并归一：版本必须为 1、capability 必须声明、operations 小写去重、inputs 名称归一/范围检查/重名拒绝、options 名称走别名/重名拒绝/约束必须二选一（值集或数值范围）、图片参数表用协议校验。

## 2. 业务逻辑（可验证的事实）

- ✅ `NormalizeCapabilitySpec`：`Version != 1` → `能力配置 version 必须为 1`；capability 为空 → 报错；operations 归一为小写去重（`:27-52,54-65`）。
- ✅ inputs：名称归一；`Min<0` 或 `Max<Min` → `输入能力范围无效`；归一后重名 → `输入能力存在重复名称：x`（`:66-79`）。
- ✅ options：名称经 `CanonicalModelOptionName`（image 保留原名，其余走 `CanonicalCapabilityOptionName`：duration→videoSeconds、aspectRatio→size、resolution→vquality）；空名/别名后重名拒绝（`:80-96`）。
- ✅ 选项约束：必须且只能有 `Values` 或数值范围之一；有范围必须同时有 Min/Max；`Max<Min` 无效；`Step` 必须 `>0`（`:97-116`）。
- ✅ 图片 `ImageParameters!=nil` 时调 `protocol.ValidateImageParameters`，失败转 `BadAuthRequest`（`:46-50`）。
- ❓ `DecodeCapabilitySpec` 凡 JSON 错都报“能力配置不是有效 JSON”（`:10-19`），无法区分语法错与归一错；绿地应保留 cause。

## 3. 连接（谁用它 / 它用什么）

- 上游：`logicalmodel/runtime_bridge.go:47-56`（`NormalizeSpec/DecodeSpec`）、`logicalmodel/runtime_catalog.go`、`task/application/creation_system_selection.go`、`channeladmin` 能力（规格）读写。
- 下游：`protocol.ValidateImageParameters`、`kernel`、`capability_match` 的别名规则。
- 跨域边：`capability/logicalmodel` 的 `logical_model_revisions.capability_spec_json` 保存/读取必须过 generation 规格归一；绿地可把 `CapabilitySpec` 归 `capability/generation/api`，归一纯函数在 `submission`，logicalmodel 只存/读。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`Values` 与数值范围互斥、范围必须双端、Step>0、名称别名后查重——这些都是防空规格的硬校验。
- 反例：`DecodeCapabilitySpec` 吞掉原始错误（不保留 `Unwrap`），排障困难；绿地用 `%w` 或结构化 cause。
- 反例：别名映射依赖 `capability_match/rules` 的全局函数；作为纯规则可保留，但应在 `submission/internal` 自包含。
- 反例：图片参数校验再次依赖 `protocol` 包（`ValidateImageParameters`）；绿地参数定义应作为 API 数据校验。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/generation/submission/internal`（`NormalizeSpec/ValidateSpec` 纯函数）+ `capability/generation/api`（`CapabilitySpec` 定义）。
- 保留：version=1、capability 必填、operations 去重、inputs 范围、options 互斥约束、别名去重。
- 改变：错误保留 cause；不 import `protocol`；把 spec 定义与消费方（logicalmodel）解耦为 `api`。
- 最小测试：version≠1 拒；`Values`+范围同时给拒；inputs Max<Min 拒；别名重复（`duration` 与 `videoSeconds`）拒；JSON 语法错可 `errors.As`。

## 6. 证据

- `backend/internal/generation/capability_normalize_spec.go:10-52` — 编解码与入口。
- `backend/internal/generation/capability_normalize_spec.go:54-116` — 三项归一与约束校验。
- 调用点：`backend/internal/logicalmodel/runtime_bridge.go:47-56`。
