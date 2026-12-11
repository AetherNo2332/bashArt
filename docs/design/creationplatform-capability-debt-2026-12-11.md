# creationplatform 能力重合技术债台账（2026-12-11）

> 性质：正式技术债登记。发现来源：[专项探查报告](./creationplatform-capability-overlap-recon-2026-12-11.md)（commit `15f4a40f3`）。
> 状态：**待收敛**。以下条目全部未修复，任何阶段交付说明不得写成"已解决"。
> 标注：**【事实】** 可由 `file:line` 复核；**【开放】** 需人工裁决；**【推断】** 基于事实的判断。

## 裁决约束（用户 2026-12-11 澄清 + git 历史复核，收敛前必读）

### 包演化事实（git 证据）

| 包 | 最早落地 | 性质 |
|---|---|---|
| `generation` | `7ce967df0`（2026-09-11 拆分）；`5b41ee7f2`（11-02 生成合同/deps 大量落地） | capability（`package_roles.go:48`） |
| `creationplatform` | `bc726f005`（11-05 创作平台 SDK 合同）；`a41b739d5`（12-08 从 `internal/app` 抽出独立包） | business_domain（`package_roles.go:61`） |
| `task` | `1e6832c76`（12-05 登记 domain 角色、迁入门面） | capability（`package_roles.go:53`） |

`a41b739d5` 显示 CP 的 `IdempotencyReplay` / `BuildQuote` / `rules.go` 是 12-08 从 `internal/app` **原样抽出**的；而 task 控制面 12-05 才刚独立。**结论**：CP 是项目原有业务逻辑（其根可追溯至 11-05 甚至更早的 `internal/app`），`task` 与 `generation` 是近半个月重构新建的目标能力包。重复实现的根因是**建包迁移时两边从同一段历史代码分叉，各取一份、未做单向收敛**，而非某个包刻意抄袭另一个。

### 由此确定的收敛方向

1. **默认权威方 = `generation` / `task` 能力包**：它们是本次重构明确的目标归属，CP 侧重复实现原则上应收敛为对能力包门面的消费。
2. **但禁止机械删除**：`IdempotencyReplay` 等 CP 规则比 task 控制面独立更早，且可能带有能力包尚未覆盖的业务语义（业务键命名空间、费用上限、CreationRun 会话作用域）。每条债务收敛前仍必须做**逐项语义对比**：CP 实现处理了哪些能力包未覆盖的输入 / 约束 / 作用域。
3. **先补接收方、再删源方**：若对比发现 CP 侧逻辑更完整（能力包缺失该能力），收敛方向是把 CP 逻辑搬入能力包，而不是删 CP；若能力包已覆盖，则 CP 改为薄门面消费。
4. **特例保留**：`submission_scope.go`（审批范围）、`CreationRun` 会话 lease、报价/费用授权等创作域专属不变式，能力包无对应规则，保持现状（见"已排除"表）。
5. 收敛必须补专项负例，锁定两侧行为等价或明确差异边界。

## 分层复核后的定性（2026-12-11，见 `model-capability-layering-recon-2026-12-11.md` §6）

专项分层探查把"model 能力"拆成四层事实：字段目录（generation 唯一真相）、值域配置（channeladmin 写 + model 持久化，单向消费）、判定口径（generation）、协议选择（logicalmodel/provider）。多数看似重合处其实是**分层消费**，不是第二份真相。目标分层见分层报告 §6.1（task 为独立控制面，不与 model 能力线交叉；creationplatform 定位为域编排 / 合同适配层，非能力包）。

据此，本台账条目重新定性：

