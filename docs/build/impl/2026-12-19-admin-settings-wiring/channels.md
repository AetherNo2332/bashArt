# Channels lane — admin 设置接线（渠道 / 渠道模型）

- 分支：`feat/admin-wire-channels`
- 基线：`439b85f17`
- 范围：P0 写面闭环（渠道 / 模型 新建·编辑·删除）+ 持久化 `revision` + 真回执；读面、导出、向导类能力后置。
- 上一轮缺口报告：`docs/build/impl/2026-12-19-admin-settings-gap/channels-models.md`

> **2026-12-26 后置注记**：H-CHANNEL-21 已落（`963063b41` / `aec1a4ae4`）：渠道模型 wire 已去 `tags_json` / `capability_config_json` / `headers_json`，改为结构化字段（`tags: []ModelTag`、`capability_config` / `token_price_rules` 对象、`headers` map）；下文旧字段为 2026-12-19 当时记录（`*_json` 仅保留为 DB 存储列名）。

## 1. 状态

**完成（P0）**。渠道与渠道模型在前端 registry 解除 `new` 禁用，补齐行内 edit/delete；后端写回执不再硬编码 `revision: 0`，版本号来自服务端返回实体或写后回读列表；迁移 `00068_channeladmin.sql` 落地双库兼容写法并配 SQLite 实库测试。

## 2. 后端改动

### 2.1 迁移 `backend/migrations/00068_channeladmin.sql`

- 对 `model_channels`、`channel_models` 各加一列 `revision INTEGER NOT NULL DEFAULT 1`。
- **纯加列**：不改表所有权、不挪列、不建索引；旧行由 `DEFAULT 1` 回填（测试覆盖）。
- 写法同时兼容 SQLite 与 PostgreSQL（沿用既有迁移风格：`ALTER TABLE ... ADD COLUMN` + 显式默认值）。
- 未改 `ownership.txt`（无新表、无所有权变更）。

### 2.2 合同 `backend/capability/channeladmin/api/contract.go`

- `Channel` 增加 `Revision int64 \`json:"revision"\``。
- `ChannelModel` 增加 `Revision int64 \`json:"revision"\``。
- `ChannelWrite` 增加 `Revision int64 \`json:"revision,omitempty"\``（CAS / 回执预留；SQLite store 内部按旧行递增计算，不依赖入参版本）。
- `ChannelModelRow`（跨渠道快照投影）补齐编辑表单预填所需字段：`provider_model_key / channel_label / tags_json / description / icon / billing_mode / 五项定价 / price_configured / capability_config_json / revision`。这是只读投影扩列，不改变写入合同。

### 2.3 Store `backend/capability/channeladmin/store/store.go`

| 操作 | revision 处理 |
| --- | --- |
| `CreateChannel` | 插入置 `1` |
| `UpdateChannel` | 取旧行 `old.Revision + 1`（旧行为 0 时兜底为 1），UPDATE 携带新值 |
| `UpdateChannelEnabled` | SQL `revision = revision + 1` |
| `UpdateConcurrencyLimit` | SQL `revision = revision + 1` |
| `SaveChannelModel`（upsert） | 命中旧行 `existing.Revision + 1`；新建 `1`；UPDATE/INSERT 均携带 |
| `ToggleChannelModelEnabled` | SQL `revision = revision + 1` |
| `ReorderChannels` | 受影响行 `revision = revision + 1` |
| `ReorderChannelModels` | 受影响行 `revision = revision + 1` |
| `DeleteChannel` / `DeleteChannelModel` | 无实体版本，不写 revision |

- 现有签名保持 error-only（未扩展返回值）；排序类回执的真实 revision 由前端写后回读列表取得，侵入面最小。
- 渠道更新沿用既有凭证 merge 语义：入参 `api_key / secret_key / headers_json` 为空时回退旧值（`store.UpdateChannel` 已实现），前端编辑态密钥留空即保留。

### 2.4 内存双实现 `api/contracttest/contracttest.go`

- 与 SQL store 对齐：创建置 1；更新 / 启停 / 改并发 / 模型 upsert / 启停 / 排序均递增；快照行携带 revision。

### 2.5 后端测试 `store/store_sqlite_test.go`

新增 `TestStore_ChannelAndModelRevisionProgression`（SQLite 实库）：
- 渠道创建 revision=1；更新→2；启停→3；改并发→4；排序→5。
- 模型插入 revision=1；同业务键 upsert→2；启停→3；排序后两行分别为 4 / 2。
- 直接 SQL 插入的“迁移前旧行”读取 revision=1（DEFAULT 回填，不出现 0）。

