# lane `assets` · admin 存储资源 / 设置回执接线（2026-12-19）

- 工作根：`F:\Trae projects\bashArt-greenfield-wt-wire-assets`
- 分支：`feat/admin-wire-assets`；基线 HEAD：`439b85f17`
- 上游材料：`docs/build/impl/2026-12-19-admin-settings-gap/storage.md`；共同简报 `lanes-brief.md`；`recon-actions.md` §2.G-4 / §3.1；`recon-settings-policy.md` §3.8 / §3.9。
- 范围口径：P0 低成本启用 resources 批量删除（真实行选择 + 二次确认 + 真实回执核对）；核对 `storage.system` / `allow_user_s3` 回显与回执。范围外：用户自带 OSS 面板、容量账本、多供应商原生驱动、CDN 签名、Range 流式、schema 迁移、E2E。

## 1. 状态

**完成（P0 闭环）**。resources 批量删除已接通真实端口，registry 解除 `resources.delete` disabled；`storage.system` 保存带 `expectedRevision`、回执真实 revision；`allow_user_s3` 开关读写回显正常，但当前无用户侧入口可安全接闸，登记为 P2 未消费债务（见 §4）。后端合同本轮未改动。

## 2. 改动摘要

### 2.1 resources 批量删除闭环（前端）

文件：`web/src/features/admin/ui/storage-resources-panel.tsx`

- **行选择**：单行复选框；表头“选择本页”复选框；全选 / 半选（`indeterminate`）/ 取消全选；已选计数（按钮文案 `删除所选（{count}）`）；选择后提供“清空选择”按钮；未选择时删除按钮禁用，删除进行中（`deleting`）按钮同步禁用。
- **二次确认弹窗**：复用 `ConfirmDialog`（danger），描述携带已选数量；被引用 / 占用资源由后端保留，不在前端预判。
- **真实回执核对**：批量删除经 `use-admin-action` 调 `deleteStorageResources(ids)`，如实透传后端仲裁摘要 `{deleted, failed, referenced}`：
  - 全部删除：info 通知 `已删除 {deleted} 个，失败 {failed} 个，被引用 {referenced} 个`；
  - 存在失败或被引用：warning 通知；
  - 端口抛错（分类化错误 / 不可用）：danger 通知 `删除请求失败，所选资源未被移除`，**保留选择供重试**，不伪造成功、不重读列表 / 统计。
- **删除后刷新**：成功 / 部分失败后清空选择，重读列表与存储统计（`refreshTick` 同时驱动两个 effect）。

文件：`web/src/features/admin/hooks/use-admin-action.ts`

- 新增控制器方法 `deleteResources(ids: string[]): Promise<AdminDeleteSummary>`：空列表短路返回空摘要；否则透传端口调用；分类化错误向上抛出，由视图如实展示，不在 hook 内造成功回执。

文件：`web/src/features/admin/model/configs/registry.ts`

- `resources` 条目动作由 `disabled: true` 改为声明 `intent: 'deleteStorageResources'`；选择 / 确认 / 仲裁摘要在面板内完成，动作 intent 供声明驱动框架识别。未选择仍由面板按钮禁用，不留“按钮存在但永远 fallback”的假接线。

文件：`web/src/features/admin/model/types.ts`

- `AdminActionIntent` 增补 `'deleteStorageResources'`。

### 2.2 i18n 双语

文件：`web/src/features/admin/messages/zh-CN.ts`、`en-US.ts`；生成物 `web/src/i18n/generated/registry.ts`（`bun run i18n:gen` 重新生成）。

新增键：

- `admin.resources.action.clearSelection`：清空选择 / Clear selection；
- `admin.resources.delete.requestFailed`：删除请求失败，所选资源未被移除 / Delete request failed; selected resources were not removed。

### 2.3 测试

文件：`web/src/features/admin/ui/storage-resources-panel.mount.test.tsx`（新增，happy-dom 挂载回归，端口注入 fake）：

1. 未选择时删除按钮禁用，不渲染清空选择按钮；
2. 勾选单行后计数更新、本页复选框半选；全选后清空选择按钮出现；
3. 确认删除后调用真实端口（入参为所选 id）、展示全量删除摘要、清空选择、列表与统计均重读；
4. 部分失败 + 被引用资源如实展示为 warning 摘要，已删除项不再保留选择；
5. 端口抛错时展示失败提示并保留选择，不伪造成功回执。

既有 `web/src/capabilities/assets/adapter.test.ts` 已覆盖 `deleteResources` 的 deleted / failed / referenced 映射与分类化错误归类，本轮未改动。

## 3. 实测结果（本 worktree 实跑）

