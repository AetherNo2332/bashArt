# storage lane 实现报告（01-storage-oss）

- **基线**：`742cee216`（主仓分支 `feat/canvas-greenfield-capability-wiring` 由集成者统一合并，本 lane 未触碰主 worktree 或其他 lane）
- **分支**：`feat/admin-storage`（独立 worktree `F:\Trae projects\bashArt-greenfield-wt-storage`）
- **对应侦察报告**：`docs/build/recon/2026-12-19-admin-settings-gap/01-storage-oss.md`
- **施工契约 / 存量债务**：`docs/design/gen2/storage-s3-construction-2026-12-18.md`、`docs/build/storage-s3-debt-ledger-2026-12-18.md`
- **性质**：本轮只落报告 01 划归本域的 P0 项；不新建 `capability/storage`，驱动留在 `backend/cmd/server/infra/`（与既有裁决一致）。

---

## 1. 状态总览

| 项 | 状态 | 说明 |
| --- | --- | --- |
| 后端连接自检端点 | ✅ 本轮完成 | `POST /assets/admin/storage/test`，驱动能力经 infra local/s3 扩展并装配注入 |
| 后端 admin 资源预览 | ✅ 本轮完成 | `GET /assets/admin/resources/{id}/file`（跨用户取资源 + 字节，octet-stream、inline） |
| S-03 env↔policysettings 双源一致性校验 | ✅ 本轮完成 | 启动期装配后只读比对；不一致 fail-closed（`infra.ErrInvalidConfig`）；缺持久化行以 env 为源，不算冲突 |
| 后端资源 stats / 筛选 / 分页 / 选择删除 | ✅ 既有骨架收敛 | `ListResources` / `StorageStats` / `DeleteResourcesAsAdmin` 基线已存在；本轮前端面板接通既有端口。依赖新表列的 provider/status/bucket 筛选与扩展统计维度随表结构后置（见 §5 债务） |
| 前端 capabilities/assets 端口/适配器 | ✅ 本轮完成 | 补 `testPlatformStorage`、`readResourceFile`（Blob）；stats / 筛选分页透传 |
| 前端 admin 配置表单 / 资源面板接线 | ✅ 本轮完成 | storage 表单 probe 动作；resources 专用面板（统计卡、关键词/类型/位置筛选、分页、勾选批量删除、预览/下载）；`allow_user_s3` 独立 bool 设置对象 |
| 前端 i18n | ✅ 本轮完成 | zh-CN / en-US 双语言补全，已 gen 并 check 通过 |
| account 存储面板 | ⏸ 延后（P2） | 保持既有显式未接入禁用外壳，未造假接线；本轮不改 |
| PG 实库验证 | ❌ 未验证 | 本机未设置 PG DSN；本轮无 SQL 变更，涉 SQL 路径仅 SQLite 实库覆盖（见 §5 S-04） |
| 浏览器端到端联调 | ❌ 未验证 | 前端仅单测（注入 fetch / 假适配）；未与真实后端同起走查 |

---

## 2. 提交记录

| 提交 | 范围 | 内容 |
| --- | --- | --- |
| `fbd2cbe85` | 后端 | infra 端口 `Verify` 往返自检；assets `TestPlatformStorage` / `ReadResourceAsAdmin` 与两条 HTTP 路由；assembly `SystemStorageSetting`；main 启动期双源一致性校验；测试 fake 补齐 + Local/S3 Verify 单测 |
| `067d428cc` | 前端 | capabilities/assets 端口/适配器；admin 端口/类型/注册表/适配器接线；resources 专用面板与预览 hook；`allow_user_s3` 设置对象；i18n 双语言 |
| 本报告提交 | 文档 | 即本文件，随 `feat/admin-storage` 分支提交 |

> 未合并、未推送；`web/dist/` 为构建产物，未纳入提交。

---

## 3. 改动摘要（按层落位）

### 3.1 后端

**infra（`backend/cmd/server/infra/`）**
- `ObjectStore` 端口新增 `Verify(ctx, key, sample) (ok bool, digest string, bytes int64, err error)`：一轮写 → 读回比对 → 删除；探测对象在所有路径上移除，结论不落库；读回不匹配以 `ok=false` 上报，后端故障抛分类错误而非假成功。
- `LocalStore`（`localfs.go`）与 `S3Store`（`s3.go`）各自实现 Verify；返回 SHA-256 hex 摘要与字节数。
- 不新建 capability/storage；infra 不 import 任何 capability。

