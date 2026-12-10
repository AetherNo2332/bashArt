package agentadapter

import (
	"errors"
	"strings"
)

// 审批载荷只承载「服务端已经编译出的稳定 op」，任何缺失或重复都按拒绝处理：
// 审批卡一旦出现无法逐项寻址的条目，整批决策就没有可靠边界。
var (
	ErrApprovalEmpty       = errors.New("画布 Agent 审批：载荷没有可审批操作")
	ErrApprovalInvalid     = errors.New("画布 Agent 审批：条目缺少稳定 op 身份或操作名")
	ErrApprovalDuplicateOp = errors.New("画布 Agent 审批：稳定 op 身份重复")
)

// NormalizeApprovalItems 校验并复制审批条目：OpID 唯一且非空、Operation 非空，
// 顺序保持编译顺序（逐项决策与回执都按这份顺序定位）。
func NormalizeApprovalItems(items []ApprovalItem) ([]ApprovalItem, error) {
	if len(items) == 0 {
		return nil, ErrApprovalEmpty
	}
	seen := make(map[string]bool, len(items))
	out := make([]ApprovalItem, 0, len(items))
	for _, item := range items {
		item.OpID = strings.TrimSpace(item.OpID)
		item.Operation = strings.TrimSpace(item.Operation)
		if item.OpID == "" || item.Operation == "" {
			return nil, ErrApprovalInvalid
		}
		if seen[item.OpID] {
			return nil, ErrApprovalDuplicateOp
		}
		seen[item.OpID] = true
		item.Details = append([]string{}, item.Details...)
		item.Fields = append([]string{}, item.Fields...)
		out = append(out, item)
	}
	return out, nil
}

// NewApprovalPayload 构造逐 op 审批载荷；Kind 与 Title 由消费方提供，Items 走统一校验。
func NewApprovalPayload(kind, title, description string, items []ApprovalItem) (ApprovalPayload, error) {
	if strings.TrimSpace(kind) == "" {
		return ApprovalPayload{}, ErrApprovalInvalid
	}
	normalized, err := NormalizeApprovalItems(items)
	if err != nil {
		return ApprovalPayload{}, err
	}
	return ApprovalPayload{Kind: kind, Title: title, Description: description, Items: normalized}, nil
}
