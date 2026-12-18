# storage S3 兼容施工：遗留债务登记（2026-12-18）

> 定位：登记本轮 storage 施工（路线 A：`Objects` 加 S3 兼容驱动、`Local` 保留本地暂存盘）落地的遗留债务与未验证项，供后续迭代逐条退出。
> 范围：**只登记 / 跟踪**，不改任何能力包不变量、不改 `docs/design/gen2/` 既有定稿；合同与裁决见 `docs/design/gen2/storage-s3-construction-2026-12-18.md`。
> 依据：`docs/design/gen2/storage-s3-construction-2026-12-18.md`；代码证据以当前仓库为准。
> 归属口径：**infra**＝`backend/cmd/server/infra/**`（供应商驱动/配置/工厂）；**assets**＝`backend/capability/assets/**`；**assembly**＝`backend/cmd/server/main.go` 与 `backend/assembly/**`；**web**＝`web/src/**`；**运维/合同**＝跨端或需先裁决的口径。

---

## 1. 本轮交付基线（先看事实）

| 项 | 现状 | 证据 |
| --- | --- | --- |
| SDK | 只引入 `github.com/minio/minio-go/v7 v7.4.1`（Apache-2.0）；未同时引 `aws-sdk-go-v2`，不自托管 MinIO server | `backend/go.mod`；`docs/design/gen2/storage-s3-construction-2026-12-18.md §1.1` |
| 供应商驱动 | `S3Store` 实现 `Put/Delete/Join/Read/ReadHead`；`FreeBytes` 无 S3 对应物，由 `LocalStore` 承担本地暂存 | `backend/cmd/server/infra/s3.go:33,65,82,100,153,176`；`storage.go` |
| 能力包端口 | `api.Objects` 扩 `Read/ReadHead`；新增 `AdminResources` 契约与三个 admin 端点；`Local` 语义不变 | `backend/capability/assets/api/deps.go`、`api/contract.go`、`surface/http/handler.go:210-215` |
| 装配 | `main.go` 用 `infra.NewStorage(cfg.Storage, …)` 按 `BASHART_STORAGE_DRIVER` 选 local/s3；`wireAssets` 注入 `Admin: module` | `backend/cmd/server/main.go`、`backend/assembly/slice1.go` |
| 前端 | 新建 `capabilities/policysettings`；`capabilities/assets` 增 `AssetAdminPort`；admin storage 表单 save 与 resources 列表接真实端口 | `web/src/capabilities/policysettings/`、`web/src/capabilities/assets/`、`web/src/features/admin/model/configs/registry.ts:573-578` |

---

## 2. 债务台账

