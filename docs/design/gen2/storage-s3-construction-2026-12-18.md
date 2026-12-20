# Storage S3 兼容施工：对齐清单与共享契约（2026-12-18）

> 依据：调研报告 `bashart-storage-s3-minio-evaluation.md`（条件推荐 → 路线 A：纯适配器替换）。
> 硬边界：不新建 `capability/storage`（存储能力包仍是 `backend/capability/assets`）；存储不放 `foundation/`；供应商驱动只放 `backend/cmd/server/infra/`；`cmd/` 只 import `assembly/`、`foundation/`、`migrations/`、自身，不 import `capability/assets`；共享接线（`cmd/server/main.go`、`assembly/**`）只由集成者修改；不写 legacy/兼容层；不改 `capability/mail`。

## 1. 裁决摘要

| 项 | 裁决 |
| --- | --- |
| 路线 | 路线 A：`Objects` 走 S3 兼容端点（`cmd/server/infra/s3.go`），`Local` 继续由本地 FS 适配器（`localfs.go`）承担本地暂存盘/offload 回退；能力包合同只做必要的窄端口扩面（见 §3），不变量子包规则不动 |
| SDK（二选一） | `github.com/minio/minio-go/v7 v7.4.1`（Apache-2.0）。不引入 `aws-sdk-go-v2`；不自托管 MinIO server（AGPLv3 + 社区版 EOL） |
| 凭证 | 只走环境变量（`BASHART_STORAGE_S3_ACCESS_KEY_ID` / `BASHART_STORAGE_S3_SECRET_ACCESS_KEY`），不入 policysettings DB、不入仓库 |
| 桶/端点/CDN（URL 签发） | 仍由 `policysettings` 的 `storage.setting.<id>` / `storage.system`（`{bucket, endpoint, cdn_base_url}`，已有严格校验）提供；驱动自身的 endpoint/bucket 由 `BASHART_STORAGE_S3_*` 提供，二者由运维保持一致（登记债务） |
| 本地暂存/回退 | 保留：`Local` 端口（`FreeBytes/Read/ReadHead/Remove`）继续由 `LocalStore` 实现，`FreeBytes` 无 S3 对应物，不写空实现 |
| 轮询/事务/迁移 | 不碰迁移；无新表；不引入轮询 |

### 1.1 依赖准入四问（minio-go v7.4.1）

- **谁消费**：`capability/assets` 的对象 IO，经 `cmd/server/infra/s3.go` 适配器；基础设施级，不携带业务私有语义。
- **为什么不能手写**：S3 SigV4 签名、分段上传/合并、Range/错误分类、重试与重定向是非平凡协议栈。
- **谁维护**：MinIO 社区活跃维护，v7.4.1（最新 release），Apache-2.0（仅 SDK；非 AGPL 的 server）。
- **静态成本**：`go.mod` 新增直接依赖 1 个 + 间接模块约 15 个（`klauspost/compress`、`klauspost/crc32`、`minio/crc64nvme`、`minio/md5-simd`、`tinylib/msgp`、`philhofer/fwd`、`zeebo/xxh3`、`rs/xid`、`cespare/xxhash/v2`、`gopkg.in/ini.v1`、`go.yaml.in/yaml/v3`、`golang.org/x/net` 等）。后端无首屏约束；体积/构建时间增量在集成收尾时记录。仅引此一个 S3 SDK。

## 2. 对齐清单（老项目只读参考 → 新仓库现状 → 缺口与验收点）

