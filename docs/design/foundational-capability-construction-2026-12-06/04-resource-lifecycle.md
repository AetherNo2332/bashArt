# S4 资源引用 / 生命周期 / representation 施工文档

> **现状校正（2026-12-11）**：本文是 S4 施工合同快照。落地包为 `backend/internal/assets/**`（含 `adminstorage`、`library`、`resource`）与 `backend/internal/storage/**`；`internal/app` 已删除（step 18，`9aada8da2`），文中 `app/resource_*.go`、`asset_library.go` 等证据路径失效。§迁移编号「不复用上游 v75+」口径已被 v78 取代：fork 运行时迁移固定 v78，新迁移在其后编号。
> 当前权威描述见 [影策当前架构（2026-12-11 实测）](../architecture-current-state-2026-12-11.md)。

> 上位总纲：[基础能力前置总纲](../foundational-capability-prerequisites.md)
> 侦察依据：[资源生命周期侦察](../foundational-capability-recon-2026-12-06/02-resource-lifecycle.md)
> 施工编排：[基础能力施工分工编排](README.md)
> 串行裁决：本面主要落点不是文件锁；跨面接线可做最小改动并登记，完成本面当前阶段即停。
> 基线：`pr3` / `codex/pr3-takeover` / `827416222`
> 状态：施工规划文档；本轮只写文档，不改生产代码，不运行 test/build/lint/迁移。

## 1. 目标、非目标与主要落点

### 1.1 目标

把资源引用、删除仲裁、派生对象和 representation 选择收口成 `internal/assets` 的资源生命周期面，使以下判断只有一个 owner：

- 一个资源引用是什么、指向哪个资源、在什么角色下被引用；
- 删除前哪些业务引用必须阻止，哪些在“彻底删除”时保留资源行和物理对象；
- 原件、播放副本、缩略图等物理对象如何进入删除队列和容量计量；
- 角色素材的 `turnaround_sheet -> primary -> front` 选择顺序和 readiness 判定；
- 旧 `CanvasMediaVersion` 不再作为沉默的第二数据源。

### 1.2 非目标

- 不改 `backend/internal/assets/access.go` 的投递策略、签名、变体回退和 `ResolveAccess` 行为；资源生命周期只提供对象/representation 事实，不重做投递。
- 不实现浏览器本地优先、IndexedDB/OPFS 缓存、上传/摄取决策；容量只统计服务端实际保存的对象。
- 不改 `web/**` 的资源展示；S9b 消费 S4 冻结的 `resolvedImage`/readiness 合同。
- 不改 task 控制面、任务状态机、计费、审批、Agent 调度和 identity/authz。
- 不把 `resource_deletion_jobs`、`resource_offload_jobs` 或资源表搬进 `durablejob`；S3 只提供 claim/lease/terminal fencing。
- 不新增 `internal/app/...` 能力包；`app` 只保留装配、旧路径适配和迁移期 bridge。

### 1.3 主要落点

| 路径 | 用途 | 归属 |
| --- | --- | --- |
| `backend/internal/assets/resource_ref.go` | `ResourceRef`、locator 解析、canonical `resource:<id>` | S4 主落点 |
| `backend/internal/assets/reference_roles.go` | `ReferenceRole`、别名归一化、未知角色拒绝 | S4 主落点 |
| `backend/internal/assets/references.go` | 文档引用提取；解析失败 fail closed | S4 主落点 |
| `backend/internal/assets/representation.go` | `RepresentationRole`、readiness、单一 resolver | S4 主落点 |
| `backend/internal/assets/lifecycle/*.go` | 纯删除计划、引用处置、物理对象值合同；只 import `assets`/`model`，不 import `repository`/`app` | S4 主落点 |
| `backend/internal/repository/resource_reference.go`、新增 `resource_reference_sources.go` | 引用源扫描、快照、事务内复查 | S4 主落点 |
| `backend/internal/repository/resource_cleanup.go` | 孤儿清理的引用扫描和删除事务 | S4 主落点 |
| `backend/internal/repository/resource_deletion.go` | 删除 job 的持久化；claim 接入 S3 后保留资源 payload | S4 主落点 |
| `backend/internal/repository/resource_offload.go` | 补传 job 的持久化；只改 claim/fencing 接线 | S4 主落点 |
| `backend/internal/repository/repository_storage_resources.go` | 容量查询、派生对象字段读写 | S4 主落点 |
| `backend/internal/repository/canvas_media_versions.go` | 旧媒体版本行的引用扫描桥 | S4 主落点 |
| `backend/internal/app/resource_delete.go`、`resource_deletion_worker.go`、`resource_offload_worker.go` | 只保留装配/适配；业务判断移入 `assets/lifecycle` 与 `repository` | S4 主落点（删除协调） |
| `backend/internal/app/asset_library.go`、`cloud_agent_character.go`、`project_character.go` | 消费 resolver 和 `resolvedImage`，删除本地角色顺序 | S4 协调（representation 消费） |
| `backend/internal/app/creation_platform_references.go` | 角色边界适配；调用 `assets.NormalizeReferenceRole` | S4 协调（角色边界） |
| `backend/internal/app/video_transcode.go` | 播放副本 ready 时写入 `PlaybackSize`；不改转码算法 | S4 协调（派生对象） |
| `backend/internal/model/models_project.go` | `Resource` 派生对象字段、`ResourceDeletionJob` 对象字段 | S4 协调（schema 合同） |
| `backend/internal/model/models_canvas_media_version.go` | 旧表只读/退场所需的模型调整 | S4 协调（schema 合同） |
| `backend/internal/database/migrations_media_versions.go` 及新增资源生命周期迁移 | schema 变更；迁移编号由汇总阶段统一分配 | 汇总阶段统一 |

