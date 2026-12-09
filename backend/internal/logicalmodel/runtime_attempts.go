package logicalmodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"yingce/backend/internal/billing"
	"yingce/backend/internal/generation"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	taskmod "yingce/backend/internal/task"
)

func (s *Runtime) createRouteAttempt(task *model.Task, routed *RoutedModel, attemptNumber int) (*model.RouteAttempt, error) {
	id, err := s.repo.NextPrefixedID("ATTEMPT")
	if err != nil {
		return nil, err
	}
	channelModel, err := s.repo.ChannelModelByID(routed.ChannelModel.ChannelID, routed.ChannelModel.ID)
	if err != nil {
		return nil, err
	}
	attempt := &model.RouteAttempt{ID: id, TaskID: task.ID, RouteRun: task.RouteRun, AttemptNumber: attemptNumber, LogicalModelID: routed.LogicalModel.ID, LogicalModelRevisionID: routed.Revision.ID, RouteID: routed.Route.ID, ChannelModelID: channelModel.ID, ChannelID: channelModel.ChannelID, Status: "selected", DispatchState: "not_sent", StartedAt: time.Now()}
	if err := s.repo.CreateRouteAttempt(attempt); err != nil {
		return nil, err
	}
	return attempt, nil
}

func (s *Runtime) beginTaskRouteAttempt(task *model.Task) (*model.RouteAttempt, error) {
	if task == nil {
		return nil, nil
	}
	attempts, err := s.repo.RouteAttempts(task.ID, task.RouteRun)
	if err != nil {
		return nil, err
	}
	if len(attempts) > 0 {
		existing := &attempts[len(attempts)-1]
		switch existing.DispatchState {
		case "not_sent":
			return existing, nil
		case "accepted", "submission_unknown":
			return s.recoverSubmittedRouteAttempt(task, existing)
		case "rejected_no_job":
			if task.LogicalModelID == "" {
				return nil, errors.New("上游已拒绝本次请求，请检查渠道配置后再试")
			}
			return s.switchTaskToNextRoute(task, attempts)
		}
	}
	if task.LogicalModelID == "" {
		return s.createDirectTaskAttempt(task)
	}
	routed, routeErr := s.routedModelForTaskSelection(task)
	if routeErr != nil {
		return s.switchTaskToNextRoute(task, attempts)
	}
	return s.createRouteAttempt(task, routed, len(attempts)+1)
}

func (s *Runtime) recoverSubmittedRouteAttempt(task *model.Task, existing *model.RouteAttempt) (*model.RouteAttempt, error) {
	if existing.ProviderRequestID == "" && task.ProviderRequestID == "" {
		if existing.DispatchState == "accepted" {
			return nil, NewRouteDispatchUncertain("上游已接受请求，但没有可恢复的任务 ID")
		}
		return nil, NewRouteDispatchUncertain("上一次提交结果不明确，为避免重复扣费已停止自动重发")
	}
	if task.ProviderRequestID == "" {
		task.ProviderRequestID = existing.ProviderRequestID
		if err := s.repo.UpdateTaskProviderState(task.ID, task.ProviderRequestID, task.PollStage, task.NextPollAt); err != nil {
			return nil, err
		}
	}
	if existing.DispatchState == "submission_unknown" {
		existing.DispatchState = "accepted"
		if err := s.repo.SaveRouteAttempt(existing); err != nil {
			return nil, err
		}
	}
	return existing, nil
}

func (s *Runtime) markRouteAttemptDispatching(attempt *model.RouteAttempt) error {
	if attempt == nil || attempt.DispatchState != "not_sent" {
		return nil
	}
	// A stale worker must not dispatch the same selected attempt a second time.
	if err := s.repo.MarkRouteAttemptDispatching(attempt.ID); err != nil {
		return routeDispatchUncertainError{"提交状态未能独占确认，为避免重复扣费已停止自动重发"}
	}
	attempt.Status, attempt.DispatchState = "dispatching", "submission_unknown"
	return nil
}

func isRouteDispatchUncertain(err error) bool {
	var target routeDispatchUncertainError
	return errors.As(err, &target)
}

type taskRouteSnapshot struct {
	logicalModel *model.LogicalModel
	revision     *model.LogicalModelRevision
	route        *model.LogicalModelRoute
	channelModel *model.ChannelModel
}

