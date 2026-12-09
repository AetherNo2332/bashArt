package app

// The canvas facade binds migrated rules to the current app transaction,
// authenticated model resolution, staged runtime and persistence policy.
import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"yingce/backend/internal/canvas/commands"
	"yingce/backend/internal/platform"

	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/canvas/agentadapter"
	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/execute"
	"yingce/backend/internal/canvascommand/facade"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// canvasCommandAdapter 实现 canvascommand 的全部端口。作用域是一次工具调用，
// 因此 repo / policy / recorder 都取自 4AI 当前检查点上下文。
type canvasCommandAdapter struct {
	service  *Service
	run      *model.CloudAgentExecution
	state    *cloudAgentRuntime
	call     cloudAgentCall
	repo     *repository.Repository
	userID   string
	canvasID string
	policy   platform.RuntimePolicySetting
	recorder cloudAgentMutationRecorder
	services []*Service
	reads    map[string]canvasCommandDeliveredRead
	fields   map[string]map[string]canvasCommandDeliveredRead
	// createdNodeIDs 只记录本次门面执行里 new op 真实产出的 nodeID，
	// 供 run @new 在损坏核对/恢复重放之外的内存态绑定使用。
	createdNodeIDs map[string]string
}

var _ canvasruntime.GenerateHost = (*canvasCommandAdapter)(nil)

type canvasCommandDeliveredRead struct {
	fs     *canvasruntime.CanvasCommandFS
	output string
	node   map[string]any
}

func (a *canvasCommandAdapter) container() facade.Container {
	return facade.Container{
		Compiler:                 a,
		Catalog:                  a,
		Freshness:                a,
		WriteValidation:          a,
		Read:                     a,
		Write:                    a,
		Preview:                  a,
		Filter:                   a,
		Footprint:                a,
		ReadLedger:               a,
		Generate:                 a,
		NodeRef:                  a,
		ExpectedFreshnessVersion: canvasruntime.CloudAgentReadFreshnessVersion,
		// 稳定 op-N 身份：随 PlanState / StateJSON 持久化，恢复后按游标认领不重复发号。
		NextOpID: func(callID string, index int) string {
			return fmt.Sprintf("op-%d", index+1)
		},
	}
}

// canvasCommandFacadeFor 是 Service 侧构造门面的唯一入口；不往 Service 结构里塞可变状态。
func (s *Service) canvasCommandFacadeFor(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, repo *repository.Repository, policy platform.RuntimePolicySetting, recorder cloudAgentMutationRecorder) facade.Facade {
	adapter := &canvasCommandAdapter{
		service: s, run: run, state: state, call: call, repo: repo,
		userID: run.UserID, canvasID: state.Request.CanvasID,
		policy: policy, recorder: recorder, services: []*Service{s},
	}
	return facade.New(adapter.container())
}

// canvasCommandCompileFacade 供 prewarm 的编译薄转发使用，只需要编译器与命令表。
func canvasCommandCompileFacade() facade.Facade {
	adapter := &canvasCommandAdapter{}
	return facade.New(facade.Container{Compiler: adapter, Catalog: adapter})
}

// prepareCanvasOpApproval 接在 4AI checkpointCloudAgentWriteApproval 闸门之后：
// 逐 op 出卡（稳定 op-N），准备期只生成预览和待决策状态。
// 只写 state.Approval.Preview 与 state.CanvasPlanState，随 StateJSON 落盘，不进 state.Calls。
func (s *Service) prepareCanvasOpApproval(run *model.CloudAgentExecution, current *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, policy platform.RuntimePolicySetting, repo *repository.Repository) error {
	facadeService := s.canvasCommandFacadeFor(run, state, call, repo, policy, canvasRuntimeEventRecorder(run.ID, state))
	runtime := canvasCommandRuntimeFor(run.UserID, state)
	preview, nextState, err := facadeService.PrepareApproval(context.Background(), runtime, toFacadeCall(call), state.CanvasPlanState)
	if err != nil {
		return err
	}
	card, err := canvasruntime.FacadePreviewToApp(preview)
	if err != nil {
		return err
	}
	if state.Approval != nil {
		state.Approval.Preview = card
	}
	state.CanvasPlanState = nextState
	return cloudAgentSave(current, state)
}

