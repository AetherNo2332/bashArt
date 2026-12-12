# S8 插件权限宿主施工文档

> **现状校正（2026-12-11）**：本文是 S8 施工合同快照。插件宿主现落在 `backend/internal/plugincenter/**`（`registry.go`、`runtime.go`、`payment_runtime.go`、`reload.go`、`snapshot.go`）与 `backend/internal/payment/**`；`internal/app` 已删除（step 18，`9aada8da2`）。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 侦察依据：[06 Agent 与插件](../foundational-capability-recon-2026-12-06/06-agent-plugin.md)、[05 前端平台](../foundational-capability-recon-2026-12-06/05-frontend-platform.md)
> 工作树：`F:\Trae projects\open-ai-canvas-pr3`
> 分支：`codex/pr3-takeover`
> 当前 HEAD：`4d637f17d`（侦察文档基线为 `827416222`；行号以当前工作树为准）
> 性质：施工规划文档。本轮只新增本文件，不改生产代码、不改其他文档、不运行 test/build/lint。

## 1. 目标、非目标与主要落点

### 1.1 目标

把插件权限从“清单里可以写任意字符串、宿主只检查极少数调用”收口成一条可验证的宿主合同：

1. 后端 `protocol` 拥有版本化权限目录，manifest 的 `permissions []string` 必须落在当前 `apiVersion` 的白名单内。
2. contribution 声明必须覆盖其所需权限；缺权限的 contribution 在安装/注册阶段 fail-closed。
3. 前端 `PluginHost` 提供统一 `requirePermission`，asset source、自动上传、editor slot、命令代发都走同一检查。
4. `pluginMayRenderEditorSlot` 从“只有测试调用”变成 editor slot 注册/渲染的真实检查点。
5. v2 `editorSlots` 在未完成投影前显式拒绝，不静默降级成 v1；内置 `editor-shell` 的静态 v2 注册不受影响。
6. 后端与前端使用同一份权限 ID/contribution 映射合同，并用跨语言契约测试阻止漂移。

### 1.2 非目标

- 不设计 Agent 工具权限、Agent 权限模式、工具审批/回执/能力目录；这些属于 S6。
- 不设计 feature catalog、路由/导航 gate、user-scope 存储、query key、任务/Agent/资源展示、本机 runtime client；这些属于 S9a/S9b。
- 不实现插件沙箱、Worker、RPC 执行器或上传代码隔离；本面只做 manifest 权限与宿主调用检查。
- 不替代后端画布、资源、生成、支付、短信等域的真实授权、配额、归属和计费校验。
- 不新增 `internal/app/...` 能力实现。后端权限目录与校验放 `backend/internal/protocol`；`internal/app` 只允许作为调用方接入，不新增子包、DTO 或规则实现。
- 不批量修改官方插件包内容；只有官方包扫描证明缺少必需权限时，才按最小范围补清单。

### 1.3 主要落点与保护路径

| 类型 | 路径 |
| --- | --- |
| 后端权限目录与 manifest 校验 | `backend/internal/protocol/`（含新增权限目录 JSON、Go 校验、测试与 `testdata`） |
| 前端插件纯规则/类型/注册器 | `web/src/lib/plugins/` |
| 前端插件宿主服务 | `web/src/services/plugin-host.ts` |
| 外部素材源与自动上传 | `web/src/services/external-asset-sources.ts` |
| 插件相关页面/标签 | `web/src/pages/plugins/`、`web/src/pages/admin/plugins/` 中只涉及权限标签/说明的改动 |
| 插件文档标签 | `web/src/pages/plugins/plugin-development-guide.md`、`docs/content/docs/plugins/plugin-system.mdx` 中只涉及权限目录/宿主行为的段落 |

禁改：

- `backend/internal/app/` 的新能力实现、Agent 工具权限、Agent Profile/Definition、`agentreceipt`。
- `web/src/components/auth/`、路由/导航 feature gate、`web/src/lib/user-scope*`、query key、API error presenter。
- `web/src/lib/generation-task-display.ts`、Agent presentation、resource presentation、本机 runtime client。
- 插件沙箱/Worker/RPC 执行器、支付/短信域授权实现。

如果施工中发现必须改上述保护路径，先登记交接点并说明原因；可以做最小接线，但不得以“顺手修复”重写对应面的实现。

## 2. 现状证据与问题定义

### 2.1 后端只有字符串，没有权限合同