## 3. 前端改动

### 3.1 capability 端口 / 适配 / 合同

- `contracts.ts`：`AdminChannelDTO / AdminChannelModelDTO` 增加 `revision`；新增 wire 写形状 `ChannelWriteDTO`、`ChannelModelWriteDTO`（字段对齐后端 `ChannelWrite` 与 `ChannelModel` 持久化列，未臆造后端没有的字段）。
- `ports.ts`：`ChannelAdminPort` 增加 `createChannel / updateChannel / deleteChannel / createChannelModel / updateChannelModel / deleteChannelModel`。
- `adapter.ts`：分别接到 `POST /admin/channels`、`PUT /admin/channels/{id}`、`DELETE /admin/channels/{id}`、`POST /admin/channel-models`（upsert，更新体携带 `id`）、`DELETE /admin/channel-models/{id}`；新增 `deleteJson` 辅助。
- `index.ts` 补出上述 DTO 类型。

### 3.2 admin 域模型

- `types.ts`：新增 `ChannelWriteInput`、`ChannelModelWriteInput`（camelCase 草稿，适配器翻译成 wire snake_case）；`AdminActionIntent` 增加 `createChannel / editChannel / deleteChannel / createChannelModel / editChannelModel / deleteChannelModel`。
- `ports.ts`：`AdminPorts` 增加六个写方法，回执为 `AdminWriteResult`。
- `unavailable-ports.ts`：回退端口补齐六个方法，全部返回 `unavailable`，不造假成功回执。

### 3.3 装配层适配 `app/adapters/admin-capability-ports.ts`

- 行映射：`channelToRow` / `channelModelToRow` 随行带出编辑表单字段与 `revision`。
- 写回执：
  - toggle / 创建 / 更新 / 导入：revision 取服务端返回实体（`model.revision / channel.revision`）。
  - reorder：后端排序只回状态；写后调用 `listChannels` / `listChannelModels` 回读，取受影响行的真实 revision（找不到时 `revision: null`）。
  - delete：无实体版本，回执 `revision: null`。
  - 所有失败经 `writeResultFromError` 分类，`ok: false`，不会被记成成功。
- 输入→DTO 映射：空字符串密钥 / 可选字段不下发；模型草稿字段完整翻译到 wire 形状。

### 3.4 hook / UI / 注册表

- `use-admin-action.ts`：新增 `channelDialog`、`channelModelDialog` 弹窗态；`submitChannel / submitChannelModel` 提交后按结果关闭弹窗或回退到 submitting；`confirmRowAction` 扩展处理 `deleteChannel / deleteChannelModel`；`openIntent` 路由新建 / 编辑 / 删除；取消 / 清瞬态同步清理新弹窗。
- `ui/dialogs/channel-dialog.tsx`（新建）：名称、上游地址、接口格式、并发上限、代理、模型清单 JSON、API/Secret Key、启用开关。新建强制填 API Key；编辑密钥留空保留旧值；空值 / 负数校验。
- `ui/dialogs/channel-model-dialog.tsx`（新建）：渠道下拉（`listChannels` 回读）、模型标识、供应商标识、展示名、渠道标签、排序、能力、协议、描述、五项定价、计费方式、标签 JSON、图标、能力配置 JSON、是否已配置定价、启用开关。编辑态模型标识锁定（upsert 身份键）。
- `ui/config-list.tsx`：挂载两个新弹窗；删除确认标题 / 正文按 intent 分支（渠道 / 模型 / 公告 / 横幅）。
- `model/configs/registry.ts`：
  - `channels`：`new` 解除禁用（intent `createChannel`）；行内补 `editChannel` / `deleteChannel`；`export` 保持 `disabled: true`（后端无 `ExportSystemChannels` 合同，P1 后置）。
  - `models`：`new` 解除禁用（intent `createChannelModel`）；行内补 `editChannelModel` / `deleteChannelModel`。
- i18n：`zh-CN.ts` / `en-US.ts` 补齐字段、弹窗标题 / 正文、成功回执 key；`bun run i18n:gen` 重生成 `generated/registry.ts` 与 `boot-messages.json`，`i18n:check` 一致（2555 keys × 2 locales）。

## 4. 真回执口径（对照任务 §3）