标为“协调”的路径不是 S4 可单独改写的主落点。串行施工时可以做最小接线，但先冻结接口和迁移需求，并在完成报告中登记跨面改动。

### 1.4 保护路径

- `backend/internal/assets/access.go` 的 delivery/variant 决策；`backend/internal/storage` 的签名与投递实现。
- 浏览器本地优先、媒体摄取、上传会话、前端缓存和 `web/src/**`。
- task 控制面、Agent run 调度、审批、计费、identity/authz。
- `backend/internal/durablejob` 的内部实现；S4 只消费其公开 claim/lease/CAS 接口。
- 不新增 `backend/internal/app/*` 子目录，不在 `app` 下放领域规则、DTO 或引用扫描。

## 2. 现状缺口

| 缺口 | 当前证据 | S4 处理 |
| --- | --- | --- |
| shortplay/ecommerce 未进入固定引用清单 | `ShortplayAssetImage.ResourceID`、`ShortplayAssetAudio.ResourceID`；`EcommerceRound.PlanJSON`；`resource_reference.go` 只覆盖到 drama 和部分 JSON | 在引用源 registry 中登记 direct 列和归档 JSON；protected 删除阻止，purge 保留资源行/对象 |
| 文档解析失败被当成“无引用” | `assets.DocumentReferencedIDs` 在 `CollectDocumentResourceReferences` 出错后返回空集合 | 新提取 API 返回 error；删除事务任何扫描错误都中止 |
| 删除二次检查是字符串包含 | `repository/resource_cleanup.go` 只匹配 `resource:<id>"` 和 `/api/resources/<id>/` | 事务内复用同一 `ExtractDocumentReferences` 和同一 registry，不再用 `strings.Contains` 判定 |
| 派生对象脱离删除/配额 | `Resource.PlaybackObjectKey` 只被访问层使用；`ResourceDeletionJob` 只冻结原始 `ObjectKey`；`UserStoredFileBytes` 只算 `resources.size` | 引入 `ResourceObjectRef`；删除 job 按物理对象拆分；容量合计原件/播放副本/缩略图 |
| 角色词表分叉 | canvas 合同用 `first-frame`/`last-frame`，workbench/protocol 用 `first_frame`/`last_frame`，`app` 局部 helper 还保留未知角色 | `assets.NormalizeReferenceRole` 作为 canonical；未知角色报错；wire 适配留在各入口 |
| representation 选择重复 | `asset_library.go`、`cloud_agent_character.go` 和前端弹窗各自写 `turnaround_sheet -> primary -> front`；readiness 只在 Agent 路径检查 | `assets.ResolveRepresentation` 单一 resolver；API 下发 `resolvedImage` 和 readiness |
| 旧媒体版本是第二数据源 | v80 把 ready 行搬进节点 metadata，但 `canvas_media_versions` 仍保留；`MediaVersionResourceReferences` 只读 metadata | 增加 legacy 行引用扫描桥；迁移/清理到零行后删除桥，不能沉默漏删 |

## 3. 冻结合同

### 3.0 依赖与接口冻结点

| 依赖 | 冻结内容 | S4 消费方式 |
| --- | --- | --- |
| S3 `durablejob` | `Claim`、`Renew/Heartbeat`、`Retry`、`Finish`、`Fail`、claim token/epoch、terminal CAS | 只包住资源删除/补传 worker 的领取与终态；`resource_deletion_jobs`、`resource_offload_jobs` 和资源 payload 仍由 repository 拥有 |
| S10 `ObjectDeleter` | 按 provider/对象键删除的窄端口，不暴露 OSS SDK 细节 | S4 生成 `ResourceObjectRef` 并调用端口；不在 `app` 新增 provider switch |
| S9b 前端展示 | 消费 `resolvedImage`、representation readiness、fallback reason | S4 只冻结 API 字段；不修改 `web/**`，不把前端顺序当后端合同 |
| 既有媒体计划 | `assets.ResolveAccess`、storage 签名、浏览器本地优先 | S4 不改投递策略；只补对象事实、引用和 representation |
| 现有 task/identity 合同 | 任务状态、ExecutionLease、Principal/OwnerScope | S4 不复制状态机或授权；task/log/result 只作为引用源 |

冻结点一旦被消费者使用，S4 不通过新增平行字段、第二 resolver 或第二套引用字符串规则来“兼容”变更。需要变更时先改合同和负例，再迁移消费者。

