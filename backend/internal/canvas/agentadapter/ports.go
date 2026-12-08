package agentadapter

import (
	"context"
	"encoding/json"

	"yingce/backend/internal/identity"
)

// 本文件只声明 Canvas 域内的窄端口与公共 DTO。端口由组合根注入，消费者
// （app 的 Agent 运行态）只拿这里定义的类型，不把运行状态机塞进画布域。
// 所有方法都接收已铸造的 identity.Principal；消费者不得自造 Principal 或从
// 请求正文、binding 行反推 owner。

// CanvasRef 是画布身份与归属：OwnerID 必须来自服务端记录，不接受客户端传入。
type CanvasRef struct {
	CanvasID string `json:"canvasId"`
	OwnerID  string `json:"ownerId"`
}

// NodeRef 是节点目录级只读视图，不携带服务端私有值。
type NodeRef struct {
	ID     string `json:"id"`
	Type   string `json:"type,omitempty"`
	Title  string `json:"title,omitempty"`
	Locked bool   `json:"locked,omitempty"`
}

// CanvasSnapshot 是一次授权读取拿到的画布身份、修订与节点目录。
type CanvasSnapshot struct {
	Ref      CanvasRef `json:"ref"`
	Revision int64     `json:"revision"`
	Nodes    []NodeRef `json:"nodes,omitempty"`
}

// ToolCall 是门面接收的一次工具调用；Arguments 保持原始 JSON，不在适配层改写。
type ToolCall struct {
	ID        string          `json:"id"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

// ToolStep 是一条命令步骤的窄回执。
type ToolStep struct {
	Name   string `json:"name,omitempty"`
	Status string `json:"status,omitempty"`
	Output string `json:"output,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ToolResult 是工具执行回执；Data 只放调用方需要的结构化补充。
type ToolResult struct {
	Output string          `json:"output,omitempty"`
	Steps  []ToolStep      `json:"steps,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// NodeWriteRequest 是节点写回请求：ExpectedRevision 必须等于写入时读到的快照修订。
type NodeWriteRequest struct {
	Canvas           CanvasRef       `json:"canvas"`
	NodeID           string          `json:"nodeId"`
	ExpectedRevision int64           `json:"expectedRevision"`
	Patch            json.RawMessage `json:"patch,omitempty"`
}

// NodeWriteResult 是写回后的画布修订。
type NodeWriteResult struct {
	CanvasID string `json:"canvasId"`
	NodeID   string `json:"nodeId"`
	Revision int64  `json:"revision"`
}

// ApprovalItem 是审批卡的一条稳定 op 条目；OpID 只进审批卡，不进模型回执。
type ApprovalItem struct {
	OpID      string   `json:"opId"`
	Operation string   `json:"operation"`
	NodeID    string   `json:"nodeId,omitempty"`
	NodeTitle string   `json:"nodeTitle,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Details   []string `json:"details,omitempty"`
	Fields    []string `json:"fields,omitempty"`
}

// ApprovalPayload 是逐 op 审批载荷；执行仍重新校验原调用与快照，卡片不授予能力。
type ApprovalPayload struct {
	Kind        string         `json:"kind"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Items       []ApprovalItem `json:"items"`
}

// CommandProjection 是画布命令投影事件的身份。CallID + OpID 稳定，重放同一
// 操作必须命中同一键；Revision 是投影建立时的画布修订。
type CommandProjection struct {
	CanvasID  string `json:"canvasId"`
	RunID     string `json:"runId,omitempty"`
	CallID    string `json:"callId"`
	OpID      string `json:"opId"`
	Operation string `json:"operation,omitempty"`
	NodeID    string `json:"nodeId,omitempty"`
	Revision  int64  `json:"revision"`
}

// ProjectionOutcome 报告投影是否首次落库；Applied=false 表示该键已投影过。
type ProjectionOutcome struct {
	Applied  bool  `json:"applied"`
	Revision int64 `json:"revision"`
}

// CanvasContextPort 由画布域实现：按 principal 加载画布快照并校验归属。
type CanvasContextPort interface {
	LoadCanvas(ctx context.Context, principal identity.Principal, canvasID string) (CanvasSnapshot, error)
}

// ToolExecutorPort 由 Agent 运行态实现：执行一次画布工具调用并返回窄回执。
type ToolExecutorPort interface {
	ExecuteTool(ctx context.Context, principal identity.Principal, call ToolCall) (ToolResult, error)
}

// NodeWritePort 由画布写路径实现：在目标域再次校验归属与修订后写回节点。
type NodeWritePort interface {
	WriteNode(ctx context.Context, principal identity.Principal, request NodeWriteRequest) (NodeWriteResult, error)
}

// ApprovalPort 由 Agent 审批闸门实现：准备期只生成预览与待决策状态，不执行写入。
type ApprovalPort interface {
	PrepareApproval(ctx context.Context, principal identity.Principal, call ToolCall) (ApprovalPayload, error)
}

// CommandProjectionPort 由画布命令投影实现：同一投影键只能生效一次。
type CommandProjectionPort interface {
	Project(ctx context.Context, projection CommandProjection) (ProjectionOutcome, error)
}