| 动作 | 回执 revision 来源 |
| --- | --- |
| `toggleChannelModel` | 服务端返回模型实体 `revision` |
| `reorderChannels` | 写后回读渠道列表受影响行 `revision` |
| `reorderChannelModels` | 写后回读模型列表受影响行 `revision` |
| `importUpstreamModels` | 服务端返回模型数组首项 `revision` |
| `createChannel / updateChannel` | 服务端返回渠道实体 `revision` |
| `createChannelModel / updateChannelModel` | 服务端返回模型实体 `revision` |
| `deleteChannel / deleteChannelModel` | 无实体版本，回执 `revision: null`（已在本节与代码注释说明） |
| 任何 send 失败 | `ok: false` + 分类错误，不产生成功回执 |

- capability adapter 窄测：CRUD 端点 / 方法 / 请求体 / revision 透传；reorder 写后回读取真实 revision；失败分类（503 unavailable / 409 conflict / network）。
- admin adapter 测试夹具：渠道 / 模型实体携带真实 revision；stub 补齐六个新方法。

## 5. 实测结果

后端：
- `go build ./...` — 通过。
- `go test -race -count=1 ./capability/channeladmin/...` — 全部 ok（store 19.5s，其余子包 1–4s）。
- `go test -count=1 ./migrations/...` — ok。
- `go test ./assembly/ -short -count=1` — ok（52.7s）。
- `go run ./scripts/arch --quiet` — **0 findings**（`arch: OK (0 findings, no baseline, no exemptions)`）。

前端：
- `bun run typecheck` — 通过（无 TS 错误）。
- `bun test --isolate`（全量 182 文件）— **1078 pass / 0 fail**（670 expect 于本次窄测集，全量 10580 expect）。
- `bun run lint` — 通过（874 文件；既有 advisory 为其他域历史项，未新增违规）。
- `bun run i18n:gen` + `i18n:check` — 注册表一致。
- `bun run build` — 通过（vite 构建成功，admin chunk 106.58 kB）。

## 6. 仍 disabled / 后置项与原因

| 项 | 状态 | 原因 / 债务 |
| --- | --- | --- |
| `channels.export`（导出系统渠道） | **保持 disabled** | 后端无 `ExportSystemChannels` 合同；注册表占位动作保留 `disabled: true`，登记 **P1**，待合同落地后接线。 |
| 渠道 duplicate / provider-catalog 向导 | **后置 P1/P2** | 本轮未实现；依赖上游目录合同与向导编排，不在 P0 写面范围。 |
| `fetchUpstreamModels` 上游候选 | fail-closed / unavailable | 注入为 nil 或上游不可用时返回空 / 分类不可用，不造假候选列表；现有行为保持。 |
| 多 provider 插件迁移 | **未做** | 不迁移多 provider 插件体系；本轮只接既有系统渠道 / 模型轴。 |
| 日志读面 | **未改** | 渠道调用日志 / 统计读面不在本轮范围。 |
| PostgreSQL 实库 revision 路径 | **未实库验证** | 迁移与 store 写法双库兼容，但当前环境无 PG 实库；SQLite 实库测试已覆盖递增与回填。登记债务：PG 联调时复核 `revision = revision + 1` 与 `INTEGER DEFAULT 1` 行为。 |
| 模型更新端点 | 复用 POST upsert | 后端无独立 `PUT /admin/channel-models/{id}`；`updateChannelModel` 走 `POST /admin/channel-models` 并携带 `id`，由 store 按业务键 upsert 保留旧行。后续若引入乐观锁 CAS，可在合同层补版本字段。 |

## 7. 共享文件冲突点（供总协调合并参考）

- `web/src/features/admin/messages/zh-CN.ts`、`en-US.ts`：新增字段 / 弹窗 / 回执 key；其他 lane 若也加 key，按文件级合并、以 i18n:gen 产物为准。
- `web/src/i18n/generated/registry.ts`、`boot-messages.json`：codegen 产物，勿手改；合并后重跑 `i18n:gen --check`。
- `web/src/app/adapters/admin-capability-ports.ts`：渠道 / 模型轴与其他设置轴共处一文件；新增方法集中在 channelAdmin 段。
- `web/src/features/admin/hooks/use-admin-action.ts`、`model/types.ts`、`model/ports.ts`、`model/configs/registry.ts`：新 intent / 输入类型 / 端口方法 / 动作声明，其他 lane 可能并行扩展同名配置。
- `web/src/app/adapters/adapters.test.ts`：channelAdmin stub 与夹具被扩展。
- `web/src/features/admin/api/unavailable-ports.ts`：回退端口补齐六个方法。
- `backend/capability/channeladmin/api/contract.go`、`store/store.go`、`contracttest/contracttest.go`：revision 与快照列变更。
- `web/dist/` 为本地构建产物，**未纳入提交**。