**assets 合同 / 模块 / HTTP（`backend/capability/assets/`）**
- `api.AdminResources` 新增 `TestPlatformStorage(ctx)` 与 `ReadResourceAsAdmin(ctx, resourceID)`；DTO `StorageProbeResult{OK, Message, TestedAt, Digest, Bytes}`。
- `module.go`：`TestPlatformStorage` 经 Objects 端口跑自检，填充 DTO（失败分类为 `ErrStoreUnavailable`）；`ReadResourceAsAdmin` 按 ID 跨用户取资源与字节，缺失归 `ErrNotFound`，读失败归 `ErrStoreUnavailable`。
- `surface/http/handler.go`：
  - `POST /assets/admin/storage/test`（admin 鉴权后调自检，响应 `{"probe": ...}`）；
  - `GET /assets/admin/resources/{id}/file`（跨用户预览，`Content-Type: application/octet-stream`，`Content-Disposition: inline`）。
- 测试 fake（`contracttest/contracttest.go`、`read_test.go`、`surface/http/handler_admin_test.go`）补齐新接口方法；新增 infra Local/S3 Verify 往返单测。

**装配 / 启动校验（`backend/assembly/slice1.go`、`backend/cmd/server/main.go`）**
- `Slice1.SystemStorageSetting(ctx)` 读取持久化 `storage.system` 描述符（bucket / endpoint / cdn_base_url），assembly 拥有该读，capability 不 import policysettings。
- `checkStorageConsistency`：`BuildPlatform` 之后、挂载 worker 之前调用；env 驱动/bucket/endpoint 与持久化描述符比对：
  - 持久化行缺失 → env 为源，不判冲突；
  - `local` 驱动但持久化声明远端 bucket/endpoint → fail-closed；
  - `s3` 驱动两侧均非空且不一致 → fail-closed（`ErrInvalidConfig`）；两侧任一为空不阻断（缺省由 env 兜底）。

### 3.2 前端

**能力包 `web/src/capabilities/assets/`**
- `contracts.ts`：新增 `AdminStorageProbe`。
- `ports.ts`：`AssetAdminPort` 新增 `testPlatformStorage(signal)`、`readResourceFile(resourceId, signal)`。
- `adapter.ts`：`testPlatformStorage` POST `/assets/admin/storage/test` 解包 `{probe}`；`readResourceFile` GET 资源文件并返回 `Blob`（非 2xx 走既有分类错误映射）；均经 `wrap` 注入。

**admin 域 `web/src/features/admin/`**
- `model/types.ts`：新增 `AdminStorageProbe`、`AdminStorageResourceStats`、`AdminResourceStat`；`model/ports.ts`：`AdminPorts` 新增 `testStorageConnection`、`storageStats`、`readStorageResourceFile`。
- `model/configs/registry.ts`：
  - `storage` 表单 probe 动作由禁用改为启用；
  - 新增 `storage-access` 设置对象（`policyKey: allow_user_s3`，单 switch 字段），走既有 `/admin/settings` 通用端点；凭证不入库。
- `hooks/use-resource-preview.ts`（新）：封装预览字节取回与对象 URL 创建/回收，经设备下载轴（`foundation/device` DownloadPort），视图只收结果；卸载回收在持对象 URL。
- `ui/storage-resources-panel.tsx`（新）：统计卡（资源总数 / 已用容量 / 待卸载 / 删除失败）、关键词 + 类型 + 位置筛选、分页、勾选与全选本页、批量删除（二次确认，展示 Deleted/Failed/Referenced 仲裁结果）、图片/视频预览对话框与下载链接；未接通保持空态外壳，不造假回执。
- `ui/config-form.tsx`：probe 动作接线，自检结论以 Notice 呈现（成功带摘要摘要 digest/bytes；未通过/不可用提示分类）。
- `api/unavailable-ports.ts`：新增三方法回退（返回 `null`）。
- `app/adapters/admin-capability-ports.ts`：probe / stats / 文件读取映射；`storage.system` 对象与 `allow_user_s3` 标量 bool 分开编解码。

