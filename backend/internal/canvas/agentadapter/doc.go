// Package agentadapter 承载 Canvas 域内的云端 Agent 适配契约。
//
// 这里是画布 Agent 的窄端口、DTO 与纯规则落点：画布节点读取、命令词法与命令表、
// 字段文件编解码、审批载荷、命令投影幂等都在本包定义。app 只保留与 Agent 运行
// 状态机耦合的薄转发，通过端口注入本包；本包不 import internal/app，internal/agent
// 仅允许 sessionpresence 消费侧适配器（sessionpresence.go）导入。
//
// 迁移边界（Phase 2 · Stage 2）：
//   - 已收：canvas shell 命令表与词法、文本过滤/格式化、字段文件编解码、
//     画布/节点授权规则、审批载荷归一化、命令投影键与幂等去重。
//   - 仍留 app：读写路径与 Agent 检查点/审批状态机、媒体生成批次、模型解析。
//     它们依赖运行态与 repository 事务，等端口消费者迁移后再下沉。
//
// 未完成债务（由 Coordinator 登记到技术债表）：
//   - S2-CANVAS-01：cloud_agent_canvas_read/command_write/commandrun/run* 仍在 app，
//     依赖 cloudAgentRuntime、repository 事务与媒体批次；退出条件是把
//     CanvasContextPort / ToolExecutorPort 的 app 实现接到读、写、生成三条路径。
//   - S2-CANVAS-02：node_field_* / node_model* 仍在 app，依赖 Service 模型目录与
//     repository；退出条件是模型查询能力包提供消费侧端口。
//   - S2-CANVAS-03：审批闸门与检查点（prepareCanvasOpApproval、写审批落盘）仍在
//     app；本包只提供载荷 DTO 与归一化规则，退出条件是把审批状态机交给运行态端口。
//   - S2-CANVAS-04：character/director/drawing 工具仍在 app；退出条件是先确定
//     canvas 与 drama 的域归属并抽 Store 端口。
//   - S2-CANVAS-05：命令投影幂等目前只有纯规则与 DTO；app 仍依赖
//     canvascommand/plan.PlanState 与 revision CAS，退出条件是 CommandProjectionPort
//     的首个消费者落地。
package agentadapter
