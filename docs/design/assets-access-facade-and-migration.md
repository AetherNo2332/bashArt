# assets/access 门面与消费者迁移施工说明（2026-12-06）

> 上位设计：`docs/design/capability-granularity-and-consumer-driven-splitting.md` 的候选 A。
> 状态：阶段一（门面）、阶段二（消费者迁移）和阶段三（实现、测试与 baseline 收口）已于 2026-12-06 完成。
> 范围：`backend/internal/assets/access` 的公共 API、类型合同、消费者迁移记录和最终收口步骤。
> 当前边界：access 已拥有真实实现和 DTO；根 `assets` 只保留引用/ID、内容类型与 `ResourceStream`；四个引用型生产包的 `storage/outbound` 传递依赖已消失。

## 0. 决策

1. **先立门面，再拆实现。** 消费者迁移已于 2026-12-06 完成；阶段一先新增 `assets/access` 作为唯一新公共入口。
2. **门面不复制实现。** 阶段一用类型别名和 forwarding wrapper 转发到根 `assets` 的现有实现，避免两套 access 策略漂移。
3. **根 `assets` 不 import `assets/access`。** 依赖方向固定为 `access -> assets`，为后续把实现迁入 access、根包保持纯引用/ID能力留出单向路径。
4. **`ResourceStream` 与 `InlineMediaType` 暂留根包。** 它们被 `resource_store`、`video_transcode` 等非 access 流程使用；本阶段只在新包暴露 `ResourceStream` 别名，不移动源实现。最终收口时 `ResourceStream` 仍留在根包，`access` 保留 `type ResourceStream = assets.ResourceStream` 作为唯一长期别名；`ResourceDelivery.Stream` 的类型是 `*assets.ResourceStream`，与 access 别名等价。
5. **测试随实现迁移。** 阶段一不迁测试；阶段三已把 `access_test.go`、`content_delivery_test.go` 和 helper 迁入 access。
6. **依赖收益分阶段声明。** 阶段一/二不宣称依赖收益；阶段三已兑现，见 §5/§6。

## 1. 目标形状

阶段一/二（已完成）曾使用 `access -> assets` 转发。阶段三收口后的当前形状：

```text
internal/assets
  references.go / urls.go / content_type.go   # 引用、ID、内容类型
  types.go                                     # 只保留 ResourceStream
internal/assets/access
  access.go                                    # 访问/分发策略
  types.go                                     # DTO、ResourceDelivery、ResourceStream 别名
  access_test.go
  content_delivery_test.go
  doc.go
```

根 `assets` 不再拥有 access 类型和策略，也不保留 access 别名；access import 根 `assets` 使用 `InlineMediaType` 和 `ResourceStream`，根 `assets` 不反向 import access。

## 2. 公共面（已落地）

`assets/access` 完整暴露以下符号，名称、字段、JSON tag 和函数签名与迁移前根 `assets` 导出一致：

| 类别 | 符号 |
| --- | --- |
| 类型 | `AccessPurpose`、`ResourceVariant`、`DeliveryMode`、`AccessOptions`、`AccessRequest`、`ResourceAccess`、`ResourceDelivery`、`ResourceStream` |
| 常量 | `PurposeDisplay`、`PurposeCopy`、`PurposeDownload`、`PurposeProcess`、`PurposeEcommerceExport`、`PurposeProvider` |
| 常量 | `VariantOriginal`、`VariantPlayback`、`VariantThumbnail` |
| 常量 | `DeliveryCDN`、`DeliveryOrigin`、`DeliveryLocal`、`DeliveryProxy` |
| 函数 | `NormalizeAccessOptions`、`ResolveAccess`、`BrowserDisplaySupported`、`AccessError` |

函数签名必须逐字保持：

```go
func AccessError(status int, reason, message string) *kernel.AppError

func NormalizeAccessOptions(options AccessOptions, allowProvider bool) (AccessOptions, error)

func ResolveAccess(resource *model.Resource, setting storage.Settings, options AccessOptions,
	now time.Time, platformURL func(ResourceVariant, time.Time) (string, error)) (*ResourceAccess, error)

func BrowserDisplaySupported(mimeType string, setting storage.Settings) (reason, message string, ok bool)
```

约束：

- `AccessOptions`、`AccessRequest`（含 `resourceId`）、`ResourceAccess` 的 JSON tag 不变。
- `DeliveryMode` 的四个字符串值不变。
- `ResolveAccess` 仍是唯一访问/分发策略入口，门面不得添加第二套策略。
- `ResourceDelivery` 只做 DTO 组合，不在门面里新增行为。
- 不在根 `assets` 增加 `type = access.X`、`var = access.X` 或 forwarding wrapper；本阶段只允许反方向的 `access -> assets`。
- 阶段一/二使用类型别名兼容；阶段三已切换为 access 的真实类型，`reflect.Type.PkgPath` 现为 `assets/access`。`ResourceStream` 仍是指向根 `assets` 的长期别名。当前未发现依赖类型包路径的反射或生成器。
- `service` 的稳定导入面不需要改代码；`backend/internal/service/aliases_types.go:296-299` 会经 app 别名自动跟随新类型。

