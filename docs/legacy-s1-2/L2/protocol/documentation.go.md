# `protocol/documentation.go`

> 域：protocol · 角色：内嵌协议文档渲染与宿主合同文案 · 迁移判断：收敛合并 · 代码量：约 113 行

## 1. 角色（承担什么）

用 `//go:embed docs/*.md` 把 23 份内置协议文档编进二进制；`AttachDocumentation(info)` 在 `Metadata.Documentation` 为空时按 `docs/<ID>.md` 读取并渲染占位符（`{{NAME}}`、`{{OPERATIONS}}`、`{{PARAMETERS}}`、`{{CONTRACT}}`）。同时生成“宿主运行时合同”文案。

## 2. 业务逻辑（可验证的事实）

- ✅ 沿用：`//go:embed docs/*.md` 的 `builtinDocumentationFS`（`documentation.go:9-10`）；快照内 `protocol/docs/` 有 23 个 `.md`（如 `agnes-video.md`、`chat-completion.md`），不在 27 个 Go 文件统计内。
- ✅ 沿用：`attachDocumentation` 在 info 为 nil 或已有 Documentation 时不动；读不到 `docs/<ID>.md` 则静默返回；否则渲染并 `TrimSpace` + 末尾换行（`documentation.go:12-21, 28-39`）。
- ✅ 沿用：`renderOperations` 生成“阶段/方法与相对路径/请求类型/宿主行为”表：创建（默认 ContentType 或 `application/json`）、轮询、取消（存在才写）（`documentation.go:41-52`）。
- ✅ 沿用：`renderParameters`：无声明参数时明确写“这不表示上游没有参数，只表示宿主尚未建立稳定映射”；否则输出宿主字段/类型/必填/实际映射/说明（含可选值）（`documentation.go:54-68`）。
- ✅ 沿用：宿主运行时合同文案（`documentation.go:70-84`）：Base URL 只填根地址、相对路径由适配器拼；密钥由后端渠道中转读取、插件详情与浏览器不保存；模型名原样发送、不按名字猜价/额度/能力；HTTP 非 2xx、非 JSON、缺任务 ID、成功无结果都作为真实错误；异步状态词表与轮询速率/媒体 URL 时效提示；参考素材只接受 HTTP(S) URL 或带 MIME 的 data URL；只保证“当前实现”列出的字段。
- ✅ 沿用：`markdownCell` 转义 `|`、换行→空格；`writeOperation` 拆 method/path；`firstNonEmpty`（`documentation.go:86-113`）。
- ❓ 文档“必填”未被生产校验强制：`ValidateManifest` 不检查 `Documentation`（见 L2 `manifest.go`）；`TestDeclarativeManifestRequiresDocumentation`（`builtin_test.go:449-462`）用 `APIVersion:"v1"` 构造，实际因 apiVersion 非法而失败，名不副实。真正强制在官方包测试（`official_catalog_test.go:48-55` 要求 documentation 等于 README+docs/interface.md）与内置文档测试（`builtin_test.go:487-510` 要求 ≥900 runes 与固定章节）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`AttachDocumentation` 主要被测试与宿主文档展示调用（`builtin_test.go:479, 491`；packages/API 面板）；`builtin.go` 的 `metadata()` 并不自动 attach，需宿主显式调用或预置。
- 下游：`embed`、`fmt`、`strings`；读取同目录 `docs/*.md`。
- 跨域边：`channeladmin`/插件管理/前端展示 `Metadata.Documentation`；文档内嵌资源随 protocol 包发布。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：“文档即契约”的三张表（操作、参数、宿主合同）很实用；状态词表、错误语义、媒体 URL 约束写进文案，对插件作者明确边界。
- 病灶：把“产品文档/前端展示文案”编进协议翻译包的二进制，并与代码规则靠测试维持一致（`TestBuiltinDocumentationMatchesTextRequestShape` 等）。任何新增内置协议都要同时维护 Go 规则、`docs/<id>.md`、`Metadata.Parameters` 三处，漂移只能靠测试发现（且只覆盖内置，不覆盖 70+ 官方 manifest 包）。
- `AttachDocumentation` 是导出函数，直接改传入 `Metadata` 指针；失败静默；在 G1“api 禁导出函数”的绿地纪律下不应作为 api 出口，宜由文档投影/搜索投影统一产出。

## 5. 绿地重写落点（What if rewriting）

- 落点：不在 `capability/protocol` 核心（PR13 04 §1.3 的 protocol 只列 adapter/registry/manifest）；文档渲染归 `surface`/插件目录投影/文档构建脚本；若 W1 仍要内置协议文档，可由 provider 子包提供静态说明、由消费方组装。
- 保留：宿主合同的关键口径（密钥不进插件/浏览器；模型名原样；错误不静默；参考素材 URL/DataURL 限制；状态词表）；参数说明里的“未映射 ≠ 上游无参数”。
- 改变：删除 `embed` 到协议包；文档从契约/清单生成（单一事实源）；如保留参数表渲染则作为纯函数放 `provider` 或文档工具。
- 最小测试点：参数表转义；操作表缺方法/路径处理；合同文案包含状态词表与错误口径；模板占位符全部被替换（无残留 `{{...}}`）。

## 6. 证据

- `backend/internal/protocol/documentation.go:9-39` — 嵌入与渲染入口。
- `backend/internal/protocol/documentation.go:41-84` — 操作/参数/合同渲染。
- `backend/internal/protocol/builtin_test.go:449-510` — 文档相关测试（含名不副实的 Validatemanifest 测试）。
- `backend/internal/protocol/official_catalog_test.go:48-55` — 官方包文档强制口径。
- `backend/internal/protocol/docs/` — 23 个协议文档资产（快照实测）。
