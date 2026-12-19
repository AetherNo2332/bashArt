# receipts lane · 假回执改真回执（mail + announcements/banners）施工报告（2026-12-19）

> 基线：`439b85f17`；分支：`feat/admin-wire-receipts`。范围：共同简报 `lanes-brief.md` 的 P0——把 mail / 公告 / 横幅写回执里硬编码的 `revision: 0` 替换为服务端真实持久化版本（回读）或显式 `null`（无实体版本动作）。不碰 access / channels / models / billing / identity 回执区域；不新增表；不改变既有业务语义；不做 E2E。

## 1. 状态与一句话结论

**状态：完成（本 lane 范围闭环）。** 后端给 `mail_config`、`announcements`、`banner_announcements` 增加持久化 `revision` 列，create=1、update/close 递增，读取与写响应回显真实版本；前端 capability 合同 / 适配器 / admin 端口翻译层把实体版本透传到写回执，测试信与横幅删除显式回执 `revision: null`。本地必跑验证（Go 窄测 + race、migrations、assembly、`go build`、arch；前端 typecheck、窄测 + 全量 `bun test --isolate`、lint、i18n:gen + `i18n:check`、build）全部通过；PG 实库未验证，已登记债务。

## 2. 改动文件清单

### 后端（`backend/`）

| 文件 | 变更 |
| --- | --- |
| `migrations/00070_mail.sql`（新增） | `mail_config` 加 `revision INTEGER NOT NULL DEFAULT 1`；单行配置所有权不变（仍归 mail，见 `00054_mail.sql`）。纯增量 `ALTER TABLE ADD COLUMN`，沿用既有 SQLite 并发重复列容错口径。 |
| `migrations/00071_announcements.sql`（新增） | `announcements`、`banner_announcements` 各加 `revision INTEGER NOT NULL DEFAULT 1`；表所有权不变（仍归 announcements）。 |
| `capability/mail/api/contract.go` | `ConfigRow`、`AdminConfig` 增加 `Revision int64`（json 面经 `configWire` 写出键 `revision`）。 |
| `capability/mail/config/config.go` | `Project` 投影携带 `Revision`；空密码保留已存凭证的既有语义不变。 |
| `capability/mail/module.go` | `UpdateAdminConfig`：缺行（首次 upsert）revision=1；读到现行则 `current.Revision + 1`；递增决策在能力根，store 只持久化传入值。 |
| `capability/mail/store/store.go` | 配置读 SQL 加 `revision` 列并扫描；upsert SQL 加列、`ON CONFLICT DO UPDATE revision = excluded.revision`；参数位同步。 |
| `capability/mail/surface/http/handler.go` | GET/PATCH 配置响应 `configWire` 增加 `revision` 键。 |
| `capability/mail/store/store_sqlite_test.go` | SQLite 实库：首次保存 revision=1 且回读一致；再次保存 revision=2 且回读一致。 |
| `capability/mail/surface/http/handler_test.go` | GET 回显 revision=3；PATCH 成功响应回执 revision=2。 |
| `capability/announcements/api/contract.go` | `Announcement`、`BannerAnnouncement` 增加 `Revision int64 \`json:"revision"\``。 |
| `capability/announcements/store/store.go` | 两张表 insert / update SQL 带 `revision`；公告 close SQL `revision = revision + 1` 后重读返回新值；列表 / feed / 公开横幅 / 单行 SELECT 全部带 revision 列，`scanAnnouncement / scanFeedItem / scanBanner` 扫描并回填。 |
| `capability/announcements/announcement/announcement.go` | Create 置 `Revision=1`；Update 经 `nextRevision`（<1 兜底 1，否则 +1）递增；新增私有 `nextRevision` 助手。 |
| `capability/announcements/banner/banner.go` | Create 置 `Revision=1`；Update 经 `nextRevision` 递增；新增私有 `nextRevision` 助手。 |
| `capability/announcements/store/sqlite_test.go` | SQLite 实库：公告 create=1 → update=2 → close=3 链路与回读一致；横幅 create=1 → update=2，公开 active 轴回读 revision=1。 |

### 前端（`web/`）

| 文件 | 变更 |
| --- | --- |
| `src/capabilities/mail/contracts.ts` | `MailConfig` 增加 `revision: number`（服务端持久化版本，写回执真实回读）。 |
| `src/capabilities/mail/adapter.ts` | wire `revision` 解析（缺数兜底 0）并映射到端口类型；`saveConfig` 返回带 revision 的配置投影。 |
| `src/capabilities/announcements/contracts.ts` | `AnnouncementDTO`、`BannerDTO` 增加 `revision: number`。 |
| `src/app/adapters/admin-capability-ports.ts`（仅 mail / announcements / banners 区域） | `getEmailConfig` 行回显 revision；`saveEmailConfig` 回执取保存后投影的真实 revision；`sendTestEmail` 成功显式 `revision: null`；公告 create/update/close、横幅 create/update 回执取实体 DTO revision；`deleteBanner` 成功显式 `revision: null`；公告 / 横幅列表行保留 revision 供后续编辑使用。错误分类路径未改。 |
| `src/capabilities/mail/adapter.test.ts` | 夹具 wire 补 `revision`；读取断言映射 revision=3。 |
| `src/capabilities/announcements/adapter.test.ts` | 列表 / 写链路夹具补 `revision`（create=1、更新/关闭=2）。 |
| `src/app/adapters/adapters.test.ts` | 共享公告/横幅假实体补 revision；新增一组「写回执真实化」用例：邮件配置回读 revision、保存回执 revision、测试信 null、公告三动作与横幅两动作透传 revision、删除 null、列表行保留 revision。 |