- `protocol.Manifest.Permissions` 是 `[]string`，没有枚举或版本白名单：`backend/internal/protocol/types.go:238`。
- `ValidateManifest` 校验 API 版本、metadata、provider/payment 字段，但没有权限 ID、重复项或 contribution 一致性校验：`backend/internal/protocol/manifest.go:269`。
- 安装入口 `ParsePluginPackage` 会调用 `ValidateManifest`，因此这里是后端最合适的 fail-closed 点：`backend/internal/protocol/package.go:137`。
- 后端内置 SMS 使用 `sms.send`：`backend/internal/app/sms_plugins.go:20`；前端 `PluginPermission` 联合类型没有这个 ID：`web/src/lib/plugins/plugin-types.ts:132`。这是已经存在的目录漂移。

### 2.2 前端只检查重复和单个服务

- `assertManifest` 只校验 ID、API 版本、权限不重复、至少一种贡献：`web/src/lib/plugins/plugin-registry.ts:18`。
- `createPluginHostContext` 只把权限放进 `Set`，服务里只有 `ai.text` 做了一次检查：`web/src/services/plugin-host.ts:6`、`:17`。
- `createHostedAssetSources` 把权限 Set 传进上下文，但没有 `asset.read/search/import/upload` 检查；自动上传也没有权限断言：`web/src/services/external-asset-sources.ts:29`、`:41`、`:53`。
- `registerEditorSlot` 注册插槽时不校验权限：`web/src/lib/plugins/editor-slot-registry.ts:46`。
- `pluginMayRenderEditorSlot` 和 `assertEditorPermission` 只有纯函数与测试调用；生产 `rg` 没有调用者：`web/src/lib/plugins/plugin-permission-check.ts:42`、`:55`。

### 2.3 v2 `editorSlots` 被静默丢弃

- 后端接受 `yingce.plugin/v2`：`backend/internal/protocol/manifest.go:277`。
- `ManifestContributions` 没有 `editorSlots` 字段：`backend/internal/protocol/types.go:331`；后端 JSON 解码会忽略该字段。
- `PluginManifestView` 固定回 `APIVersion: "yingce.plugin/v1"`：`backend/internal/app/protocol_plugins.go:851`。该文件不在 S8 主要落点，只作为现状证据。
- 前端 `PluginManifestV2` 定义 `editorSlots`，但只有内置 `editor-shell` 走静态注册；远程插件拿不到 v2 插槽：`web/src/lib/plugins/plugin-types.ts:340`、`web/src/lib/plugins/builtin/editor/editor-shell.tsx:16`。

### 2.4 文档承诺与执行层不一致

- `plugin-development-guide.md` 写“没有对应权限的 contribution 不会被激活”：`web/src/pages/plugins/plugin-development-guide.md:77`；当前代码没有这条执行层。
- 页面与文档各有一份权限中文标签，且缺 `media.read`、`usage.read`、`payment.*`、`sms.send`、`timeline.*`、`export.run`：`web/src/pages/plugins/index.tsx:47`、`web/src/pages/plugins/plugin-documentation.ts:3`。

### 2.5 结论

当前问题是“权限只有声明，没有 owner 和执行面”，不是某个插件缺一个判断。修复必须同时覆盖：

- 后端安装/重载时的 manifest 白名单；
- 前端注册/宿主调用时的统一检查；
- contribution → required permission 的同一张表；
- v2 插槽的显式接受或拒绝；
- 文档标签与真实行为一致。

## 3. 依赖与接口冻结点

### 3.1 冻结顺序

1. 先冻结权限 ID、版本映射、contribution 映射和 v2 决策。
2. 再依次实现后端 manifest 校验与前端 catalog/注册器校验。
3. 最后接入 asset source、自动上传、editor slot、命令代发和标签迁移。

权限 ID 一旦进入 v1/v2 目录，不删除、不改语义；废弃项先标记 `deprecated`，宿主停止检查并经过一个发布周期后再移除。新增权限必须同时有宿主检查点和负例，不允许只加字符串。

### 3.2 冻结的公共形状

后端：

```go
type PluginPermissionSpec struct {
    ID                string   `json:"id"`
    Scope             string   `json:"scope"` // read | write | execute | payment | system
    APIVersions       []string `json:"apiVersions"`
    ContributionKinds []string `json:"contributionKinds,omitempty"`
    Deprecated        bool     `json:"deprecated,omitempty"`
}

func PluginPermissionsForAPIVersion(apiVersion string) []PluginPermissionSpec
func RequiredPermissionsForContribution(apiVersion, kind string, manifest Manifest) []string
func ValidateManifestPermissions(manifest Manifest) error
```

前端：