### 3.1 `ResourceRef`

`ResourceRef` 只表达资源身份，不携带角色。角色属于“引用边”，不属于资源本身。

```go
type ResourceRef struct {
    ResourceID string
}

func ParseResourceRef(raw string) (ResourceRef, error)
func ResourceRefFromID(id string) (ResourceRef, error)
func (r ResourceRef) StorageKey() string // "resource:" + ResourceID
func (r ResourceRef) Valid() bool
```

规则：

- 接受 canonical locator `resource:<id>` 和受控文件地址 `/api/resources/<id>/file`（可带 query）。
- 不接受任意外部 URL、`data:`、`blob:`、空串、超长 ID 或非法字符。
- `ResourceRefFromID` 只供已经由 typed ID 字段读出的 ID 使用；不能把任意字符串当资源 ID。
- 旧 `assets.ResourceID`/`ValidID` 保留为兼容 helper，但新代码只使用 `ParseResourceRef`/`ResourceRefFromID`，并通过错误区分“空”“格式非法”“外部地址”。

### 3.2 `ReferenceRole`

canonical 角色使用下划线；wire 层可以保留现有拼写，由入口边界转换。

| canonical | 接受的别名 | 说明 |
| --- | --- | --- |
| `reference` | 空值按默认 `reference` 处理 | 普通参考素材 |
| `source_text` | `source-text`、大小写变体 | 文本来源 |
| `first_frame` | `first-frame`、大小写变体 | 视频首帧 |
| `last_frame` | `last-frame`、大小写变体 | 视频尾帧 |
| `mask` | 无 | 遮罩 |

```go
type ReferenceRole string

func NormalizeReferenceRole(raw string) (ReferenceRole, error)
func NormalizeReferenceRoleOrDefault(raw string) (ReferenceRole, error)
```

- `NormalizeReferenceRole` 对空值返回错误；需要默认值的调用方使用 `NormalizeReferenceRoleOrDefault`。
- 未知角色必须报错，不能像当前 `normalizeReferenceRole` 一样原样返回。
- canvas 合同的 JSON enum 可以继续使用 `first-frame`；进入 `assets`/task 输入前归一化为 `first_frame`。workbench/protocol 可以继续使用下划线。provider 私有角色（如 `edit_source`、`reference_image`、`reference_video`、`reference_audio`）不属于 `ReferenceRole`，只存在于协议适配层。

### 3.3 文档引用提取

```go
type DocumentReference struct {
    Ref    ResourceRef
    Field  string
    Path   string
    NodeID string
}

func ExtractDocumentReferences(raw string) ([]DocumentReference, error)
func ExtractDocumentReferenceIDs(raw string, candidates map[string]struct{}) (map[string]struct{}, error)
```

规则：

- 空文档返回空集合和 `nil`。
- 合法 JSON 对象/数组按字段和值遍历；合法 JSON 字符串按 scalar locator 解析。
- 非 JSON 的裸 `resource:<id>` 或 `/api/resources/<id>/file` 作为兼容 scalar locator 接受。
- 非空、非 JSON、也不是合法 scalar locator 的文档返回 `ErrReferenceDocumentInvalid`，不能返回空集合。
- 任意字段值只要恰好是 canonical `resource:<id>` 或受控文件地址，就登记为引用；这覆盖未来新增 locator 字段，不依赖字段白名单。
- 裸资源 ID 只在 typed ID 字段中登记：`resourceId`、`resourceIds`、`sourceResourceId`、`sampleResourceId`、`previewResourceId`、`referenceResourceId`、`referenceResourceIds`，以及同义的大小写/下划线变体。
- `storageKey` 必须是 canonical `resource:<id>`；非空非法值报错。`content`、`url`、`dataUrl` 等可能保存外部地址的字段只识别 canonical 受管 locator，外部 URL 不冒充资源引用。
- 任务/任务日志的 `LIKE '%id%'` 只用于候选收窄，最终是否引用必须由 `ExtractDocumentReferences` 判定。
- 删除事务内和事务外使用同一提取器；不允许出现第二套字符串匹配规则。

### 3.4 representation

representation 角色与 `ReferenceRole` 分开建模，避免把“角色素材视图”混进“生成参考角色”。

```go
type RepresentationRole string

const (
    RepTurnaroundSheet RepresentationRole = "turnaround_sheet"
    RepPrimary         RepresentationRole = "primary"
    RepFront           RepresentationRole = "front"
    RepSide            RepresentationRole = "side"
    RepBack            RepresentationRole = "back"
    RepExpressionSheet RepresentationRole = "expression_sheet"
)

type RepresentationReadiness string

const (
    RepresentationReady            RepresentationReadiness = "ready"
    RepresentationMissing          RepresentationReadiness = "missing"
    RepresentationResourceNotFound RepresentationReadiness = "resource_not_found"
    RepresentationResourceNotReady RepresentationReadiness = "resource_not_ready"
    RepresentationMIMEMismatch     RepresentationReadiness = "mime_mismatch"
)

type RepresentationCandidate struct {
    Representation model.AssetRepresentation
    Resource       *model.Resource
}

type RepresentationRequest struct {
    Roles     []RepresentationRole
    MediaType string
}

type RepresentationSelection struct {
    Representation *model.AssetRepresentation
    Resource       *model.Resource
    Role           RepresentationRole
    Readiness      RepresentationReadiness
    Skipped        []RepresentationSkip
}

func ResolveRepresentation(candidates []RepresentationCandidate, request RepresentationRequest) (RepresentationSelection, error)
func ResolveCharacterImage(candidates []RepresentationCandidate) (RepresentationSelection, error)
```