| 能力 | 老项目参考（只读） | 新仓库现状 | 本轮缺口 / 验收点 |
| --- | --- | --- | --- |
| 对象存储驱动 | `internal/storage/objects.go` + `s3.go`（aws-sdk-go v1 SigV4、Put/Get R ange/Delete/连接测试，多供应商） | 仅 `cmd/server/infra/localfs.go`（210 行，实现 `Objects`/`Local`） | **Lane 2**：`s3.go` S3Store 实现 `Put/Delete/Join/Read/ReadHead`；`Join` 用流式拼接（Get 各 part → 自动 multipart Put），不依赖 MinIO 专有 ComposeObject；`ReadHead` 强制 `LimitReader` 守界；Delete 幂等；错误分类包装；`FreeBytes` 无 S3 对应物（文档说明，留 `LocalStore`） |
| 配置映射/工厂 | `storage/settings.go`、`settings_key.go`、bootstrap `storage_runtime.go`（provider/endpoint/accessKey/secret 等进设置） | `config.go` 无存储块；`main.go` 直接读 `BASHART_STORAGE_LOCAL_ROOT` / `BASHART_STORAGE_FREE_BUDGET_BYTES` | **Lane 2**：`StorageConfig`/`S3Config` + `LoadConfig` 解析 `BASHART_STORAGE_DRIVER=local\|s3` 与 `BASHART_STORAGE_S3_*`；部分配置即报错；`NewStorage(...)` 工厂返回 `{Objects, Local}`；单测 |
| 签名 / Range / Head | `objects.go` GetOSSObjectRange / SignedOSSObjectURL / 连接测试（Put+Range读+删） | `access` 已是应用层 AES-256-GCM 密封描述符（`endpoint/bucket/key?d=token`），非 S3 presigned；probe 走 `Local.ReadHead` | **Lane 3**：`api.Objects` 扩 `Read/ReadHead`，probe 改读 `Objects`（远端对象也能有界探测）；avatar 读改 `Objects.Read`（集成者改 `slice1.go`）。连接测试端点：后端暂无 → 前端保持禁用 + 登记债务 |
| 存储设置校验 | 老项目设置校验（provider/凭证/完整性） | `policysettings` 已有 `storage.setting.<id>` / `storage.system` 家族 + `validateStorage` 严格 JSON（`{bucket, endpoint?, cdn_base_url?}`，未知字段拒绝） | **无需后端改动**；前端表单字段改对齐 `{bucket, endpoint, cdn_base_url}`，去掉 accessKey/secretKey/region/provider（凭证走 env） |
| 后台存储资源管理 | `assets/adminstorage`（read/facts/ports/delete）+ `handler/admin_storage.go`（stats / resources 分页 / file / delete） | `assets` 仅 `/assets/admin/{quota,grants,deletions/retry,offload/drain,probe/backfill}`；无资源列表/统计/删除；前端 `AdminPorts.listStorageResources` 返回空页 | **Lane 3**：新增 admin 3 个端点（§4）+ `api.AdminResources` 契约 + store 查询 + 测试；**Lane 4**：前端 `capabilities/assets` 管理面端口 + `features/admin` 资源列表接真实端点、去掉对应 disabled/unavailable 占位 |
| 前端后台存储表单 | 老 admin storage 表单/探测 | `features/admin` storage 配置项 `disabled: true`、`AdminPage` 未注入真实端口、无 `capabilities/policysettings` | **Lane 4**：新建 `web/src/capabilities/policysettings`（GET/PUT `/admin/settings`）；`app/adapters` 注入真实 `AdminPorts`（storage 表单读/写 + 资源列表）；表单 `save` 可用、`probe` 保持禁用并记债务 |

## 3. 共享契约（前后端与各 lane 按此逐字对齐）

### 3.1 `backend/capability/assets/api/deps.go` — `Objects` 扩面（Lane 3 改，Lane 2 实现）

```go
type Objects interface {
    Put(ctx context.Context, key string, data []byte) error
    Delete(ctx context.Context, key string) error
    Join(ctx context.Context, destKey string, partKeys []string) error
    // Read / ReadHead read object bytes from whichever backend owns final
    // objects (local volume or remote S3). ReadHead returns at most limit
    // leading bytes (Range GET + client-side LimitReader; limit must be > 0).
    Read(ctx context.Context, key string) ([]byte, error)
    ReadHead(ctx context.Context, key string, limit int64) ([]byte, error)
}
```

`Local` 不变（`FreeBytes/Read/ReadHead/Remove`，仅本地暂存盘路径）。`LocalStore` 已具备 `Read/ReadHead`，无需改动。

### 3.2 `backend/capability/assets/api/contract.go` — 管理面契约（Lane 3 新增）

```go
type AdminResources interface {
    ListResources(ctx context.Context, filter AdminResourceFilter) (AdminResourcePage, error)
    StorageStats(ctx context.Context) (AdminStorageStats, error)
    DeleteResourcesAsAdmin(ctx context.Context, resourceIDs []string) (DeleteResult, error)
}
type AdminResourceFilter struct {
    UserID   string
    Keyword  string // matches resource id or object key substring
    Kind     string
    Location string // "local" | "object_storage" | ""
    Page     int    // default 1
    PageSize int    // default 20, clamp 1..100
}
type AdminResourcePage struct {
    Items    []Resource
    Total    int64
    Page     int
    PageSize int
}
type AdminStorageStats struct {
    TotalResources   int64
    TotalStoredBytes int64
    ByKind           []AdminResourceStat // Key = kind
    ByLocation       []AdminResourceStat // Key = storage_location
    PendingOffload   int64               // offload outbox pending+failed rows
    FailedDeletion   int64               // deletion outbox failed rows
}
type AdminResourceStat struct {
    Key         string
    Resources   int64
    StoredBytes int64
}
```

### 3.3 Admin HTTP 端点（Lane 3 实现，Lane 4 消费；沿用 `/assets/admin/` 挂载与现有 admin 鉴权）

