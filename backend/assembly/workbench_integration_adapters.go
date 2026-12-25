package assembly

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	"bashart/backend/capability/identity"
	"bashart/backend/capability/logicalmodel"
	"bashart/backend/capability/policysettings"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	providerapi "bashart/backend/capability/provider/api"
	taskapi "bashart/backend/capability/task/api"
	taskstore "bashart/backend/capability/task/store"
)

// logicalModelNameHolder breaks the billing -> logicalmodel construction order
// dependency: billing is built inside BuildSlice1 before the workbench catalog
// exists, so the model-name readers resolve the catalog through this local
// pointer assigned once the logicalmodel module is constructed. The nil target
// answers an explicit empty projection rather than failing a read.
type logicalModelNameHolder struct {
	logical *logicalmodel.Module
}

// billingModelNames projects logicalmodel's name directory onto billing's
// read-time model projection port.
type billingModelNames struct {
	holder *logicalModelNameHolder
}

func (a billingModelNames) ModelNamesByIDs(ctx context.Context, ids []string) ([]billingapi.ModelNameProjection, error) {
	if a.holder == nil || a.holder.logical == nil || len(ids) == 0 {
		return []billingapi.ModelNameProjection{}, nil
	}
	projections, err := a.holder.logical.ModelNamesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]billingapi.ModelNameProjection, 0, len(projections))
	for _, projection := range projections {
		out = append(out, billingapi.ModelNameProjection{
			ID: projection.ID, Code: projection.Code, Name: projection.Name,
		})
	}
	return out, nil
}

// callLogModelNames projects logicalmodel's name directory onto channeladmin's
// call-log model projection port.
type callLogModelNames struct {
	holder *logicalModelNameHolder
}

func (a callLogModelNames) ModelNamesByIDs(ctx context.Context, ids []string) ([]channeladminapi.ModelNameProjection, error) {
	if a.holder == nil || a.holder.logical == nil || len(ids) == 0 {
		return []channeladminapi.ModelNameProjection{}, nil
	}
	projections, err := a.holder.logical.ModelNamesByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]channeladminapi.ModelNameProjection, 0, len(projections))
	for _, projection := range projections {
		out = append(out, channeladminapi.ModelNameProjection{
			ID: projection.ID, Code: projection.Code, Name: projection.Name,
		})
	}
	return out, nil
}

// frontend models catalog gate. A missing row or corrupt value fails closed to
// disabled (not an error that widens the catalog); a store failure propagates
// so the public list never silently widens.
type logicalCatalogGateAdapter struct {
	policy *policysettings.Module
}

func newFrontendModelsGate(policy *policysettings.Module) logicalCatalogGateAdapter {
	return logicalCatalogGateAdapter{policy: policy}
}

func (g logicalCatalogGateAdapter) FrontendModelsEnabled(ctx context.Context) (bool, error) {
	if g.policy == nil {
		return false, nil
	}
	availability, err := g.policy.FeatureAvailability(ctx)
	if err != nil {
		if errors.Is(err, policysettingsapi.ErrMissingKey) || errors.Is(err, policysettingsapi.ErrInvalidValue) {
			return false, nil
		}
		return false, err
	}
	return availability.FrontendModelsEnabled, nil
}

// taskUpstreamQuery resolves the frozen task's channel credentials and asks
// the provider capability for one read-only upstream job lookup. The provider
// error identity is preserved verbatim so task recovery can classify a 404 as
// the explicit not_found conclusion instead of a dependency failure.
type taskUpstreamQuery struct {
	channels channeladminapi.CredentialReader
	provider providerapi.TaskQuerier
}

func (q taskUpstreamQuery) QueryTask(ctx context.Context, req taskapi.UpstreamQueryRequest) (taskapi.UpstreamQueryResult, error) {
	if q.channels == nil || q.provider == nil {
		return taskapi.UpstreamQueryResult{}, fmt.Errorf("%w: upstream query port is not wired", taskapi.ErrRecoveryUnavailable)
	}
	credentials, err := q.channels.Credentials(ctx, strings.TrimSpace(req.ChannelID))
	if err != nil {
		return taskapi.UpstreamQueryResult{}, fmt.Errorf("%w: channel credentials unavailable: %w", taskapi.ErrRecoveryUnavailable, err)
	}
	baseURL := strings.TrimSpace(credentials.BaseURL)
	if baseURL == "" {
		return taskapi.UpstreamQueryResult{}, fmt.Errorf("%w: channel base URL is empty", taskapi.ErrRecoveryUnavailable)
	}
	headers := map[string]string{}
	if apiKey := strings.TrimSpace(credentials.APIKey); apiKey != "" {
		headers["Authorization"] = "Bearer " + apiKey
	}
	result, err := q.provider.QueryTask(ctx, providerapi.QueryTaskRequest{
		Protocol:       req.Protocol,
		BaseURL:        baseURL,
		Model:          req.Model,
		Capability:     req.Capability,
		Operation:      req.Operation,
		ProviderTaskID: req.ProviderRequestID,
		Headers:        headers,
	})
	if err != nil {
		// Keep the provider error identity (especially ErrTaskNotFound) intact;
		// the task recovery axis maps it onto UpstreamStatus "not_found".
		return taskapi.UpstreamQueryResult{}, err
	}
	media := make([]taskapi.UpstreamQueryMedia, 0, len(result.Media))
	for _, entry := range result.Media {
		media = append(media, taskapi.UpstreamQueryMedia{
			URL: entry.URL, Kind: entry.Kind, Role: entry.Role,
			MIMEType: entry.MIMEType, Name: entry.Name, Order: entry.Order,
		})
	}
	return taskapi.UpstreamQueryResult{
		Status: string(result.Status), Stage: result.Stage, Message: result.Message, Media: media,
	}, nil
}

