// Package eventsync 提供持久化事件链的只读对齐门面。
//
// 本包只做“读侧对齐”：以领域无关契约暴露既有事件链的 head/cursor/gap/snapshot
// 读面，供消费端续传、gap 早退与 snapshot 冷启动使用。它不发布事件、不写库、
// 不解释 payload 语义，也不绑定任何业务域；具体事件链的查询由各域注入 Log。
//
// 契约与既有设施保持同源：Envelope/Cursor 是 eventbus/contract 的别名，
// ErrReplayGap 与 eventbus 的回放缺口信号同源；catch-up 分类对齐
// canvas/commands 的 contiguous / epochMismatch / missingOrStale /
// resetRequired 语义。cursor 落后于可追溯下界时必须报 gap，绝不假装追平；
// epoch 只做等值比较，不解析、不排序。
package eventsync