```ts
export type PluginPermissionDecision =
    | { allowed: true }
    | {
          allowed: false;
          reason:
              | "plugin-not-registered"
              | "plugin-disabled"
              | "unknown-permission"
              | "missing-contribution"
              | "missing-permission";
          missing?: PluginPermission | EditorPluginPermission;
      };

export class PluginHost {
    requirePermission(permission: PluginPermission | EditorPluginPermission): void;
    may(permission: PluginPermission | EditorPluginPermission): PluginPermissionDecision;
    requireContribution(kind: PluginContributionKind): void;
    createContext(): PluginHostContext;
}
```

`PluginHostContext` 增加 `requirePermission` 和 `requireContribution`，但权限 Set 仍保留给只读展示；任何宿主服务不得只读 Set 后自行判断。

### 3.3 单一权限目录文件

建议在 `backend/internal/protocol/pluginpermissions/` 放版本化 JSON：

- `v1.json`
- `v2.json`

Go 侧用 `go:embed` 读取并校验；前端 `web/src/lib/plugins/plugin-permission-catalog.ts` 镜像同一份 ID/contribution 映射。跨语言契约测试读取同一 JSON，比较：

- 权限 ID 集合；
- 每个 ID 的 `apiVersions`；
- contribution → required permission 映射；
- editor slot → required permission 映射。

这样后端、前端和文档标签不会各维护一套“事实标准”。JSON 是校验合同；中文标签只在前端 catalog 中维护。

### 3.4 v2 `editorSlots` 决策

本面选择“显式拒绝”，不做投影：

- `protocol.ManifestContributions` 增加 `EditorSlots []ManifestEditorSlot`，先让字段可见、可校验，不再被 JSON 静默忽略。
- `ValidateManifest` 对 `apiVersion == yingce.plugin/v2` 且 `len(EditorSlots) > 0` 的包返回明确错误：后端插件中心尚未接受远程 v2 editorSlots。
- 内置 `editor-shell` 是前端静态注册，不经过后端包校验；前端对 `source === "bundled"` 的 v2 editorSlots 继续放行。
- 远程/上传插件在前端 `registerPlugin` 也拒绝 editorSlots，错误原因与后端一致，防止后端 view 未来变化时静默放行。

如果产品决定开放远程 editor 插件，必须另立切片完成：

- `PluginManifestView` 保留 `APIVersion` 和 `Contributes.EditorSlots`；
- 前端远程注册器接受并校验 editorSlots；
- 增加 v2 投影契约测试和真实插件包验收。

在完成上述切片前，不允许把“拒绝”改成“忽略字段”。

## 4. 权限目录与 contribution 映射

### 4.1 版本化权限 ID

v1 目录：

| 权限 | 说明 |
| --- | --- |
| `canvas.read` | 读取画布/节点/连线 |
| `canvas.write` | 通过宿主命令写画布 |
| `asset.read` | 读取素材 |
| `asset.search` | 搜索外部素材 |
| `asset.import` | 导入外部素材到站点 |
| `asset.upload` | 上传/写回外部素材 |
| `generation.run` | 调用生成 |
| `ai.text` | 调用宿主文本/视觉理解模型 |
| `media.read` | 读取输入媒体 |
| `usage.read` | 读取用量观察数据 |
| `payment.create` | 创建支付 |
| `payment.query` | 查询支付 |
| `payment.close` | 关闭支付 |
| `payment.reconcile` | 对账 |
| `external.open` | 打开外部详情 |
| `sms.send` | 发送短信（系统 SMS 插件） |

v2 目录在 v1 基础上增加：

| 权限 | 说明 |
| --- | --- |
| `timeline.read` | 读取时间线 |
| `timeline.command` | 代发时间线命令 |
| `export.run` | 提交导出 |

`timeline.write` 当前不进入目录。编辑器计划里出现过该词，但生产代码没有对应宿主检查点；先不加“只有字符串、没有执行面”的权限。若后续引入，必须先补宿主检查、负例和迁移说明。

### 4.2 contribution → required permission