func (a *canvasCommandAdapter) Compile(command string) ([]canvascommand.CompiledStep, error) {
	return canvasruntime.Compile(command)
}

func (a *canvasCommandAdapter) Known(name string) bool       { return agentadapter.Known(name) }
func (a *canvasCommandAdapter) Sensitive(name string) bool   { return agentadapter.Sensitive(name) }
func (a *canvasCommandAdapter) Destructive(name string) bool { return agentadapter.Destructive(name) }
func (a *canvasCommandAdapter) ReadNames() []string          { return agentadapter.Names(false) }
func (a *canvasCommandAdapter) Action(name string) string    { return agentadapter.Action(name) }

// --- FreshnessPort：账本与 revision 都取服务端权威 ---

// canvasCommandRuntimeFor 是门面上下文的唯一构造器：Freshness 只来自服务端读账本，
// 模型传入的版本令牌永远不会进入门面。
func canvasCommandRuntimeFor(userID string, state *cloudAgentRuntime) canvascommand.Context {
	runtime := canvascommand.Context{
		UserID:         userID,
		CanvasID:       state.Request.CanvasID,
		PermissionMode: state.Request.PermissionMode,
	}
	if state.CanvasRead != nil {
		runtime.Freshness = &canvascommand.Freshness{
			Version:  state.CanvasRead.Version,
			Revision: state.CanvasRead.Revision,
			Partial:  state.CanvasRead.Partial,
		}
	}
	return runtime
}

func (a *canvasCommandAdapter) Ledger(ctx context.Context, userID, canvasID string) (*canvascommand.Freshness, error) {
	if a.state == nil {
		return nil, nil
	}
	return canvasCommandRuntimeFor(userID, a.state).Freshness, nil
}

func (a *canvasCommandAdapter) CurrentRevision(ctx context.Context, userID, canvasID string) (int64, error) {
	if a.repo == nil {
		return 0, errors.New("画布仓库未注入")
	}
	canvas, err := a.repo.CanvasProjectForUser(userID, canvasID)
	if err != nil {
		return 0, err
	}
	return canvas.Revision, nil
}

// --- ReadPort / WritePort / PreviewPort：4AI 原子函数接线 ---

func (a *canvasCommandAdapter) Read(ctx context.Context, call canvascommand.Call) (any, error) {
	if a.repo == nil || a.state == nil {
		return nil, errors.New("只读端口缺少仓库或运行态")
	}
	// 低层 4AI 只读原子函数不消费管道。这里 fail-closed：管道必须先在门面
	// 编译成过滤 op 并经 FilterPort 执行，绝不能带着管道原文静默返回全文。
	command := call.Command
	if command == "" {
		var args struct {
			Command string `json:"command"`
		}
		_ = json.Unmarshal(call.Arguments, &args)
		command = args.Command
	}
	steps, err := canvasruntime.CanvasCommandCompile(command)
	if err != nil {
		return nil, err
	}
	for _, step := range steps {
		if len(step.Pipeline) > 0 {
			return nil, canvasruntime.CanvasCommandError("command", "unsupported", "只读原子函数不执行管道过滤；请经 canvas 门面执行，由过滤段真实消费上一段输出")
		}
	}
	return canvasCommandHandleReadSnapshot(a.repo, a.userID, a.state, fromFacadeCall(call), func(fs *canvasruntime.CanvasCommandFS, output string) {
		if a.reads == nil {
			a.reads = map[string]canvasCommandDeliveredRead{}
		}
		a.reads[call.ID] = canvasCommandDeliveredRead{fs: fs, output: output}
	}, a.services...)
}

func (a *canvasCommandAdapter) ValidateWrite(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) error {
	if a.repo == nil || a.state == nil {
		return errors.New("写入校验缺少仓库或运行态")
	}
	// Plan against the complete call before executing any operation. The caller
	// holds the same repository transaction through validation and execution.
	_, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(a.repo, a.userID, a.canvasID, fromFacadeCall(call),
		&canvasruntime.WriteContext{Ledger: a.state.CanvasRead, RequireRead: true,
			Models: a.nodeModels(), NewFieldProjection: a.receiptProjection})
	return err
}