func (s *Runtime) selectedTaskRouteSnapshot(task *model.Task) (*taskRouteSnapshot, error) {
	route, err := s.repo.LogicalModelRoute(task.RouteID)
	if err != nil {
		return nil, err
	}
	if !route.Enabled || route.Weight <= 0 || route.LogicalModelRevisionID != task.LogicalModelRevisionID {
		return nil, errors.New("任务使用的模型服务配置已失效")
	}
	if route.ChannelModelID != task.ChannelModelID {
		return nil, errors.New("任务使用的模型服务配置已失效")
	}
	channelModel, err := s.repo.ChannelModel(task.ChannelModelID)
	if err != nil {
		return nil, err
	}
	if !channelModel.Enabled {
		return nil, errors.New("任务使用的模型服务配置已失效")
	}
	if _, err := s.repo.SystemChannel(channelModel.ChannelID); err != nil {
		return nil, err
	}
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil {
		return nil, err
	}
	revision, err := s.repo.LogicalModelRevision(task.LogicalModelRevisionID)
	if err != nil {
		return nil, err
	}
	if revision.LogicalModelID != logicalModel.ID {
		return nil, errors.New("任务前台模型版本不一致")
	}
	return &taskRouteSnapshot{logicalModel: logicalModel, revision: revision, route: route, channelModel: channelModel}, nil
}

func (s *Runtime) routedModelForTaskSelection(task *model.Task) (*RoutedModel, error) {
	snapshot, err := s.selectedTaskRouteSnapshot(task)
	if err != nil {
		return nil, err
	}
	logicalModel, revision := snapshot.logicalModel, snapshot.revision
	route, channelModel := snapshot.route, snapshot.channelModel
	productSpec, err := generation.DecodeCapabilitySpec(revision.CapabilitySpecJSON)
	if err != nil {
		return nil, err
	}
	capabilitySpec, err := channelModelCapabilitySpec(*channelModel, s)
	if err != nil || s.logicalRouteBlocked(cachedLogicalRoute{Route: *route, CapabilitySpec: capabilitySpec, ChannelModel: *channelModel}) {
		return nil, errors.New("当前模型服务暂不可用")
	}
	productSpec = capabilitySpecWithRoutePresets(productSpec, []generation.CapabilitySpec{capabilitySpec})
	defaults, err := DecodeLogicalDefaults(revision.DefaultOptionsJSON, productSpec)
	if err != nil {
		return nil, err
	}
	if logicalModel.PricePolicy == "channel" && !channelModel.PriceConfigured {
		return nil, errors.New("任务使用的模型服务价格配置已失效")
	}
	if logicalModel.PricePolicy == "unified" && logicalModel.BillingMode == "token" && !SupportsTokenBilling(logicalModel.Capability, channelModel.Protocol) {
		return nil, errors.New("任务使用的模型服务不再支持当前 Token 计费配置")
	}
	routed := &RoutedModel{LogicalModel: *logicalModel, Revision: *revision, Route: *route, ChannelModel: *channelModel, CapabilitySpec: capabilitySpec, Defaults: defaults}
	return routed, nil
}

func (s *Runtime) switchTaskToNextRoute(task *model.Task, attempts []model.RouteAttempt) (*model.RouteAttempt, error) {
	decrypted, err := s.deps.DecryptTaskInputJSON(task.InputJSON)
	if err != nil {
		return nil, err
	}
	var input map[string]any
	if err := decodeRuntimeJSON([]byte(decrypted), &input); err != nil {
		return nil, kernel.BadAuthRequest("任务输入格式无效，无法恢复模型服务")
	}
	routed, err := s.nextTaskRouteSelection(task, input, attempts)
	if err != nil {
		return nil, err
	}
	prepared, err := s.prepareTaskRouteSwitch(task, input, routed)
	if err != nil {
		return nil, err
	}
	if err := s.commitTaskRouteSwitch(task, routed, prepared); err != nil {
		return nil, err
	}
	return s.createRouteAttempt(task, routed, len(attempts)+1)
}