| contribution | 必需权限 | 说明 |
| --- | --- | --- |
| `providers` | `generation.run`；capabilities 含 image/video/audio 或声明 upload 时加 `media.read` | 文本 provider 不强制 `media.read`，但允许额外声明 |
| `paymentProviders` | `payment.create`、`payment.query`、`payment.close`、`payment.reconcile` | 与现有 v1 支付包一致 |
| `workflows` | `generation.run` | 工作流最终走生成 |
| `canvasNodes` | `canvas.read`、`canvas.write` | 节点读取画布并写回 |
| `transforms` | `canvas.read`、`canvas.write`、`media.read` | 媒体转换读写当前画布 |
| `commands` | v1：`canvas.write`；v2：`timeline.command` | 命令目标由 API 版本区分 |
| `assetSources` | `asset.read` | 方法级再检查 search/import/upload |
| `usageObservers` | `usage.read` | 用量观察 |
| `aiCapabilities` | `ai.text` | 文本模型能力 |
| `agents` | 预留，S8 不定义 | 由 S6 提供 required permission 前不激活；当前无生产包使用 |
| `importExport` | `asset.read` | 导入路径方法级再加 `asset.import` |
| `editorSlots` | 按插槽表 | 仅 v2；本面先显式拒绝远程包 |
| `smsProviders` | `sms.send` | 系统短信插件 |

`external.open` 不绑定 contribution，由宿主“打开外部详情”服务在调用时检查。

### 4.3 editor slot → required permission

沿用现有纯判定表，并把它迁入 catalog：

| slot | 必需权限 |
| --- | --- |
| `timeline-panel` | `timeline.command` |
| `preview-renderer` | `timeline.read` |
| `inspector` | `timeline.command` |
| `asset-ingest` | `timeline.command` |
| `subtitle-tool` | `timeline.command` |
| `transcription-provider` | `timeline.command` |
| `export-renderer` | `export.run` |
| `ai-assistant` | `timeline.read` |

新增 slot 必须同时补 catalog、后端校验、前端注册检查和负例；找不到映射时 fail-closed，不允许默认放行。

### 4.4 现有包的最小迁移

只读抽查 `plugin-packages/`：105 个 v2 包、5 个 v1 包；v2 均为 `generation.run` + `media.read`，v1 支付包为四项 `payment.*`。白名单必须包含这些 ID，否则会阻断官方包。

前端内置包需要两处最小修正：

- `web/src/lib/plugins/builtin/eagle.ts`：实现 `importAsset`，但清单只有 `asset.read/search/upload/external.open`；补 `asset.import`，否则导入路径在 fail-closed 后不可用。
- `web/src/lib/plugins/builtin/user-feedback.ts`：声明 `usageObservers`，但只有 `canvas.read`；补 `usage.read`。

其余内置包按当前清单可通过：`prompt-optimizer` 有 `ai.text`，`media-conversion` 有 `canvas.read/write/media.read`，`ai-art-critique` 有 `canvas.read/write`，`editor-shell` 有 `timeline.read/command/export.run`，`workflows` 有 `generation.run`。

## 5. 原子施工切片

### S8.1 版本化权限目录与标签源

**涉及路径**

- 新增 `backend/internal/protocol/pluginpermissions/v1.json`
- 新增 `backend/internal/protocol/pluginpermissions/v2.json`
- 新增 `backend/internal/protocol/plugin_permissions.go`
- 新增 `backend/internal/protocol/plugin_permissions_test.go`
- 新增 `web/src/lib/plugins/plugin-permission-catalog.ts`
- 新增 `web/test/plugin-permission-catalog.test.ts`
- 修改 `web/src/pages/plugins/plugin-documentation.ts`
- 修改 `web/src/pages/plugins/index.tsx`（只改标签引用）

**改动**

- 把第 4 节权限 ID、版本、contribution 映射、editor slot 映射写入两份 JSON。
- Go 侧 `go:embed` 读取，暴露 `PluginPermissionsForAPIVersion`、`RequiredPermissionsForContribution`、`ValidateManifestPermissions`。
- 前端 catalog 导出 `PLUGIN_PERMISSION_CATALOG`、`pluginPermissionLabel()`、`pluginPermissionIdsForAPIVersion()`、`requiredPermissionsForContribution()`。
- 页面和文档只从 catalog 取标签，删除重复 `permissionLabels`。
- 补 `sms.send`、`media.read`、`usage.read`、`payment.*`、`timeline.*`、`export.run` 标签。

**退出条件**

- 后端/前端 catalog 的 ID、版本、contribution 映射与同一 JSON 完全一致。
- 所有现有内置插件和官方包声明的权限 ID 都能在对应版本目录找到。
- 页面不再有第二份权限标签表。

**回退**

- 本切片只加目录和标签，不改执行路径；回退即删除新增 catalog 并恢复页面标签引用。不得通过放宽白名单回退。

### S8.2 后端 manifest 白名单与 contribution 一致性

**涉及路径**