- 角色图片固定优先级：`turnaround_sheet -> primary -> front`。
- 候选必须同时满足：角色在请求顺序中、`ResourceID` 非空、资源存在、`status=ready`、MIME 匹配请求的 `MediaType`。
- 按优先级选择第一个 ready 候选；更高优先级存在但不可用时，记录到 `Skipped`，返回实际选中的候选。一个都不可用时返回 `ErrRepresentationUnavailable`，不能回退到任意第一条 representation。
- `ResolveCharacterImage` 只封装固定顺序，不复制 readiness 判断；所有后端消费者必须调用它或 `ResolveRepresentation`。
- `CharacterCardSummary` 增加 `ResolvedImage`（representationId、role、resourceId、mediaType、readiness、fallbackReason、skipped）；`visualStatus` 由 resolver 结果派生：`turnaround_sheet` ready，或 `front`/`side`/`back` 全部 ready 为 `ready`；有任意 ready 为 `partial`；否则 `missing`。
- `assets` 不查数据库；调用方一次性加载候选和资源行，避免每个 representation 单独查询。

### 3.5 物理对象 `ResourceObjectRef`

资源逻辑身份仍是 `Resource`；物理对象是删除和容量计量的单位。

```go
type ResourceObjectKind string

const (
    ObjectOriginal  ResourceObjectKind = "original"
    ObjectPlayback  ResourceObjectKind = "playback"
    ObjectThumbnail ResourceObjectKind = "thumbnail"
)

type ResourceObjectRoot string

const (
    ObjectRootResources ResourceObjectRoot = "resources"
    ObjectRootPlayback  ResourceObjectRoot = "playback"
)

type ResourceObjectRef struct {
    ResourceID       string
    Kind             ResourceObjectKind
    Provider         string
    Endpoint         string
    Bucket           string
    StorageSettingID string
    Root             ResourceObjectRoot
    ObjectKey        string
    Size             int64
    MimeType         string
}

func PhysicalObjects(resource *model.Resource) ([]ResourceObjectRef, error)
func ThumbnailObjectKey(objectKey string) string
```

- `original`：来自 `Resource.ObjectKey`/`Size`，root 为 `resources`。
- `playback`：仅当 `PlaybackStatus=ready` 且 `PlaybackObjectKey` 非空；root 为 `playback`；大小来自新增 `PlaybackSize`。
- `thumbnail`：仅当 `ThumbnailStatus=ready` 时生成；root 为 `resources`；对象键由 `ThumbnailObjectKey(objectKey)` 统一派生，不新增第二持久字段；大小来自已有 `ThumbnailSize`。
- ready 状态但对象键/大小为空的派生对象返回错误，不能静默跳过；这是“派生对象不得永久孤儿化”的硬边界。
- `ObjectIdentity` 对 local 对象包含 root，避免把 `resources/playback/x` 与 `playback/x` 当成同一对象；对 OSS 对象使用 provider/endpoint/bucket/objectKey。
- 本施工不为未来多档转码建通用对象表；如果后续出现多档变体，再在同一 `ResourceObjectRef` 合同下物化 `resource_objects` 表，不能先造第二真相。

### 3.6 删除处置与计划

```go
type DeletionIntent string

const (
    DeletionProtected DeletionIntent = "protected"
    DeletionPurge     DeletionIntent = "purge"
)

type ReferenceDisposition string

const (
    ReferenceBlocking       ReferenceDisposition = "blocking"
    ReferenceRetainPhysical ReferenceDisposition = "retain_physical"
    ReferenceIgnoreTerminal ReferenceDisposition = "ignore_terminal"
)

type Reference struct {
    Kind        string
    OwnerID     string
    OwnerTitle  string
    Ref         ResourceRef
    Disposition ReferenceDisposition
}

type DeletionPlan struct {
    Allowed  bool
    Blocking []Reference
    Retained []Reference
    Objects  []ResourceObjectRef
    Shared   []ResourceObjectRef
}

func PlanDeletion(intent DeletionIntent, resources []model.Resource, references []Reference, shared []ResourceObjectRef) (DeletionPlan, error)
```

