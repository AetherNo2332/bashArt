# 迁移执行手册（Runbook）

本文件写清 Studio → world-model 数据迁移的**操作步骤、判定条件与回退方式**。它是执行清单，不是授权：任何一步的落地都需要用户当次确认，生产操作另一次审批。

工具与合同见 `api-data-map.md` §8；已验证与未验证的边界见 `validation-log.md`。

## 0. 适用范围与前置事实

| 事实 | 现状 |
| --- | --- |
| 源库引擎 | PostgreSQL 17.11（2026-11-24 副本实测） |
| 源库规模 | 172 张表；用户 18、邀请 23/使用 13、资源 1274、素材 1457、任务 1151、订单 1089、积分流水 2497、API 日志 2759、Agent 事件 4371 |
| 源库账本 | 主 109 项（v1–v110，缺保留号 v44）+ `yingce_schema_migrations` 4 项 |
| 副本 | 已确认可 `pg_restore` 成功（`--exit-on-error` 退出码 0） |
| 目标结构 | v129（`CurrentSchemaVersion`，已在 PostgreSQL 17 建库并用真实副本跑通导入） |
| **未知项** | 该副本对应哪个环境、是否脱敏、切换窗口、是否有持续写入 |

未知项未落实前，**不得**对生产执行第 3 步及之后的动作。

## 1. 准备（不影响生产）

1. 取一份新的全量副本，确认 `pg_dump` 版本与目标集群兼容。
2. 在隔离环境恢复该副本（独立容器/实例，`--network none`，数据卷独立，dump 目录只读挂载）。
3. 准备目标库：新建空库，跑 `migrate-schema up`，确认 `{"current":129,"expected":129,"ready":true}`。
4. 写两份连接配置 JSON（`source.json` / `target.json`），凭据只放文件，不放命令行。
5. **复制源站 `.settings-key` 到目标数据目录**。源库有若干配置与渠道密钥以 `enc:v1:` 加密保存，
   目标没有同一把密钥就解不出来；`inspect` 会统计并告警（真实副本：5 项配置 + 18 个渠道）。
   缺密钥不是"少个字段"，而是 `/api/auth/settings` 直接 500、登录页打不开。详见第 9 节。

## 2. 预检（只读，可反复）

```bash
migrate-studio inspect --source-config source.json --report-dir reports/
```

判定：

- `status=passed` 且 `sourceKind=studio` → 继续。
- 出现 `missing_ledger` / `missing_yingce_ledger` / `incomplete_ledger` / `unexpected_migration` → **停止**。来源不是已知的 Studio 形态，不要猜、不要改账本。

```bash
migrate-studio plan --source-config source.json --target-config target.json --report-dir reports/
```

判定：

- `needModelTables > 0` 且这些表在源库有数据 → **停止**。目标还缺表，先补模型与迁移。
- `unsupportedItems` 逐条确认原因可接受（目前是两张账本与上游 Pi 会话表）。

## 3. 维护窗口内：停写与备份

1. 应用进入维护模式，停止新写入（停 web/backend 写入口或切只读）。
2. 排空任务队列：确认没有运行中的生成任务、没有排队中的 Agent 运行。
3. **最终备份**源库与资源存储快照，记录备份位置与校验值。
4. 记录停写时刻（`T0`）与最后一条业务记录 ID/时间。

## 4. 导入

```bash
migrate-studio import \
  --source-config source.json --target-config target.json --report-dir reports/ \
  --import-id <环境>-<T0 时间戳> --expected-target-schema 129 --batch-size 500
```

判定与重试：

- 退出码 0 且 `status=passed` → 进入第 5 步。
- 退出码 1 且报 `target already holds business data: target is owned by import <别的 id>` → 目标已被另一次导入占用，**不要换 id 重来**，先确认该目标的来历。
- 中断（进程被杀、断连）→ 用**同一个** `--import-id` 重跑；每批与进度在同一事务提交，重跑靠 `ON CONFLICT DO NOTHING` 不产生重复行。
- 导入会把 Studio 的运行记录（`cloud_agent_executions`）统一标记为归档：保留审计，但不出现在当前 Agent 会话历史里。
  不要事后手工取消归档——fork 运行时表与 Studio 的列语义不同，取消归档会让这些行有可能被重新领取。
