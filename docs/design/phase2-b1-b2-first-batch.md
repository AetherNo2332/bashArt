# Phase 2 第一批：兼容投影与 Agent 编排归位

起点：`codex/composition-guard-wiring`，`1b05ecacca2ddc049252a1191599f68a6690924a`。沿用原工作树，只本地提交，禁止 push。设计依据为 `bootstrap-teardown-and-cmd-guard-plan-2026-12-10.md` 的 B1/B2；原设计初稿行数由已提交 G5 基线校正为 200 文件、35,828 行。

## 目标与边界

本批完成单一兼容投影边界、媒体 dispatch 状态事务所有权收口，以及首批至少 18 个 `cloud_agent_*` 生产文件的真实领域归位。目标 bootstrap 清单不超过 182 文件，所有 G1–G8、O3、协议 map 与媒体边界额度只减不增。Host 的完整私有 checkpoint 不整体平移到新包；领域仅接收操作所需的类型化事实或不透明 JSON，返回决定、事件或比较式 checkpoint patch。

不创建新的统一编排中间层，不通过合并文件冒充领域拆解，不迁移其他业务消费者，不运行业务全量测试。组合根、共享门面、基线、版本和文档由集成者统一修改。

## 现象、根因与责任

1. 工具结果跨 `RawMessage` 后，数字、对象数组及能力约束失去历史具体类型。多个 bootstrap 文件各自补投影，导致兼容规则分散。兼容形状属于组合边界，集中到既有 `cloud_agent_event_payload.go`，领域导出协议保持强类型或 Raw JSON。不同数字策略独立保留，不能将 int64 计费值先解成 float64。
2. `advanceCloudAgentMediaBatchControl` 先用独立仓储 mutation 保存整份 Calls、CallIndex、PiToolBatchTaskID，再调用 mediaflow.ControlBatch 更新 batch.CallID。两次事务导致中间 dispatch 状态可提交、增加 CAS 窗口。mediaflow 在同一运行事务内产生显式比较式 attachment patch，并和批次状态、回执及事件一次提交；Calls 不加入 mediaflow 的通用 ownedFields。
3. Context、Pi、恢复文件混合规则、状态应用、仓储与业务尾部。通用规则归现有 `internal/agent` 子包，画布语义归 `canvas/agentadapter`；实际事务、端口实例与进程依赖留组合根。`internal/agent` 不得导入包含 platform 在内的业务域。

## 契约与硬门禁

- 2026-12-11 用户裁决：取消单文件 600 行硬上限及对应 `file_lines` 基线；不为文件行数拆文件或压缩排版。函数 120 行、圈复杂度 20、G5 文件清单/总行数收缩及其他边界守卫保持不变。下文快照中的 600 行处理要求仅记录历史，不再适用。
- 现有 owner/run/revision/lease 事务验证保持；不得从请求或 checkpoint 反推全权身份。
- dispatch attachment 比较持久基线与提议状态，核对当前 cursor、call ID 和调用正文；拒绝凭调用参数制造不存在的 dispatch。保存未知原始 call 字段和其他 checkpoint 字段。
- 回放不得重复回执、任务、计费或重试扣减；控制失败必须回滚 attachment 和批次变化。媒体工厂失败继续 fail-closed。
- owned document read、reference migration gate、依赖工厂检查、事务写入的顺序保持；事务内还需复核文档是否恢复为旧格式。
- 空 pending generation 在检查媒体依赖前返回无变化；声明式 fixture 显式提供 ExecuteCachedAgent。

## 分片与集成顺序

1. 合入 stash 两处合理修复，保留 stash 到验收后；收敛兼容 DTO/codec。
2. 并行扩展现有 context/sessionpreset、runtime/sessionprewarm、pi、vision、canvasruntime/runops、mediaflow 的互斥写域。
3. 集成者应用精确 bootstrap 替换，删除已无真实责任的源文件，保留薄事务/仓储端口；纯规则测试随 owner 归位。
4. 架构检查后仅删除或降低已有基线条目，不接受新 ID 或迁移额度。
5. 本地提交，最终提交同步 VM3 运行五项快速必检，并记录迁出清单、实际计数及未覆盖项。

## 债务与阶段退出

| ID | 状态 | 现象与归属 | 临时方案/门禁 | 退出条件与负责人 |
| --- | --- | --- | --- | --- |
| P2-B1-VERIFY | 待验证 | dispatch 原子性、回放与迁移先后负例属于 mediaflow；本批用户仅授权五项快检 | 新增负例随域实现，尚未执行；相关硬门禁不得据编译推定通过 | 集成者报告实际覆盖；行为证据不足时明确阻断硬门禁退出，协调专项验证范围 |
| P2-B2-REMAINDER | 未完成，阻断本批退出 | 当前仅删除 1 文件；Pi session/transcript CAS、piCompletionHost、ToolState 双向同步及媒体/视觉绑定仍占据候选文件 | 当前只交付部分规则归位；完整 checkpoint codec 暂留 bootstrap，不迁移额度或合并文件冒充删除 | 集成者继续建立真实操作 owner 与窄事务能力，删除至少另外 17 文件并达到 182 上限；下一施工片按下文划分 |