| ID | 原定性 | 分层复核后定性 | 处理 |
| --- | --- | --- | --- |
| CPDT-01 | 视频操作推导双真相 | **维持**——真能力重合，且口径已分叉 | **暂不施工，仅登记为技术债**（用户裁决 2026-12-11，见下） |
| CPDT-02 | 幂等第二套 + 依赖倒挂 | **降级**——CP 幂等属业务键作用域（域职责），与 task 控制面作用域不同；真正要处理的仅是 `task/idempotency.go:9` 错误码依赖倒挂（O3 baseline） | 幂等保持现状；仅按既有 O3 baseline 处理依赖，不单独立债 |
| CPDT-03 | legacy 键表漂移 | **维持**——真能力重合 | P2 收敛 |
| CPDT-04 | 能力集合第三份 | **维持**——真能力重合（第四份手写） | P1 收敛 |

**已排除的"疑似重合"以分层报告 §6.2「保持」表为准**：报价/费用授权、状态只读投影、CreationRun lease、参考资源归属、审批范围校验、图片操作薄封装、指纹委托均为域职责或合理薄封装，不下沉、不算债。

## 债务总览（分层复核后）

| ID | 标题 | 等级 | 门禁 | 归属 | 退出阶段 |
| --- | --- | --- | --- | --- | --- |
| CPDT-01 | 视频操作推导双真相且口径已分叉 | P0（暂缓施工） | 硬（行为一致性） | generation + creationplatform + 消费点 | 用户裁决：仅登记为技术债，暂不施工 |
| CPDT-03 | legacy 参数键表手写漂移 | P2 | 软（字段一致性） | generation 目录 + creationplatform | 汇总前 |
| CPDT-04 | 能力集合第四份定义 | P2 | 软（集合一致性） | generation + creationplatform | 汇总前 |
| O3 | `task/idempotency.go:9` 错误码依赖 creationplatform | P1 | 架构守卫（baseline 只降不升） | task | 按既有 baseline |

## CPDT-01 视频操作推导双真相且口径已分叉（P0）

- **现象【事实】**：`creationplatform.DeriveVideoOperation`（`backend/internal/creationplatform/operation.go:37-64`）按参考种类 / 角色推导操作名，不看模型能力；首尾帧一律归 `image_to_video`。`generation.SelectVideoOperation`（`backend/internal/generation/media_operation.go:20-44`）按 `operations/defaultOperation` 与参考数量选，普通图片归 `reference_to_video`。两者被同一文件的两条分支分别调用（`creationplatform/agentadapter/runops/video.go:24-29` 与 `:50-64`），另 `workbench/tasks.go:244`、`shortplay/service_image.go:229,256` 使用 CP 版。
- **根因【开放】**：【推断】建包时两套并行保留；**必须先确认 CP 版带参考角色 / 首尾帧语义是否是 generation 版缺失的先进逻辑**，再决定合并方向。
- **影响**：同一参考素材场景，不同入口会推出不同操作名，属用户可见行为分叉；现有测试只锁 canvas↔generation 字段镜像（`canvas/contract/catalog_test.go:20-55`），发现不了 CP 侧漂移。
- **当前临时方案**：保持现状，禁止新增第三份推导。
- **施工状态【用户裁决 2026-12-11】**：**暂不施工，本条仅作为技术债留存**。分层报告 §6.2 原将其列为 P0 收敛动作，用户明确本批不派工、不进入当前施工队列；保留完整的分叉事实、证据与退出条件，待后续专项排期再启动。修订时不预设合并方向，仍按下方"先补接收方、再删源方"约束执行。
- **退出条件**（暂不触发）：唯一来源确定；`SelectVideoOperation` 接受参考角色 / 首尾帧输入并覆盖 CP 版全部用例；消费点改调同一门面；补"推导唯一来源"负例。
- **门禁**：硬（行为一致性）——仅在启动施工时适用。

## CPDT-02 幂等回放 —— 分层复核后撤销本条（P1）

