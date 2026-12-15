# `model_access.go`

> 域：logicalmodel · 角色：Agent 运行时的模型目录读取门面 · 迁移判断：仅作反例 · 代码量：约 111 行

## 1. 角色（承担什么）
给 Agent 运行时提供只读模型访问：`NormalizedCapability` 从渠道模型恢复归一化能力配置、`TextRoutes` 列出某逻辑模型全部线路的 text 能力、`ChannelText` 按渠道+模型 key 查声明。它通过 `Runtime.ChannelCapabilityRecordRaw` / `RouteCatalogStateRaw` 走旧 state wire，属于运行时桥接门面。

## 2. 业务逻辑（可验证的事实）
- ✅ `NormalizedCapability(item)`（`model_access.go:32-53`）：`Models==nil || item==nil` → `ErrRuntimeUnavailable`；把公开 JSON 与显式 `EncodeChannelModelState` 一起喂给 `Runtime.ChannelCapabilityRecordRaw`，还原完整 `CapabilityConfigJSON` 后解码成 `generation.ModelCapabilityConfig`。注释明确：不能从公共 JSON 投影重建（会丢 capabilityConfig、价格档 selector/cost、DeletedAt，静默降级为“未声明能力”）。
- ✅ `TextRoutes(id)`（`model_access.go:65-87`）：读 `RouteCatalogStateRaw`（含隐藏持久化字段）；目录缺失/模型缺失 → `(nil,nil)`；逐线路取 `Capability` 原值；单条 `NormalizedCapability` 失败只把该条 `Text` 置 nil，**不丢线路**；不按能力预筛选，由调用方决策。
- ✅ `ChannelText(channel,key)`（`model_access.go:104-119`）：`Channels==nil`/参数空白/查找失败/能力缺失 → nil（“只回答有没有声明，不造默认能力”）；查禁用/软删模型也允许（`ChannelModelByKeyIncludingDisabled`），因为历史运行可能仍要解析。
- 失败语义：缺运行时 → `ErrRuntimeUnavailable`；读取失败向上传播；其余查询“找不到”返回 nil 而非错误。

## 3. 连接（谁用它 / 它用什么）
- 上游：Agent 运行时/媒体工具（`ChannelModelByKeyIncludingDisabled` 由组合根注入；实际 `canvas/agentadapter/agentmedia` 等读能力）；旧 `Runtime` 的 `RouteCatalogStateRaw/ChannelCapabilityRecordRaw`。
- 下游：`logicalmodel.Runtime`、`runtime_state_wire.go`、`runtime_wire.go`（state codec）、`generation.ModelCapabilityConfig`、`model.ChannelModel`。
- 跨域边：绿地的等价读需求（“给 Agent 工具看模型能力清单”）应经 `logicalmodel/api` 的目录读接口 + `channeladmin/api` 的能力事实，不应暴露 state wire。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：`TextRoutes` 的“单条损坏不丢整条线路”、`ChannelText` 的“缺失即 nil 不造默认”、允许查禁用记录的“历史运行仍要解析能力”——都是好的失败/兼容语义。
- 反面 1：**整个门面建立在 state wire 上**：为保留 `json:"-"` 字段必须先 `EncodeChannelModelState` 再塞进 `runtimeState` 再解码（`model_access.go:36-50`、`channel_capability_view.go:5-27`）。这是旧实现“公开 JSON 是事实源”的补丁，绿地应直接读 store 行/typed 端口。
- 反面 2：`ModelAccess` 持 `*Runtime`（一个巨大可变运行时），并用接口 `ChannelModelByKeyIncludingDisabled` 让组合根注入 repository；职责跨了目录、渠道、能力解码三层。
- 反面 3：依赖 `generation` 的具体能力配置结构，而非稳定契约。
- 删除测试：若绿地有 typed 目录读契约 + channeladmin 能力事实，此文件可整体消失而不丢业务。

## 5. 绿地重写落点（What if rewriting）
- 落点：不迁移本文件。等价能力：
  - `capability/logicalmodel/api.Directory`（`Revision/Routes` 等）+ 只读 `CapabilityProfile` 投影；
  - `capability/channeladmin/api.Directory`（渠道模型能力事实）；
  - Agent 媒体工具的模型查询在 Slice 4 由 `capability/agent` 组织，不反向持有 logicalmodel Runtime。
- 要保留的语义：按模型列出全部线路的 text 能力（保留坏线路占位/降级策略由调用方决定）；缺失返回 nil 不造默认；历史禁用模型仍可解析能力。
- 必须改变的做法：禁止 state wire / raw JSON / `EncodeChannelModelState` 往返；读 store 的 typed 字段。
- 最小测试点：无运行时/无模型 → 明确错误/空；单线路能力损坏 → 线路保留、Text 为 nil；禁用模型仍可返回 text 能力；空参数返回 nil。

## 6. 证据
- `backend/internal/logicalmodel/model_access.go:14-24` — 接口与结构。
- `backend/internal/logicalmodel/model_access.go:32-53` — 走 state wire 的 `NormalizedCapability`。
- `backend/internal/logicalmodel/model_access.go:65-99` — `TextRoutes` / 目录读取失败语义。
- `backend/internal/logicalmodel/model_access.go:104-119` — `ChannelText` 缺失即 nil。
- `backend/internal/logicalmodel/channel_capability_view.go:5-27` — `runtimeState` 拼接补丁。
