# `polling/transport_other.go`

> 域：generation · 角色：非 Windows 平台的瞬态套接字错误判定 · 迁移判断：收敛合并 · 代码量：约 14 行（非空）

## 1. 角色（承担什么）

`//go:build !windows`：`isTransientSocketError(err)` 判断是否为 `ECONNRESET/ECONNABORTED/EPIPE`，供 `IsTransientTransport` 区分“已提交任务的一次网络抖动”与永久失败。

## 2. 业务逻辑（可验证的事实）

- ✅ 三个 POSIX 错误码命中任一即瞬态（`polling/transport_other.go:10-16`）。
- ✅ 仅被 `polling.go:364` 的 `IsTransientTransport` 调用；与 Windows 版本同语义、不同错误常量。

## 3. 连接（谁用它 / 它用什么）

- 上游：`polling/poll.go:358-365`。
- 下游：`errors`、`syscall`。
- 跨域边：传输层瞬态分类 → 轮询重试；绿地归 `capability/provider`/`foundation/outbound` 的传输错误分类（provider 在 query 时直接产出可重试/不可重试 observation）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：明确列出连接中断类错误码，避免仅靠 `net.Error.Temporary()`（Go 对读写阶段 ECONNRESET 返回 false）；这是线上踩过的坑。
- 反例：平台差异用 build tag 复制两份错误码表，且放在 generation/polling 包内；绿地把传输层错误归一放到 provider/outbound（一个平台适配层），轮询状态机不感知 socket。

## 5. 绿地重写落点（What if rewriting）

- 落点：`foundation/outbound` 或 `capability/provider/transport`（错误→`Retryable` 分类）；`capability/generation/polling` 不保留此文件。
- 保留：ECONNRESET/ECONNABORTED/EPIPE（+ Windows WSA*/ERROR_BROKEN_PIPE）判定在对应平台。
- 改变：不放在 generation 纯状态机；一处实现+跨平台测试；显式暴露 `Transient bool`。
- 最小测试：构造 wrap 的 syscall 错误 → 可重试；无关错误 → 不重试；Windows 下 WSAECONNRESET 命中（`transport_windows_test.go` 可迁移）。

## 6. 证据

- `backend/internal/generation/polling/transport_other.go:10-16` — 平台实现。
- 使用：`backend/internal/generation/polling/poll.go:358-365`。