func (s *Runtime) nextTaskRouteSelection(task *model.Task, input map[string]any, attempts []model.RouteAttempt) (*RoutedModel, error) {
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil {
		return nil, err
	}
	revision, err := s.repo.LogicalModelRevision(task.LogicalModelRevisionID)
	if err != nil || revision.LogicalModelID != logicalModel.ID {
		return nil, errors.New("任务前台模型版本不存在或归属不一致")
	}
	productSpec, err := generation.DecodeCapabilitySpec(revision.CapabilitySpecJSON)
	if err != nil {
		return nil, err
	}
	candidates, err := s.taskRouteCandidates(logicalModel, revision)
	if err != nil {
		return nil, err
	}
	productSpec = capabilitySpecWithRoutePresets(productSpec, enabledLogicalRouteSpecs(candidates))
	defaults, err := DecodeLogicalDefaults(revision.DefaultOptionsJSON, productSpec)
	if err != nil {
		return nil, err
	}
	intent := ResolveIntent(productSpec, IntentFromTaskInput(input, task.Type, task.Operation), defaults)
	if match := MatchCapability(productSpec, intent); !match.Matched {
		return nil, kernel.BadAuthRequest("任务参数不再符合前台模型能力：" + strings.Join(match.Reasons, "；"))
	}
	selected, err := s.chooseNextTaskRoute(task, attempts, candidates, intent, logicalModel.PricePolicy == "channel")
	if err != nil {
		return nil, err
	}
	var priceTier *model.ChannelModelPriceTier
	if logicalModel.PricePolicy == "channel" {
		priceTier = PriceTierForIntent(selected.ChannelModel, intent, selected.CapabilitySpec)
		if priceTier == nil {
			return nil, kernel.BadAuthRequest("当前模型尚未配置所选规格的价格")
		}
	}
	return &RoutedModel{LogicalModel: *logicalModel, Revision: *revision, Route: selected.Route, ChannelModel: selected.ChannelModel, CapabilitySpec: selected.CapabilitySpec, PriceTier: priceTier, Defaults: defaults, Intent: intent}, nil
}

func (s *Runtime) taskRouteCandidates(logicalModel *model.LogicalModel, revision *model.LogicalModelRevision) ([]cachedLogicalRoute, error) {
	routes, err := s.repo.LogicalModelRoutes(revision.ID, false)
	if err != nil {
		return nil, err
	}
	channelModelIDs := make([]string, 0, len(routes))
	for _, route := range routes {
		channelModelIDs = append(channelModelIDs, route.ChannelModelID)
	}
	channelModels, err := s.repo.ChannelModelsByIDs(channelModelIDs)
	if err != nil {
		return nil, err
	}
	channelIDs := make([]string, 0, len(channelModels))
	for _, channelModel := range channelModels {
		channelIDs = append(channelIDs, channelModel.ChannelID)
	}
	systemChannels, err := s.repo.SystemChannelsByIDs(channelIDs, false)
	if err != nil {
		return nil, err
	}
	enabledSystemChannels := make(map[string]bool, len(systemChannels))
	for _, channel := range systemChannels {
		enabledSystemChannels[channel.ID] = true
	}
	channelModelByID := make(map[string]model.ChannelModel, len(channelModels))
	for _, channelModel := range channelModels {
		if channelModel.Enabled && enabledSystemChannels[channelModel.ChannelID] && (logicalModel.PricePolicy != "channel" || HasActivePriceTier(channelModel)) {
			channelModelByID[channelModel.ID] = channelModel
		}
	}
	candidates := make([]cachedLogicalRoute, 0, len(routes))
	for _, route := range routes {
		channelModel, channelOK := channelModelByID[route.ChannelModelID]
		if !channelOK {
			continue
		}
		capabilitySpec, specErr := channelModelCapabilitySpec(channelModel, s)
		if specErr != nil {
			continue
		}
		candidates = append(candidates, cachedLogicalRoute{Route: route, CapabilitySpec: capabilitySpec, ChannelModel: channelModel})
	}
	return candidates, nil
}

func (s *Runtime) chooseNextTaskRoute(task *model.Task, attempts []model.RouteAttempt, candidates []cachedLogicalRoute, intent Intent, channelPricing bool) (cachedLogicalRoute, error) {
	tried := make(map[string]bool, len(attempts))
	for _, attempt := range attempts {
		tried[attempt.RouteID] = true
	}
	access, err := s.deps.UserAccess(task.UserID)
	if err != nil {
		return cachedLogicalRoute{}, err
	}
	eligible := s.eligibleLogicalRoutes(access, candidates, intent, tried, channelPricing)
	if len(eligible) == 0 {
		return cachedLogicalRoute{}, kernel.BadAuthRequest("当前模型暂时无法满足这组输入和参数")
	}
	return weightedRoute(eligible), nil
}