| 命令 | 结果 |
| --- | --- |
| `bun run typecheck`（`tsc --noEmit --pretty false`） | 通过，零诊断，退出 0 |
| `bun test --isolate src/features/admin src/capabilities/assets` | **74 pass / 0 fail**，633 expect() calls（10 文件） |
| `bun run lint`（`node scripts/guard.mjs`） | 通过（873 文件）；仅既有 advisory 观测，无新增红线 |
| `bun run i18n:gen` + `bun run i18n:check` | 注册表一致（2502 keys × 2 locales），退出 0 |
| `bun run build`（`tsc --noEmit && vite build`） | `✓ built`，退出 0；`web/dist/` 为构建产物，未纳入提交 |

后端本轮未改文件，未跑 `go test -race -count=1 ./capability/assets/...` / `go build ./...` / `go run ./scripts/arch --quiet`。

### 3.1 存储设置回显与回执核对结论

- **`storage.system`**：`getPolicySetting('storage.system')` 经 `STORAGE_MAPPER.toRow` 回显 `{bucket, endpoint, cdn_base_url}` 并携带 `revision`；保存 `savePolicySetting(scope, draft, expectedRevision)` 把 `expectedRevision` 透传到 `policySettings.set`，回执取后端 `stored.revision`（真实版本号）。本路径未发现硬编码 `revision: 0` 或未回读。
- **`storage-access`（`allow_user_s3`）**：`ALLOW_USER_S3_MAPPER.toRow` 回显 bool + revision；`toValue` 落库 `{allowUserS3: bool}`。开关本身读写回显正常。
- **`testStorageConnection`**：后端探测写 → 读回 → 删除自检；adapter 分类化失败时返回 `null`，表单展示不可用 danger 通知，不展示假成功。观察项（非本轮阻断）：分类化错误的具体 message 在 `null` 归一后未上浮到表单，仅呈现“不可用”；如需区分“未接通”与“后端存储故障”，后续波次把 `AdminStorageProbe` 失败态携带错误原因。

## 4. 仍 disabled / 未消费项及原因

### 4.1 `allow_user_s3` —— P2 未消费债务（根因 / 落点）

- **现状**：开关在后台 `storage-access` 表单可读写、回显；后端 seed 仅出现在 `module_test.go`，`backend/assembly`、`backend/capability/assets` 非测试代码中**无消费点**；前端除 admin 配置声明外**无用户侧 S3 入口 / 端口**。
- **根因**：用户自带 S3 入口尚未建（用户侧存储面板、上传 / 读取端口、凭据托管与端点校验均缺），当前没有可安全接闸的消费面；强行接闸会变成“开关存在但不控制任何行为”的假消费。
- **落点（后续波次）**：用户侧存储入口落地后，在账号 / 上传端口消费该开关；`storage.system` 与 `allow_user_s3` 的关系（平台默认存储 vs 用户自带端点）需产品 / 安全复核；本轮不新造大功能。

### 4.2 保持未做（范围外，非 disabled 占位）

用户自带 OSS 面板、容量账本迁移、多供应商原生驱动、CDN 签名、大对象 Range 流式读取；schema 迁移；主工作区未提交批次与旧 worktree；E2E 浏览器联调。

## 5. 共享文件冲突点

- `web/src/features/admin/model/configs/registry.ts`：`resources` 条目动作状态与 intent 取并集；其它 lane 的未接项保持 `disabled: true` 占位，本轮未改动。
- `web/src/features/admin/hooks/use-admin-action.ts`：仅追加 `deleteResources` 控制器方法与接口声明；既有公告 / 横幅 / 兑换码 / 导出等动作分支保留。
- `web/src/features/admin/model/types.ts`：仅追加 intent 字面量，未改动既有动作类型。
- i18n：`messages/zh-CN.ts`、`en-US.ts` 追加两个键；`generated/registry.ts` 由 `i18n:gen` 重生成，不手改；`boot-messages.json` 内容与 HEAD 一致（本机 `core.autocrlf=true` 下磁盘行尾差异，生成物哈希与 HEAD blob 相同），未纳入提交。
- 装配层 `route-modules.ts` / `admin-capability-ports.ts` 本轮未改；resources 五个端口上一轮已接真实能力包。

## 6. 未验证声明

- **PostgreSQL 实库未验证**：本机未提供 `BASHART_TEST_PG_DSN`；存储资源 / 设置路径仅经前端窄测（注入 fake 端口）与既有后端 SQLite 实库覆盖，PG 方言与 live 用例未跑。
- **浏览器端到端联调未做**：未与真实后端同起走查列表筛选分页、删除仲裁摘要、revision 冲突回执。
- 后端窄测 / build / arch 本轮未执行（无后端改动）；如需回归，按 `go test -race -count=1 ./capability/assets/...`、`go build ./...`、`go run ./scripts/arch --quiet` 口径补跑。