| ID | 债务项 | 现状 / 证据 | 影响 | 退出条件 / 验收方式 | 归属 |
| --- | --- | --- | --- | --- | --- |
| **S-01** | 真实 S3 端点未联调；S3 连接测试端点未实现，前端 probe 保持禁用 | `S3Store` 仅在 `cmd/server/infra/s3_test.go` 的内存假 S3 HTTP 端点上验证（`httptest`，不校验 SigV4，`s3_test.go:108-110` 注释明确忽略签名）；无 `/assets/admin/storage/test` 类端点；`registry.ts:577-578` probe `disabled: true` | 真实 provider（AWS S3 / MinIO / R2 / OSS 等）的鉴权、路径风格、regions、错误码、限流/重试未经验证；后台无法一键验证配置连通性 | 选定目标 provider（≥1 个真实 S3 兼容端点）→ 用 `BASHART_STORAGE_DRIVER=s3` 跑通 Put/Read/ReadHead/Delete/Join + probe 有界读夹具（真端点或 CI 容器）→ 新增后端连接测试端点（PUT→Range GET→DELETE 自检，凭证不入库）→ 前端移除 probe 的 `disabled` 并补 adapter/UI 测试 | infra + assets + web |
| **S-02** | `Join` 未升级为真实 S3 multipart 会话 | `s3.go:100-149`：按 `StatObject` 求总长后顺序流式 Get 各 part → 单次 `PutObject`（由 minio-go 自行分段上传），不依赖 MinIO 专有 `ComposeObject`；总长未知/超大对象未做分片上限与断点续传设计 | 大文件拼接依赖本地带宽与单次上传超时窗口；分区/分段策略对超大对象（>5 GiB 或多段失败重试）未优化；未利用 provider 服务端 copy 降低出流量 | 按实际大对象占比裁决路线 B（`CreateMultipartUpload` + `UploadPartCopy` 或等价服务端拼接）→ 在 `s3.go` 新增实现并保留现有流式路径作为兼容回退 → 增测：多段/超阈值对象、单 part 失败中止与清理、context 取消 | infra（需先裁决） |
| **S-03** | `storage.setting.*` / `storage.system`（URL 签发面）与驱动 env（`BASHART_STORAGE_S3_BUCKET/ENDPOINT`）两份配置缺少启动期交叉校验 | `storage-s3-construction-2026-12-18.md §1/§3.4`：桶/端点/CDN 仍在 policysettings（`validateStorage` 形状 `{bucket, endpoint, cdn_base_url}`），驱动端点/桶/凭证由 `BASHART_STORAGE_S3_*` 提供；`main.go` 启动时未比对二者 | 两份配置漂移时：对象写入 S3 桶 A，而 `access` 签发的 URL 指向桶 B / 端点 B，表现为下载 404 / 签名后地址不可达，且启动不报错 | 裁决配置真源（建议：驱动可直接消费 policysettings 的 `storage.system.endpoint/bucket`，env 只留凭证）→ 若保持双源，则在 `main.go` 启动/健康检查做只读比对，不一致 fail-fast 或显式告警 → 增集成测试（mock 两源一致/不一致分支）→ 文档更新 | assembly + 运维/合同 |
| **S-04** | PG 实库未跑（admin 新 SQL 仅 SQLite 验证） | `capability/assets/store/admin_resources_sqlite_test.go` 在真实 SQLite + 迁移库验证过滤/分页/排序/统计；`store/pg_live_assets_test.go` 为 `//go:build pg_live`，本环境无 PG 实例未执行（`pg_live_assets_test.go:1,46`） | PG 方言路径（`rebind` 占位、`LIKE` 大小写行为、group by 空值排序、`COALESCE`/聚合类型）未在活 PG 上复核，存在上线后 SQL 报错风险 | 起一个真实 PG（本地/CI）→ `go test -tags pg_live ./capability/assets/store/...` 全绿，覆盖 `ListResourcesAdmin` 全部筛选/分页边界、`AdminStorageStats` 空表与有数据、`ResourceByID` 缺失路径 → 结果写入 PR/验收记录 | assets（需 PG 环境） |
| **S-05** | 前端未与真实后端联调；admin 资源列表批量删除 UI 保持禁用 | 前端单测全用注入 fetch/假适配（`bun test src/capabilities src/features/admin` 89 pass）；`registry.ts` resources 项删除动作 `disabled: true`（注释：列表无勾选/行选择机制；端口 `deleteStorageResources` 与后端仲裁已接） | 真实请求的信封/鉴权（admin 会话）/错误分类仅在单测假数据下验证；后台无法从 UI 批量删除存储资源，只能走 API | 后端 + 前端同起（`admin` 会话 + `BASHART_STORAGE_DRIVER=s3`）→ 手测/窄集成测试覆盖：storage 表单读/写/冲突 revision、资源列表筛选分页、删除仲裁（Deleted/Failed/Referenced）；实现列表勾选/单行选择 UI 后移除 delete 的 `disabled` 并接 `deleteStorageResources` 真实反馈 → 补相应前端测试 | web（+ 后端联调环境） |
| **S-06** | 对象写入仍是 `[]byte` 整包端口形状（大对象内存/带宽未优化） | `api.Objects.Put(ctx, key, data []byte)` 与 `S3Store.Put` 仍整包入内存（`s3.go:65`）；`Read` 返回 `[]byte`；`Join` 虽流式但 Put/Read 单对象受内存约束 | 大视频/大素材（数百 MB～GB 级）远端写入/读取会放大内存占用与 GC 压力；本地模式无感，S3 模式下可能 OOM 或超时 | 若真实业务出现大对象：扩端口为流式（`io.Reader` + size / `io.WriterTo` 或分片 API），或把大于阈值对象改走预签名直传（不经应用内存）→ 同步 `LocalStore` 与 `S3Store`、probe 有界读不变 → 增 100MB+ 级内存占用基准测试 | assets + infra（需先裁决） |
| **S-07** | 其余 storage 相关未验证项：真实 provider 差异与故障路径未覆盖（重试/超时/5xx/慢端点/Context 取消）；`S3Store` 假端点不校验 SigV4 与权限策略 | `s3_test.go` 仅以内存假端点断言方法语义（Put/Delete/Join/Read/ReadHead、有界读、错误 `errors.Is(ErrObjectStorage)`）；`minio-go` 自带重试未做可控注入测试；`NewS3Store` 不做网络连通性检查（首次 IO 才暴露） | 端点上 5xx/超时/权限拒绝时的失败分类、重试次数、等待时间与可观测性未验证；桶不存在/凭证错误的用户可读提示未打磨；误配置可能延迟到首个用户请求才暴露 | 在 S-01 的真实端点/容器环境中补故障注入测试（错误凭证、缺桶、500、超时、取消）并核对 `ErrObjectStorage` 包装与日志可观测性；对启动期连通性探测做取舍裁决并落文档 | infra |
| **S-08** | 其它 admin 配置对象与浏览器端到端未接通/未验证 | `web/src/features/admin/model/configs/registry.ts` 中除 storage/resources 外多数配置仍 `disabled: true`（本轮只接 storage 表单与资源列表，`unavailable-ports.ts` 保留回退，不造假成功回执）；前端未跑浏览器端到端（项目本身不做 E2E，见 AGENTS §1）；`storage` 表单后端 `PUT /admin/settings/{key}` 的 revision 冲突分支仅在 adapter 单测覆盖 | 后台其它配置自助管理仍不可用；真实组件渲染（表单草稿回填、保存后 Notice、列表空态/错误态）未在真实浏览器路径验证 | 后续逐配置对象接通时按同一端口模式补 adapter + 测试并移除 `disabled`；对 storage 表单/资源列表在真实前端构建 + 后端联调下走查（成功保存、revision 冲突、空列表、403/500），结果登记到验收记录 | web |