- `backend/internal/protocol/manifest.go`
- `backend/internal/protocol/types.go`
- `backend/internal/protocol/package.go`
- `backend/internal/protocol/*_test.go`
- 必要时 `plugin-packages/*.yingce-plugin` 的 manifest（只补缺失权限）

**改动**

- `ValidateManifest` 增加 `validateManifestPermissions(manifest)`：
  - 权限去空白后不得为空；
  - 不得重复；
  - 必须属于当前 `apiVersion` 白名单；
  - v1 不得声明 v2-only 权限；
  - contribution 所需权限必须是声明集合的子集；
  - 未登记映射的 contribution fail-closed。
- `ManifestContributions` 增加 `EditorSlots []ManifestEditorSlot`；v2 远程包声明 editorSlots 时返回明确错误（第 3.4 节）。
- 保持 wire 形状 `permissions: []string`，不改成枚举对象；白名单只在服务端校验。
- 安装、`LoadManifest`、`LoadInstalledProviders` 都经过同一 `ValidateManifest`。
- 补官方包扫描测试：遍历 `plugin-packages/*.yingce-plugin`，解析并验证权限目录；失败时打印包名和缺失权限。

**退出条件**

- 未知权限、重复权限、v1 使用 v2 权限、contribution 缺权限、v2 远程 editorSlots 都有负例并返回可读错误。
- 现有 110 个官方包全部通过；不能通过的包必须补清单或证明目录遗漏，不能放宽校验。
- 上传包在 `ParsePluginPackage` 阶段就失败，不留下半安装记录。

**回退**

- 回退本切片即恢复旧 `ValidateManifest`；不得保留“只记录 warning 但继续安装”的中间态作为长期方案。

### S8.3 前端 manifest 校验与同源契约

**涉及路径**

- `web/src/lib/plugins/plugin-types.ts`
- `web/src/lib/plugins/plugin-registry.ts`
- `web/src/lib/plugins/plugin-permission-catalog.ts`
- `web/test/plugin-permission-catalog.test.ts`
- `web/test/plugin-upload-merge.test.ts`

**改动**

- `PluginPermission` / `EditorPluginPermission` 从 catalog 派生，避免联合类型与 catalog 双维护。
- `assertManifest` 调用 `validatePluginPermissions(manifest)`：
  - 未知/重复权限拒绝；
  - v1 使用 v2-only 权限拒绝；
  - contribution 缺必需权限拒绝；
  - 远程/上传 v2 editorSlots 拒绝；`source === "bundled"` 的 editor-shell 放行。
- `assertManifestV2` 保留 slot 类型、priority 校验，并增加 slot → required permission 校验。
- 契约测试读取 `backend/internal/protocol/pluginpermissions/v1.json`、`v2.json`，比较前端 catalog。
- 补内置插件回归：所有 `web/src/lib/plugins/builtin/*` 注册的 manifest 都能通过新校验。

**退出条件**

- 前端注册器与后端 `ValidateManifest` 对同一 manifest 给出相同的允许/拒绝结论（v2 bundled editorSlots 例外需在测试中显式标注）。
- `plugin-permission-check.test.ts` 的纯函数测试仍通过，并新增生产注册路径测试。
- 上传合并测试覆盖“上传包权限非法时整包拒绝”。

**回退**

- 回退注册器校验，保留 catalog；不得删除后端校验来迁就前端。

### S8.4 `PluginHost.requirePermission` 与宿主服务

**涉及路径**

- `web/src/services/plugin-host.ts`
- `web/src/lib/plugins/plugin-types.ts`
- `web/src/lib/plugins/plugin-permission-check.ts`
- `web/test/plugin-host.test.ts`（新增）

**改动**

- 新增 `PluginHost`：持有 `plugin`、`installation`、`enabled`、`permissions`、`catalog`。
- `requirePermission(permission)` 依次检查：插件已注册、已启用、权限 ID 合法、manifest 已声明；失败抛 `PluginPermissionError`，带 `reason` 和 `missing`。
- `createPluginHostContext` 改为通过 `PluginHost.createContext()` 生成，并把 `requirePermission` / `requireContribution` 放进上下文。
- `services.ai.text` 改为 `host.requirePermission("ai.text")`，删除局部 `permissions.has` 判断。
- `plugin-permission-check.ts` 保留纯函数供测试和 catalog 使用，但生产调用统一走 `PluginHost`；`pluginMayRenderEditorSlot` 保留并接入 editor slot 注册/渲染。

**退出条件**

