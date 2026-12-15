# `protocol/payment_rpc.go`

> 域：protocol · 角色：支付 RPC 插件可执行件的平台候选与存在性判定 · 迁移判断：明确退役 · 代码量：约 78 行

## 1. 角色（承担什么）

为支付插件的 `runtime.backend="rpc"` 选择“宿主可执行的二进制”：按 OS/arch 生成候选文件名并判断包内是否存在任一候选。服务于 `package.go:157-174` 的包校验、`plugincenter/payment_runtime.go:31-43` 的解压筛选与 `payment/rpc.go:236` 的启动定位。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用（旧契约）：`PaymentRPCBackendCandidates(entry, goos, goarch)`：entry 去 `.exe`；要求 entry/goos/goarch 非空、`path.Clean(entry)==entry`、以 `backend/` 开头；候选顺序：Windows 先 `entry-goos-goarch.exe`、`<dir>/<goos>-<goarch>/<base>.exe`、`entry.exe`；随后 `entry-goos-goarch`、`<dir>/<goos>-<goarch>/<base>`、`entry`；去重（`payment_rpc.go:8-25`）。
- ✅ 沿用：`HasAnyPaymentRPCBackend(entry, files)`：entry 存在或 `entry.exe` 存在；或任意文件名以 `entry+"-"` 开头；或 `<dir>/<os>-<arch>/<base>`（或 `.exe`）形式存在（任意 os/arch 目录，不校验目录名是否合法平台）；`IsPaymentRPCBackendArtifact(entry, name)` 单文件封装（`payment_rpc.go:27-65`）。
- ✅ 沿用：`uniqueStrings` 去重保序（`payment_rpc.go:67-78`）。
- ❓ `HasAnyPaymentRPCBackend` 的 `strings.HasPrefix(name, entry+"-")` 会接受 `backend/pay-linux-amd64.bak` 等任意后缀；只用于“包内有可执行件”的粗判，真正运行由 `payment/rpc.go` 按候选精确匹配。粗判与精确匹配不一致可能导致“校验通过但运行时找不到”。

## 3. 连接（谁用它 / 它用什么）

- 上游：`package.go:165`（rpc 包必须有可执行件）；`plugincenter/payment_runtime.go:31-43`（决定哪些包内文件需要解压）；`payment/rpc.go:236`（运行时按候选定位可执行件）。
- 下游：`path`、`strings`。
- 跨域边：`payment ↔ protocol`（支付插件 ABI 的可执行件定位）；`plugincenter → protocol`（包校验）。这是 protocol 越界到支付/插件平台的最直接证据之一。

## 4. 反思（旧实现的反面教材或可复用内核）

- 与 AI 协议翻译毫无关系：纯支付插件部署细节（OS/arch 命名约定、`.exe` 兼容、平台目录）。PR13 04 §1.3 的 protocol 无支付位置；旧仓 `protocol` 是 foundation 角色（`architecture/package_roles.go:31-38`），so 什么都往里放。
- 可复用的内核（若未来保留支付 RPC 插件）：平台候选顺序（Windows 优先 `.exe`）、跨平台打包约定、按内容摘要校验后解压、运行目录物化与路径清理；但应归 `capability/payment` 或 plugin admin。
- 命名与实现不一致（见 ❓）：`HasAny...` 粗判可被伪造后缀满足；`PaymentProviderMethodsValidation` 测试也表明这些规则是被当作支付契约在维护，而不是协议翻译。

## 5. 绿地重写落点（What if rewriting）

- 落点：不落 `capability/protocol`；明确退役本文件。W1 支付不做 RPC 插件（PR13 04 的 `capability/billing` 是原生 Go 适配）；若未来恢复，应迁 `capability/payment` 的插件运行时（或 `modules/pluginadmin`）。
- 保留（迁走后）：候选顺序与 `backend/` 前缀/clean 校验；`.exe` 兼容；`entry-<os>-<arch>` 与目录布局两种命名。
- 改变：`HasAny` 只接受 `entry.{exe}`、`entry-<os>-<arch>[.exe]`、`<dir>/<os>-<arch>/<base>[.exe]` 且 os/arch 属于合法枚举；不要 `entry+"-"` 任意前缀；与运行时候选共用同一份匹配函数。
- 最小测试点：三平台候选顺序与去重；entry 非法（绝对/`..`/非 backend/）返回空；`.exe` 与无扩展；目录布局；伪造后缀拒绝（新规则）。

## 6. 证据

- `backend/internal/protocol/payment_rpc.go:8-25` — 候选生成。
- `backend/internal/protocol/payment_rpc.go:27-78` — 存在性判定与去重。
- `backend/internal/protocol/package.go:157-174` — 包校验调用。
- `backend/internal/plugincenter/payment_runtime.go:31-43` — 解压筛选调用。
- `backend/internal/payment/rpc.go:236` — 运行时定位调用。
- `backend/internal/protocol/payment_rpc_test.go` — 3 个测试。