- **分层复核结论（2026-12-11）**：原定性"幂等第二套"**撤销**。分层探查确认 CP 的 `PlatformSubmission` + `IdempotencyReplay` 是**业务键作用域**的幂等（带业务归属 / 费用上限 / 业务键命名空间），与 task 控制面 owner / consumer / target 作用域的幂等**作用域不同、职责不同**，属 creationplatform 域职责（见分层报告 §6.2「保持」表），不是能力重复。
- **保留的唯一债务 = O3 依赖倒挂【事实】**：`task/idempotency.go:9` import `creationplatform`（仅错误码引用），已在 `backend/internal/architecture/capability_dependency_baseline.json:202-204` 登记为 O3 债务。与幂等策略无关，是错误码类型归属问题。
- **处理**：幂等双实现保持现状，不下沉、不合并；`task/idempotency.go:9` 改中性错误类型后清 baseline 条目，按既有 O3 baseline 流程走，不单独立 CPDT。
- **门禁**：架构守卫（capability_dependency baseline 只降不升），非幂等硬门禁。

## CPDT-03 legacy 参数键表手写漂移（P2）

- **现象【事实】**：`creationplatform/application/application_legacy_1.go:225-233` 的 `creationSafeConfig` 手写 16 键白名单；`task_intent_validation.go:65-71`、`submission_scope.go:25-41` 另有规格键清单。与 `generation.CapabilityOptions()`（`capability_catalog.go:70-90,94`，canvas 合同由 `catalog_test.go:20-55` 双向锁定）不一致：缺 `imageResolution / imageParameters / audio*`，多 `count` 等非能力键。
- **根因【开放】**：`count` 是画布拆单数（目录明确 `ContractField:false`，`capability_catalog.go:78`），语义故意不同，不应混进模型能力；其余缺项【推断】为建包后新增能力未回流 CP 表。
- **当前临时方案**：保持现状，禁止新增手写键表。
- **退出条件**：CP 键表由 generation 目录派生；`count` 显式标为域字段；补"CP 参数键 ⊆ generation 目录"负例。
- **门禁**：软（字段一致性）。

## CPDT-04 能力集合第三份定义（P2）

- **现象【事实】**：`creationplatform.Capability.Valid()`（`contract.go:29-35`）自行枚举 `text/image/video/audio`；generation 侧权威为 `NormalizeCapability`（`capability_match.go:14-22`）与目录（`capability_catalog.go:70-90`）。
- **根因【开放】**：低风险重复；收敛前确认 CP 合同枚举是否承载了额外平台语义。
- **当前临时方案**：保持现状。
- **退出条件**：CP 委托 `generation.NormalizeCapability`，消除第三份集合定义。
- **门禁**：软（集合一致性）。

## 已排除的疑似重合（不登记为债）

| 项 | 判定 | 证据 |
| --- | --- | --- |
| 第二套生成执行引擎 / 协议直连 | **不存在**；CP 最终走 `generation.Engine.Execute`（`step16_task_worker.go:88`） | 探查报告 §5 |
| 状态机 / 终态 | CP 只有只读投影 `facts.go:74-112,144-186`，复用 `task.UpstreamSubmitted` 等判定（`store/facts.go:32-41`） | 探查报告 §3 |
| worker 租约 | `run_actions.go:38-47` 的 45s lease 属 CreationRun 会话，非 task worker lease | 同上 |
| 路由 / 计费触发 | CP 只做报价 / 上限，不解析渠道协议、不写计费状态 | 同上 |
| `task_intent_validation.go` / `submission_scope.go` | 层级不同 / 创作域专属不变式，task 无等价规则 | 探查报告 §3.1 |
| 图片操作推导 | `operation.go:32-35` 是 `imageop.DeriveImageOperation` 的薄封装 | 探查报告 §2 |

## 收敛纪律

1. 按 ID 逐条收敛，一次只动一条；每条单独 commit（中文 message + hash），默认不 push。
2. **先补接收方能力，再删源方实现**；禁止反向。
3. 收敛涉及 `generation` / `task` 能力包时，同步跑 `go test ./internal/architecture/...` 与 baseline 检查；baseline 只降不升。
4. 用户裁决为"开放"的条目，若语义对比后判定 CP 逻辑更完整，需在债务条目下补记裁决依据与反向搬迁记录，不得静默处理。
5. 汇总全量转绿后才可关闭债务；阶段专项通过不得关闭。