type preparedTaskRouteSwitch struct {
	inputJSON   string
	replacement *model.BillingOrder
	cost        model.BillingCostSnapshot
}

func (s *Runtime) prepareTaskRouteSwitch(task *model.Task, input map[string]any, routed *RoutedModel) (*preparedTaskRouteSwitch, error) {
	nextInput := applyRuntimeProviderSelection(input, routed)
	if err := s.validateTaskCapability(nextInput); err != nil {
		return nil, err
	}
	if err := s.protectTaskSecrets(nextInput); err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(nextInput)
	if err != nil {
		return nil, err
	}
	replacement, err := s.routeReplacementBillingOrder(task, routed, nextInput)
	if err != nil {
		return nil, err
	}
	var costOrder model.BillingOrder
	if replacement != nil {
		costOrder.BillingCostSnapshot = replacement.BillingCostSnapshot
	} else if task.BillingOrderID != "" {
		config, _ := nextInput["config"].(map[string]any)
		capability := routed.ChannelModel.Capability
		snapshotCreditCost(&costOrder, PriceTierForIntent(routed.ChannelModel, routed.Intent, routed.CapabilitySpec), billing.RequestedBillingQuantity(capability, config), billing.EstimateTaskBillingTokens(nextInput, capability))
	}
	return &preparedTaskRouteSwitch{inputJSON: string(encoded), replacement: replacement, cost: costOrder.BillingCostSnapshot}, nil
}

func (s *Runtime) commitTaskRouteSwitch(task *model.Task, routed *RoutedModel, prepared *preparedTaskRouteSwitch) error {
	// Route CAS, replacement charge and cost snapshot remain one store transaction.
	if err := s.repo.SwitchTaskLogicalRoute(task.ID, task.RouteID, routed.Route.ID, prepared.inputJSON, task.BillingOrderID, routed.ChannelModel.ChannelID, routed.ChannelModel.ID, prepared.replacement, prepared.cost); err != nil {
		if errors.Is(err, ErrInsufficientCredits) {
			return kernel.BadAuthRequest("模型服务价格发生变化，当前积分余额不足")
		}
		if errors.Is(err, ErrBillingChargeLimit) {
			return creationConflict("备用线路报价超过已批准费用上限，未切换线路；请重新确认生成报价")
		}
		return err
	}
	// Publish the new in-memory selection only after the transaction succeeds.
	task.RouteID = routed.Route.ID
	task.ChannelModelID = routed.ChannelModel.ID
	task.InputJSON = prepared.inputJSON
	task.ProviderRequestID = ""
	return nil
}

func (s *Runtime) routeReplacementBillingOrder(task *model.Task, routed *RoutedModel, input map[string]any) (*model.BillingOrder, error) {
	if routed.LogicalModel.PricePolicy != "channel" || task.BillingOrderID == "" {
		return nil, nil
	}
	config, _ := input["config"].(map[string]any)
	capability := generation.NormalizeCapability(fmt.Sprint(input["mode"]))
	if capability == "" {
		capability = taskmod.CapabilityFromTaskType(task.Type)
	}
	priceTierID, _ := config["priceTierId"].(string)
	// 换线路仍属于同一次任务：分时 Token 规则沿用原订单创建时的时段。
	current, err := s.repo.BillingOrder(task.BillingOrderID)
	if err != nil {
		return nil, err
	}
	replacement, err := s.newBillingOrderWithPriceTierAt(current.CreatedAt, task.UserID, task.ID, "route-switch:"+task.ID+":"+routed.Route.ID, routed.ChannelModel.ChannelID, routed.ChannelModel.ModelKey, capability, kernel.FirstNonEmpty(strings.TrimSpace(task.Operation), task.Type), billing.RequestedBillingQuantity(capability, config), s.estimateTaskBilling(task.UserID, input, capability), strings.TrimSpace(priceTierID), routed.Intent)
	if err != nil {
		return nil, err
	}
	replacement.Model = routed.LogicalModel.Code
	return replacement, nil
}