- 报 `table(s) need a model before import` → 回到第 2 步，不要强行导入。

## 5. 核验

```bash
migrate-studio verify --source-config source.json --target-config target.json --report-dir reports/
```

判定：

- `status=passed`（退出码 0）→ 行数、主键身份集合、财务金额合计三项一致。
- `countErrors` 非空 → 逐条看：行数不符或主键集合不同，都说明导入不完整或被改写，**停止切换**。
- `financialErrors` 非空 → 金额合计不符，**停止切换**。不允许用调整金额"凑平"。

**本工具不覆盖**：外键级引用完整性、资源文件真实可读性。这两项必须另外人工核验（见第 6 步），不能因为 `verify: passed` 就认为迁移完整。

## 6. 人工补验（工具不覆盖的部分）

1. 按 `docs/migrations/studio-world-model/source-baseline.md` §9.2 的 17 张 Studio 独有表逐项确认是否已按计划移植；缺表即视为未完成。
2. 抽样打开真实画布：确认世界/预演信息、节点媒体、历史可读。
3. 抽样访问资源文件：确认对象存储地址与权限可用，不是只有数据库记录。
4. 抽样核对订单与积分流水：金额、币种、冻结/实扣/退款与原流水对得上。
5. Agent 历史：确认用户可见对话已保留；旧 Pi JSONL 若无法安全续跑，标为历史只读并建新会话，不伪造续跑。

## 7. 切换

前置条件全部满足才可切：

1. `inspect`、`plan`、`import`、`verify` 四步结论都是 passed。
2. 第 6 步人工补验无未解决项。
3. 停写期间的增量已确认（`T0` 之后没有新写入，或已按同一导入身份补入）。

切换动作：

1. 部署目标版本（v129），指向新库。
2. 保持旧应用与旧库**只读可达**，不删除、不改写。
3. 冒烟：登录、画布打开/保存、任务提交、资源访问、Agent 事件流。
4. 恢复写入口。


## 8. 失败与回退

| 失败点 | 处理 |
| --- | --- |
| 第 2 步预检不通过 | 不写任何数据，终止；来源形态问题交回分析 |
| 第 4 步中断 | 同一 `--import-id` 重跑续跑；不要换 id |
| 第 4 步某表报错 | 修模型/迁移后重跑；目标未被其他 id 占用时可继续 |
| 第 5 步核验失败 | **停止切换**，保留目标库现场用于排查，不删除 |
| 第 7 步切换后冒烟失败 | 回退到旧应用 + 旧库；旧库与资源快照在窗口内不可动 |
| 新系统已产生写入后才发现问题 | **不能**简单恢复旧快照——会丢新交易。必须先停写、核对增量、再决定前滚修复或双向对账 |

PostgreSQL 模式下后端**强制要求 `REDIS_URL`**，缺了会直接退出（`PostgreSQL 多实例模式必须配置 REDIS_URL`）。切库前先确认 Redis 可用，否则会把「配置缺失」误判成「数据切换失败」。

回退 = 把连接串指回原库并重启（已实测可恢复服务）。回退所需的三个东西必须同时在手：
旧应用镜像、旧数据库（或最终备份）、匹配的资源存储快照。**只有镜像回退不构成回退。**

## 4.5 存储配置跟着设置一起迁移（实测踩到，必须提前决定）

`system_settings.oss` 与相关存储配置会随数据一起搬到目标库，所以**目标实例启动后立刻就在用生产对象存储**。
部署演练里上传了一张 77 字节的测试图，它直接写进了生产桶（`studiobb` /
`https://cn-nb2.rains3.com`，key 前缀 `studio-assets/`），而不是落在本地目录。