- 未注册、已停用、未知权限、未声明权限四类负例都有测试。
- `ai.text` 行为不变；无权限插件调用仍抛错，错误包含插件 ID 和缺失权限。
- 生产代码不再出现“只读 Set 后自行判断”的新调用点。

**回退**

- 回退 `PluginHost` 接入，保留纯函数和 catalog；不得恢复“只检查 ai.text”的长期状态。

### S8.5 asset source、自动上传、editor slot、命令代发 fail-closed

**涉及路径**

- `web/src/services/external-asset-sources.ts`
- `web/src/lib/plugins/editor-slot-registry.ts`
- `web/src/lib/plugins/plugin-permission-check.ts`
- `web/src/services/plugin-host.ts`
- `web/src/lib/plugins/builtin/eagle.ts`
- `web/src/lib/plugins/builtin/user-feedback.ts`
- `web/test/external-asset-sources.test.ts`（新增）
- `web/test/editor-slot-registry.test.ts`
- `web/test/plugin-permission-check.test.ts`

**改动**

- `createHostedAssetSources`：
  - 先 `requireContribution("assetSources")`、`requirePermission("asset.read")`；
  - 用 `wrapAssetSourceProvider(host, provider)` 包装每个方法：
    - `listFolders` / `list` → `asset.read`，搜索路径再加 `asset.search`；
    - `importAsset` → `asset.import`；
    - `uploadAsset` / `uploadAssetToFolder` / `uploadFile` / `createFolder` → `asset.upload`；
    - `openAsset` → `external.open`。
  - 不再 `catch { return [] }` 静默吞错；返回 `{ sources, failures }`，failure 带 `pluginId`、`name`、`reason`、`missing`。
- `uploadGeneratedAssetToConfiguredSources`：
  - 自动上传安装项先检查 `assetSources` contribution 和 `asset.upload`；
  - 缺权限时写入 failed sync record，不调用 provider；
  - 失败记录继续保留“站点已保存 / 外部未写入”的区分。
- `registerEditorSlot`：
  - 调用 `pluginMayRenderEditorSlot(pluginId, slot)`；
  - 拒绝时抛错，不注册 renderer；
  - `getEditorSlots` / `useEditorSlots` 渲染前再次过滤，防止注册后权限变化或插件停用。
- 命令代发：
  - `PluginHost` 暴露 `dispatchCommand(pluginId, permission, command)` 或等价包装；
  - 编辑器宿主代发时间线命令前必须 `assertEditorPermission` / `requirePermission`；
  - 未注册或未声明 `timeline.command` 时抛错，命令不进入 store。
- `eagle` 补 `asset.import`；`user-feedback` 补 `usage.read`。

**退出条件**

- 无 `asset.read` 的插件不能创建 asset source；无 `asset.upload` 的插件不能自动上传；无 `asset.import` 的 Eagle 导入被拒绝（补权限后通过）。
- 无 `timeline.command` 的插件不能注册 timeline-panel/inspector/asset-ingest/subtitle-tool/transcription-provider，也不能代发命令。
- `pluginMayRenderEditorSlot` 在生产代码中有真实调用者；`rg` 不再只命中测试和自身。
- asset source 失败不再静默消失；UI 能看到插件 ID、缺失权限和失败原因。

**回退**

- 回退本切片即恢复旧 asset source/插槽注册；但不得把“静默跳过”作为回退后的长期行为。命令代发和插槽检查必须保留 fail-closed。

### S8.6 v2 决策、文档与旧路径清理

**涉及路径**

- `backend/internal/protocol/manifest.go`
- `backend/internal/protocol/types.go`
- `web/src/lib/plugins/plugin-registry.ts`
- `web/src/pages/plugins/plugin-development-guide.md`
- `docs/content/docs/plugins/plugin-system.mdx`
- `web/src/pages/plugins/plugin-documentation.ts`

**改动**

- 确认 v2 远程 `editorSlots` 显式拒绝的错误文案和文档说明；内置 `editor-shell` 单独标注为 bundled 例外。
- 文档写清：
  - 权限 ID 按 API 版本白名单校验；
  - contribution 缺权限不会被激活；
  - 前端检查不是安全边界，真实写入仍由后端域授权；
  - 远程 v2 editorSlots 暂不接受，内置 editor-shell 不受影响。
- 删除页面/文档重复标签表，统一调用 catalog `pluginPermissionLabel()`。
- 清理旧路径：
  - `createHostedAssetSources` 的静默 `catch`；
  - 只检查 `ai.text` 的局部逻辑；
  - 直接调用 `assertEditorPermission` 的旁路（统一走 `PluginHost`）；
  - 文档中“已执行但代码没有”的权限承诺。

