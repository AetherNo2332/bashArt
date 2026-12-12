# Wave 0 W1-GEN-02 插件读取归属边界（2026-12-07）

> **现状校正（2026-12-11）**：本文件是历史边界取证快照，保留当时结论，不再作为现状依据。
> 文中 `backend/internal/app/model_capability_screen_spec.go` 等坐标已失效：`internal/app` 于 step 18 整体删除，插件读取的宿主实现现留在 `cmd/server/bootstrap/`，规则部分在 `internal/generation/capability_screen_spec.go`。
> 「app 是组合根」的措辞属于当时口径；唯一组合根是 `backend/cmd/server`。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 基线：`codex/pr3-takeover` / `319d401dcc24e4978523deda850f1d3398dbb2c6`

## 1. 现状证据

- `backend/internal/app/model_capability_screen_spec.go`（历史路径；`internal/app` 已删除，宿主侧现为 `cmd/server/bootstrap/`）读取官方插件目录和插件包，再把 `pkg.info.Manifest.Contributes.Workflows` 交给 `generation.NormalizeAutoDLVideoScreenSpec`。
- `backend/internal/generation/capability_screen_spec.go` 只处理已经解析好的工作流清单，不读文件系统。
- `backend/internal/protocol` 拥有插件包解析、manifest 类型和已安装 provider 加载契约。
- `backend/internal/generation/registry.go` 已提供独立的 `OfficialPluginPackageDir`，并直接使用 `protocol.ParsePluginPackage`。
- `backend/internal/app/protocol_plugins.go` 另有一份 `officialPluginPackageDir`；同一实现存在双份，已在 `docs/design/partial-consolidation-bypass-audit.md` 登记为 A5。

## 2. 归属裁决

- `NormalizeAutoDLVideoScreenSpec` 的能力规范化规则继续归 `internal/generation`。
- 插件包字节读取、manifest 解析、摘要和 provider 合同归 `internal/protocol`。
- 官方插件目录发现与插件包读取的 app 侧适配属于 Wave B2 的 `generation` 契约收口，不进入 Wave A。
- Wave B2 应把 app 文件系统读取替换为窄端口（如 `ScreenSpecResolver.AutoDLVideoScreenSpec`），由组合根注入；不得让 `generation` 反向 import `app`。
- `app` 与 `generation` 的目录发现双实现应在 Wave B2 一并收口，Wave A 不触碰。

## 3. 对 Wave A 的约束

- A1 `logicalmodel` 只消费 `generation` 已导出的规格和纯报价事实，不读取插件包，也不 import `app`。
- A1/A2/A3 均不得修改 `app/model_capability_screen_spec.go`、`app/protocol_plugins.go`、`generation/registry.go` 或 `internal/protocol/**`。
- W1-GEN-02 保持开放技术债，退出条件为：`generation` 通过端口获得已解析工作流，`app` 不再自行读取官方插件包，且无 `app` 反向依赖。