- `ReferenceBlocking`：protected 删除拒绝；purge 按产品约定忽略，但扫描错误仍中止。
- `ReferenceRetainPhysical`：protected 删除拒绝；purge 删除业务包装记录但保留 Resource 行和物理对象。shortplay、ecommerce 归档轮次、drama、项目封面、声音样本、公告、反馈附件等业务引用使用此处置。这里的 purge 指素材库彻底删除；删除 shortplay/ecommerce 项目本身有各自的业务清理入口，不把 retain 解释为永不删除。
- `ReferenceIgnoreTerminal`：已结束任务的日志/结果等仅作历史记录，不阻止删除；是否忽略由引用源结合任务状态决定，不由调用方临时判断。
- 同一物理对象被多个 Resource 行共享时进入 `Shared`，不生成删除 job；这是现有 `ResourceStorageReferenceCount` 的扩展，必须同时覆盖原件和派生对象。
- `PlanDeletion` 是纯函数，不查库、不写库、不 import `repository`/`app`；事务外预检和事务内复查使用同一函数。

### 3.7 冻结错误 reason

以下 reason 只作为 S4 的域内原因，最终 HTTP 投影由 S1 的 `apierr` 负责：

| reason | 语义 |
| --- | --- |
| `reference_document_invalid` | 文档不是合法 JSON，也不是合法 scalar locator |
| `reference_field_invalid` | typed locator 字段非空但格式非法 |
| `reference_scan_failed` | 引用源查询/扫描失败；删除必须中止 |
| `resource_still_referenced` | protected 删除存在 blocking/retain 引用 |
| `deletion_plan_conflict` | 事务内引用集或资源集已变化 |
| `representation_unavailable` | 没有 ready 的 representation |
| `resource_object_invalid` | ready 派生对象缺少对象键/大小，或对象类型未知 |

## 4. 原子施工切片

### S4-1 合同冻结与 fail-closed 引用提取

**路径**：`backend/internal/assets/resource_ref.go`、`reference_roles.go`、`references.go` 及对应测试。

**改动**：

- 新增 `ResourceRef`、`ParseResourceRef`、`ResourceRefFromID`、`StorageKey`。
- 新增 `ReferenceRole`、`NormalizeReferenceRole`、`NormalizeReferenceRoleOrDefault`；未知角色报错。
- 新增 `ExtractDocumentReferences`/`ExtractDocumentReferenceIDs`；实现 3.3 的字段和 scalar 规则。
- 旧 `DocumentReferences`/`DocumentReferencedIDs` 只作为迁移期兼容 wrapper，标记 deprecated；新代码不得使用 bool 版本，删除路径不得调用它们。
- 添加表驱动测试：`first-frame`/`first_frame`/`FIRST_FRAME` 归一化、未知角色拒绝、损坏 JSON、裸 scalar、外部 URL、未知字段 canonical locator、typed 字段非法值。

**退出条件**：`assets` 单包测试通过；损坏文档不再返回空集合；新 API 的调用方不需要自己再解析 locator。

**回退**：纯代码回退，无 schema；回退时不能恢复 fail-open 行为作为长期路径。

### S4-2 引用源登记与 shortplay/ecommerce/legacy 覆盖

**路径**：`backend/internal/repository/resource_reference.go`、新增 `resource_reference_sources.go`、`resource_cleanup.go`、`canvas_media_versions.go`；`backend/internal/app/resource_delete.go`、`resource_deletion_worker.go` 只改为调用统一快照/计划。

**改动**：

- 在 `backend/internal/assets/lifecycle/reference_sources.go` 建立代码级 `ReferenceSourceSpec`：每个 source 声明 ID、Kind、Disposition 和展示名；引用真相仍在业务表/JSON，不新建影子引用表。
- 在 `backend/internal/repository/resource_reference_sources.go` 实现 typed 扫描函数，返回 `repository.ResourceReference` 行；repository 不 import `assets/lifecycle`，也不拥有 Disposition 策略。`app/resource_delete.go` 作为组合根把扫描函数和 source spec 组装成 registry，在 app 内转换为 `lifecycle.Reference` 后传给 `PlanDeletion`。
- 登记 shortplay：`shortplay_asset_images.resource_id`、`shortplay_asset_audios.resource_id`，Disposition 为 `retain_physical`。
- 登记 ecommerce：`ecommerce_projects.draft_json/plan_json`、`ecommerce_rounds.draft_json/plan_json`，Disposition 为 `retain_physical`；归档轮次必须进入 protected 阻止和 purge 保留。
- 登记 legacy `canvas_media_versions.resource_id`：所有带 ResourceID 的行都作为过渡引用；ready 行仍以节点 metadata 为主，legacy 行只作为 fail-closed 桥。
- `DeleteDetachedResources` 和 asset 删除事务内复查改为调用同一 registry + `ExtractDocumentReferences` + `PlanDeletion`；删除旧的 `strings.Contains` 二次检查。repository 事务方法接收 `recheck func(tx *gorm.DB) error`，不自行解释 JSON 或 disposition；app 组合根在闭包里完成扫描、计划和阻断判断。这样 repository 不 import `assets/lifecycle`。
- 为 registry 增加覆盖测试：shortplay/ecommerce/legacy 行能阻止删除；purge 时保留资源行；损坏 JSON 中止；未知 locator 字段仍能被 canonical locator 捕获。