func (a *canvasCommandAdapter) Write(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) (any, error) {
	if a.repo == nil {
		return nil, errors.New("写端口缺少仓库")
	}
	// 新鲜度在门面 Execute 入口按账本判过一次；逐步执行时 revision 会推进，
	// 这里不再对每一步重复比对同一账本，落库仍由 4AI 的 revision CAS 串行化兜底。
	result, err := canvasruntime.ApplyCloudAgentCanvasCommandWithContext(a.repo, a.userID, a.canvasID, fromFacadeCall(call),
		canvasDocumentWriter{policy: a.policy},
		&canvasruntime.WriteContext{Models: a.nodeModels(), NewFieldProjection: a.receiptProjection}, a.recorder)
	if err == nil {
		a.recordCreatedNode(call.ID, result)
	}
	return result, err
}

// recordCreatedNode 记住 new op 真实产出的 nodeID；它只存在于本次门面执行的
// 内存态，供相邻 run @new 绑定，不写 PlanState、不进 StateJSON。
func (a *canvasCommandAdapter) recordCreatedNode(callID string, result any) {
	out, ok := result.(map[string]any)
	if !ok {
		return
	}
	preview, ok := out["preview"].(cloudAgentApprovalPreview)
	if !ok {
		return
	}
	for _, item := range preview.Items {
		if item.Operation != "new" || item.NodeID == "" {
			continue
		}
		if a.createdNodeIDs == nil {
			a.createdNodeIDs = map[string]string{}
		}
		a.createdNodeIDs[callID] = item.NodeID
		return
	}
}

func (a *canvasCommandAdapter) Prepare(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) (canvascommand.Preview, error) {
	if a.repo == nil {
		return canvascommand.Preview{}, errors.New("预览端口缺少仓库")
	}
	var ledger *canvasruntime.CanvasReadLedger
	if a.state != nil {
		ledger = a.state.CanvasRead
	}
	_, preview, err := canvasruntime.ResolveCloudAgentCanvasCommandApproval(a.repo, a.userID, a.canvasID, fromFacadeCall(call),
		&canvasruntime.WriteContext{Ledger: ledger, RequireRead: true, Models: a.nodeModels(), NewFieldProjection: a.receiptProjection})
	if err != nil {
		return canvascommand.Preview{}, err
	}
	out := canvascommand.Preview{Kind: preview.Kind, Title: preview.Title, Description: preview.Description}
	for _, item := range preview.Items {
		out.Items = append(out.Items, canvascommand.PreviewItem{
			Operation: item.Operation, NodeID: item.NodeID, NodeTitle: item.NodeTitle,
			Summary: item.Summary, Details: append([]string{}, item.Details...), Fields: append([]string{}, item.Fields...),
		})
	}
	return out, nil
}

// FilterPort：管道过滤段走画布域的文本口径（head/tail/grep/wc），
// 输入来自前一段交付的文本而非字段文件路径。
func (a *canvasCommandAdapter) Filter(ctx context.Context, name string, args []string, numbered bool, source, input string) (string, error) {
	out, err := agentadapter.FilterText(name, args, numbered, source, input)
	return out, canvasruntime.CanvasCommandCompatError(err)
}

// --- ReadFootprintPort / ReadLedgerPort：字段级足迹接到 4AI 读账本 ---

