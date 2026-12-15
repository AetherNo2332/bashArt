# `media_transport_read.go`

> 域：channeladmin · 角色：渠道级参考素材传输策略只读查询（薄壳） · 迁移判断：保留并重写（用量若 W1 不需要则删除） · 代码量：约 14 行

## 1. 角色（承担什么）

对外暴露只读查询 `ChannelMediaTransport(id)`：读取某渠道的参考素材发送策略（`generation.ReferenceMediaTransport`），底层是 `channels.go:514-542` 的 `channelMediaTransport`（读取 `SystemSetting` 键 `channel_media_transport:<id>`）。属于「读取投影/薄壳」，供外部（如生成执行、素材预备）查询渠道的媒体发送方式。

## 2. 业务逻辑（可验证的事实）

- ✅ `s == nil || s.repo == nil` → `kernel.NewAppError(503, "渠道管理服务未配置")`（失败关闭）。
- ✅ 否则 `s.channelMediaTransport(id)`：`repo.SystemSetting("channel_media_transport:" + id)`；`ErrRecordNotFound` → `(nil, nil)`（未配置 = 默认策略）；解析 `ValueJSON` 为 `generation.ReferenceMediaTransport` 失败 → 错误「渠道参考素材发送方式配置无效」；返回 `generation.NormalizeReferenceMediaTransport(&value)` 的结果。
- ✅ 值语义：nil 表示渠道未覆盖、由调用方走默认；非 nil 为归一化后的传输策略（具体字段由 generation 定义）。

## 3. 连接（谁用它 / 它用什么）

- 上游：生成/素材相关执行路径（旧 handler 或 bootstrap）以及 `channels.go` 的 admin 投影 decorate；本文件是公开读入口。
- 下游：`Service.channelMediaTransport` → `repository.SystemSetting` → `generation.ReferenceMediaTransport` 归一。
- 02 边：`channeladmin → generation`（媒体传输策略类型）；策略存储借用 system_settings（非渠道表）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：渠道级策略存 `system_settings` 而不是渠道聚合内，删除渠道不清理（`repository_channels_settings.go:101-119` 不删 setting），产生孤儿；读接口又只按渠道 ID 而非租户/启用状态校验（不检查渠道存在）。
- 病灶：未配置返回 `(nil, nil)` 与「服务未配置返回 503」两种「无值」语义不同，调用方需区分。
- 可复用内核（若 W1 仍需媒体传输策略）：未配置 = 默认；解析失败要报错不能静默当默认；读取做归一化。

## 5. 绿地重写落点（What if rewriting）

- 落点：PR13 §1.1 的 `channeladmin` 表结构与子包清单（channels/pricingtier/calllog/store/surface/http）**没有** `media_transport`；若 W1 不需要参考素材传输策略，则整条能力删除（含 `SystemSetting` 存取与 `ChannelInput.MediaTransport` 投影）。若需要，归属 `channels` 子包并在 `channels` 表加列或独立表（同 ownership、随渠道软删清理），读取经 `api.Directory`。
- 必须保留：未配置=默认、坏配置报错、归一化。
- 必须改变：不要借通用 `SystemSetting` 存放渠道子状态；删除渠道时清理。
- 最小测试点：未配置返回 nil；坏 JSON 报错；渠道删除后无孤儿。

## 6. 证据

- `backend/internal/channeladmin/media_transport_read.go:8-14` — 只读入口与 503。
- `backend/internal/channeladmin/channels.go:514-564` — 读写实现与 `channel_media_transport:<id>` 键。
- `backend/internal/repository/repository_channels_settings.go:101-119` — 删除渠道未清理该键。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.1 — 渠道表/子包清单不含 media transport。