func (s *Runtime) nextRouteAttemptAfterFailure(task *model.Task, attempt *model.RouteAttempt, taskErr error) (*model.RouteAttempt, error) {
	if task == nil || task.LogicalModelID == "" || attempt == nil || attempt.DispatchState != "rejected_no_job" {
		return nil, nil
	}
	if errors.Is(taskErr, context.Canceled) || errors.Is(taskErr, context.DeadlineExceeded) {
		return nil, nil
	}
	s.blockLogicalRouteForFailure(attempt, taskErr)
	attempts, err := s.repo.RouteAttempts(task.ID, task.RouteRun)
	if err != nil {
		return nil, err
	}
	return s.switchTaskToNextRoute(task, attempts)
}

func (s *Runtime) blockLogicalRouteForFailure(attempt *model.RouteAttempt, taskErr error) {
	if attempt == nil {
		return
	}
	key := ""
	duration := time.Duration(0)
	if attempt.FailureCode == "upstream_401" || attempt.FailureCode == "upstream_403" {
		key, duration = "channel:"+attempt.ChannelID, 10*time.Minute
	} else if attempt.FailureCode == "upstream_404" {
		key, duration = "channel-model:"+attempt.ChannelModelID, 10*time.Minute
	} else if attempt.FailureCode == "upstream_429" {
		key, duration = "channel:"+attempt.ChannelID, 30*time.Second
		if retry := s.deps.FailureFacts(taskErr).RetryAfter; retry > 0 {
			duration = retry
		}
	}
	if key == "" || duration <= 0 {
		return
	}
	until := time.Now().Add(duration)
	s.routeHealthMu.Lock()
	// 本地状态是 Redis 不可用时的降级，也能覆盖 Redis 写入瞬间的网络抖动。
	s.routeHealthBlocked[key] = until
	s.routeHealthMu.Unlock()
	if s.coordinator != nil && s.coordinator.Enabled() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		if err := s.coordinator.BlockRoute(ctx, key, until); err != nil {
			log.Printf("logical route distributed health update failed key=%s: %v", key, err)
		}
	}
}

func (s *Runtime) prepareLogicalTaskRetry(task *model.Task, input map[string]any) error {
	if task == nil || task.LogicalModelID == "" {
		return nil
	}
	intent := IntentFromTaskInput(input, task.Type, task.Operation)
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil {
		return err
	}
	var routed *RoutedModel
	if logicalModel.ArchivedAt != nil {
		// 归档只隐藏新任务的公开目录；历史任务重试必须使用任务快照，不能重新从公开目录选路。
		routed, err = s.resolveArchivedTaskRoute(task, intent)
	} else {
		var access *Access
		if access, err = s.deps.UserAccess(task.UserID); err != nil {
			return err
		}
		routed, err = s.resolveLogicalModel(access, task.LogicalModelID, intent)
	}
	if err != nil {
		return err
	}
	input = applyRuntimeProviderSelection(input, routed)
	if err := s.validateTaskCapability(input); err != nil {
		return err
	}
	if err := s.protectTaskSecrets(input); err != nil {
		return err
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return err
	}
	task.LogicalModelRevisionID = routed.Revision.ID
	task.RouteID = routed.Route.ID
	task.ChannelModelID = routed.ChannelModel.ID
	task.Model = routed.LogicalModel.Code
	task.Provider = "managed"
	task.InputJSON = string(encoded)
	return nil
}

