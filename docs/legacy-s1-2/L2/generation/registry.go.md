# `registry.go`

> 域：generation · 角色：协议注册表的 context/全局回退与官方接口清单 · 迁移判断：明确退役 · 代码量：约 229 行（非空）

## 1. 角色（承担什么）

让未显式注入注册表的调用方“看起来也能用协议”：从 context 取 `*protocol.Registry`，否则回退到进程级 `officialFallbackRegistry`（带 `sync.Mutex` 与 loaded 标志，扫描 `CANVAS_OFFICIAL_PLUGIN_DIR` 或 `/app/plugin-packages`/向上 8 层 `plugin-packages` 目录的 `.yingce-plugin` 包）；并提供官方声明式视频/图片/音频接口白名单、`EnsureOfficialProtocolAdapter`、以及一组未导出小写兼容包装。

## 2. 业务逻辑（可验证的事实）

- ✅ context 键 `protocolRegistryContextKey`；`WithProtocolRegistry/ProtocolRegistryFromContext`；`ProtocolAdapterForContext` 只读 context 的 registry，无则空 registry（不会自动回退）（`registry.go:15-37`）。
- ✅ `EnsureOfficialProtocolAdapter`：context 已显式放 registry（哪怕空）→不动；否则只有当 interfaceType 能在官方回退注册表解析且 `Execution=="declarative"` 时注入（`:39-55`）。
- ✅ 官方清单：视频（Agnes、MiniMax、Gemini Veo、Novita、NewAPI Channel1/2、xAI、Ark/Ark Plan、即梦、OpenAI Videos）；图片（Gemini/OpenAI/Grok/Ark/Ark Plan/即梦）；音频（OpenAI/Doubao Streaming TTS/Async Audio）（`:57-114`）。
- ✅ `DeclarativeProtocolAdapterForContext` 要求 `Execution=="declarative"`；`AgentProtocolAdapterForContext` 还要求实现 `AgentAdapter` 且 `AgentAvailable()`（`:116-139`）。
- ✅ `LoadOfficialFallbackRegistry`：惰性加载，`sync.Mutex` 保护；读取每个 `.yingce-plugin` 文件→`ParsePluginPackage`→`LoadInstalledProviders`→`protocol.NewRegistry(adapters...)`；任一文件读/解析失败则整个加载中止，注册表保持空且 loaded 仍 false（下次重试）（`:141-183`）。
- ✅ 插件目录：`CANVAS_OFFICIAL_PLUGIN_DIR`（须为可读目录）；否则 `/app/plugin-packages`、工作目录向上最多 8 层的 `plugin-packages`（`:185-213`）。
- ✅ 末尾 12 个未导出小写包装函数（`:215-245`）是为“包内未导出旧名/兼容”保留的别名，实际无调用者（Go 未使用函数是允许的）——纯兼容壳。
- 🛠️ 与 greenfield 冲突：`capability/protocol` 设计为“编译期注册 + manifest 显式装载、每实例 `Registry` 由 `module.New` 构造并冻结、无运行时全局可变单例”（PR13 04 §1.3）；本文件是全局可变回退注册表，应 **明确退役**，generation 不再持有 registry（由 `assembly` 显式注入 `capability/protocol` 的只读 Registry 或 adapter 查询端口）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`engine.go:36-64,168-172`、`protocol_runtime.go:56-71`（`ValidateInterfaceStandalone` 回退）、`cancellation.go:43-45`、`provider`/`bootstrap` 的 `EnsureOfficialProtocolAdapter`、`strategy` 调用。
- 下游：`protocol`（NewRegistry/ParsePluginPackage/LoadInstalledProviders/Resolve）、`model`、`os/filepath/sync`。
- 跨域边：**generation → 文件系统插件目录 + 全局注册表**；绿地：`capability/protocol` 拥有 registry，`assembly` 构造并注入，generation 纯规则不读磁盘/环境/全局。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：`Execution=="declarative"` 过滤、`AgentAvailable` 能力判断、显式空 registry 表示“测未安装”的测试意图、官方接口清单（迁移为 protocol 元数据/内置 adapter 清单）。
- 反例：**全局可变单例 + sync.Mutex + 文件系统扫描 + 环境变量**（`:17-20,141-213`），直接违反 G4（禁包级可变状态/Once）与 G5（capability 禁 os.Getenv/os.ReadFile）；多实例/不同插件目录无法隔离。
- 反例：`EnsureOfficialProtocolAdapter` 在求值中间“顺手”往 context 塞 registry，使调用顺序影响行为（`:39-55`）。
- 反例：末尾 12 个兼容包装函数（`:215-245`）是旧重构留下的死代码噪音；绿地不做同名别名导出。
- 反例：回退注册表加载失败时静默返回空表（`:149-180`），错误只在后续“接口未安装”时暴露，根因丢失。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/protocol`（Registry 实例由 `module.New` 构造并冻结；显式清单/内置 adapter）；`capability/provider`（adapter 装配）；`assembly`（注入到 task/worker 的 adapter 查询端口）；generation **不保留** registry/context 注入/全局回退。
- 保留：声明式过滤、Agent 可用性判定、官方接口清单（数据化）、未知/未启用接口 fail-closed。
- 改变：删 `LoadOfficialFallbackRegistry`/`EnsureOfficialProtocolAdapter`/context 注入/小写包装；插件目录由 assembly 配置读取；加载失败显式报错（不静默）。
- 最小测试：未注入/空 registry 时接口校验报“未安装”；装好后按 mode 校验（供 protocol 包测）；无全局状态（arch guard 可证）。

## 6. 证据

- `backend/internal/generation/registry.go:15-55` — context/回退/注入。
- `backend/internal/generation/registry.go:57-139` — 官方清单与适配器判定。
- `backend/internal/generation/registry.go:141-245` — 全局加载、插件目录、兼容包装。
- 圣经：PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §1.3（Registry 单实例/无全局单例）。
