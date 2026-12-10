package agentadapter

import (
	"errors"
	"strings"

	"yingce/backend/internal/identity"
)

// 授权规则一律 fail-closed：空 principal、空画布、缺失归属、跨用户、
// 未知节点、过期修订和锁定节点都不能被当作允许。
var (
	ErrUnauthorized    = errors.New("画布 Agent 适配：缺少已认证主体")
	ErrCanvasRequired  = errors.New("画布 Agent 适配：缺少画布身份")
	ErrCanvasForbidden = errors.New("画布 Agent 适配：画布不属于当前用户")
	ErrNodeNotFound    = errors.New("画布 Agent 适配：节点不在当前画布")
	ErrNodeLocked      = errors.New("画布 Agent 适配：节点已锁定，不能写入")
	ErrRevisionStale   = errors.New("画布 Agent 适配：修订已变化，请重新读取")
)

// AuthorizeCanvas 校验 principal 对画布的所有权。OwnerID 缺失按拒绝处理：
// 没有服务端归属信息的画布不能靠「看起来是同一个用户」放行。
func AuthorizeCanvas(principal identity.Principal, canvas CanvasRef) error {
	if strings.TrimSpace(principal.ID) == "" {
		return ErrUnauthorized
	}
	if strings.TrimSpace(canvas.CanvasID) == "" {
		return ErrCanvasRequired
	}
	owner := strings.TrimSpace(canvas.OwnerID)
	if owner == "" || owner != principal.ID {
		return ErrCanvasForbidden
	}
	return nil
}

// FindNode 在快照里按 ID 查找节点；重复 ID 取第一条，保持快照顺序。
func FindNode(snapshot CanvasSnapshot, nodeID string) (NodeRef, bool) {
	id := strings.TrimSpace(nodeID)
	if id == "" {
		return NodeRef{}, false
	}
	for _, node := range snapshot.Nodes {
		if node.ID == id {
			return node, true
		}
	}
	return NodeRef{}, false
}

// AuthorizeNodeRead 校验节点属于 principal 的画布快照。
func AuthorizeNodeRead(principal identity.Principal, snapshot CanvasSnapshot, nodeID string) (NodeRef, error) {
	if err := AuthorizeCanvas(principal, snapshot.Ref); err != nil {
		return NodeRef{}, err
	}
	node, ok := FindNode(snapshot, nodeID)
	if !ok {
		return NodeRef{}, ErrNodeNotFound
	}
	return node, nil
}

// AuthorizeNodeWrite 校验写回目标：画布一致、节点存在、修订一致且节点未锁定。
func AuthorizeNodeWrite(principal identity.Principal, snapshot CanvasSnapshot, request NodeWriteRequest) (NodeRef, error) {
	if err := AuthorizeCanvas(principal, request.Canvas); err != nil {
		return NodeRef{}, err
	}
	if request.Canvas.CanvasID != snapshot.Ref.CanvasID {
		return NodeRef{}, ErrCanvasForbidden
	}
	node, err := AuthorizeNodeRead(principal, snapshot, request.NodeID)
	if err != nil {
		return NodeRef{}, err
	}
	if request.ExpectedRevision != snapshot.Revision {
		return NodeRef{}, ErrRevisionStale
	}
	if node.Locked {
		return NodeRef{}, ErrNodeLocked
	}
	return node, nil
}