// Footprint 只认「单条 cat 字段文件、无 -n、无管道、正文完整交付」这一种形态。
// 宁可少记：少记只让后续写入被 stale 拒绝（模型重读），多记会静默放行过期写入。
func (a *canvasCommandAdapter) Footprint(ctx context.Context, call canvascommand.Call, output string) map[string][]string {
	if a.state == nil {
		return nil
	}
	command := call.Command
	if command == "" {
		var args struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(call.Arguments, &args) != nil {
			return nil
		}
		command = args.Command
	}
	steps, err := canvasruntime.CanvasCommandCompile(command)
	if err != nil || len(steps) != 1 {
		return nil
	}
	step := steps[0]
	if step.Name != "cat" || step.Number || step.Redirect != "" || len(step.Args) != 1 || len(step.Pipeline) != 0 {
		return nil
	}
	read, ok := a.reads[call.ID]
	if !ok || read.fs == nil || read.output != output {
		return nil
	}
	entry, key, err := read.fs.ResolveFieldPath(step.Args[0])
	if err != nil || key == "" {
		return nil
	}
	if !canvasruntime.CanvasCommandFieldWasDelivered(entry, key, output) {
		return nil
	}
	if a.fields == nil {
		a.fields = map[string]map[string]canvasCommandDeliveredRead{}
	}
	if a.fields[entry.ID] == nil {
		a.fields[entry.ID] = map[string]canvasCommandDeliveredRead{}
	}
	read.node = entry.Node
	a.fields[entry.ID][key] = read
	return map[string][]string{entry.ID: []string{key}}
}

// RecordFields only records the snapshot whose field text was delivered.
func (a *canvasCommandAdapter) RecordFields(ctx context.Context, userID, canvasID string, revision int64, footprints map[string][]string) error {
	if a.state == nil || userID != a.userID || canvasID != a.canvasID {
		return nil
	}
	entityKeys := make([]string, 0, len(footprints))
	for nodeID, keys := range footprints {
		for _, key := range keys {
			read, ok := a.fields[nodeID][key]
			if ok && read.fs != nil {
				a.state.CanvasRead = canvasruntime.CloudAgentReadLedgerRecordFields(a.state.CanvasRead, read.node, read.fs.Revision, []string{key})
			}
		}
		if nodeID != "" {
			entityKeys = append(entityKeys, "node:"+nodeID)
		}
	}
	canvasruntime.CloudAgentRecordLedgerEntityRevisions(a.repo, a.userID, a.canvasID, a.state.CanvasRead, entityKeys...)
	return nil
}

// --- 调用形状转换：门面 DTO ↔ 4AI cloudAgentCall ---

func toFacadeCall(call cloudAgentCall) canvascommand.Call {
	out := canvascommand.Call{
		ID:        call.ID,
		Tool:      call.Function.Name,
		Arguments: json.RawMessage(call.Function.Arguments),
	}
	if call.Function.Name == cloudAgentCanvasToolName {
		var args struct {
			Command string `json:"command"`
		}
		if agenttool.DecodeJSONObject(call.Function.Arguments, &args) == nil {
			out.Command = args.Command
		}
	}
	return out
}

func fromFacadeCall(call canvascommand.Call) cloudAgentCall {
	var out cloudAgentCall
	out.ID = call.ID
	out.Type = "function"
	out.Function.Name = call.Tool
	if out.Function.Name == "" {
		out.Function.Name = cloudAgentCanvasToolName
	}
	if len(call.Arguments) > 0 {
		out.Function.Arguments = string(call.Arguments)
	} else {
		out.Function.Arguments = canvasruntime.CanvasShellEncodeArgs(map[string]any{"command": call.Command})
	}
	return out
}

// receiptToApp 把门面回执转成 app 既有回执形状，供 prewarm 的严格失败判据继续消费。
func receiptToApp(receipt execute.Receipt, program *cloudAgentCanvasProgram) (any, []cloudAgentCanvasOpOutcome) {
	steps := make([]any, 0, len(receipt.Steps))
	outcomes := make([]cloudAgentCanvasOpOutcome, 0, len(receipt.Steps))
	for index, step := range receipt.Steps {
		entry := map[string]any{"command": strings.TrimSpace(step.Source), "status": step.Status}
		switch step.Status {
		case "skipped":
			if step.Error != "" {
				entry["reason"] = step.Error
			}
		case "error":
			entry["error"] = step.Error
		default:
			entry["output"] = step.Output
		}
		steps = append(steps, entry)
		outcome := cloudAgentCanvasOpOutcome{Skipped: step.Status == "skipped", SkipReason: step.Error}
		if program != nil && index < len(program.Ops) {
			outcome.Op = program.Ops[index]
		}
		if step.Error != "" && step.Status == "error" {
			outcome.Err = errors.New(step.Error)
		} else if step.Status != "skipped" {
			outcome.Result = step.Output
		}
		outcomes = append(outcomes, outcome)
	}
	result := map[string]any{"output": receipt.Output, "steps": steps, "summary": receipt.Summary}
	if len(receipt.CreatedNodeIDs) > 0 {
		result["createdNodeIds"] = append([]string{}, receipt.CreatedNodeIDs...)
	}
	if receipt.Error != "" {
		result["error"] = receipt.Error
	}
	return result, outcomes
}