## 3. 消费者迁移记录（已完成）

消费者迁移是独立批次，已于 2026-12-06 完成；本节保留为迁移记录。

### 3.1 app

优先迁移 access 语义文件：

- `backend/internal/app/resource.go`
- `backend/internal/app/resource_access.go`
- `backend/internal/app/resource_offload_worker.go`
- `backend/internal/app/resource_offload_worker_test.go`
- `backend/internal/app/resource_test.go`
- `backend/internal/app/ecommerce_export_access_test.go`
- `backend/internal/app/admin_storage.go`
- `backend/internal/app/analytics_api_logs.go`
- `backend/internal/app/announcement.go`
- `backend/internal/app/appearance.go`
- `backend/internal/app/appearance_updates.go`
- `backend/internal/app/ark_portrait_groups.go`
- `backend/internal/app/canvas_bridge.go`
- `backend/internal/app/provider_resource_helpers.go`
- `backend/internal/app/workbench_bridge.go`

`resource.go` 需要同时 import 根 `assets` 和 access：`ResourceStream = assets.ResourceStream` 保持根包，`ResourceDelivery` 改指 access。`canvas_bridge.go` 同样需要双 import，不能整体替换根 `assets`。其余文件的 `Purpose*`、`Delivery*`、`NormalizeAccessOptions`、`ResolveAccess`、`BrowserDisplaySupported` 改走 access。

以下文件仍使用根 `assets` 的引用/内容类型能力，不得为了“统一 import”改成 access：

- `backend/internal/app/resource_store.go`
- `backend/internal/app/resource_delete.go`
- `backend/internal/app/resource_url.go`
- `backend/internal/app/canvas_emotion_output.go`
- `backend/internal/app/cloud_agent_asset_binding.go`
- `backend/internal/app/cloud_agent_canvas_field_index.go`
- `backend/internal/app/cloud_agent_drawing.go`
- `backend/internal/app/cloud_agent_drawing_edit.go`

### 3.2 canvas

- `backend/internal/canvas/host.go`：`PrepareResourceDelivery` 的 options/result 改走 access；`ResourceStream` 继续走根 `assets`。
- `backend/internal/canvas/canvas_share.go`：交付签名改走 access；同文件的 `ResourceID`、`ResourceStream` 继续走根 `assets`，需要双 import。

以下包只做引用解析，永远不应 import `assets/access`：

- `backend/internal/canvas/commands`
- `backend/internal/canvas/snapshots`
- `backend/internal/repository`
- `backend/internal/task/canvasbinding`

### 3.3 handler

- `backend/internal/handler/resource_delivery.go`：`AccessPurpose`、`PurposeDownload`、`Delivery*` 改走 access；`InlineMediaType` 继续走根 `assets`。
- `backend/internal/handler/resource_delivery_test.go`：access 的 `ResourceAccess`/`Delivery*` 与根 `assets` 的 `ResourceStream` 双 import。
- `backend/internal/handler/resource_content_delivery_test.go`：只 import access；`ResourceStream` 走 `service.ResourceStream`，不需要根 `assets`。

### 3.4 import 别名与遮蔽

以下文件存在局部变量 `access`，迁移时使用 `assetaccess` 别名，避免包名被遮蔽：

- `backend/internal/app/resource_access.go`
- `backend/internal/app/provider_resource_helpers.go`
- `backend/internal/app/workbench_bridge.go`
- `backend/internal/app/resource_offload_worker_test.go`
- `backend/internal/handler/resource_delivery.go`

其他没有局部遮蔽的文件可以直接 import 为 `access`。

## 4. 最终收口步骤（已完成）

1. 消费者按 §3 迁移到 `assets/access`，引用型消费者继续只 import 根 `assets`。
2. 把 `access.go` 的实现和 `types.go` 的 `ResourceDelivery` 移入 `assets/access`；同一批删除根包的 access 类型、常量、函数和 `ResourceDelivery`，根 `types.go` 只保留 `ResourceStream`，根包不保留 access 别名。
3. 删除新包里的 forwarding wrapper 和已迁实现的类型别名，改为真实定义；**唯一例外是 `type ResourceStream = assets.ResourceStream` 必须保留**。消费者 import 不变。
4. 把 `access_test.go`、`content_delivery_test.go` 随实现迁入新包，测试 helper 一并迁移。
5. 更新 `backend/internal/architecture/baseline.json` 中 `ResolveAccess` 的路径，并在 `baseline-moves.json` 写一对一搬迁。目标 ID 固定为 `internal/assets/access/access.go:func:ResolveAccess:complexity`（实现文件名保持 `access.go`）；合并后清空迁移声明。
6. 执行 §5 的生产依赖证明，确认四个引用型生产包的 `storage/outbound` 传递依赖消失。

## 5. 验收

阶段一包级验收（已完成）：