**退出条件**：删除/孤儿清理的所有引用判断都经过同一 registry；shortplay/ecommerce/legacy 负例通过；事务内不再存在独立字符串匹配。

**回退**：schema 无变化；回退二进制即可。若 registry 出现误报，只能修正 source/字段规则，不能恢复“扫描失败视为无引用”。

### S4-3 派生对象、容量与按对象删除

**路径**：`backend/internal/model/models_project.go`、`backend/internal/repository/repository_storage_resources.go`、`backend/internal/app/resource_delete.go`、`resource_deletion_worker.go`、`video_transcode.go` 及测试。

**改动**：

- `Resource` 增加 `PlaybackSize`；`ThumbnailSize`/`ThumbnailStatus` 继续使用，缩略图对象键由 `assets.ThumbnailObjectKey` 统一派生，不新增持久字段。
- 在 `assets/lifecycle/objects.go` 新增 `PhysicalObjects(resource)`：返回原件、ready 播放副本、ready 缩略图；ready 但字段不完整时返回错误。
- `ResourceDeletionJob` 增加 `ObjectKind`、`ObjectRoot`、`Size`、`MimeType`；同一 Resource 可以有多个 job，每个物理对象一个 job。旧 job 回填 `object_kind=original`、`object_root=resources`。
- 删除计划按 `ResourceObjectRef` 生成 job；播放副本使用 `root=playback`，缩略图使用 `root=resources`；`app/resource_deletion_worker.go` 通过 S10 的 `ObjectDeleter` 端口删除，不再自己写 provider switch；对象 job 必须幂等，不再只删原始 `ObjectKey`。
- `UserStoredFileBytes` 改为物理对象并集：原件 + playback + thumbnail，按 provider/endpoint/bucket/objectKey/root 去重后取 MAX(size)，只统计 `status=ready` 的服务端对象；不统计浏览器本地对象。
- `video_transcode.go` 在播放副本 ready 时写 `PlaybackSize`。缩略图生产端不属于 S4；没有生产端时只登记/计量/删除已存在的对象，不伪造 ready，也不新增第二套对象键。
- 为存量播放副本增加有界 backfill：本地 `playback/` 文件 stat 后写 `PlaybackSize`；无法读取的文件记录 soft 债务，不阻塞启动。

**退出条件**：播放副本和缩略图都进入删除 job；容量测试覆盖重复物理对象、派生对象、pending/failed、缺失大小；删除后没有已知派生对象孤儿。

**回退**：字段和 job 字段均为 additive；旧二进制可读旧字段，但旧 worker 不认识多对象 job，回退前必须排空新 job 或保留新 worker 运行。

### S4-4 单一 representation resolver 与 readiness

**路径**：`backend/internal/assets/representation.go`、`backend/internal/app/asset_library.go`、`cloud_agent_character.go`、`project_character.go` 及测试。

**改动**：

- 实现 `ResolveRepresentation`/`ResolveCharacterImage`，固定顺序 `turnaround_sheet -> primary -> front`，统一 readiness/MIME 判定。
- `CharacterCardSummary` 增加 `ResolvedImage`；`CharacterRepresentationSummary` 增加 `readiness`/`unavailableReason`；`visualStatus` 由 resolver 结果派生。
- `characterCoverResourceID` 和 `cloudAgentCharacter.imageRepresentation` 改为消费 resolver；删除两处本地顺序和局部 ready/MIME 检查。
- `cloud_agent_character` 仍可在选中后读取 Resource 详情，但不得再自行重排 representation 或另写 readiness 规则。
- 前端 `canvas-character-reference-modal.tsx` 的本地顺序留给 S9b 删除；S4 只冻结 API 字段和测试，不改 `web/**`。

**退出条件**：素材库、Agent 角色读取和 API 返回使用同一选择结果；`turnaround_sheet` 不可用时能返回 `primary` 并在 `Skipped` 说明原因；全部不可用返回 `representation_unavailable`；顺序/readiness 测试覆盖。

**回退**：API 字段 additive；旧消费者可继续读 `representations`，但不能恢复新的本地顺序实现。

### S4-5 删除仲裁、事务复查与 durablejob fencing

**路径**：`backend/internal/assets/lifecycle/*.go`、`backend/internal/repository/resource_deletion.go`、`resource_offload.go`、`backend/internal/app/resource_deletion_worker.go`、`resource_offload_worker.go` 及测试。

**改动**：

- 在 `assets/lifecycle` 实现 `PlanDeletion`、引用处置和对象计划；`app` 只负责把用户意图、资源快照和引用快照传入。
- 删除事务：锁定候选 Resource → 用同一 registry 重新扫描 → `PlanDeletion` → 插入按对象拆分的 deletion jobs → 删除业务行/Resource 行；引用集变化返回 `deletion_plan_conflict`。
- 孤儿清理走同一计划；扫描失败时跳过该用户批次并记录，不把失败当“无引用”。
- 删除/补传 worker 接入 S3 `Claim`/`Renew`/`Finish`/`Retry`：资源表仍是 payload owner；S3 只提供 claim token/epoch、lease 续租和 terminal CAS。
- `SwitchResourceToObjectStorage`、`MarkLocalResourceMissing`、job 完成/重试必须带当前 claim token；旧 lease 的迟到 worker 不能切换资源或写终态。
- 上传完成但 lease 已失效时，按现有 cancel 路径清理未切换的目标对象，不把对象留成孤儿。