**i18n**：`messages/zh-CN.ts`、`messages/en-US.ts` 补全面板 / 表单 / 配置文案；`web/src/i18n/generated/registry.ts` 经 `i18n:gen` 重新生成（2277 keys × 2 locales）。

---

## 4. 验证证据

### 4.1 后端（worktree `backend/`）

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 退出 0（全量编译通过） |
| `go vet ./...` | 退出 0（无告警） |
| `go test -race -count=1 ./capability/assets/...` | 退出 0；assets 各子包（含 `store` SQLite 实库、`surface/http`、probe/quota/offload）全绿 |
| `go test -count=1 ./cmd/server/infra/... ./assembly/... ./migrations/...` | 退出 0；infra（含新增 Local/S3 Verify 往返）、assembly、migrations 全绿 |
| `go run ./scripts/arch --quiet` | 退出 0，**0 findings**；输出仅为既有 advisory 观测（api 导出计数 / 子包导出计数 / 能力对齐提示），无新增门面边，无需登记 `dag.txt` |

### 4.2 前端（worktree `web/`）

| 命令 | 结果 |
| --- | --- |
| `bun run i18n:gen` | 退出 0（registry 重新生成） |
| `bun run i18n:check` | 退出 0（注册表一致，2277 keys × 2 locales） |
| `bun run typecheck` | 退出 0 |
| `bun test --isolate src/features/admin src/app/adapters src/capabilities/assets` | 退出 0，**85 pass / 0 fail**（627 expect） |
| `bun run lint`（guard.mjs） | 退出 0，**通过（825 文件）**；仅剩既有 advisory 观测，无 G16/G32/G33/G35 违规 |
| `bun run build` | 退出 0（`tsc --noEmit && vite build`，3503 模块构建成功） |

### 4.3 未覆盖 / 未验证项

- **PG 实库**：本机未设置 PG DSN，`store/pg_live_assets_test.go`（`//go:build pg_live`）未执行；本轮无 SQL 变更，SQL 路径仅 SQLite 实库覆盖。
- **真实 S3 / 多 provider 联调**：S3 驱动 Verify 仅在内存假 S3 HTTP 端点（`httptest`，不校验 SigV4）上验证；真实端点鉴权、路径风格、region、错误码、限流/重试未经验证。
- **浏览器端到端**：前端未与真实后端同起走查；admin 会话信封、revision 冲突分支、403/500 提示仅在单测假数据下覆盖。

---

## 5. 遗留债务 / 待裁决

| 编号 | 债务项 | 本轮状态 | 退出条件 |
| --- | --- | --- | --- |
| **S-01** | 真实 S3 端点未联调；连接测试端点此前缺失、前端 probe 禁用 | 部分关闭：端点 + 自检 + 前端接线已落；真实 provider 联调仍欠 | 选定 ≥1 个真实 S3 兼容端点（真端点或 CI 容器），跑通 Put/Read/ReadHead/Delete/Join + probe 有界读夹具；核对 SigV4 鉴权、路径风格、region、故障码 |
| **S-02** | `Join` 未升级真实 S3 multipart 会话 | 未动（需先裁决路线 B） | 按大对象占比裁决 `CreateMultipartUpload` + `UploadPartCopy` 或服务端拼接；保留流式回退；补多段/失败中止/取消测试 |
| **S-03** | `storage.system` 与 `BASHART_STORAGE_S3_*` 双源缺启动期交叉校验 | 部分关闭：启动期只读比对已落（fail-closed）；**配置真源仍待裁决** | 裁决驱动是否直接消费 `storage.system.endpoint/bucket`（env 只留凭证）；若保持双源，补两源一致/不一致分支集成测试与文档 |
| **S-04** | admin SQL 仅 SQLite 验证，PG 实库未跑 | 未关闭（环境受限） | 起真实 PG → `go test -tags pg_live ./capability/assets/store/...` 全绿，覆盖筛选/分页/统计空表与有数据、ResourceByID 缺失路径 |
| **S-05** | 前端未与真实后端联调；资源批量删除 UI 此前禁用 | 部分关闭：勾选/批量删除/预览面板已接既有仲裁端口；真实联调仍欠 | 前后端同起（admin 会话 + s3 驱动）手测/窄集成：表单读/写/revision 冲突、列表筛选分页、删除仲裁（Deleted/Failed/Referenced） |
| **S-06** | 对象写入/读取仍为 `[]byte` 整包，大对象内存/带宽未优化 | 未动（需先裁决） | 大对象出现时扩端口为流式（`io.Reader` + size / `io.WriterTo`）或预签名直传；同步 Local/S3；补 100MB+ 内存基准 |
| **S-07** | 其余 provider 故障路径 / SigV4 假端点未覆盖 | 未动 | 在真实端点/容器补故障注入（错误凭证、缺桶、500、超时、取消），核对 `ErrObjectStorage` 包装与可观测性 |
| **S-08** | 其它 admin 配置对象与浏览器端到端未接通/未验证 | 未动 | 后续逐配置对象按同一端口模式补 adapter + 测试并移除 `disabled`；真实构建 + 后端联调走查 |