---

## 3. 有意不做（不是债，避免误登记）

- **不建 `capability/storage`、不把存储放入 `foundation/`**：存储能力包仍是 `backend/capability/assets`，供应商驱动留在 `backend/cmd/server/infra/`（与 `localfs.go` 同层）；见 `storage-s3-construction-2026-12-18.md §1`。
- **不自托管 MinIO server**：社区版 AGPLv3 已 EOL，安全修复走商业 AIStor；仅选 `minio-go` SDK 对接任意 S3 兼容端点。
- **不同时引两套 S3 SDK、不写 `aws-sdk-go-v2` 兼容分支**：遵守依赖准入四问，禁止 legacy/兼容层。
- **不为 `FreeBytes` 写 S3 空 stub**：本地暂存与 offload 回退保留在 `LocalStore`。
- **不在本轮改迁移/加表**：无新表、无 schema 变更。

---

## 4. 证据索引

- 施工契约与裁决：`docs/design/gen2/storage-s3-construction-2026-12-18.md`
- 供应商驱动：`backend/cmd/server/infra/s3.go`、`storage.go`、`config.go`、`s3_test.go`、`config_storage_test.go`
- 能力包：`backend/capability/assets/api/{deps.go,contract.go}`、`module.go`、`probe/probe.go`、`store/store.go`、`store/sql.go`、`store/admin_resources_sqlite_test.go`、`store/pg_live_assets_test.go`、`surface/http/handler.go`、`surface/http/handler_admin_test.go`
- 装配：`backend/cmd/server/main.go`、`backend/assembly/slice1.go`、`backend/assembly/avatar_wiring_test.go`
- 前端：`web/src/capabilities/policysettings/`、`web/src/capabilities/assets/{contracts.ts,ports.ts,adapter.ts,adapter.test.ts}`、`web/src/features/admin/**`、`web/src/app/adapters/{policysettings-runtime.ts,admin-capability-ports.ts}`、`web/src/app/routes/route-modules.ts`