**退出条件**

- 文档、页面标签、catalog、后端校验对同一权限给出一致说明。
- 远程 v2 editorSlots 的拒绝路径有测试和用户可读错误。
- 旧标签表、静默 asset source 失败、旁路权限检查全部删除或有明确删除条件。

**回退**

- 回退文档切片不影响执行；回退 v2 拒绝必须同时回退前端远程注册器，不能只改一端。

## 6. 消费者迁移顺序与旧路径删除

### 6.1 迁移顺序

1. `plugin-packages` 官方包与内置 manifest 先跑目录扫描，确认没有遗漏权限。
2. 后端 `ValidateManifest` 先接入安装/解析路径；这是所有上传包的入口。
3. 前端 catalog/注册器接入；先保证内置插件全部通过。
4. `PluginHost.requirePermission` 接入 `ai.text`，再接入 asset source、自动上传、editor slot、命令代发。
5. 页面/文档标签改为 catalog 单一来源。
6. 最后清理旧路径和静默失败。

### 6.2 旧路径删除条件

| 旧路径 | 删除条件 |
| --- | --- |
| `web/src/pages/plugins/index.tsx` 的 `permissionLabels` | catalog 标签函数接入并通过页面构建 |
| `web/src/pages/plugins/plugin-documentation.ts` 的 `permissionLabels` | 同上 |
| `createHostedAssetSources` 的 `catch { return [] }` | 所有调用方消费 `{ sources, failures }`，UI 能显示失败 |
| `createPluginHostContext` 内局部 `permissions.has("ai.text")` | `PluginHost.requirePermission` 接入并通过负例 |
| `assertEditorPermission` 的直接调用 | 编辑器宿主统一走 `PluginHost.dispatchCommand` 或等价包装 |
| 后端无权限校验的 `ValidateManifest` | 新校验、官方包扫描、负例全部通过 |
| 远程 v2 editorSlots 静默忽略 | 显式拒绝测试通过；若改为投影，则投影合同测试通过 |

### 6.3 消费者交接

- `web/src/hooks/use-external-asset-sources.ts`：消费 `{ sources, failures }`，显示失败；S8 提供接口，hook 由对应 owner 接入。
- `web/src/stores/editor/editor-store.ts`、`web/src/components/editor/editor-context.tsx`：命令代发调用 `PluginHost` 包装；S8 提供 API 和测试，编辑器域接入。
- `backend/internal/app/protocol_plugins.go`：`reload` 对所有 stored manifest 调用 `protocol.ValidateManifest`；`PluginManifestView` 如需保留 v2 `apiVersion`，由插件运行时 owner 接入。S8 不新增 app 能力。
- `web/src/pages/admin/plugins/plugin-detail-modal.tsx`：继续使用 `pluginPermissionLabel`，不新增标签表。

## 7. 硬门禁、软门禁与验证

### 7.1 硬门禁

- 后端安装/解析：未知权限、重复权限、v1 使用 v2 权限、contribution 缺权限、远程 v2 editorSlots 必须失败。
- 前端注册：同一 manifest 与后端同结论；bundled v2 editorSlots 例外必须显式标注。
- asset source：缺 `asset.read` 不创建；缺方法级权限不调用 provider；失败必须可见。
- 自动上传：缺 `asset.upload` 不写外部源，记录 failed，不把站点保存误报为外部成功。
- editor slot：缺 required permission 不注册、不渲染；`pluginMayRenderEditorSlot` 有生产调用者。
- 命令代发：缺 `timeline.command` / `canvas.write` 抛错，命令不进入 store。
- 安全边界：前端检查不得被描述成后端授权；真实画布/资源/生成/支付写入仍由后端域校验。

### 7.2 软门禁

- 远程 v2 provider 包在 API view 中仍显示 `yingce.plugin/v1`；这是展示兼容债务，不影响权限执行。若产品要求保留 v2 版本号，由插件运行时 owner 另立切片。
- `external.open` 的宿主服务覆盖可能滞后；未接入的打开路径登记债务，不得假装已检查。
- 非 provider 的 stored manifest 重载校验依赖 app 接入；未接入前登记债务，上传路径仍由 `ParsePluginPackage` 硬校验。
- 插件直接发网络请求可绕过前端宿主；沙箱/Worker 隔离是独立能力，本面不宣称解决。

### 7.3 窄检查命令（规划，不在本轮执行）

后端：

```powershell
cd backend
go test ./internal/protocol -run 'TestPluginPermission|TestManifest|TestOfficialPluginPackages' -count=1
```