| 方法/路径 | 请求 | 响应 200 |
| --- | --- | --- |
| `GET /assets/admin/resources` | query：`user_id`、`keyword`、`kind`、`location`、`page`（默认 1）、`page_size`（默认 20，1..100） | `{"items":[Resource...],"total":N,"page":N,"page_size":N}`（`Resource` 沿用 Go 字段名 PascalCase：`ID/UserID/Kind/ObjectKey/StoredBytes/IngestMode/StorageLocation/CreatedAt/...`） |
| `GET /assets/admin/resources/stats` | — | `{"stats":{"TotalResources":N,"TotalStoredBytes":N,"ByKind":[{"Key":"image","Resources":N,"StoredBytes":N}],"ByLocation":[{"Key":"local","Resources":N,"StoredBytes":N}],"PendingOffload":N,"FailedDeletion":N}}` |
| `POST /assets/admin/resources/delete` | body `{"resource_ids":["r1","r2"]}` | `{"result":{"Deleted":[...],"Failed":[...],"Referenced":[...]}}`；按 ID 跨用户解析资源并走既有删除仲裁（被引用跳过归 `Referenced`，不存在/失败归 `Failed`）；空列表 400 `assets.invalid_input` |

### 3.4 Infra 配置与工厂（Lane 2，main.go 由集成者接线）

- `BASHART_STORAGE_DRIVER`：空/`local`（默认）或 `s3`；其他值启动报错。
- `BASHART_STORAGE_S3_ENDPOINT`（必填，`host[:port]` 或带 scheme；带 `http://` 时 `Secure=false`）、`BASHART_STORAGE_S3_BUCKET`（必填）、`BASHART_STORAGE_S3_ACCESS_KEY_ID`（必填）、`BASHART_STORAGE_S3_SECRET_ACCESS_KEY`（必填）、`BASHART_STORAGE_S3_REGION`（可选，默认 `us-east-1`）、`BASHART_STORAGE_S3_SECURE`（可选 bool，默认 true）、`BASHART_STORAGE_S3_PATH_STYLE`（可选 bool，默认 true → `minio.BucketLookupPath`；false → `minio.BucketLookupAuto`）。
- `driver=local` 时若出现任一 `BASHART_STORAGE_S3_*` → 配置错误；`driver=s3` 时缺必填 → 配置错误（fail-closed）。
- 工厂：`type ObjectStore interface{ Put/Delete/Join/Read/ReadHead }`、`type Storage struct{ Objects ObjectStore; Local *LocalStore }`、`func NewStorage(cfg StorageConfig, localRoot string, freeBudgetBytes int64) (*Storage, error)`；`local` → 同一 `*LocalStore`；`s3` → `*S3Store` + `*LocalStore`。

## 4. 写域划分（互不重叠）

| Lane | 写域 | 不碰 |
| --- | --- | --- |
| 1（本文档） | `docs/design/gen2/storage-s3-construction-2026-12-18.md` | 全部代码 |
| 2 infra S3 | `backend/cmd/server/infra/s3.go`、`s3_test.go`、`config.go`、`config_test.go`（可新增 `storage.go`/`storage_test.go`） | `localfs.go`、`main.go`、`assembly/**`、`capability/**`、`go.mod/go.sum` |
| 3 capability/assets | `backend/capability/assets/**` | `assembly/**`、`main.go`、其它 capability、`go.mod/go.sum` |
| 4 前端/设置 | `web/src/capabilities/assets/**`、`web/src/capabilities/policysettings/**`（新）、`web/src/features/admin/**`、`web/src/app/adapters/**`、`web/src/app/routes/route-modules.ts`、`web/src/features/admin/messages/*` | `web/scripts/**`、`backend/**`、`go.mod` |
| 5 集成（集成者） | `backend/cmd/server/main.go`、`backend/assembly/**`、`go.mod/go.sum`、文档 | 各自 lane 文件（反馈由对应 lane 修） |

## 5. 验收点

- Lane 2：`go build ./cmd/server/infra` + `go test ./cmd/server/infra`；`NewStorage` 两种 driver + 配置校验 + S3Store 五方法测试（含伪造端点忽略 Range 时的有界读、Join 顺序/清理、Delete 幂等）。
- Lane 3：`go test ./capability/assets/...` + `go run ./scripts/arch --scope capability/assets` 无新增 finding；两方言 SQL（SQLite 实库 + `pg_live` tagged 测试按既有约定）；`api/` 种类与端口约束不破坏。
- Lane 4：`bun run typecheck`、`bun test src/capabilities src/features/admin`、`node scripts/guard.mjs`、`bun run i18n:check`。
- Lane 5：`go build ./...`、受测 `go test`（assets/assembly/cmd server/infra）、`go run ./scripts/arch --quiet`（既有 2 条无关 finding 以外零新增）；汇报改动文件 / 测试结果 / 遗留债务 / 未验证项。

## 6. 已登记债务（本轮不做）

- S3 连接测试端点（前端 `probe` 按钮保持 `disabled`）。
- `Join` 未升级为真实 S3 multipart 会话（路线 B）；不依赖 MinIO 专有 `ComposeObject`，大文件流式拼接受本地内存/带宽影响。
- `storage.setting.*`（URL 签发）与 `BASHART_STORAGE_S3_BUCKET/ENDPOINT`（驱动）两份配置由运维保持一致，未做启动期交叉校验。
- 对象写入仍为 `[]byte` 整包（能力包端口形状不变），大对象远端带宽/内存未优化。
- 前端 admin 其余配置对象仍为 unavailable 回退（本轮只接通 storage 表单与资源列表）。