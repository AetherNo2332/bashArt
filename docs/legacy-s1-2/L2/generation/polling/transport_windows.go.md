# `polling/transport_windows.go`

> 域：generation · 角色：Windows 平台的瞬态套接字错误判定 · 迁移判断：收敛合并 · 代码量：约 17 行（非空）

## 1. 角色（承担什么）

`//go:build windows`：在 `ECONNRESET/ECONNABORTED/EPIPE` 之外增加 `WSAECONNRESET/WSAECONNABORTED/ERROR_BROKEN_PIPE`，供 `IsTransientTransport` 在 Windows 上正确识别已提交任务的连接中断。

## 2. 业务逻辑（可验证的事实）

- ✅ 命中 `syscall.ECONNRESET/ECONNABORTED/EPIPE/WSAECONNRESET/WSAECONNABORTED/ERROR_BROKEN_PIPE` 任一即瞬态（`polling/transport_windows.go:10-19`）。
- ✅ 原因：Windows 原生套接字错误使用 WSA 常量，与 POSIX 数值不同（注释见 `poll.go:355-357`）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`polling/poll.go:358-365`。
- 下游：`errors`、`syscall`。
- 跨域边：同 `transport_other.go`；绿地归传输层错误分类。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：Windows WSA 兼容是生产必需（Windows 是实际部署环境）；遗漏就会把一次网络抖动当永久失败。
- 反例：平台细节混在轮询状态机包；绿地由 provider/outbound 归一。

## 5. 绿地重写落点（What if rewriting）

- 落点：`foundation/outbound` / `capability/provider/transport` 的瞬态错误分类；generation 不保留。
- 保留：WSA 三个常量；改变：统一在一处并带平台单测。
- 最小测试：`transport_windows_test.go` 中 wrap WSA 错误 → 瞬态；普通错误 → 非瞬态。

## 6. 证据

- `backend/internal/generation/polling/transport_windows.go:10-19` — 平台实现。
- 相关测试：`backend/internal/generation/polling/transport_windows_test.go`。