```bash
cd backend
gofmt -w internal/assets/access/*.go
go test -run '^$' ./internal/assets/...
go vet ./internal/assets/...
```

阶段三验收（已完成，2026-12-06）：

```bash
cd backend
go test ./internal/assets/...
go test -count=1 ./internal/architecture
go run ./cmd/check-architecture-baseline --base <merge-base>

go list -deps ./internal/canvas/snapshots ./internal/repository \
  ./internal/task/canvasbinding ./internal/canvas/commands |
  rg '^yingce/backend/internal/(storage|outbound)$'

go list -deps ./internal/assets |
  rg '^yingce/backend/internal/(storage|outbound)$'
```

最后两条命令在最终收口时应无输出。阶段一有输出是预期行为，不得把“新包已存在”误报成“依赖已经拆干净”。

本轮实际结果：

```text
go test ./internal/assets/...
  ok  yingce/backend/internal/assets
  ok  yingce/backend/internal/assets/access

go test ./internal/app -run '^(TestEcommerce|TestResourceOffload|TestResourceAccess|TestPrepareResourceDelivery|TestUpdateAnnouncementMedia)' -count=1
  ok  yingce/backend/internal/app  31.274s

go test ./internal/canvas -run '^(TestCanvasShare|TestPublicCanvasShare|TestPublicCanvasProject|TestCanvasResourceID)' -count=1
  ok  yingce/backend/internal/canvas  1.688s

go test ./internal/handler -run '^(TestServeResourceDelivery|TestNonMediaDeliveryAttachment)' -count=1
  ok  yingce/backend/internal/handler  0.670s

go test -count=1 ./internal/architecture
  ok  yingce/backend/internal/architecture  11.611s

go run ./cmd/check-architecture-baseline --base HEAD
  Architecture baseline: unchanged or reduced; workspace scan passed

go vet ./internal/assets/...
  # 无输出，退出码 0

go list -deps ./internal/assets
go list -deps ./internal/canvas/snapshots ./internal/repository \
  ./internal/task/canvasbinding ./internal/canvas/commands
  # 无 storage/outbound 输出

go list -deps ./internal/assets/access
  yingce/backend/internal/assets
  yingce/backend/internal/outbound
  yingce/backend/internal/storage
```

本阶段只跑定向包与消费者回归，未跑全量 `go test ./...` 或 `verify-before-push`；完整回归仍由主 Agent 在推送前调度。

`go list -deps` 默认只覆盖生产 import 闭包，不包含 `-test`。最终验收只声明生产包依赖收益；测试闭包（例如 `canvas/commands/*_test.go` import canvas 根包）可能仍包含 `storage`，不得混入同一结论。

## 6. 证据与工具

- 阶段一/二的四个引用型消费者最短路径为 `消费者 -> assets -> storage -> outbound`；阶段三迁走实现后，`go list -deps` 已无 `storage/outbound`。
- `ResolveAccess` 的复杂度豁免已从 `internal/assets/access.go:func:ResolveAccess:complexity` 一对一迁到 `internal/assets/access/access.go:func:ResolveAccess:complexity`，max 仍为 32。
- codegraph 索引可用，但当前 CLI 缺少 `linux-x64` 原生包；需要时直接只读查询 `.codegraph/codegraph.db`，最终以 `go list` 和源码为准。
- 已同步 `docs/content/docs/backend/code-map.mdx:45` 与 `docs/design/desktop-media-residency.md` 的活动路径引用；历史设计稿保留原文。
- 当前工作树有未提交的 `agent/` 和设计文档变更；施工应使用独立 worktree，开工前检查 `backend/internal/assets`、`app/resource*`、`canvas/host.go`、`canvas/canvas_share.go`、`handler/resource_delivery*` 是否被其他分支占用。

## 7. 阶段门禁

阶段一（门面，已完成）：

- 本阶段不修改任何消费者文件。
- 本阶段不移动或改写现有测试。
- 根 `assets` 不 import `assets/access`。
- 新包不复制 access 实现，只转发。
- 类型别名只用于本阶段；不得把它当成最终 DTO 类型身份已经迁移。
- 不修改 JSON 合同、错误 reason、路由或 OpenAPI。
- 不新增 `baseline.json` 条目；实现迁移留给最终收口批次。

阶段二（消费者迁移，已完成）：

- 20 个 access 语义消费者已改走 `assets/access`。
- `ResourceStream`、`InlineMediaType` 仍由根 `assets` 提供。
- 四个引用型生产包仍只 import 根 `assets`。
- 定向编译与资源交付测试通过；完整回归留给阶段三和推送前脚本。

阶段三（最终收口，已完成）：

- 根 `access.go`、`ResourceDelivery` 和 access 测试已迁入 `assets/access`。
- 根 `assets` 只保留 `ResourceStream` 和引用/ID、内容类型能力。
- 根包与四个引用型生产包的 `go list -deps` 不再含 `storage/outbound`。
- 定向 assets、app、canvas、handler、architecture 测试通过；全量回归由推送前脚本负责。