前端：

```powershell
cd web
bun test test/plugin-permission-catalog.test.ts test/plugin-permission-check.test.ts test/plugin-upload-merge.test.ts test/editor-slot-registry.test.ts test/external-asset-sources.test.ts test/plugin-host.test.ts
bun run typecheck
```

格式化只对本次改动的 `web/` 文件执行 Prettier；不跑全量 `bun run format`。

全量 `go test ./...`、`bun run build`、浏览器验收和跨包 sweep 留给汇总阶段；S8 worker 只跑本面窄检查，不扩大验证范围。

## 8. 交接点、冲突规避与汇总责任

### 8.1 与 S6 的边界

- S8 只校验插件 manifest 的权限 ID 和 contribution 映射。
- `agents` contribution 在 S6 提供 required permission 前不激活；S8 不定义 Agent 工具 effect/approval/commit、权限模式或回执。
- 不修改 `backend/internal/agentprofiles`、`agentreceipt`、Agent 工具注册表。

### 8.2 与 S9a/S9b 的边界

- S9a 拥有 feature catalog、路由/导航 gate、user-scope 存储、query key、API error presenter；S8 不改这些文件。
- S9b 拥有 generation/Agent/resource presentation、本机 runtime client；S8 不改这些文件。
- S8 只改插件权限目录、宿主检查和插件页面标签；页面标签不得顺手改成 feature gate。

### 8.3 与插件运行时 owner 的边界

- `backend/internal/app/protocol_plugins.go` 的 `reload` 校验调用、`PluginManifestView` 的 v2 投影属于运行时接入，不是 S8 新能力。
- 若后续选择远程 v2 editorSlots 投影，必须由运行时 owner 保留 `APIVersion` 和 `Contributes.EditorSlots`，S8 负责前端 catalog/注册器接受。

### 8.4 汇总阶段责任

- 汇总阶段跑完整后端/前端门禁、官方包扫描、构建和真实插件上传/启停/卸载验收。
- 确认没有新增 `internal/app/...` 子包或能力 API。
- 确认架构守卫未新增例外；如拆分 `protocol` 文件，同步下调 `baseline.json`，不新增条目。
- 确认文档、页面标签、catalog、后端校验对同一权限给出一致说明。

## 9. 风险与待裁决

| 风险/待裁决 | 处理 |
| --- | --- |
| 前端检查被误认为安全边界 | 文档和代码注释明确：前端只做宿主合同和 UX gate；真实写入由后端域授权 |
| 现有插件包缺权限导致安装失败 | 先用官方包扫描和内置插件回归找全；只补真实缺失权限，不放宽白名单 |
| v2 远程 editorSlots 被拒绝影响外部作者 | 文档显式说明“暂不接受”，内置 editor-shell 单独标注；投影另立切片 |
| 权限 ID 版本演进 | 已发布 ID 不删除；新增权限必须有宿主检查点和负例；废弃先标记再移除 |
| `trusted` 被 manifest 自报 | 后端按来源计算 trusted；前端不得把 manifest 自报 trusted 当授权依据 |
| 插件直接网络访问 | 本面不解决；沙箱/Worker 隔离和后端 authz 是独立边界 |
| `agents` contribution 无映射 | S8 fail-closed，等 S6 提供映射；不把 Agent 工具权限塞进插件目录 |

## 10. 交付检查清单

- [ ] 权限 ID、版本、contribution 映射、editor slot 映射只存在一份 canonical JSON。
- [ ] 后端 `ValidateManifest` 对未知/重复/版本不符/缺 contribution 权限/远程 v2 editorSlots 全部拒绝。
- [ ] 前端注册器与后端同结论；bundled editor-shell 例外有测试。
- [ ] `PluginHost.requirePermission` 覆盖 `ai.text`、asset source、自动上传、editor slot、命令代发。
- [ ] `pluginMayRenderEditorSlot` 有生产调用者。
- [ ] asset source 失败可见，不再静默 `return []`。
- [ ] 页面/文档标签只从 catalog 生成，`sms.send`、`media.read`、`usage.read`、`payment.*`、`timeline.*`、`export.run` 都有标签。
- [ ] Eagle 补 `asset.import`，user-feedback 补 `usage.read`。
- [ ] 没有新增 `internal/app/...` 能力实现。
- [ ] 没有重写 S6/S9a/S9b 的实现。
- [ ] 本轮未运行 test/build/lint；施工后按第 7.3 节跑窄检查，汇总阶段再跑全量。
