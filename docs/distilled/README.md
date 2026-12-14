# 旧仓业务逻辑蒸馏台账总览（Docs Distilled Index）

> **参考旧仓坐标**：`D:/DevProjects/pr10-agent-sdk-v2`（只读基线，严禁修改）。  
> **使用原则**：**业务逻辑与边界条件默认复用旧仓已验证事实（✅），仅重写结构实现、无状态多实例承载以及明确拍板变更项（🛠️）。** 遇到 **❓** 条目必须在落码前人工核对旧代码行或向主控确认，严禁猜测拍脑袋。

---

## 一、蒸馏分册导航（按业务支柱）

| 分册 | 覆盖域（映射新仓落点） | 核心蒸馏内容 |
| --- | --- | --- |
| [01-identity-billing-assets.md](01-identity-billing-assets.md) | `identity`、`billing`、`assets`、`audit`、`policysettings` | 账号与密码 `72B`、PKCE S256 与首管理员门禁；`big.Int` 计价与 Seedance 视频公式、`"income"` 7 类、支付 `yingce.payment/v1`；`7*24h` 宽限、先删物理再删 DB、`moov` 解析、4 处单机状态消除。 |
| [02-task-generation-models.md](02-task-generation-models.md) | `task`、`taskadapters`、`generation`、`logicalmodel`、`channeladmin`、`protocol`、`provider` | `SubmitForPrincipal` 授权前置、三层幂等与并发租约围栏、`RouteAttempt` 三态防重派发、`generation` 轮询/恢复/终态裁定矩阵、SSRF 防护与脱敏。 |
| [03-canvas-project-timeline.md](03-canvas-project-timeline.md) | `modules/canvas`、`modules/project`、`timeline`、`poselibrary` | 原画布写门限/四 Domain 模型/校验约束/快照历史/公开分享脱敏/项目在途保护，并与 **Canvas 2.0（Gen2）** 规则做逐项归并（废弃 `legacymigrate`/`agentadapter`/`previs`/`materializer`）。 |
| [04-drama-workbench-ark-retired.md](04-drama-workbench-ark-retired.md) | `modules/workbench`、`modules/drama`、`modules/critique`、`ark`/辅助域 + **退役域边界** | `drama` 四并发池与单事务 CAS；`workbench` 批次幂等台账；`ark`/`prompts`/`skills`/`inspirations` 规则边界；明确 **`ecommerce*`、`shortplay`、`creationplatform` 彻底退役与断连清单**。 |
| [05-agent-runtime-panel-worker.md](05-agent-runtime-panel-worker.md) | `contracts/agentprotocol`、`agent/`、`capability/agent*`、`tools`/`skills` | 目录与上下文压缩字节预算、`Profile` 限制、队列与 SSE 游标 CAS、`/internal-agent` 协议与 `RunGrant`、M5/M6 断裂实证与 **`cloud_agent_holding` 废弃改造口径**。 |

---

## 二、全域三分法核心裁决速查（与最新绿地裁定同步）

> 下表将旧仓蒸馏结果与 [00-overall-construction-map.md](../greenfield/00-overall-construction-map.md) 最新锁定裁决对齐，避免旧草稿口径与新定稿打架：

1. **已退役（绿地完全不建，只留本文档作边界隔离参考）**：
   - `ecommerce*`（约 1.82 万行）：包括商品、知识库、电商技能及 `workbench` 硬编码 `"ecommerce"` 标签；
   - `shortplay`（约 6,455 行）：包括 `shortplay` 表及独有的「自由画布资产收录（`AdoptShortplayAsset`）」与「角色音色样本（`QueueShortplayAssetAudio`）」（用户拍板**不迁入 `modules/drama`**）；
   - `creationplatform`（`/platform/v1` + `CreationRun` + `/api/creation-runs`）：职责直接拆归 `task`、`generation`、`billing`、`modules/workbench` 与 `Canvas 2.0 + Agent SDK 2.0 + modules/critique`；
   - `platform` 3 方法治理壳、`bootstrap.Host`、`internal/service`、`legacymigrate`、`MigrateLegacyStorage`、`previs/director`、`script/batch-table`、`materializer`/`mediaversions`、`canvas/agentadapter`。
2. **已改判的业务口径（🛠️ 主动修正旧仓问题）**：
   - 僵尸订单阈值统一为 **`15m` 巡检告警 + `40m` 自动退款门槛**（可按能力配置）；
   - `"income"` 流水筛选补齐 **`payment_topup` 与 `referral_commission`**；
   - Agent 计费**彻底废弃 `cloud_agent_holding` 首步占位置换**，改为按每步 LLM 预算直接走标准 `task`/`billing` 预留；
   - 全部 5 处单机内存态（上传配额预留、存储容量缓存、分片上传会话、OSS 熔断器、自动退款退避、Skill 同步锁、Agent 审批账本）Day 0 即转为 DB / Redis 多实例无状态；
   - `Register` 首个管理员并发锁、`ValidatePassword` `<=72B`、`PublicAuthUser` 真实身份返回、`NoRoute` 禁豁免、`FenceClaimed` 失败中止、`ApplyRetryCap` fail-closed、`DERIVE` 区分首尾帧等全部列为硬门禁修复。
3. **方法论补充见**：[05-gen2-impact-and-legacy-distillation.md](../greenfield/05-gen2-impact-and-legacy-distillation.md)。