上线前必须二选一：

1. 切换前把 `oss` 等存储设置改成目标环境自己的桶/账号（推荐），再放开用户写入；
2. 或明确接受两个实例共用一个桶，并确认 key 前缀不会互相覆盖。

演练里那条资源记录已从演练库删除；对象本身留在生产桶里需要单独清理（清理要动生产存储凭据，
属于需要授权后再做的动作）。

## 9. 设置密钥不随迁移走（实测踩到）

`migrate-studio` **不搬运** `.settings-key`，这是刻意的安全边界：密钥不是业务数据，工具也不该复制秘密。
但源库里存在依赖它的字段：

- `system_settings` 里以 `enc:v1:` 保存的值（SMTP 密码、第三方集成密钥等）；
- `model_channels` 的 `api_key` / `secret_key`。

真实副本上的统计（`inspect` 现在会打印）：

```
WARN 源库有 5 项配置与 18 个渠道使用设置密钥加密；迁移不搬运 .settings-key，
     上线前必须手动同步源密钥，否则邮件/渠道/OAuth 等能力在目标端不可用
```

### 症状（已在模拟迁移中复现）

目标端用新的（自动生成的）密钥去解源站密文会失败，而 `PublicAuthSettings` 会把这个错误原样上抛：

```
GET /api/auth/settings -> 500 {"code":500,...,"reason":"internal"}
```

登录页依赖这个接口，所以**整站登录页直接崩**，不是"邮件功能不可用"这种局部降级。

### 因果验证

在隔离的目标库上把这一个字段的密文去掉（`#- '{password}'`），同一进程立刻恢复：

```
改前：500 internal
改后：200 {"emailRegistration":true, ...}
```

说明失败与迁移的行数据无关，纯粹是密钥不匹配。

### 处理方式

1. 迁移前复制源 `.settings-key`（首选）；或
2. 迁移后在后台重新录入相关密钥（SMTP、渠道、OAuth）。

**不在迁移工具里自动搬运密钥**，也不把它做成"解密失败就当没配"的静默降级——那会把密钥被换掉/被篡改
这类安全事件伪装成"功能未开启"。

## 10. 启动版本门禁（已实测）

| 新库版本 | `CANVAS_AUTO_MIGRATE` | 行为 |
| --- | --- | --- |
| 等于程序期望值（129） | 任意 | 正常启动 |
| 高于程序期望值 | 任意 | 退出 1，提示拒绝旧程序连新库 |
| 低于程序期望值 | `false` | 退出 1，提示先执行 `migrate-schema up` |
| 低于程序期望值 | `true` | 自动升级后启动 |

## 11. 已完成的演练（不要再当成待办）

| 演练 | 结论 |
| --- | --- |
| 真实副本四段工具 | 172 表、114,594 行；`inspect→plan→import→verify` 全 passed；169 张搬迁表逐行 0 差异 |
| 中断续跑 | 30,000 行在 3 秒时被 kill（停在 1,800 行、状态 `running`），用同一 `--import-id` 重跑后 30,000 行，`count(*)==count(distinct id)`，verify 通过 |
| 备份与恢复 | `pg_dump -Fc` → drop → `pg_restore`：版本 v129、账本 122 行，启动门禁与 verify 均通过 |
| 服务进程门禁 | PostgreSQL + Redis 实跑：匹配 200；库版本过高/过旧均 fail-closed；落后库开自动迁移自动升级；回退指针指回旧库后恢复 200 |

## 12. 仍然必须人工完成的部分（工具不覆盖）

- 抽样打开真实画布：世界/预演信息、节点媒体、历史可读。
- 抽样访问资源文件：对象存储地址与权限可用，不是只有数据库记录。
- 抽样核对订单与积分流水：金额、币种、冻结/实扣/退款与原流水对得上。
- 外键级引用完整性。
- 切换窗口内并发写入的竞争场景。
- 前端与 Agent Worker 的端到端（画布打开、生成、Agent 运行、SSE 断线重连）。
