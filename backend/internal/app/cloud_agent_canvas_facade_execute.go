package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strings"
	"time"
	"yingce/backend/internal/billing"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/platform"

	"yingce/backend/internal/canvas/agentadapter/canvasruntime"
	"yingce/backend/internal/canvascommand"
	"yingce/backend/internal/canvascommand/execute"
	"yingce/backend/internal/canvascommand/plan"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) runCanvasCommandFacade(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, repo *repository.Repository, policy platform.RuntimePolicySetting) (any, *plan.PlanState, error) {
	// Keep the entire program atomic even when a business refusal is recorded
	// as a successful checkpoint containing an error receipt.
	staged := *state
	staged.Events = append([]CloudAgentEvent(nil), state.Events...)
	staged.ServerSnapshotHashes = maps.Clone(state.ServerSnapshotHashes)
	if state.CanvasRead != nil {
		raw, err := json.Marshal(state.CanvasRead)
		if err != nil {
			return nil, nil, err
		}
		staged.CanvasRead = &canvasruntime.CanvasReadLedger{}
		if err := json.Unmarshal(raw, staged.CanvasRead); err != nil {
			return nil, nil, err
		}
	}
	var receipt any
	var cursor *plan.PlanState
	err := repo.Transaction(func(tx *repository.Repository) error {
		var err error
		receipt, cursor, err = s.executeCanvasCommandProgram(run, &staged, call, tx, policy)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	state.Events, state.CanvasRead = staged.Events, staged.CanvasRead
	// 生成 op 在门面执行里把批次写进 staged；提交成功后随检查点一起落盘。
	state.MediaBatch = staged.MediaBatch
	state.ServerSnapshotHashes = staged.ServerSnapshotHashes
	return receipt, cursor, nil
}

func (s *Service) executeCanvasCommandProgram(run *model.CloudAgentExecution, state *cloudAgentRuntime, call cloudAgentCall, repo *repository.Repository, policy platform.RuntimePolicySetting) (execute.Receipt, *plan.PlanState, error) {
	facadeService := s.canvasCommandFacadeFor(run, state, call, repo, policy, canvasRuntimeEventRecorder(run.ID, state))
	runtime := canvasCommandRuntimeFor(run.UserID, state)
	compiled, err := facadeService.Compile(context.Background(), toFacadeCall(call))
	if err != nil {
		return execute.Receipt{}, nil, err
	}
	cursor := state.CanvasPlanState
	if cursor == nil || cursor.PlanID != call.ID {
		cursor = &plan.PlanState{PlanID: call.ID}
	} else {
		// Execute mutates its cursor. Preserve runtime state until the enclosing
		// business-write transaction has committed successfully.
		raw, cloneErr := json.Marshal(cursor)
		if cloneErr != nil {
			return execute.Receipt{}, nil, cloneErr
		}
		var copied plan.PlanState
		if cloneErr := json.Unmarshal(raw, &copied); cloneErr != nil {
			return execute.Receipt{}, nil, cloneErr
		}
		cursor = &copied
	}
	approved := state.Approval != nil && state.Approval.Decision == "approve" &&
		state.Approval.CallHash == cloudAgentApprovalCallHash(call)
	for _, op := range compiled.Ops {
		if cursor.DecisionFor(op.ID) != "" {
			continue
		}
		autoGenerate := runtime.PermissionMode == "auto" && op.Effect == canvascommand.EffectGenerate
		if approved || autoGenerate || (runtime.PermissionMode == "auto" && op.Effect == canvascommand.EffectDataWrite) {
			cursor.Decide(op.ID, "approve")
		}
	}
	receipt, nextState, err := facadeService.Execute(context.Background(), runtime, toFacadeCall(call), cursor)
	if err != nil {
		return receipt, nil, err
	}
	// The caller stores the cursor only after the receipt transaction succeeds.
	return receipt, nextState, nil
}

func (a *canvasCommandAdapter) nodeModels() *cloudAgentNodeModels {
	return newCloudAgentNodeModels(a.service, a.repo, a.userID)
}

// --- GeneratePort ---

func (a *canvasCommandAdapter) PrepareGenerate(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call, ref *canvascommand.Call) (canvascommand.GeneratePreview, error) {
	if a.run == nil || a.state == nil || a.repo == nil {
		return canvascommand.GeneratePreview{}, errors.New("生成审批缺少运行态或仓库")
	}
	appCall := fromFacadeCall(call)
	runArgs, err := canvasruntime.CanvasRunArgsForCall(appCall)
	if err != nil {
		return canvascommand.GeneratePreview{}, err
	}
	var prepared []cloudAgentMediaBatchPrepared
	var total int64
	if ref != nil {
		decl, declErr := canvasruntime.CanvasNewRunDeclaration(ref.Command)
		if declErr != nil {
			return canvascommand.GeneratePreview{}, declErr
		}
		nodeID, idErr := a.simulatedNewNodeID(fromFacadeCall(*ref))
		if idErr != nil {
			return canvascommand.GeneratePreview{}, idErr
		}
		prepared, total, err = a.prepareDeclaredGenerate(appCall, decl, nodeID)
	} else {
		var args cloudAgentMediaBatchArgs
		var doc map[string]any
		args, doc, err = canvasruntime.CloudAgentCanvasRunBatchArgs(a.repo, a.userID, a.canvasID, appCall)
		if err == nil {
			prepared, total, _, err = a.service.prepareCloudAgentBatchItems(a.run, a.state, appCall, args, doc)
		}
	}
	if err != nil {
		return canvascommand.GeneratePreview{}, err
	}
	if len(prepared) == 0 {
		return canvascommand.GeneratePreview{}, errors.New("run 没有可提交的节点")
	}
	// 审批前先按同一套并发/预算判据拦一次，避免用户批了卡却在执行期才失败。
	limit, _, _ := cloudAgentBatchConcurrency(a.policy, cloudAgentMediaBatchArgs{Concurrency: runArgs.Concurrency, MaxRetries: runArgs.MaxRetries})
	if active, countErr := a.service.repo.ActiveTaskCountForUser(a.run.UserID); countErr == nil && active >= int64(limit) {
		return canvascommand.GeneratePreview{}, kernel.BadAuthRequest(fmt.Sprintf("当前已有 %d 个任务在排队或运行，达到同时任务上限；请等它们完成后再申请批次", active))
	}
	videoSeconds := 0
	for _, entry := range prepared {
		videoSeconds += entry.plan.Args.Duration
	}
	if err := a.validateGenerateBudget(cloudAgentMediaBatchArgs{Mode: prepared[0].plan.Args.Mode, Concurrency: runArgs.Concurrency, Canary: runArgs.Canary, MaxRetries: runArgs.MaxRetries}, prepared, total, videoSeconds); err != nil {
		return canvascommand.GeneratePreview{}, err
	}
	batch := a.newGenerateBatch(runArgs, prepared, total)
	return canvascommand.GeneratePreview{Details: cloudAgentCanvasGenerateDetails(batch, prepared)}, nil
}

func (a *canvasCommandAdapter) SubmitGenerate(ctx context.Context, runtime canvascommand.Context, call canvascommand.Call, ref *canvascommand.Call) (any, error) {
	if a.run == nil || a.state == nil || a.repo == nil {
		return nil, errors.New("生成提交缺少运行态或仓库")
	}
	appCall := fromFacadeCall(call)
	runArgs, err := canvasruntime.CanvasRunArgsForCall(appCall)
	if err != nil {
		return nil, err
	}
	_, args, prepared, total, videoSeconds, err := a.prepareGenerateSubmission(appCall, runArgs, ref, call.Command)
	if err != nil {
		return nil, err
	}
	limit, _, _ := cloudAgentBatchConcurrency(a.policy, args)
	if active, countErr := a.service.repo.ActiveTaskCountForUser(a.run.UserID); countErr == nil && active >= int64(limit) {
		return nil, kernel.BadAuthRequest(fmt.Sprintf("当前已有 %d 个任务在排队或运行，达到同时任务上限；请等它们完成后再提交批次", active))
	}
	if err := a.validateGenerateBudget(args, prepared, total, videoSeconds); err != nil {
		return nil, err
	}
	batch := a.newGenerateBatch(runArgs, prepared, total)
	batch.Phase = cloudAgentMediaBatchPhaseRunning
	if batch.Canary {
		batch.Phase = cloudAgentMediaBatchPhaseCanary
	}
	batch.Items = make([]cloudAgentMediaBatchItem, 0, len(prepared))
	for _, entry := range prepared {
		batch.Items = append(batch.Items, entry.item)
	}
	if raw, err := json.Marshal(batch); err != nil {
		return nil, err
	} else if len(raw) > cloudAgentMediaBatchStateLimit {
		return nil, canvasruntime.CanvasCommandError("command", "too_long", "本批条目的提示词合计过长，请拆成两批")
	}
	latestDoc, err := a.createGenerateDrafts(prepared)
	if err != nil {
		return nil, err
	}
	a.state.MediaBatch = batch
	if a.state.ServerSnapshotHashes == nil {
		a.state.ServerSnapshotHashes = map[string]string{}
	}
	a.state.ServerSnapshotHashes["mediasnapshothash"] = canvasruntime.CloudAgentMediaContentHash(latestDoc)
	summary := cloudAgentCanvasGenerateReceipt(batch, prepared)
	return map[string]any{"output": summary, "summary": summary, "batchId": batch.ID, "batch": cloudAgentMediaBatchSummary(batch, false)}, nil
}

// --- 批次准备与提交 ---

func (a *canvasCommandAdapter) prepareGenerateSubmission(appCall cloudAgentCall, runArgs canvasruntime.CanvasRunArgs, ref *canvascommand.Call, command string) (map[string]any, cloudAgentMediaBatchArgs, []cloudAgentMediaBatchPrepared, int64, int, error) {
	if ref != nil {
		decl, err := canvasruntime.CanvasNewRunDeclaration(ref.Command)
		if err != nil {
			return nil, cloudAgentMediaBatchArgs{}, nil, 0, 0, err
		}
		nodeID, err := canvasruntime.CanvasGenerateTargetNodeID(command)
		if err != nil {
			return nil, cloudAgentMediaBatchArgs{}, nil, 0, 0, err
		}
		_, _, doc, err := a.repo.CanvasDocumentMap(a.userID, a.canvasID)
		if err != nil {
			return nil, cloudAgentMediaBatchArgs{}, nil, 0, 0, err
		}
		prepared, total, err := a.prepareDeclaredGenerate(appCall, decl, nodeID)
		if err != nil {
			return nil, cloudAgentMediaBatchArgs{}, nil, 0, 0, err
		}
		videoSeconds := 0
		for _, entry := range prepared {
			videoSeconds += entry.plan.Args.Duration
		}
		args := cloudAgentMediaBatchArgs{Mode: decl.Mode, Concurrency: runArgs.Concurrency, Canary: runArgs.Canary, MaxRetries: runArgs.MaxRetries}
		return doc, args, prepared, total, videoSeconds, nil
	}
	args, doc, err := canvasruntime.CloudAgentCanvasRunBatchArgs(a.repo, a.userID, a.canvasID, appCall)
	if err != nil {
		return nil, cloudAgentMediaBatchArgs{}, nil, 0, 0, err
	}
	prepared, total, videoSeconds, err := a.service.prepareCloudAgentBatchItems(a.run, a.state, appCall, args, doc)
	if err != nil {
		return nil, cloudAgentMediaBatchArgs{}, nil, 0, 0, err
	}
	return doc, args, prepared, total, videoSeconds, nil
}

// prepareDeclaredGenerate 为 new --run 做一次不扣费试准入：目标节点由 new 的
// 声明给出，报价与模型解析仍走 generate_media 的同一条准入链路。
func (a *canvasCommandAdapter) prepareDeclaredGenerate(call cloudAgentCall, decl canvasruntime.CanvasGenerateDeclaration, nodeID string) ([]cloudAgentMediaBatchPrepared, int64, error) {
	itemArgs := cloudAgentMediaArgs{Mode: decl.Mode, Prompt: decl.Prompt, Title: decl.Title, NodeID: nodeID}
	probe := cloudAgentMediaBatchProbeState(a.state)
	entry, err := a.service.prepareCloudAgentGenerateItem(a.run, probe, call, 0, itemArgs)
	if err != nil {
		return nil, 0, err
	}
	return []cloudAgentMediaBatchPrepared{entry}, entry.item.Amount, nil
}

func (a *canvasCommandAdapter) simulatedNewNodeID(ref cloudAgentCall) (string, error) {
	plan, err := canvasruntime.PrepareCloudAgentCanvasCommandPlan(a.repo, a.userID, a.canvasID, ref,
		&canvasruntime.WriteContext{Models: a.nodeModels(), NewFieldProjection: a.receiptProjection})
	if err != nil {
		return "", err
	}
	if len(plan.Preview.Items) == 0 || strings.TrimSpace(plan.Preview.Items[0].NodeID) == "" {
		return "", errors.New("new 预览没有产出节点 ID")
	}
	return plan.Preview.Items[0].NodeID, nil
}

func (a *canvasCommandAdapter) newGenerateBatch(runArgs canvasruntime.CanvasRunArgs, prepared []cloudAgentMediaBatchPrepared, total int64) *cloudAgentMediaBatch {
	_, concurrency, maxRetries := cloudAgentBatchConcurrency(a.policy, cloudAgentMediaBatchArgs{
		Concurrency: runArgs.Concurrency, MaxRetries: runArgs.MaxRetries, Canary: runArgs.Canary,
	})
	modelName := ""
	if len(prepared) > 0 {
		modelName = prepared[0].model
	}
	return &cloudAgentMediaBatch{
		ID: a.generateBatchID(), CallID: a.call.ID, Mode: prepared[0].plan.Args.Mode, ModelName: modelName,
		Phase: cloudAgentMediaBatchPhaseApproval, Concurrency: concurrency,
		Canary: runArgs.Canary && len(prepared) > 1, MaxRetries: maxRetries,
		CapMicrocredits: total * int64(1+maxRetries),
	}
}

func (a *canvasCommandAdapter) generateBatchID() string {
	return fmt.Sprintf("%s-%d-%d", a.run.ID, a.state.Step, a.state.CallIndex)
}

// createGenerateDrafts 在提交事务里把待生成配置投影到目标节点，返回最新画布文档。
func (a *canvasCommandAdapter) createGenerateDrafts(prepared []cloudAgentMediaBatchPrepared) (map[string]any, error) {
	resourceIDs := make([]string, 0)
	seen := map[string]bool{}
	latestDoc := map[string]any(nil)
	for _, entry := range prepared {
		_, _, doc, err := a.repo.CanvasDocumentMap(a.userID, a.canvasID)
		if err != nil {
			return nil, err
		}
		latestDoc = doc
		entry.plan.Args.SnapshotHash = canvasruntime.CloudAgentMediaContentHash(doc)
		if err := createCloudAgentMediaNode(a.repo, a.userID, a.canvasID, entry.plan, nil, a.policy, a.recorder); err != nil {
			return nil, err
		}
		for _, id := range entry.item.ResourceIDs {
			if !seen[id] {
				seen[id] = true
				resourceIDs = append(resourceIDs, id)
			}
		}
	}
	if len(resourceIDs) > 0 {
		if err := a.repo.UpsertCloudAgentResourceLeases(a.userID, a.run.ID, a.generateBatchID(), resourceIDs, time.Now().UTC().Add(cloudAgentMediaBatchLeaseLifetime)); err != nil {
			return nil, err
		}
	}
	return latestDoc, nil
}

func (a *canvasCommandAdapter) validateGenerateBudget(args cloudAgentMediaBatchArgs, prepared []cloudAgentMediaBatchPrepared, total int64, videoSeconds int) error {
	budget := a.state.Request.Budget
	if budget.MaxGenerationTasks > 0 && a.state.Generations+len(prepared) > budget.MaxGenerationTasks {
		return canvasruntime.CloudAgentFieldError("items", "item_count", fmt.Sprintf("本轮最多还能生成 %d 条，本批有 %d 条；请拆批，或请用户调高本轮生成次数预算", budget.MaxGenerationTasks-a.state.Generations, len(prepared)))
	}
	if args.Mode == "video" && budget.MaxVideoSeconds > 0 && a.state.VideoSeconds+videoSeconds > budget.MaxVideoSeconds {
		return canvasruntime.CloudAgentFieldError("items", "item_count", fmt.Sprintf("本批视频共 %d 秒，超过本轮剩余视频时长预算 %d 秒；请拆批，或请用户调高预算", videoSeconds, budget.MaxVideoSeconds-a.state.VideoSeconds))
	}
	orders, err := a.service.repo.BillingOrdersByTaskIDs(a.run.UserID, a.state.TaskIDs)
	if err != nil {
		return err
	}
	remaining := int64(math.Floor(budget.MaxCredits * float64(billing.CreditScale)))
	for _, order := range orders {
		remaining -= order.AmountMicrocredits
	}
	if total > remaining {
		return canvasruntime.CloudAgentFieldError("items", "item_count", fmt.Sprintf("本批预计 %s，超过本轮剩余积分预算 %s；请拆批，或请用户调高本轮积分预算", cloudAgentCreditsLabel(total), cloudAgentCreditsLabel(remaining)))
	}
	return nil
}

func cloudAgentCanvasGenerateDetails(batch *cloudAgentMediaBatch, prepared []cloudAgentMediaBatchPrepared) []string {
	details := []string{fmt.Sprintf("条目：%d", len(prepared))}
	if batch.ModelName != "" {
		details = append(details, "模型："+kernel.TruncateRunes(batch.ModelName, 80))
	}
	spec := make([]string, 0, 4)
	if len(prepared) > 0 {
		first := prepared[0].plan.Args
		for _, value := range []string{first.Size, first.Quality, first.ImageResolution} {
			if strings.TrimSpace(value) != "" {
				spec = append(spec, strings.TrimSpace(value))
			}
		}
		if first.Duration > 0 {
			spec = append(spec, fmt.Sprintf("%d 秒", first.Duration))
		}
	}
	if len(spec) > 0 {
		details = append(details, "规格："+strings.Join(spec, " · "))
	}
	var total int64
	for _, entry := range prepared {
		total += entry.item.Amount
	}
	if total > 0 {
		details = append(details, "预估："+cloudAgentCreditsLabel(total))
	}
	if batch.Concurrency > 0 {
		details = append(details, fmt.Sprintf("并发：%d", batch.Concurrency))
	}
	if batch.MaxRetries > 0 {
		details = append(details, fmt.Sprintf("每条最多重试 %d 次", batch.MaxRetries))
	}
	if batch.Canary {
		details = append(details, "先试跑第 1 条，其余等待放行")
	}
	return details
}

func cloudAgentCanvasGenerateReceipt(batch *cloudAgentMediaBatch, prepared []cloudAgentMediaBatchPrepared) string {
	label := map[string]string{"image": "图片", "video": "视频", "audio": "音频"}[batch.Mode]
	summary := fmt.Sprintf("已提交 %d 个%s生成任务（批次 %s）", len(prepared), label, batch.ID)
	if batch.Canary {
		summary += fmt.Sprintf("；先试跑第 1 条，其余 %d 条等待 media_batch_control(action=continue) 放行", len(prepared)-1)
	}
	return summary
}

// --- NodeRefPort ---

func (a *canvasCommandAdapter) CreatedNodeID(callID string) string {
	if a.createdNodeIDs == nil {
		return ""
	}
	return a.createdNodeIDs[callID]
}
