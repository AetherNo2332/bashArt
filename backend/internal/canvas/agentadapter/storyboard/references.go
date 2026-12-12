package storyboard

import (
	"encoding/json"
	"fmt"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/kernel"

	"yingce/backend/internal/canvas/capability"
	"yingce/backend/internal/canvas/references"
	"yingce/backend/internal/repository"
)

func (a *Adapter) ReconcileReferenceFieldsDoc(doc, before map[string]any) error {
	if !references.Enabled(doc) {
		return nil
	}
	if before == nil {
		before = map[string]any{"nodes": []any{}, "connections": []any{}}
	}
	result, err := references.Reconcile(before, doc, capability.BuiltinRegistry(), func() string { return "ref-" + kernel.NewID() })
	if err != nil {
		return a.ReferenceError(err)
	}
	for key := range doc {
		delete(doc, key)
	}
	for key, value := range result.Document {
		doc[key] = value
	}
	return nil
}

func (a *Adapter) ReconcileReferenceFields(doc map[string]any, beforeJSON string) error {
	if !references.Enabled(doc) {
		return nil
	}
	before, err := documentMap(beforeJSON)
	if err != nil {
		return err
	}
	return a.ReconcileReferenceFieldsDoc(doc, before)
}
func (a *Adapter) ReferenceError(err error) error {
	if typed, ok := err.(*references.Error); ok {
		return a.host.FieldError(typed.Field, typed.Reason, typed.Message)
	}
	return err
}

// 行与输出的 metadata 可以被历史回滚，所以 Agent 的产物归属写入也要核对持久任务
// 绑定：只有已受理且未终结的任务才能证明该槽位仍被占用。原生命令走
// commands.Service 的同类校验，这里覆盖 app 侧的语义入口。
type ActiveConsumer struct {
	RowID        string `json:"rowId"`
	OutputNodeID string `json:"outputNodeId"`
}

func (a *Adapter) ValidateOccupancy(repo *repository.Repository, userID, canvasID, boardID, rowID, outputID string) error {
	epoch, err := repo.CommandEpoch(userID, canvasID)
	if err != nil {
		if repo.IsMissing(err) {
			return nil
		}
		return err
	}
	bindings, err := repo.ActiveCanvasTaskBindings(userID, canvasID, epoch.Epoch)
	if err != nil {
		return err
	}
	for _, binding := range bindings {
		var consumer ActiveConsumer
		if err = json.Unmarshal([]byte(binding.ConsumerJSON), &consumer); err != nil {
			return err
		}
		if binding.TargetNodeID == boardID && consumer.RowID == rowID {
			return a.host.FieldError("rowId", "reference_busy", "该分镜行仍有未完成任务，请先处理已有任务")
		}
		if outputID != "" && (binding.TargetNodeID == outputID || consumer.OutputNodeID == outputID) {
			return a.host.FieldError("outputNodeId", "reference_busy", "该产物仍有未完成任务，请先处理已有任务")
		}
	}
	return nil
}
func (a *Adapter) PrepareReferenceEdit(repo *repository.Repository, userID, canvasID string, args EditArgs) (*MutationPlan, error) {
	if len(args.RowIDs) > 0 || args.Assets != nil {
		return nil, kernel.BadAuthRequest("共享引用与产物归属动作不接受 rowIds 或 assets")
	}
	if len(args.Patch) != 0 {
		return nil, kernel.BadAuthRequest("引用或产物归属动作不接受行 patch")
	}
	canvas, doc, beforeJSON, err := documentWithJSON(repo, userID, canvasID)
	if err != nil {
		return nil, err
	}
	beforeHash := a.host.CanvasHash(doc)
	if args.SnapshotHash != beforeHash {
		return nil, a.host.SnapshotConflict("画布已变化，请重新读取后修改引用")
	}
	if args.References != nil {
		if !SharedAction(args.Action) || args.ReferenceNodeIDs != nil {
			return nil, kernel.BadAuthRequest("references 仅用于 set_references，且不能与 referenceNodeIds 同时提交")
		}
		args.ReferenceNodeIDs, err = a.ResolveBusinessReferences(doc, args.References)
		if err != nil {
			return nil, err
		}
	}
	// 共享引用声明（set_references）是引用合同专属语义：历史画布必须先完成一次规范化，
	// 否则服务端不会按字段派生托管连接。产物归属（bind_output／unbind_output）写的是
	// 历史画布同样有效的行归属字段，不受这道门禁影响。
	if SharedAction(args.Action) {
		if err := a.host.ValidateReferenceMigration(doc); err != nil {
			return nil, err
		}
	}
	_, board, _, err := NodeFromDocument(doc, args.NodeID)
	if err != nil {
		return nil, err
	}
	var summary string
	var fields []string
	if SharedAction(args.Action) {
		summary, fields, err = a.ApplySharedReferences(doc, board, args)
	} else {
		summary, fields, err = a.ApplyOutputBinding(repo, userID, canvasID, doc, args)
	}
	if err != nil {
		return nil, err
	}
	if err = a.ReconcileReferenceFields(doc, beforeJSON); err != nil {
		return nil, err
	}
	return &MutationPlan{Canvas: canvas, Document: doc, BeforeJSON: beforeJSON, BeforeSnapshotHash: beforeHash, Preview: agentadapter.MutationPreview{Kind: "canvas_mutation", Title: "确认修改分镜引用", Description: summary, Items: []agentadapter.MutationPreviewItem{{Operation: "edit_storyboard", NodeID: args.NodeID, NodeType: "script", NodeTypeLabel: "分镜脚本", Summary: summary, Fields: fields}}}}, nil
}

