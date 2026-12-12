package repository

import (
	"errors"
	"reflect"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/canvas/fieldsource"
	"yingce/backend/internal/model"
)

var ErrCanvasEditLease = errors.New("节点正在其他窗口编辑，或编辑权限已过期；本地草稿已保留")

func (r *Repository) WithCanvasEditProofs(proofs []model.CanvasEditProof) *Repository {
	copy := *r
	copy.canvasEditProofs = proofs
	return &copy
}

func (r *Repository) CanvasEditLeases(userID, canvasID string, now time.Time) ([]model.CanvasEditLease, error) {
	leases := []model.CanvasEditLease{}
	err := r.db.Where("user_id = ? AND canvas_id = ? AND expires_at > ?", userID, canvasID, now).Find(&leases).Error
	return leases, err
}

// Call inside a transaction after locking the parent canvas, including renew/release.
func (r *Repository) ChangeCanvasEditLease(userID, canvasID string, proof model.CanvasEditProof, action, newToken string, now time.Time) (lease *model.CanvasEditLease, resultErr error) {
	defer func() {
		if resultErr == nil {
			r.canvasChanged(userID, canvasID)
		}
	}()
	var current model.CanvasEditLease
	err := r.db.First(&current, "user_id = ? AND canvas_id = ? AND node_id = ?", userID, canvasID, proof.NodeID).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	active := err == nil && current.ExpiresAt.After(now)
	matches := active && current.SessionID == proof.SessionID && current.Token == proof.Token
	if action == "release" {
		if !matches {
			return nil, ErrCanvasEditLease
		}
		return nil, r.db.Delete(&current).Error
	}
	if action == "renew" && !matches {
		return nil, ErrCanvasEditLease
	}
	if action == "acquire" && active && !matches {
		return nil, ErrCanvasEditLease
	}
	if !active {
		current = model.CanvasEditLease{UserID: userID, CanvasID: canvasID, NodeID: proof.NodeID, SessionID: proof.SessionID, Token: newToken}
	}
	current.ExpiresAt = now.Add(30 * time.Second)
	return &current, r.db.Save(&current).Error
}

// LeaseHolder 说明一次画布写入以谁的身份接受编辑租约判定。浏览器写入的编辑凭证由
// WithCanvasEditProofs 随仓储携带（一次请求可覆盖多个节点）；Agent 写入没有凭证。
type LeaseHolder struct {
	Kind string // LeaseHolderBrowser | LeaseHolderAgent
}

const (
	LeaseHolderBrowser = "browser"
	LeaseHolderAgent   = "agent"
)

var (
	browserLeaseHolder = LeaseHolder{Kind: LeaseHolderBrowser}
	agentLeaseHolder   = LeaseHolder{Kind: LeaseHolderAgent}
)

// CheckCanvasEditLeasesDocs checks active edit leases using assembled document maps instead of JSON strings.
func (r *Repository) CheckCanvasEditLeasesDocs(userID, canvasID string, beforeDoc, afterDoc map[string]any, holder LeaseHolder) error {
	if beforeDoc == nil {
		return nil
	}
	oldNodes := canvasLeaseNodesFromMap(beforeDoc)
	var newNodes map[string]map[string]any
	if afterDoc != nil {
		newNodes = canvasLeaseNodesFromMap(afterDoc)
	}
	return r.checkCanvasEditLeaseNodes(userID, canvasID, afterDoc != nil, oldNodes, newNodes, holder)
}

func (r *Repository) checkCanvasEditLeaseNodes(userID, canvasID string, hasAfter bool, oldNodes, newNodes map[string]map[string]any, holder LeaseHolder) error {
	if holder.Kind != LeaseHolderBrowser && holder.Kind != LeaseHolderAgent {
		return errors.New("unknown canvas edit lease holder")
	}
	leases, err := r.CanvasEditLeases(userID, canvasID, time.Now().UTC())
	if err != nil {
		return err
	}
	proofs := r.canvasEditProofs
	if holder.Kind == LeaseHolderAgent {
		proofs = nil
	}
	if len(leases) == 0 && len(proofs) == 0 {
		return nil
	}
	byNode := map[string]model.CanvasEditLease{}
	for _, lease := range leases {
		byNode[lease.NodeID] = lease
	}
	if err := verifyCanvasEditProofs(proofs, byNode, oldNodes, newNodes); err != nil {
		return err
	}
	return verifyActiveCanvasEditLeases(canvasID, holder, leases, proofs, hasAfter, oldNodes, newNodes)
}

func verifyCanvasEditProofs(proofs []model.CanvasEditProof, byNode map[string]model.CanvasEditLease, oldNodes, newNodes map[string]map[string]any) error {
	for _, proof := range proofs {
		if !canvasLeaseAuthoredChanged(oldNodes[proof.NodeID], newNodes[proof.NodeID]) {
			continue
		}
		lease, exists := byNode[proof.NodeID]
		if !exists || lease.Token != proof.Token || lease.SessionID != proof.SessionID {
			return ErrCanvasEditLease
		}
	}
	return nil
}

func verifyActiveCanvasEditLeases(canvasID string, holder LeaseHolder, leases []model.CanvasEditLease, proofs []model.CanvasEditProof, hasAfter bool, oldNodes, newNodes map[string]map[string]any) error {
	for _, lease := range leases {
		if hasAfter && !canvasLeaseAuthoredChanged(oldNodes[lease.NodeID], newNodes[lease.NodeID]) {
			continue
		}
		if hasMatchingCanvasProof(lease, proofs) {
			continue
		}
		if holder.Kind == LeaseHolderAgent {
			return &CanvasEditLeaseError{Reason: "node_locked", CanvasID: canvasID, NodeID: lease.NodeID}
		}
		return ErrCanvasEditLease
	}
	return nil
}

func hasMatchingCanvasProof(lease model.CanvasEditLease, proofs []model.CanvasEditProof) bool {
	for _, proof := range proofs {
		if proof.NodeID == lease.NodeID && proof.SessionID == lease.SessionID && proof.Token == lease.Token {
			return true
		}
	}
	return false
}

func canvasLeaseNodesFromMap(doc map[string]any) map[string]map[string]any {
	nodes := map[string]map[string]any{}
	rawList, _ := fieldsource.ObjectSlice(doc["nodes"])
	for _, item := range rawList {
		node, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id, ok := node["id"].(string); ok {
			nodes[id] = node
		}
	}
	return nodes
}

// canvasLeaseAuthoredChanged 报告节点的作者字段是否变化（含节点新增或删除）：标题、
// 文本正文、提示词、生成合同（提示词、模型、选项与引用绑定）、inputBindings 以及
// 分镜 referenceNodeIds。结果、进度和任务状态等字段不在其中，持有租约时仍可回写。
func canvasLeaseAuthoredChanged(before, after map[string]any) bool {
	if before == nil || after == nil {
		return !reflect.DeepEqual(before, after)
	}
	if !reflect.DeepEqual(before["title"], after["title"]) {
		return true
	}
	b, _ := before["metadata"].(map[string]any)
	a, _ := after["metadata"].(map[string]any)
	for _, field := range []string{"content", "richText", "prompt", "composerContent", "generationSettings", "inputBindings"} {
		if (field == "content" || field == "richText") && before["type"] != "text" && before["type"] != "markdown" && before["type"] != "script" {
			continue
		}
		if !reflect.DeepEqual(b[field], a[field]) {
			return true
		}
	}
	bs, _ := b["storyboard"].(map[string]any)
	as, _ := a["storyboard"].(map[string]any)
	return !reflect.DeepEqual(bs["referenceNodeIds"], as["referenceNodeIds"])
}