func (a *canvasCommandAdapter) ResolveCreatedNode(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call) (string, error) {
	return canvasruntime.ResolveCreatedNode(a.repo, a.userID, a.canvasID, call.Command)
}

type canvasDocumentWriter struct {
	policy platform.RuntimePolicySetting
}

var _ canvasruntime.DocumentWriter = canvasDocumentWriter{}

func (writer canvasDocumentWriter) SaveDocument(tx *repository.Repository, canvas *model.CanvasProject, raw json.RawMessage) error {
	var document map[string]any
	if err := json.Unmarshal(raw, &document); err != nil {
		return err
	}
	if document == nil {
		return errors.New("canvas document must be an object")
	}
	return saveCloudAgentDocument(tx, canvas, document, writer.policy)
}

type canvasRuntimeState struct {
	state *cloudAgentRuntime
}

var _ canvasruntime.State = canvasRuntimeState{}

func (host canvasRuntimeState) Event(runID, kind string, payload json.RawMessage) {
	var fields map[string]any
	if err := json.Unmarshal(payload, &fields); err != nil {
		panic(err)
	}
	host.state.event(runID, kind, fields)
}

func (host canvasRuntimeState) SnapshotHashes() map[string]string {
	return host.state.ServerSnapshotHashes
}

func canvasRuntimeContext(userID string, state *cloudAgentRuntime) canvasruntime.Context {
	ctx := canvasruntime.Context{UserID: userID}
	if state == nil {
		return ctx
	}
	ctx.CanvasID, ctx.RunID = state.Request.CanvasID, state.RuntimeRunID
	ctx.PermissionMode, ctx.State = state.Request.PermissionMode, canvasRuntimeState{state: state}
	ctx.HasCall = state.CallIndex >= 0 && state.CallIndex < len(state.Calls)
	if ctx.HasCall {
		ctx.CallID = state.Calls[state.CallIndex].ID
	}
	return ctx
}

func canvasRuntimeEventRecorder(runID string, state *cloudAgentRuntime) cloudAgentMutationRecorder {
	ctx := canvasRuntimeContext("", state)
	ctx.RunID = runID
	return canvasruntime.CloudAgentCanvasEventRecorder(runID, ctx, cloudAgentMutationRecorderForRun(runID))
}

func (a *canvasCommandAdapter) receiptProjection(repo *repository.Repository, userID string) *canvasruntime.NodeFieldProjection {
	return newCanvasNodeFieldProjection(repo, userID, a.service)
}

func cloudAgentCanvasEventRecorder(runID string, state *cloudAgentRuntime) cloudAgentMutationRecorder {
	return canvasRuntimeEventRecorder(runID, state)
}

func emitCloudAgentCanvasChange(repo *repository.Repository, runID string, state *cloudAgentRuntime, input cloudAgentMutationInput) error {
	return canvasruntime.EmitCloudAgentCanvasChange(repo, runID, canvasRuntimeContext(input.UserID, state), input)
}

func emitCloudAgentCanvasDocuments(runID string, state *cloudAgentRuntime, input cloudAgentMutationInput, before, after map[string]any, revision int64) error {
	return canvasruntime.EmitCloudAgentCanvasDocuments(runID, canvasRuntimeContext(input.UserID, state), input, before, after, revision)
}

func emitCloudAgentCanvasChangeSet(runID string, state *cloudAgentRuntime, input cloudAgentMutationInput, before, after map[string]any, revision int64, changes commands.ChangeSet, extras map[string]any) error {
	return canvasruntime.EmitCloudAgentCanvasChangeSet(runID, canvasRuntimeContext(input.UserID, state), input, before, after, revision, changes, extras)
}