## 3. 设计口径与边界

- **版本语义**：首次写入（upsert / create）= 1；之后每一次实际更新（mail PATCH、公告 update/close、横幅 update）+1。迁移存量行种子为 1；`nextRevision` 对 <1 的旧行兜底为 1，避免旧库行写出 0。
- **无实体版本动作**：`sendTestEmail`（一次投递动作，不改配置实体）与 `deleteBanner`（删除后无实体可回读）后端只回执动作成功，前端显式 `revision: null`，不再伪造 0。`deleteBanner` 后端合同保持 `{deleted: true}` 不变，未扩写响应体。
- **CAS / expectedRevision**：本轮只做回执真实化，未在写请求里提交 `expectedRevision`，后端 Update/Close 也未加乐观锁校验；列表行已把 revision 带出，后续若要做编辑冲突检测可在此基础上补。后端合同不支持本轮不强加。
- **共享文件**：`web/src/app/adapters/admin-capability-ports.ts` 是多 lane 共享翻译层；本轮仅修改 email / announcements / banners 相关函数与行映射，未触碰 `saveAccess`、channels/models、billing、identity 区域。
- **未新增表**：两条迁移均为既有表增量加列；`migrations/ownership.txt` 未改（表所有权未变）。

## 4. 实测结果

后端（`backend/`）：

- `go test -race -count=1 ./capability/mail/... ./capability/announcements/...`：全部 `ok`（mail 各子包 + announcements announcement/banner/store）。
- `go test -count=1 ./migrations/...`：`ok`（含两条新迁移在 SQLite 实库 replay）。
- `go test -count=1 ./assembly/...`：`ok`（`assembly` + `assembly/contracttest`）。
- `go build ./...`：通过，无编译错误。
- `go run ./scripts/arch --quiet`：`arch: OK (0 findings, no baseline, no exemptions)`；输出中的 observe 项为基线既有 advisory 提示，非 findings。

前端（`web/`，先 `bun install` 装依赖）：

- `bun run typecheck`：通过。
- `bun test --isolate src/capabilities/mail src/capabilities/announcements src/app/adapters`：42 pass / 0 fail。
- `bun test --isolate`（全量）：1081 pass / 0 fail（182 文件）。
- `bun run lint`：guard 通过（872 文件）；既有 advisory 观测项未新增违规。
- `bun run i18n:gen` + `bun run i18n:check`：注册表一致（2500 keys × 2 locales）；本轮未改 UI 文案，生成产物无内容漂移（仅行尾归一化噪音，已还原未提交）。
- `bun run build`：`tsc --noEmit && vite build` 通过。

## 5. 未做 / 仍 disabled 项与原因

- **PG 实库未验证**：本轮迁移只在 SQLite 内存库 replay 验证；PostgreSQL 路径（`ALTER TABLE ADD COLUMN`、`revision` 整数列、`revision = revision + 1`）未对实库跑过。SQL 口径沿用既有 `00054`/`00066`/`00067` 的双方言写法，风险低，但需在 PG 环境补一次启动迁移验证。
- **未加乐观锁（CAS）**：后端 Update/Close 不接收也不校验 `expectedRevision`；前端列表行虽带出 revision，编辑提交时未回传。原因：本轮范围限定回执真实化，合同扩展需另立评估；不造假冲突行为。
- **`deleteBanner` 回执不含版本**：后端保持 `{deleted: true}`，前端以 `revision: null` 显式回执；未为删除动作扩写响应实体版本。
- **未做 E2E**：按简报要求，前端浏览器 / 管理员会话端到端流程不在本轮。
- **未改动**：`saveAccess`、channels/models 回执、billing、identity、use-admin-action 之外的无关区域；未新增表；未调整公告/横幅既有状态机、排序、时间窗等业务语义。

## 6. 共享文件冲突点

- `web/src/app/adapters/admin-capability-ports.ts`：与 access / channeladmin / billing / identity 等 lane 共享。本轮改动集中在文件内 mail 段（`getEmailConfig/saveEmailConfig/sendTestEmail`）与 announcements/banners 段（列表行映射、五个写动作、`deleteBanner`）；其它 lane 若在同文件改访问设置 / 渠道 / 计费 / 用户回执，合并时按函数级分区处理，注意不要覆盖彼此的 `revision` 透传。
- 后端无跨 lane 共享改动：mail 与 announcements 包自洽；`assembly/slice1.go` 本轮未改（revision 随既有 store 通道透传，无需新接线）。