仅在实际迁出、契约编译、依赖守卫、适用硬门禁和最终五项快检均有证据时声明阶段完成。全量业务回归、PostgreSQL/Redis/Provider 烟测留到拆解后的汇总验收，不能由本批专项代替。

## 验证计划

全部 Go 命令经 `.local/pr9_vm.py` 在 VM3 执行，并发 `-p 4`：改动生产/测试 Go 文件 gofmt；`go test -p 4 -count=1 ./internal/architecture/... ./cmd/check-architecture-baseline/...`；`go run ./cmd/check-architecture-baseline --base origin/main`；`go vet -p 4 ./...`；`go build -p 4 ./...`。不运行重型业务全量测试。最终结果待施工后补入。

### 中间快照证据（不代表最终提交验收）

- 首个同步快照的 build 通过。architecture 扫描只报告三项已解决的 composition 债务仍在基线，需要删除；architecture 套件因此失败，check-architecture-baseline 命令包测试通过。
- 第二个同步快照的 build 失败：`cloud_agent_runtime.go` 仍调用已删的 `stripCloudAgentPlanBlock`。vet 因前序 build 失败未执行。修复交由 context owner，需重新验证。
- 第三轮 architecture 发现 Context 快照别名引入的依赖环及 Pi 路由边界间接暴露 GORM；当前已分别恢复纯类型及移除 Host-bearing 端口。后续 build 因 VM3 `/` 根分区满而在链接时报 no space，清理范围限定为本任务专用 GOCACHE 后重跑 build 成功。
- architecture 的 HEAD 清单测试有意扫描已提交树，未提交删除在提交前会与已收紧清单冲突，须在本地提交后复验，不能改测试消音。格式化后 Pi turn 文件超过 600 行，交原 owner 消除重复；不通过压缩行或增加额度解决。
- 第六轮 build 通过后，vet 尚在运行时清理 GOCACHE，导致缺失缓存错误，该次 vet 结果作废。改为串行后的第七轮 vet 通过；这些仍是中间快照证据。
- 已实际删除 `cloud_agent_stuck.go`；启动绑定使用既有消息、操作与 watchdog owner，保留原启动顺序及错误日志。删除后生产文件数暂为 199，尚未达到本批 182 上限。
- 恢复分片的五文件已接入领域规则，但仅部分责任下沉；整文件删除为 0。不得据新增 API 或包装数量声称 B2 完成。
- 视觉投影采用位置替换及追加消息，保留未改变消息的 Go 对象与具体数字类型。Context 同样通过原消息索引保留未修改消息，避免全量 JSON 往返造成兼容退化。
- 新增媒体原子性、CAS、回放、未知字段、报价精度负例与迁移后的纯规则测试尚未执行。静态评审未报告 B1 的 P1/P2，但不替代运行证据，`P2-B1-VERIFY` 仍未关闭。

### 剩余写域与下一步

1. Pi 操作：checkpoint、compaction、native-compaction、skill-file、snapshot、turn 共六文件，仍有 transcript/session CAS、业务完成副作用及 `piCompletionHost`。在 Pi 中建立操作 owner，组合根注入 lease/read/mutate/save 能力；不得把 Host 包装移名后声称操作归位。
2. Context 工具状态：budget、frame、compaction、pressure 四文件；`cloudAgentContextCompaction` 与 Pi RequestedCompaction 字段不一致，保留操作局部投影。去除 `cloudAgentToolHost` refresh/writeback 镜像后再删除 trampoline。
3. Runtime 与媒体：output-recovery、empty-output、step-timeout、usage-anchor、preflight 五文件仍有 director 事务绑定、终态历史、媒体回写与 prewarm 执行绑定；领域返回 patch，仓储事务能力由组合根注入。
4. 视觉两文件：historical-images、vision-tail 的位置投影已接入，但节点授权、媒体准备、持久 checkpoint 接线尚在宿主；不能简单搬到 `agent` 造成业务依赖。

以上 17 文件加已删除 stuck 可构成原 18 文件候选集，但仅是继续施工坐标，不能当作已删除清单。撤销或继续施工均以本地提交为边界，保留 stash `411028c830f6504d6eb3dc850d2487e459c01391`；未 push。
