# app 拆解波次台账（2026-12-07 实测）

> 性质：施工台账。约束来自 [app 拆除与抽包/拆包的先后顺序](app-teardown-vs-extraction-ordering.md) 与 [app 拆空规划](app-composition-root-cutover-plan.md)。
> 实测口径：`backend/internal/app` 生产 Go 文件（排除 `_test.go`），`git` HEAD `ffd3db759`。
> 用法：每波开工前重测本表；每波结束必须报告 `git diff --stat -- backend/internal/app` 与本表四列的前后差值。

## 1. 当前基线

| 指标 | 值 | 说明 |
| --- | --- | --- |
| `internal/app` 生产文件 | 634 | 全部是待拆解对象，不是可长期保留的组合根 |
| 直接 import `internal/model` | 386 | 业务编排直接持有持久化实体 |
| 直接 import `internal/repository` | 196 | 业务编排直接持有 GORM 仓储 |
| 直接 import `internal/database` | 0 | 这一层已收口 |
| `app_shrink` 生产文件超限 | 20 | 68 条测试文件超限是 `CreateCloudAgentRun(ctx, ...)` 签名迁移噪声，不计入本台账 |

**根因**：`app` 同时承担组合根、业务编排和持久化适配，`model`/`repository` 因此成为业务代码的直接依赖。拆包必须与 app 拆除同批完成，否则新包会复制同一套耦合。

## 2. 域簇实测

按文件名首段归簇，仅统计生产文件：

| 域簇 | 文件 | import model | import repository | 行数 | 波次 |
| --- | ---: | ---: | ---: | ---: | --- |
| cloud | 261 | 109 | 104 | 56592 | W6（B5，最后拆，内部再分子批） |
| ecommerce | 51 | 42 | 6 | 8841 | W5c（B4） |
| provider | 34 | 18 | 2 | 7538 | W4（B4，media/recovery 同批） |
| drama | 30 | 26 | 7 | 8776 | W5b（B4） |
| agent | 23 | 16 | 9 | 3847 | W7（B5 后，与 cloud 分开） |
| task | 21 | 18 | 4 | 3939 | W0（B2，当前活跃） |
| shortplay | 14 | 11 | 11 | 3794 | W5a（B4） |
| model | 14 | 10 | 2 | 4442 | W7 |
| channel | 13 | 11 | 5 | 2364 | W3（B4，先拆，守卫红项最多之一） |
| admin | 12 | 12 | 9 | 2638 | W3 |
| canvas | 10 | 5 | 4 | 1771 | W2（B3） |
| project | 9 | 8 | 3 | 3397 | W7 |
| creation | 9 | 7 | 3 | 1943 | W7 |
| resource | 8 | 6 | 1 | 1864 | W4（与 assets 能力合并） |
| payment | 8 | 6 | 2 | 1726 | W4 |
| ark | 7 | 6 | 4 | 2292 | W1（B1） |
| text | 7 | 4 | 1 | 1347 | W5c |
| generation | 3 | 1 | 0 | 367 | W1（B1） |
| billing | 2 | 1 | 1 | 220 | W4 |
| 其余单文件簇 | 50 | 约 38 | 约 12 | 约 12000 | 按归属并入 W3–W7，不单独开波 |

> 行数为物理行数，用于判断单波工作量；文件数是硬指标。

## 3. 波次与退出条件

每波 = 新域包 + 删除 `app` 对应实现 + `service` 别名改指 + 守卫登记 + 窄测，同片完成。**同一时刻只允许一波写代码。**

| 波 | 范围 | 前置 | 退出条件（全部满足） |
| --- | --- | --- | --- |
| W0 | B2 task 尾：R6d-2 worker、R6d-3 submit、R6d-4 teardown、R6e、R6f | R6d-1 已提交 | `app/task_*` 净减；`TaskForUser` 旁路清零或登记；`project_id=canvas_id` 双写停止；`TASK-CONTROL-WIRING-01`、`TASK-DELIVERY-01` 关闭 |
| W1 | B1 generation + ark | W0 | `app/model_capability*`、`app/ark*` 删除或只剩门面；`generation` 能力单一真相；app 文件数下降 ≥ 10 |
| W2 | B3 canvas | W1 | `app/canvas_*`、`canvas/tasks` 旧实现退出；`CanvasProjectForUser` 下降；app 文件数下降 ≥ 10 |
| W3 | B4a channel + admin | W2 | 5 个超限生产文件清零（`admin_audit`、`admin_channels`、`channel_*` 三件）；channel 域独立窄跑；app 文件数下降 ≥ 20 |
| W4 | B4b provider + media/recovery + resource + payment + billing | W3 | 4 个超限生产文件清零（`provider_task_recovery`、`task_media_recovery`、`media_transport`、`errors`）；计费 fail closed；app 文件数下降 ≥ 40 |
| W5a | B4c shortplay | W4 | shortplay 适配器接生产 materializer；旧直写退出；app 文件数下降 ≥ 12 |
| W5b | B4c drama | W5a | drama 同上；app 文件数下降 ≥ 26 |
| W5c | B4c ecommerce + text | W5b | ecommerce materializer 闭环；text 编排迁出；app 文件数下降 ≥ 50 |
| W6 | B5 cloud_agent（内部按 conversation / run / storyboard / media / tools 分子批） | W5c | 7 个超限生产文件清零；app 文件数下降 ≥ 200（最终清零） |
| W7 | agent / model / project / creation / 残余单文件簇 | W6 | app 只剩 `service.go` 等登记门面或完全清零 |

## 4. 守卫红项归属

`CAPABILITY-APP-SHRINK-01` 当前 20 个生产文件超限，按波次归属：

| 波 | 文件 |
| --- | --- |
| W0 | `task_media_recovery.go` |
| W2 | `canvas_storyboard_split.go`、`canvas_task_submitter.go` |
| W3 | `admin_audit.go`、`admin_channels.go`、`channel_models.go`、`channel_presentation.go`、`channel_transfer.go` |
| W4 | `provider_task_recovery.go`、`media_transport.go`、`errors.go`、`diagnostics.go`（stale，需下调）、`diagnostics_headers.go` |
| W6 | `cloud_agent.go`、`cloud_agent_conversation.go`、`cloud_agent_run_create.go`、`cloud_agent_run_state.go`、`cloud_agent_runtime.go`、`cloud_agent_storyboard_split.go` |

合计 1 + 2 + 5 + 5 + 7 = 20。每波只允许下调或删除自己文件的额度，不得新增或调高。

## 5. 每波报告模板

```markdown
### W<n> <范围>

- 起始 / 结束 HEAD：
- app 生产文件：<前> → <后>
- app import model：<前> → <后>
- app import repository：<前> → <后>
- app_shrink 超限生产文件：<前> → <后>
- 新域包：
- 删除的 app 实现：
- service 别名改指：
- 真实执行命令与输出：
- 未通过项与债务 ID：
- 是否触碰其他写域：否
```

## 6. 边界

- 本台账只记录拆解顺序与指标，不替代各域施工文档的契约、错误语义和迁移细节。
- 波次可因真实依赖调整顺序，但不得跳过多域并行；调整必须在施工文档和本台账同一提交更新。
- 守卫只减不增；`app_shrink_baseline.json` 的额度下调与代码删除必须在同一提交。