### 5.1 本轮明确不做（范围外，避免误登记）

- **用户自带 OSS 面板（account storage pane）**：P2 延后，保持既有禁用外壳，未造假接线；`allow_user_s3` 仅作为后台开关落库，用户侧接入随 P2 多供应商裁决一并处理。
- **容量账本迁移**：`user_storage_grants` 可追溯 / 撤销 / 到期 / 订单关联重建，依赖新表列与迁移号段，本轮不做。
- **provider/status/bucket 筛选与扩展统计维度**：`resources` 表无对应列，前端面板只透传既有 keyword/kind/location；待表结构与迁移落地后再扩。
- **多供应商原生驱动（阿里云/腾讯/七牛等）与 CDN 签名**：P2，未动。
- **Range 流式读取**：预览走既有整包字节端口；流式化随 S-06 一并裁决。
- **无数据库迁移**：本轮未加表、未改 schema；迁移号段 `00051-00053_assets.sql` 空闲未用。

### 5.2 待裁决事项（提请集成者 / 域 owner）

1. **存储配置真源**：驱动配置是否应直接消费 policysettings `storage.system`，env 只保留凭证（S-03 收口）；当前为双源 + 启动期 fail-closed 比对。
2. **用户自带 S3 范围**：`allow_user_s3` 放开后，凭证入库口径、多供应商矩阵、与 2026-12-18“平台凭证只走 env”裁决的关系，需先拍板再做用户侧面板。
3. **资源表列扩展**：provider / bucket / status / mime 等列是否进入下一轮迁移，决定筛选与统计维度能否落地。

---

## 6. 共享文件冲突点（供集成者合并参考）

本 lane 改动以下跨 lane 可能共改的文件；合并时注意口径：

| 文件 | 本 lane 落点 | 冲突风险 |
| --- | --- | --- |
| `web/src/capabilities/assets/{contracts,ports,adapter}.ts` | 新增 probe / file 方法与 DTO | 低：纯追加，未改既有签名 |
| `web/src/features/admin/model/ports.ts`、`model/types.ts` | 新增三方法 + 统计 / 探测类型 | 低：纯追加 |
| `web/src/features/admin/model/configs/registry.ts` | storage probe 启用；新增 `storage-access` 对象 | 中：其他 lane 若也改 storage/resources 条目需合并字段与动作 |
| `web/src/app/adapters/admin-capability-ports.ts` | probe / stats / 文件读取映射；`allow_user_s3` 标量编解码 | 中：policy 设置映射函数被其他 lane 复用 |
| `web/src/features/admin/api/unavailable-ports.ts` | 三方法回退 | 低：纯追加 |
| `backend/capability/assets/api/contract.go`、`api/deps.go`、`module.go`、`surface/http/handler.go` | 新 AdminResources 方法与路由 | 低：纯追加 |
| `backend/cmd/server/infra/{storage,localfs,s3}.go` | `Verify` 端口与实现 | 低：纯追加 |
| `backend/assembly/slice1.go`、`backend/cmd/server/main.go` | `SystemStorageSetting` + 启动期一致性校验 | 中：main 启动流程若被其他 lane 调整需核对调用顺序 |
| `web/src/features/admin/messages/{zh-CN,en-US}.ts`、`web/src/i18n/generated/registry.ts` | 新增文案 key | 中：registry 为生成物，合并后需重跑 `i18n:gen` |

**本 lane 占用的 policysettings 键**：`storage.system`（既有，未改形状）、`allow_user_s3`（既有内置 bool，本轮接通后台开关）；未新增键。

**未触碰**：主 worktree、其他 lane 工作区、git 远端；未执行 merge / push。