// billingOrderProjectionReader adapts billing's order snapshots onto
// channeladmin's call-log projection port. CostMicrocredits stays nil when
// billing's read-time cost projection is unknown; hold/actual/refund are never
// reused as cost.
type billingOrderProjectionReader struct {
	billing *billing.Module
}

func (r billingOrderProjectionReader) BillingOrdersByIDs(ctx context.Context, ids []string) (map[string]channeladminapi.BillingOrderProjection, error) {
	out := make(map[string]channeladminapi.BillingOrderProjection, len(ids))
	if r.billing == nil || len(ids) == 0 {
		return out, nil
	}
	orders, err := r.billing.OrdersByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, order := range orders {
		reserved, err := bigToInt64(order.ReservedMicrocredits)
		if err != nil {
			return nil, fmt.Errorf("channeladmin: order %s reserved amount: %w", order.ID, err)
		}
		actual, err := bigToInt64(order.ActualMicrocredits)
		if err != nil {
			return nil, fmt.Errorf("channeladmin: order %s actual amount: %w", order.ID, err)
		}
		var cost *int64
		if order.CostMicrocredits != nil {
			value, err := bigToInt64(*order.CostMicrocredits)
			if err != nil {
				return nil, fmt.Errorf("channeladmin: order %s cost amount: %w", order.ID, err)
			}
			cost = &value
		}
		out[order.ID] = channeladminapi.BillingOrderProjection{
			OrderID: order.ID, Status: order.Status, UsageAvailable: order.UsageAvailable,
			ReservedMicrocredits: reserved, ActualMicrocredits: actual, CostMicrocredits: cost,
			InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
			CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
		}
	}
	return out, nil
}

// callLogTaskFacts projects the persisted task execution facts onto the
// channeladmin call-log detail port. Unknown task ids are omitted; a read
// failure propagates.
type callLogTaskFacts struct {
	tasks *taskstore.S
}

func (f callLogTaskFacts) TaskFactsByIDs(ctx context.Context, taskIDs []string) (map[string]channeladminapi.TaskCallLogFacts, error) {
	out := make(map[string]channeladminapi.TaskCallLogFacts, len(taskIDs))
	if f.tasks == nil {
		return out, nil
	}
	for _, taskID := range taskIDs {
		taskID = strings.TrimSpace(taskID)
		if taskID == "" {
			continue
		}
		if _, exists := out[taskID]; exists {
			continue
		}
		snapshot, err := f.tasks.ReadTask(ctx, taskID)
		if err != nil {
			if errors.Is(err, taskapi.ErrNotFound) {
				continue
			}
			return nil, err
		}
		out[taskID] = channeladminapi.TaskCallLogFacts{
			TaskStatus: snapshot.Execution.Status, MediaStage: snapshot.Execution.Stage,
			ProviderStatus: snapshot.Execution.ProviderStatus, PollCount: snapshot.Execution.PollCount,
		}
	}
	return out, nil
}

// callLogUserNames adapts identity's read-only directory name projection onto
// channeladmin's call-log display-name port. Unknown users are omitted; an
// empty display name falls back to the identity user name.
type callLogUserNames struct {
	identity *identity.Module
}