**退出条件**：双 claimant 只有一个成功；过期 lease 的 finish/switch 失败；引用集变化不会部分删除；`app` 中不再保留引用仲裁和对象拆分规则。

**回退**：保留现有 job 表和 payload；回退前先排空/停止新 worker，避免旧 worker 只处理 original job 而遗漏派生对象。

### S4-6 旧路径退场与守卫

**路径**：`backend/internal/assets/references.go`、`backend/internal/app/resource_delete.go`、`resource_deletion_worker.go`、`asset_library.go`、`cloud_agent_character.go`、`backend/internal/repository/resource_reference.go`、`canvas_media_versions.go`、相关测试；迁移文件由汇总阶段统一登记。

**改动**：

- 删除 fail-open 的 bool 引用 API 和所有 `strings.Contains` 引用判断。
- 删除 `app.normalizeReferenceRole` 的本地副本；canvas/workbench/protocol 的消费者迁移由对应 owner 在同一批次或紧邻批次完成。
- 删除 `characterCoverResourceID`、`cloudAgentCharacter.imageRepresentation` 和前端本地顺序的重复实现；前端由 S9b 删除。
- 对 legacy `CanvasMediaVersion` 做一次对账：ready 行必须能在节点 metadata 找到等价版本；不能对账的行保留在 legacy 桥并阻止删除。只有表内带 ResourceID 的行清零或明确归档后，才移除 legacy 扫描和运行时模型引用；不直接 drop 表，先备份/改名。
- 增加 repository 覆盖测试：所有已知 `*ResourceID` 直连字段都在 registry 中登记；新增字段未登记时测试失败。架构守卫的最终规则由汇总阶段加入 `internal/architecture`，S4 提供 fixture 和 source 清单。

**退出条件**：仓库内没有 fail-open 引用调用；没有第二套角色顺序；legacy 表不再被运行时静默读取；删除/容量/representation 的旧路径有明确删除记录。

**回退**：legacy 表先改名/备份再移除；任何 schema 删除都必须可恢复。回退不能恢复“扫描失败视为无引用”。

## 5. 消费者迁移顺序与旧路径删除

| 顺序 | 消费者 | 旧路径 | 目标 | 删除条件 |
| --- | --- | --- | --- | --- |
| 1 | 资源删除/孤儿清理 | `resourceCleanupDocuments` 字符串包含、`OtherAssetResourceReferences` 窄快照 | registry + `ExtractDocumentReferences` + `PlanDeletion` | 所有删除入口走同一事务计划；负例通过 |
| 2 | 素材库/Agent 角色读取 | `characterCoverResourceID`、`imageRepresentation` 本地顺序 | `ResolveCharacterImage` + `ResolvedImage` | API 字段上线；两个后端消费者切换完成 |
| 3 | canvas/workbench/protocol 角色入口 | `app.normalizeReferenceRole`、各入口本地 switch | `assets.NormalizeReferenceRole` + `app/creation_platform_references.go` 边界适配 | 各入口只做 wire 别名转换；未知角色拒绝测试通过；workbench/protocol 的 wire 拼写不强行改 |
| 4 | shortplay/ecommerce 引用 | 不在固定清单、归档 JSON 未扫描 | registry source + `retain_physical` | protected/purge 负例通过；无业务写入改动 |
| 5 | 旧媒体版本 | 只读 metadata、legacy 表沉默 | legacy 扫描桥 + 对账 | legacy 带 ResourceID 行清零/归档；桥删除 |
| 6 | 播放副本/缩略图 | 只删原始 `ObjectKey`、容量只算 `resources.size` | `ResourceObjectRef` + 按对象 job + 容量并集 | 派生对象删除/容量测试通过；存量 backfill 完成 |
| 7 | 前端资源展示 | 弹窗本地 `turnaround_sheet -> primary -> front` | S9b 消费 `resolvedImage`/readiness | S9b 删除本地顺序；S4 不改前端 |
| 8 | storage 删除分派 | `app` 内 provider switch | S10 的 `ObjectDeleter` 端口 | S10 端口可用；S4 不再新增 provider 分支 |

旧路径删除原则：

- 先迁移消费者，再删除导出；不能为了兼容长期保留两套删除规则。
- 旧 API 只允许作为未导出 wrapper 或带删除阶段的迁移 bridge；新消费者不得依赖。
- 前端重复顺序在 S9b 删除前可以暂时存在，但后端必须已经返回 canonical `resolvedImage`；不能以“前端还没改”为由保留第二套后端顺序。

## 6. 门禁与窄检查

### 6.1 硬门禁

