# `capability_image_config.go`

> 域：generation · 角色：把协议声明的图片参数合同导入/限制到模型能力配置 · 迁移判断：收敛合并 · 代码量：约 89 行（非空）

## 1. 角色（承担什么）

处理“插件声明了 `ImageParameter` 合同”的模型：从旧字段（`Size/Resolution/Quality/TransparentBackground/MaxOutputs`）一次性导入参数配置，再按协议定义收紧可取值/默认值，最后交给 `protocol.ResolveImageParameters` 与 `ProjectImageParameters`。

## 2. 业务逻辑（可验证的事实）

- ✅ `ResolveImageCapabilityParameters`：先 `importImageCapabilityParameters`，再 `protocol.ResolveImageParameters(definitions, configured, model)`，失败转 `BadAuthRequest("图片参数配置无效："+err)`，成功后 `ProjectImageParameters` 回投旧字段（`capability_image_config.go:8-16`）。
- ✅ 仅当 `image.Parameters == nil` 时导入（已有配置不覆盖）：跳过不适用于当前模型的参数；老 quality-only 线路仅当所有 quality 值都在协议契约内时才升格为 imageResolution（`:18-61`）。
- ✅ `importImageParameterFields` 的字段映射：size←`Size.Parameter!="none"`；imageResolution←`Resolution.Supported`；quality←`Quality.Supported`；transparentBackground←`Supported/Default`；count←`MaxOutputs`（保留两者较小上界）（`:42-73`）。
- ✅ `restrictImportedImageParameter`：把旧值按 `definition.Accepts` 过滤，空则禁用；默认值不在允许值内时取第一个；写回 `Enabled`（`:74-92`）。
- ❓ `hasQuality` 只看协议是否有 quality 定义；若插件同时声明 quality 与 imageResolution，旧 quality 不会再升格（预期）；需确认与新 `protocol.ImageParameter` 契约一致。

## 3. 连接（谁用它 / 它用什么）

- 上游：`capability_normalize.go:71-83`（`normalizeImageCapability` 在 registry 有图片参数合同时调用）。
- 下游：`protocol.ResolveImageParameters`、`ProjectImageParameters`、`ImageParameterDefaults`、`kernel`。
- 跨域边：`capability/protocol` 的参数合同 → generation 归一化 → channeladmin 保存的能力 JSON；绿地这是“协议声明 → 能力归一化”的边界，归 `submission` 或 `channeladmin` 管理端归一化，不应在运行时重新导入。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：旧字段到参数合同的单向导入 + 限制规则（保证升级不丢配置、不引入非法值）是迁移期真需求；绿地若做参数化能力，应保留“旧配置升级一次、规范化落库”的语义。
- 反例：导入逻辑在**运行时归一化**里执行（每次读都做），把“迁移”与“校验”混在一起；绿地应在管理端保存时一次性规范化并带 `version`，运行时只读冻结配置。
- 反例：函数依赖 `protocol` 包的定义结构；与 capability_spec 一样存在两套字段源的耦合。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin`（保存/迁移时的能力配置归一化，复用纯规则）+ `capability/generation/submission`（运行时只读校验）；`capability/protocol` 只提供参数定义类型。
- 保留：旧字段→参数的导入映射、按协议收紧值域、`Enabled` 处理。
- 改变：不做运行时重复导入；不直接读 `protocol.Registry`；错误类型统一。
- 最小测试：quality-only 升格仅在值全在契约内；越界值被过滤/禁用；默认值回退第一个；count 取 `min(MaxOutputs, definition.Max)`。

## 6. 证据

- `backend/internal/generation/capability_image_config.go:8-40` — 入口与导入。
- `backend/internal/generation/capability_image_config.go:42-92` — 字段映射与限制。
- 调用点：`backend/internal/generation/capability_normalize.go:71-83`。