func (a callLogUserNames) DisplayNamesByIDs(ctx context.Context, userIDs []string) (map[string]string, error) {
	out := make(map[string]string, len(userIDs))
	if a.identity == nil || len(userIDs) == 0 {
		return out, nil
	}
	projections, err := a.identity.DisplayNames(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for userID, projection := range projections {
		name := strings.TrimSpace(projection.DisplayName)
		if name == "" {
			name = strings.TrimSpace(projection.UserName)
		}
		if name != "" {
			out[userID] = name
		}
	}
	return out, nil
}

// taskRecoveryHolder breaks the channeladmin -> task construction order
// dependency: channeladmin constructs before task.New, so its media recovery
// port resolves the task module through this local pointer.
type taskRecoveryHolder struct {
	target taskapi.MediaRecoveryAdmin
}

// callLogMediaRecovery is the thin channeladmin port adapter over the task
// MediaRecoveryAdmin contract. Task error identities propagate unchanged and
// batch receipt error codes are copied verbatim for the channeladmin module to
// map onto its own ReceiptError* vocabulary.
type callLogMediaRecovery struct {
	holder *taskRecoveryHolder
}

func (a callLogMediaRecovery) target() (taskapi.MediaRecoveryAdmin, error) {
	if a.holder == nil || a.holder.target == nil {
		return nil, fmt.Errorf("%w: task media recovery port is not wired", channeladminapi.ErrOutboundUnavailable)
	}
	return a.holder.target, nil
}

func (a callLogMediaRecovery) RecoverMedia(ctx context.Context, actor string, req channeladminapi.CallLogMediaRecoveryRequest) (channeladminapi.CallLogMediaRecoveryResult, error) {
	target, err := a.target()
	if err != nil {
		return channeladminapi.CallLogMediaRecoveryResult{}, err
	}
	result, err := target.AdminRecoverMedia(ctx, actor, taskapi.MediaRecoveryRequest{
		TaskID: req.TaskID, Decision: req.Decision, AmountMicrocredits: req.AmountMicrocredits,
		Reason: req.Reason, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return channeladminapi.CallLogMediaRecoveryResult{}, err
	}
	return channeladminapi.CallLogMediaRecoveryResult{
		TaskID: result.TaskID, OrderID: result.OrderID, Status: result.Status, Replayed: result.Replayed,
	}, nil
}

func (a callLogMediaRecovery) RecoverMediaBatch(ctx context.Context, actor string, req channeladminapi.CallLogMediaRecoveryBatchRequest) (channeladminapi.CallLogMediaRecoveryBatchResult, error) {
	target, err := a.target()
	if err != nil {
		return channeladminapi.CallLogMediaRecoveryBatchResult{}, err
	}
	items := make([]taskapi.MediaRecoveryRequest, 0, len(req.Items))
	for _, item := range req.Items {
		items = append(items, taskapi.MediaRecoveryRequest{
			TaskID: item.TaskID, Decision: item.Decision, AmountMicrocredits: item.AmountMicrocredits,
			Reason: item.Reason, IdempotencyKey: item.IdempotencyKey,
		})
	}
	result, err := target.RecoverMediaBatch(ctx, actor, taskapi.MediaRecoveryBatchRequest{Items: items})
	if err != nil {
		return channeladminapi.CallLogMediaRecoveryBatchResult{}, err
	}
	out := make([]channeladminapi.CallLogMediaRecoveryReceipt, 0, len(result.Items))
	for i, receipt := range result.Items {
		mapped := channeladminapi.CallLogMediaRecoveryReceipt{
			TaskID: receipt.TaskID, Error: receipt.Error,
		}
		if i < len(req.Items) {
			mapped.LogID = req.Items[i].LogID
		}
		if receipt.Result != nil {
			mapped.Result = &channeladminapi.CallLogMediaRecoveryResult{
				LogID:  mapped.LogID,
				TaskID: receipt.Result.TaskID, OrderID: receipt.Result.OrderID,
				Status: receipt.Result.Status, Replayed: receipt.Result.Replayed,
			}
		}
		out = append(out, mapped)
	}
	return channeladminapi.CallLogMediaRecoveryBatchResult{Items: out}, nil
}

func (a callLogMediaRecovery) RecoverMediaByURL(ctx context.Context, actor string, req channeladminapi.CallLogRecoverByURLRequest) (channeladminapi.CallLogMediaRecoveryResult, error) {
	target, err := a.target()
	if err != nil {
		return channeladminapi.CallLogMediaRecoveryResult{}, err
	}
	result, err := target.AdminRecoverMediaByURL(ctx, actor, taskapi.MediaRecoverByURLRequest{
		TaskID: req.TaskID, SourceURL: req.SourceURL, Decision: req.Decision,
		AmountMicrocredits: req.AmountMicrocredits, Reason: req.Reason, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return channeladminapi.CallLogMediaRecoveryResult{}, err
	}
	return channeladminapi.CallLogMediaRecoveryResult{
		TaskID: result.TaskID, OrderID: result.OrderID, Status: result.Status, Replayed: result.Replayed,
	}, nil
}

func (a callLogMediaRecovery) AdminQueryUpstreamTask(ctx context.Context, actor string, req channeladminapi.CallLogQueryUpstreamRequest) (channeladminapi.CallLogQueryUpstreamResult, error) {
	target, err := a.target()
	if err != nil {
		return channeladminapi.CallLogQueryUpstreamResult{}, err
	}
	result, err := target.AdminQueryUpstreamTask(ctx, actor, taskapi.MediaQueryUpstreamRequest{
		TaskID: req.TaskID, Decision: req.Decision, AmountMicrocredits: req.AmountMicrocredits,
		Reason: req.Reason, IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		return channeladminapi.CallLogQueryUpstreamResult{}, err
	}
	mapped := channeladminapi.CallLogQueryUpstreamResult{
		TaskID: result.TaskID, OrderID: result.OrderID,
		Status: result.TaskStatus, ProviderStatus: result.UpstreamStatus,
		Recovered: result.Recovered, Replayed: result.Replayed,
	}
	if result.Resource != nil {
		mapped.Resource = &channeladminapi.CallLogQueryUpstreamResource{
			ID: result.Resource.ID, Kind: result.Resource.Kind,
			Role: result.Resource.Role, Name: result.Resource.Name,
		}
	}
	return mapped, nil
}
