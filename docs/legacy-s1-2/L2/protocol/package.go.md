# `protocol/package.go`

> 域：protocol · 角色：插件包 zip 容器解析与安全校验 · 迁移判断：明确退役 · 代码量：约 197 行

## 1. 角色（承担什么）

插件上传/安装的容器层：解析 `.yingce-plugin`（zip）包，校验字节上限、文件数、路径白名单、重复、符号链接、单文件声明/实际大小、manifest.json 大小与内容、运行时入口（web/rpc/wasm）是否在包内；提供“完整解析 / 只读清单（不解压其余）/ 按需解压”三种读取方式。**不执行上传代码**。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用（旧契约）：`PluginPackageFormat="yingce.plugin/package-v1"`；总大小 1..**48 MiB**；manifest.json ≤**512 KiB**；文件数 1..**256**；单条目解压上限 **16 MiB**（`package.go:14-20, 74-83, 100-102, 130-132`）。
- ✅ 沿用：路径校验：去空白；不允许 `\`、绝对路径、`path.Clean` 改变、`../` 或 `..`；允许根：`manifest.json`、`web/`、`backend/`、`assets/`、`docs/`、`README.md`、`LICENSE`（`package.go:146-155`）。
- ✅ 沿用：重复文件名报错；目录跳过；`os.ModeSymlink` 拒绝；`UncompressedSize64 > 16 MiB` 先拒；实际读取用 `LimitReader(16MiB+1)` 再验；`manifest.json` 必须存在；JSON 解析 → `ValidateManifest` → `validatePluginPackageRuntime`（`package.go:84-143`）。
- ✅ 沿用：`InspectPluginPackage`：做同样结构校验，但只解压 manifest.json，其余条目只验 zip 头声明大小（不验 CRC）；整包完整性由调用方对原始字节 SHA-256 保证；需要落盘执行文件时必须走 `ParsePluginPackage`（`package.go:44-59, 73-106`）。
- ✅ 沿用：`ParsePluginPackageFiles(data, keep)`：只解压 manifest 与 `keep` 命中的条目，其余 `Files[name]=nil` 仅作存在性判断（`package.go:61-69, 103-105`）。
- ✅ 沿用：运行时校验（`package.go:157-196`）：`Runtime.Backend` 为 `rpc|wasm` 时 `BackendEntry` 必须在 `backend/` 下且 `Clean==自身`；rpc 必须存在任意平台可执行件（`HasAnyPaymentRPCBackend`，见 `payment_rpc.go`）；wasm 必须存在且 `.wasm` 后缀；`Entry` 非空时必须 `web/` 下、存在、`Runtime.Web` 必须 `sandbox|worker`；`Entry` 空时不允许 `Runtime.Web` 非空，也不允许包内出现 `web/` 文件。
- ✅ 沿用：包摘要与持久化由调用方负责：`plugincenter/registry.go:71-111` 计算 SHA-256、以摘要命名落盘、写 registry、reload 失败回滚（不在本文件）。
- ❓ `InspectPluginPackage` 的“只校验 zip 头声明大小”意味着声明很小但实际解压流更大的条目不校验（它不解压）；若后续按“存在”直接落盘执行则必须重新 `ParsePluginPackage`；注释已写明，调用方需遵守（`plugincenter/official_packages.go:57` 只用于列表）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`plugincenter`：`registry.go:41-57` 安装、`runtime.go:150` 装载校验、`official_packages.go:57` 启动时只读清单、`payment_runtime.go:31-43` 按需解压 `files/` 中的支付后端、`application/management_0.go:274-293` 上传校验、`generation/registry.go:165` 官方回退；`cmd/server/bootstrap` 测试。
- 下游：`archive/zip`、`bytes`、`encoding/json`、`fmt`、`io`、`os`、`path`、`strings`；同包 `ValidateManifest`、`HasAnyPaymentRPCBackend`。
- 跨域边：`plugincenter ↔ protocol`（打包/校验）；`payment` 经插件包加载 RPC 执行器（`payment/rpc.go:236`）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 越界：这是插件市场/安装器能力（zip 容器、文件白名单、web/rpc/wasm 入口、支付可执行件），被塞进 protocol 是因为旧架构把 protocol 当 foundation + 插件契约中心。PR13 04 §1.3 的 protocol 只做翻译；绿地没有插件安装域，本文件整体无落点。
- 可复用的安全规则（若未来有插件包）：大小/文件数/解压上限；路径白名单与 `..` 拒绝；符号链接拒绝；`LimitReader` 双检；rpc/wasm 入口约束；Inspect 与完整解析的区分及 CRC/摘要责任说明。这些规则本身设计得比较扎实。
- 风险：`zip` 端“UncompressedSize64”可被伪造，代码用 `LimitReader` 兜底实际大小（好）；但 `InspectPluginPackage` 只读头，必须保证后续真正落盘时仍走完整解析——这一约束只写在注释里，依赖调用方纪律。
- `PluginPackageFormat`、`PluginPackageMaxBytes` 等被 `plugincenter` 引用（`registry.go:23,44`）；删除需同步改插件中心（本域不动代码，列开放问题）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**不落 `capability/protocol`**；明确退役。W1 不做插件市场/上传安装（PR13 04 §1.1 只落 System 渠道；旧插件中心不在 Batch 2A 范围）。若未来确有插件包，应归 `modules/pluginadmin`（或 admin 域）+ `payment` 各自校验，协议包只接收 manifest bytes。
- 保留（若未来重建插件包）：全部上限、路径白名单、符号链接/重复拒绝、LimitReader 双检、rpc/wasm 入口规则、Inspect 与完整解析区分、摘要由调用方校验。
- 改变：不要把它作为 protocol 的一部分；`HasAnyPaymentRPCBackend` 归支付域；`manifest.json` 的 validator 拆出协议/provider 部分与插件平台部分。
- 最小测试点（若迁走）：裸 manifest 拒绝；路径穿越/反斜杠/绝对路径/`..`；符号链接；包体/文件数/单文件超限；manifest 超限；web entry 缺文件/非法 runtime；rpc 无平台可执行件；wasm 非 `.wasm`；`keep` 只解压选中条目。

## 6. 证据

- `backend/internal/protocol/package.go:14-20` — 常量上限。
- `backend/internal/protocol/package.go:38-69` — 三种解析入口。
- `backend/internal/protocol/package.go:73-144` — 容器校验主流程。
- `backend/internal/protocol/package.go:146-196` — 路径与运行时入口校验。
- `backend/internal/protocol/package_test.go` — 5 个包解析测试。
- `backend/internal/plugincenter/registry.go:41-111` — 调用方摘要/落盘/回滚。