- 损坏/未知引用文档不得被当成“无引用”；任何扫描错误都中止删除。
- protected 删除存在 blocking/retain 引用时不得删除 Resource 行或物理对象。
- shortplay/ecommerce 归档/drama 等业务引用在 purge 时保留 Resource 行和对象，不产生断链。
- legacy `CanvasMediaVersion` 带 ResourceID 的行不得被删除路径漏掉。
- ready 播放副本/缩略图必须有完整对象事实；删除 job 必须覆盖所有已知物理对象。
- 容量按物理对象去重，派生对象计入，pending/failed/浏览器本地对象不计入。
- `turnaround_sheet -> primary -> front` 只允许一个 resolver；不可用不得回退到任意 representation。
- `first-frame`/`first_frame` 归一化结果一致；未知角色拒绝。
- 删除/补传 worker 的迟到 claim 不能 finish、不能 switch、不能写终态。
- 资源表和 job payload 不进入 `durablejob`；`durablejob` 只拥有 claim/lease/CAS。

### 6.2 软门禁

- 缩略图生产端仍未落地时，`thumbnail` readiness 只能是 `missing`/`not_generated`；不得伪造 ready 或把原件冒充缩略图。
- 存量播放副本大小 backfill 未完成时，容量允许暂时低估，但必须有可观测债务和 backfill 进度；新写入不得继续缺失。
- legacy 媒体版本对账可能因真实库残留而延后；延后期间 legacy 扫描桥必须保留，不能删除。
- S9b 未迁移前，前端可能仍有本地顺序；后端 API 合同和测试必须先完成。

### 6.3 后续窄检查命令（规划阶段不执行）

```powershell
cd backend
go test ./internal/assets/... -count=1
go test ./internal/repository -run 'Resource|Reference|Cleanup|Deletion|Offload|MediaVersion|Storage' -count=1
go test ./internal/app -run 'Resource|Asset|Character|Deletion|Offload|MediaVersion' -count=1
go test ./internal/architecture -count=1
```

如果本面同时迁移了角色入口，再补：

```powershell
cd backend
go test ./internal/canvas/contract ./internal/workbench ./internal/protocol -count=1
```

如果新增迁移，再补：

```powershell
cd backend
go test ./internal/database -run 'Migration|MediaVersion|Resource' -count=1
```

全量 `go test ./...`、前端构建和跨包 sweep 属于汇总阶段，不由 S4 在切片内主动扩大。

## 7. 交接点与冲突规避

| 面/轨道 | 交接内容 | S4 边界 |
| --- | --- | --- |
| S3 durablejob | claim token/epoch、Renew、Finish/Retry CAS 接口 | 只消费；资源 job 表和 payload 留在 repository |
| S10 storage 删除分派 | `ResourceObjectRef` + `ObjectDeleter` 端口 | S4 产出对象清单；不新写 provider switch |
| S9b 前端展示 | `ResolvedImage`、readiness、`fallbackReason` | 不改 `web/**`；S9b 删除本地顺序 |
| S6 Agent 运行时 | 角色读取消费 resolver；不新增 Agent 权限/Profile 规则 | 不改 Agent 调度、审批、工具元数据 |
| S1 API 错误 | 3.7 reason 的 HTTP 投影 | S4 不新造 envelope；使用统一错误合同 |
| S2 关联/审计 | 删除计划、物理对象删除审计 | S4 只发事件；不改 logging/redaction 实现 |
| S5 配置/策略 | 容量策略仍读现有 runtime policy | 不新增 env/feature 开关；不绕过 policy |
| task 控制面 | task/task log/result 只作为引用源 | 不改任务状态机、ExecutionLease、结果路由 |
| 媒体本地优先 | 只统计服务端对象；浏览器本地对象不在 S4 容量内 | 不实现上传/摄取/缓存 |
| 迁移编号 | 新增表/字段/回填的迁移函数 | 编号和顺序由汇总阶段统一分配；不复用上游已用号（原文「v75+」为当日边界；2026-12-11 实测 fork Agent 运行时到 v78、上游到 v77） |

汇总阶段责任：

- 统一登记迁移编号和 schema 文档；
- 执行全量后端测试、迁移回放、容量对比和真实删除/补传 smoke；
- 更新 `docs/content/docs/backend/backend-database.mdx`、资源/删除相关专题和待验收记录；
- 检查 S9b/S10 是否完成旧路径删除，避免 S4 文档已退场而代码仍保留双路径。

## 8. 完成定义

S4 完成不是“新增了 resolver 或扫描函数”，而是：

1. canonical `ResourceRef`/`ReferenceRole` 被真实消费者使用，未知角色和损坏引用 fail closed；
2. shortplay、ecommerce 归档轮次和 legacy 媒体版本不再沉默漏扫；
3. 原件、播放副本、缩略图都进入删除 job 和容量计量，已知对象无永久孤儿；
4. 角色图片选择只有一个 resolver，所有后端消费者和 API 使用同一 readiness 结果；
5. 删除/补传 worker 的 claim fencing 由 S3 提供，资源表没有搬进 `durablejob`；
6. 旧 fail-open、字符串匹配、重复角色顺序和窄快照路径有明确删除记录，未删除项有 owner、债务和退出条件。