func (s *Runtime) archivedTaskRouteSnapshot(task *model.Task) (*taskRouteSnapshot, error) {
	if task == nil || task.LogicalModelID == "" || task.LogicalModelRevisionID == "" || task.RouteID == "" || task.ChannelModelID == "" {
		return nil, kernel.BadAuthRequest("历史任务缺少完整的模型服务快照，无法重试")
	}
	logicalModel, err := s.repo.LogicalModel(task.LogicalModelID)
	if err != nil {
		return nil, err
	}
	if logicalModel.ArchivedAt == nil {
		return nil, kernel.BadAuthRequest("任务模型已恢复为可用模型，请重新选择后重试")
	}
	revision, err := s.repo.LogicalModelRevision(task.LogicalModelRevisionID)
	if err != nil || revision.LogicalModelID != logicalModel.ID {
		return nil, kernel.BadAuthRequest("历史任务前台模型版本不存在或归属不一致")
	}
	route, err := s.repo.LogicalModelRoute(task.RouteID)
	if err != nil || route.LogicalModelRevisionID != revision.ID || route.ChannelModelID != task.ChannelModelID || !route.Enabled || route.Weight <= 0 {
		return nil, kernel.BadAuthRequest("历史任务原模型供应线路已失效，无法重试")
	}
	channelModel, err := s.repo.ChannelModel(task.ChannelModelID)
	if err != nil || !channelModel.Enabled {
		return nil, kernel.BadAuthRequest("历史任务原模型服务已失效，无法重试")
	}
	if _, err := s.repo.SystemChannel(channelModel.ChannelID); err != nil {
		return nil, kernel.BadAuthRequest("历史任务原模型渠道已失效，无法重试")
	}
	return &taskRouteSnapshot{logicalModel: logicalModel, revision: revision, route: route, channelModel: channelModel}, nil
}

func (s *Runtime) resolveArchivedTaskRoute(task *model.Task, intent Intent) (*RoutedModel, error) {
	snapshot, err := s.archivedTaskRouteSnapshot(task)
	if err != nil {
		return nil, err
	}
	logicalModel, revision := snapshot.logicalModel, snapshot.revision
	route, channelModel := snapshot.route, snapshot.channelModel
	productSpec, err := generation.DecodeCapabilitySpec(revision.CapabilitySpecJSON)
	if err != nil {
		return nil, err
	}
	capabilitySpec, err := channelModelCapabilitySpec(*channelModel, s)
	if err != nil || s.logicalRouteBlocked(cachedLogicalRoute{Route: *route, CapabilitySpec: capabilitySpec, ChannelModel: *channelModel}) {
		return nil, kernel.BadAuthRequest("历史任务原模型供应线路暂不可用，无法重试")
	}
	productSpec = capabilitySpecWithRoutePresets(productSpec, []generation.CapabilitySpec{capabilitySpec})
	defaults, err := DecodeLogicalDefaults(revision.DefaultOptionsJSON, productSpec)
	if err != nil {
		return nil, err
	}
	intent.Options = MergeIntentDefaults(intent.Options, defaults)
	if match := MatchCapability(productSpec, intent); !match.Matched {
		return nil, kernel.BadAuthRequest("历史任务不再符合前台模型能力：" + strings.Join(match.Reasons, "；"))
	}
	if match := MatchCapability(capabilitySpec, intent); !match.Matched {
		return nil, kernel.BadAuthRequest("历史任务原供应线路不再支持这些参数：" + strings.Join(match.Reasons, "；"))
	}
	if logicalModel.PricePolicy == "channel" && !channelModel.PriceConfigured {
		return nil, kernel.BadAuthRequest("历史任务原模型价格配置已失效，无法重试")
	}
	return &RoutedModel{LogicalModel: *logicalModel, Revision: *revision, Route: *route, ChannelModel: *channelModel, CapabilitySpec: capabilitySpec, Defaults: defaults, Intent: intent}, nil
}

func (s *Runtime) finishTaskRouteAttempt(attempt *model.RouteAttempt, task *model.Task, taskErr error) {
	if attempt == nil {
		return
	}
	now := time.Now()
	attempt.CompletedAt = &now
	if task != nil {
		attempt.ProviderRequestID = task.ProviderRequestID
	}
	if taskErr == nil {
		attempt.Status = "succeeded"
		attempt.DispatchState = "accepted"
	} else {
		attempt.Status = "failed"
		attempt.FailureMessage = kernel.TruncateRunes(s.deps.FailureFacts(taskErr).Message, 1000)
		attempt.FailureCode = s.deps.FailureFacts(taskErr).Code
		if attempt.ProviderRequestID != "" {
			attempt.DispatchState = "accepted"
		} else if s.deps.FailureFacts(taskErr).SafeRejection {
			attempt.DispatchState = "rejected_no_job"
		} else {
			attempt.DispatchState = "submission_unknown"
		}
	}
	if err := s.repo.SaveRouteAttempt(attempt); err != nil {
		log.Printf("route attempt terminal state save failed attempt_id=%s task_id=%s: %v", attempt.ID, attempt.TaskID, err)
	}
}