// ApplySharedReferences replaces, adds or removes the
// storyboard's shared references and checks they still resolve.
func (a *Adapter) ApplySharedReferences(doc, board map[string]any, args EditArgs) (string, []string, error) {
	if args.RowID != "" || args.ReferenceNodeIDs == nil || len(args.ReferenceNodeIDs) > 100 || args.OutputMode != "" || args.OutputNodeID != "" {
		return "", nil, kernel.BadAuthRequest("共享引用需要 referenceNodeIds，不接受行或输出参数")
	}
	next := append([]string{}, stringIDs(board["referenceNodeIds"])...)
	if args.Action == "set_references" {
		next = args.ReferenceNodeIDs
	} else {
		if len(args.ReferenceNodeIDs) == 0 {
			return "", nil, kernel.BadAuthRequest("增量共享引用需要非空 references")
		}
		if _, err := a.ResolveBusinessReferences(doc, args.ReferenceNodeIDs); err != nil {
			return "", nil, err
		}
		next = ApplyReferenceDelta(next, args.ReferenceNodeIDs, args.Action == "add_references")
	}
	if len(next) > 100 {
		return "", nil, kernel.BadAuthRequest("共享引用最多100项")
	}
	board["referenceNodeIds"] = next
	if _, err := references.Resolve(doc, references.Scope{Kind: "storyboard-context", NodeID: args.NodeID}, capability.BuiltinRegistry()); err != nil {
		return "", nil, a.ReferenceError(err)
	}
	return "修改分镜共享引用", []string{"referenceNodeIds"}, nil
}

// ApplyReferenceDelta adds (keeping order, skipping duplicates) or
// removes every listed reference ID.
func ApplyReferenceDelta(next, ids []string, add bool) []string {
	for _, id := range ids {
		if add {
			if !containsString(next, id) {
				next = append(next, id)
			}
			continue
		}
		retained := []string{}
		for _, old := range next {
			if old != id {
				retained = append(retained, old)
			}
		}
		next = retained
	}
	return next
}

// ApplyOutputBinding binds or unbinds one row's image or
// video output after checking the slot is not occupied by a running task.
func (a *Adapter) ApplyOutputBinding(repo *repository.Repository, userID, canvasID string, doc map[string]any, args EditArgs) (string, []string, error) {
	if args.ReferenceNodeIDs != nil {
		return "", nil, kernel.BadAuthRequest("输出绑定不接受 referenceNodeIds")
	}
	output := args.OutputNodeID
	if args.Action == "unbind_output" {
		if output != "" {
			return "", nil, kernel.BadAuthRequest("解除输出不接受 outputNodeId")
		}
	} else if output == "" {
		return "", nil, kernel.BadAuthRequest("绑定输出需要 outputNodeId")
	}
	// 绑定与解除都先核对持久占用：解除一个正在生成中的槽位同样会打乱回填。
	if err := a.ValidateOccupancy(repo, userID, canvasID, args.NodeID, args.RowID, output); err != nil {
		return "", nil, err
	}
	if err := references.BindStoryboardOutput(doc, args.NodeID, args.RowID, args.OutputMode, output); err != nil {
		return "", nil, a.ReferenceError(err)
	}
	return fmt.Sprintf("修改镜头 %s 的 %s 输出归属", args.RowID, args.OutputMode), []string{args.OutputMode + "NodeId"}, nil
}
