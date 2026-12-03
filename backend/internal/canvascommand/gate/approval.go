// A2 审批分层：按 Effect 把计划里的 op 分成「需逐项出卡」与「准备期落库认领」两类。
//
// 口径遵循 approval-crud-nonblocking-spec：审批只针对 destructive / generate，
// dataWrite 的 CRUD 不进审批面，但按「先落画布」在准备期真实落库并在结算期跳过。
// 本文件只做纯数据与判定，不接触 4AI 状态机；闸门原子函数由 app adapter 经端口注入。
package gate

import (
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/plan"
)

// RequiresApproval 判断 effect 是否需要逐 op 出卡。
// CRUD / dataWrite / 读 / 过滤一律不进审批面，不会被 run 的审批连坐。
func RequiresApproval(effect string) bool {
	return effect == canvascommand.EffectDataWrite || effect == canvascommand.EffectDestructive || effect == canvascommand.EffectGenerate
}

// NeedsLanding 判断 effect 是否要在审批准备期落库认领（先落画布，回执延后）。
// walk 深度优先遍历主体与管道过滤段；过滤段是纯文本处理，不参与审批/落库。
func walk(ops []plan.Op, visit func(plan.Op)) {
	for _, op := range ops {
		if op.Effect != canvascommand.EffectFilter {
			visit(op)
		}
		walk(op.Pipeline, visit)
	}
}

// Targets 返回批内所有需审批 op 的稳定 op-N 身份，顺序与计划一致。
func Targets(ops []plan.Op) []string {
	ids := make([]string, 0)
	walk(ops, func(op plan.Op) {
		if RequiresApproval(op.Effect) {
			ids = append(ids, op.ID)
		}
	})
	return ids
}

// Pending 返回仍「未逐项决策」的需审批 op。
// 非空即整批零执行：只要批内有一个 op 还没决定，整批写入都不放行；
// 已明确拒绝的 op 不在此列——它在放行时单独结算为 rejected，不连坐其它 op。
func Pending(ops []plan.Op, state *plan.PlanState) []string {
	pending := make([]string, 0)
	walk(ops, func(op plan.Op) {
		if !RequiresApproval(op.Effect) {
			return
		}
		if state.DecisionFor(op.ID) == "" {
			pending = append(pending, op.ID)
		}
	})
	return pending
}

// Ready 判断批内需审批 op 是否全部获批。
func Ready(ops []plan.Op, state *plan.PlanState) bool {
	return len(Pending(ops, state)) == 0
}

// ApprovalItems 逐 op 出卡：每张卡带稳定 op-N 身份与 effect 分类摘要。
// 只含需审批 op；dataWrite / 读 / 过滤不出现在审批面。
func ApprovalItems(ops []plan.Op) []canvascommand.PreviewItem {
	items := make([]canvascommand.PreviewItem, 0)
	walk(ops, func(op plan.Op) {
		if !RequiresApproval(op.Effect) {
			return
		}
		summary := "执行破坏性画布操作"
		if op.Effect == canvascommand.EffectGenerate {
			summary = "提交生成式任务"
		}
		items = append(items, canvascommand.PreviewItem{
			OpID:      op.ID,
			Operation: op.Name,
			Summary:   summary,
			Details:   []string{op.Source},
		})
	})
	return items
}

// AttachOpIDs 把稳定 op-N 贴到 4AI 预览明细上，按写操作在计划中的顺序一一对应。
// 4AI 预览只列 sensitive 写步骤，不含读与管道过滤段，因此要与同序写 op 对齐。
func AttachOpIDs(ops []plan.Op, items []canvascommand.PreviewItem) []canvascommand.PreviewItem {
	writes := make([]plan.Op, 0, len(items))
	walk(ops, func(op plan.Op) {
		if RequiresApproval(op.Effect) {
			writes = append(writes, op)
		}
	})
	out := make([]canvascommand.PreviewItem, 0, len(items))
	for index, item := range items {
		if index < len(writes) {
			item.OpID = writes[index].ID
		}
		out = append(out, item)
	}
	return out
}
