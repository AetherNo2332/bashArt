package assembly

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"bashart/backend/capability/assets"
	assetsapi "bashart/backend/capability/assets/api"
	auditapi "bashart/backend/capability/audit/api"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	channeladminapi "bashart/backend/capability/channeladmin/api"
	generationapi "bashart/backend/capability/generation/api"
	identityapi "bashart/backend/capability/identity/api"
	identitysession "bashart/backend/capability/identity/session"
	logicalmodelapi "bashart/backend/capability/logicalmodel/api"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	providerapi "bashart/backend/capability/provider/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
	"bashart/backend/foundation/tx"
	workbenchapi "bashart/backend/modules/workbench/api"
)

func errclassInternal(code, message string) error {
	return errclass.NewError(errclass.ClassInternal, code, message)
}

// auditSink adapts audit.Recorder to the narrow Record shape consumed by the
// channel/logical/workbench modules.
type auditSink struct{ recorder auditapi.Recorder }

func (s auditSink) Record(ctx context.Context, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	if s.recorder == nil {
		return errclassInternal("assembly.audit", "audit recorder is not wired")
	}
	return s.recorder.Append(ctx, auditapi.Entry{
		ActorUserID: actor, Action: action, TargetType: targetType, TargetID: targetID,
		Summary: summary, Metadata: metadata,
	})
}

func (s auditSink) RecordTx(ctx context.Context, txn tx.Tx, actor, action, targetType, targetID, summary string, metadata map[string]string) error {
	if s.recorder == nil {
		return errclassInternal("assembly.audit", "audit recorder is not wired")
	}
	return s.recorder.AppendTx(ctx, txn, auditapi.Entry{
		ActorUserID: actor, Action: action, TargetType: targetType, TargetID: targetID,
		Summary: summary, Metadata: metadata,
	})
}

// taskFactSource supplies billing's refund scan with the task evidence and
// combines it with any application-provided facts.
type taskFactSource struct {
	task     *task.Module
	upstream func(ctx context.Context, orderIDs []string) ([]billingapi.Incident, error)
}

func (s *taskFactSource) Facts(ctx context.Context, orderIDs []string) ([]billingapi.Incident, error) {
	out := make([]billingapi.Incident, 0, len(orderIDs))
	if s.task != nil {
		for _, orderID := range orderIDs {
			status, restored, providerSucceeded, persistenceFailed, found, err := s.task.TaskFactForOrder(ctx, orderID)
			if err != nil {
				return nil, err
			}
			if found {
				out = append(out, billingapi.Incident{
					OrderID: orderID, TaskStatus: status, MediaRestored: restored,
					ProviderSucceeded: providerSucceeded, ResultPersistenceFailed: persistenceFailed,
				})
			}
		}
	}
	if s.upstream != nil {
		extra, err := s.upstream(ctx, orderIDs)
		if err != nil {
			return nil, err
		}
		out = append(out, extra...)
	}
	return out, nil
}

// providerFetch adapts provider's neutral request to the hardened outbound
// client. SSRF checks, timeout and body caps stay in foundation/outbound.
type providerFetch struct{ client *outbound.Client }

func (f providerFetch) Do(ctx context.Context, request providerapi.FetchRequest) (providerapi.FetchResponse, error) {
	if f.client == nil {
		return providerapi.FetchResponse{}, errclassInternal("assembly.provider.fetch", "outbound client is not wired")
	}
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, request.URL, bytes.NewReader(request.Body))
	if err != nil {
		return providerapi.FetchResponse{}, err
	}
	for key, value := range request.Headers {
		httpRequest.Header.Set(key, value)
	}
	response, err := f.client.Do(ctx, httpRequest)
	if err != nil {
		return providerapi.FetchResponse{}, err
	}
	headers := make(map[string]string, len(response.Header))
	for key, values := range response.Header {
		headers[key] = strings.Join(values, ", ")
	}
	return providerapi.FetchResponse{Status: response.Status, Headers: headers, Body: response.Body}, nil
}

// channelUpstreamFetch lists upstream models for a channel through the
// hardened outbound client. SSRF checks, timeout and body caps stay in
// foundation/outbound; the vendor-neutral candidate mapping lives here at the
// implementation edge so channeladmin's contract stays vendor-agnostic.
type channelUpstreamFetch struct{ client *outbound.Client }

// FetchModelList resolves the channel's credentials, calls the upstream
// `/models` endpoint through the outbound client and projects the result into
// neutral candidates. An unwired client fails closed.
func (f channelUpstreamFetch) FetchModelList(ctx context.Context, creds channeladminapi.ChannelCredentials) ([]channeladminapi.UpstreamModelCandidate, error) {
	if f.client == nil {
		return nil, errclassInternal("assembly.channeladmin.fetch", "outbound client is not wired")
	}
	base := strings.TrimSuffix(strings.TrimSpace(creds.BaseURL), "/")
	if base == "" {
		return nil, fmt.Errorf("%w: base URL is required", channeladminapi.ErrInvalidChannel)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(creds.APIKey) != "" {
		httpRequest.Header.Set("Authorization", "Bearer "+strings.TrimSpace(creds.APIKey))
	}
	for key, value := range creds.Headers {
		httpRequest.Header.Set(key, value)
	}
	response, err := f.client.Do(ctx, httpRequest)
	if err != nil {
		return nil, err
	}
	if response.Status < 200 || response.Status >= 300 {
		return nil, fmt.Errorf("channeladmin: upstream returned status %d", response.Status)
	}
	return parseUpstreamModelCandidates(response.Body, creds.APIFormat), nil
}

// parseUpstreamModelCandidates accepts the two common upstream model listing
// shapes (`{"data":[...]}` and `{"models":[...]}`) and projects each entry into
// a neutral candidate. Unknown entries are skipped rather than guessed.
func parseUpstreamModelCandidates(body []byte, protocol string) []channeladminapi.UpstreamModelCandidate {
	var envelope struct {
		Data   []map[string]any `json:"data"`
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil
	}
	entries := envelope.Data
	if len(entries) == 0 {
		entries = envelope.Models
	}
	out := make([]channeladminapi.UpstreamModelCandidate, 0, len(entries))
	for _, entry := range entries {
		modelKey := firstString(entry, "id", "model", "model_key", "name")
		if strings.TrimSpace(modelKey) == "" {
			continue
		}
		out = append(out, channeladminapi.UpstreamModelCandidate{
			ModelKey:    modelKey,
			DisplayName: firstString(entry, "name", "display_name", "label"),
			Capability:  firstString(entry, "capability", "type"),
			Protocol:    protocol,
		})
	}
	return out
}

func firstString(entry map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := entry[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// taskBillingAdapter projects the billing capability into task's narrow billing port.
type taskBillingAdapter struct{ billing *billing.Module }

// Reserve places the order hold and runs the task-store callback inside the
// billing transaction. wrote is true only when the callback actually ran: a
// replay of (user, idempotency key) never runs Then, so the caller must answer
// from its own idempotency record.
func (a *taskBillingAdapter) Reserve(ctx context.Context, request taskapi.OrderReserveRequest, then func(tx.Tx) error) (string, bool, error) {
	wrote := false
	req := billingapi.ReserveRequest{
		UserID: request.UserID, OrderID: request.OrderID, Capability: request.Capability,
		IdempotencyKey: request.IdempotencyKey, Microcredits: request.Microcredits,
		ChargeLimitSet: request.ChargeLimitSet, ChargeLimitMicrocredits: request.ChargeLimitMicrocredits,
		MultiplierBPS: request.MultiplierBPS, BillingMode: request.BillingMode,
		ModelKey: request.Model, LogicalModelID: request.LogicalModelID,
		ChannelID: request.ChannelID, ChannelModelID: request.ChannelModelID,
		Quantity:     request.Quantity,
		Resolution:   request.Resolution,
		VideoSeconds: request.VideoSeconds,
		PriceTierID:  request.PriceTierID, PriceTierVersion: request.PriceTierVersion, UserGroup: request.UserGroup,
		PriceCurrency: request.PriceCurrency, CurrencyRateMicrocredits: request.CurrencyRateMicrocredits,
		VideoFormulaTokens:               request.VideoFormulaTokens,
		ReferenceVideoDurationMillis:     request.ReferenceVideoDurationMillis,
		ReferenceVideoPixels:             request.ReferenceVideoPixels,
		InputTokenPriceMicrocredits:      request.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:     request.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:     request.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits: request.CacheWriteTokenPriceMicrocredits,
		UnitPriceMicrocredits:            request.UnitPriceMicrocredits,
		Then: func(txn tx.Tx) error {
			wrote = true
			if then == nil {
				return nil
			}
			return then(txn)
		},
	}
	order, err := a.billing.Reserve(ctx, req)
	if err != nil {
		if errors.Is(err, billingapi.ErrInsufficientCredits) {
			return "", wrote, fmt.Errorf("%w: %w", taskapi.ErrInsufficientCredits, err)
		}
		return "", wrote, fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return order.ID, wrote, nil
}

func (a *taskBillingAdapter) Order(ctx context.Context, orderID string) (billingapi.Order, error) {
	order, err := a.billing.Order(ctx, orderID)
	if err != nil {
		return billingapi.Order{}, fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return order, nil
}

func (a *taskBillingAdapter) MarkRunning(ctx context.Context, orderID, providerReqID string) error {
	if _, err := a.billing.MarkRunning(ctx, orderID, providerReqID); err != nil {
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return nil
}

func (a *taskBillingAdapter) Settle(ctx context.Context, orderID string, usage taskapi.Usage) error {
	if _, err := a.billing.Settle(ctx, billingapi.SettleRequest{
		OrderID: orderID, InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
		CachedTokens: usage.CachedTokens, CacheWriteTokens: usage.CacheWriteTokens,
		ActualDurationMillis: usage.ActualDurationMillis,
		Quantity:             usage.Quantity,
	}); err != nil {
		if errors.Is(err, billingapi.ErrInsufficientCredits) {
			return fmt.Errorf("%w: %w", taskapi.ErrInsufficientCredits, err)
		}
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return nil
}

// taskRecoveryActor is the system actor recorded by the assets salvage write on
// the task recovery axis. The recovery request itself carries no caller actor.
const taskRecoveryActor = "system:task-recovery"

// taskRecoveryDecision projects billing's two reference-based recovery decisions
// onto the task RecoveryDecision port. Billing stays the single ledger writer;
// task only supplies the recorded amount and the replay reference key.
type taskRecoveryDecision struct {
	billing *billing.Module
}

func (a *taskRecoveryDecision) RestoreCharge(ctx context.Context, orderID, actor string, amountMicrocredits int64, reason, referenceKey string) error {
	if a.billing == nil {
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, errors.New("billing recovery port is not wired"))
	}
	if _, err := a.billing.RestoreChargeByReference(ctx, actor, orderID, amountMicrocredits, reason, referenceKey); err != nil {
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return nil
}

func (a *taskRecoveryDecision) Waive(ctx context.Context, orderID, actor, reason, referenceKey string) error {
	if a.billing == nil {
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, errors.New("billing recovery port is not wired"))
	}
	if _, err := a.billing.WaiveByReference(ctx, actor, orderID, reason, referenceKey); err != nil {
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return nil
}

// taskSalvage projects assets' admin salvage onto the task MediaSalvage port.
// The assets module is resolved through a closure so the recovery adapter has no
// construction cycle with the workbench graph. When the task snapshot names an
// existing resource but supplies neither bytes nor a source URL, the adapter
// reads the resource back through the assets admin read face to backfill the
// salvaged object before handing it over.
type taskSalvage struct {
	assets func() *assets.Module
}

func (a *taskSalvage) Salvage(ctx context.Context, req taskapi.TaskSalvageRequest) (taskapi.SalvageResult, error) {
	module := a.assets()
	if module == nil {
		return taskapi.SalvageResult{}, fmt.Errorf("%w: assets salvage port is not wired", taskapi.ErrRecoveryUnavailable)
	}
	assetsReq := assetsapi.SalvageRequest{
		SourceURL:    req.SourceURL,
		Bytes:        req.Bytes,
		OwnerUserID:  req.OwnerUserID,
		Kind:         req.Kind,
		ReferenceKey: req.ReferenceKey,
	}
	if len(req.Bytes) == 0 && strings.TrimSpace(req.SourceURL) == "" && strings.TrimSpace(req.ResourceID) != "" {
		resource, bytes, err := module.ReadResourceAsAdmin(ctx, req.ResourceID)
		if err != nil {
			return taskapi.SalvageResult{}, err
		}
		assetsReq.Bytes = bytes
		assetsReq.SourceURL = resource.PublicURL
	}
	result, err := module.AdminSalvage(ctx, taskRecoveryActor, assetsReq)
	if err != nil {
		return taskapi.SalvageResult{}, err
	}
	return result, nil
}

// taskWake publishes the best-effort worker wake hint through the shared KV.
type taskWake struct{ kv KV }

func (w taskWake) Wake(ctx context.Context, taskID string) error {
	if w.kv == nil {
		return nil
	}
	return w.kv.Publish(ctx, "bashart:task:wake", taskID)
}

// workbenchTasksAdapter bridges modules/workbench's Tasks port to capability/task.
type workbenchTasksAdapter struct{ tasks *task.Module }

func (a *workbenchTasksAdapter) Submit(ctx context.Context, principal workbenchapi.Principal, request workbenchapi.TaskSubmission) (workbenchapi.TaskHandle, error) {
	refs := make([]taskapi.Reference, 0, len(request.References))
	for _, ref := range request.References {
		refs = append(refs, taskapi.Reference{ResourceID: ref.ResourceID, Kind: ref.Kind, Role: ref.Role, SlotKey: ref.SlotKey})
	}
	application := strings.TrimSpace(request.Application)
	if application == "" {
		application = "workbench"
	}
	handle, err := a.tasks.SubmitForPrincipal(ctx, taskPrincipalFromWorkbench(principal), taskapi.Submission{
		Target:       taskapi.Target{Kind: "workbench", ID: principal.UserID},
		ConsumerKind: "workbench", WorkbenchKind: request.Kind, Application: application,
		BusinessRef: request.Metadata["batch_id"], IdempotencyKey: request.IdempotencyKey,
		ClientID: request.ClientID, OperationID: request.OperationID, Metadata: request.Metadata,
		Intent: taskapi.Intent{Capability: request.Kind, Operation: request.Operation,
			Model: request.Model, Prompt: request.Prompt, Width: request.Width, Height: request.Height,
			Resolution: request.Resolution, References: refs, Options: request.Parameters,
			MaxChargeMicrocredits: request.MaxChargeMicrocredits},
	})
	if err != nil {
		return workbenchapi.TaskHandle{}, mapTaskToWorkbenchError(err)
	}
	return workbenchapi.TaskHandle{TaskID: handle.TaskID, OrderID: handle.OrderID, Status: handle.Status}, nil
}

func (a *workbenchTasksAdapter) Snapshot(ctx context.Context, principal workbenchapi.Principal, taskID string) (workbenchapi.TaskView, error) {
	snapshot, err := a.tasks.Snapshot(ctx, taskPrincipalFromWorkbench(principal), taskID)
	if err != nil {
		return workbenchapi.TaskView{}, mapTaskToWorkbenchError(err)
	}
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return workbenchapi.TaskView{}, fmt.Errorf("%w: snapshot encode failed", workbenchapi.ErrUnavailable)
	}
	return workbenchapi.TaskView{TaskID: snapshot.ID, UserID: snapshot.UserID, Application: snapshot.Application, Status: snapshot.Execution.Status,
		Stage: snapshot.Execution.Stage, Progress: snapshot.Execution.Progress,
		BillingStatus: snapshot.Billing.Status, Snapshot: encoded}, nil
}

func (a *workbenchTasksAdapter) Quote(ctx context.Context, principal workbenchapi.Principal, request workbenchapi.TaskRequest) (workbenchapi.AgentQuote, error) {
	options := make(map[string]any, len(request.Parameters)+2)
	for key, value := range request.Parameters {
		options[key] = value
	}
	quote, err := a.tasks.QuoteTask(ctx, taskPrincipalFromWorkbench(principal),
		taskapi.Target{Kind: "workbench", ID: principal.UserID}, taskapi.Intent{
			Capability: request.Kind, Operation: request.Operation, Model: request.Model, Prompt: request.Prompt,
			Width: request.Width, Height: request.Height, Resolution: request.Resolution, Options: options,
		})
	if err != nil {
		return workbenchapi.AgentQuote{}, mapTaskToWorkbenchError(err)
	}
	return workbenchapi.AgentQuote{AmountMicrocredits: quote.AmountMicrocredits}, nil
}

type workbenchAgentModelDirectory struct{ logical logicalmodelapi.Directory }

func (d workbenchAgentModelDirectory) Models(ctx context.Context, kind string) ([]workbenchapi.AgentModel, error) {
	models, err := d.logical.Models(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("%w: logical model list: %v", workbenchapi.ErrUnavailable, err)
	}
	result := make([]workbenchapi.AgentModel, 0, len(models))
	for _, model := range models {
		if !model.Enabled || model.Capability != kind || model.ActiveRevisionID == "" {
			continue
		}
		revision, err := d.logical.Revision(ctx, model.ActiveRevisionID)
		if err != nil {
			return nil, fmt.Errorf("%w: active model profile unavailable", workbenchapi.ErrUnavailable)
		}
		var profile generationapi.CapabilitySpec
		if err := json.Unmarshal(revision.CapabilitySpec, &profile); err != nil || profile.Capability != kind {
			continue
		}
		if !slices.Contains(profile.Operations, "text_to_"+kind) || len(profile.Resolutions) == 0 {
			continue
		}
		needsReference := false
		for _, input := range profile.Inputs {
			if input.Min > 0 {
				needsReference = true
				break
			}
		}
		if needsReference {
			continue
		}
		item := workbenchapi.AgentModel{Code: model.Code}
		if !strings.EqualFold(model.Name, model.Code) {
			item.Name = model.Name
		}
		for _, resolution := range profile.Resolutions {
			item.Resolutions = append(item.Resolutions, resolution.Name)
		}
		if kind == "video" {
			seconds, ok := profile.Options["videoSeconds"]
			if !ok {
				continue
			}
			if len(seconds.Values) > 0 {
				item.Seconds = &workbenchapi.AgentSeconds{}
				for _, v := range seconds.Values {
					n, err := strconv.ParseInt(fmt.Sprint(v), 10, 64)
					if err == nil && n > 0 {
						item.Seconds.Values = append(item.Seconds.Values, n)
					}
				}
				if len(item.Seconds.Values) == 0 {
					continue
				}
			} else {
				minVal, okMin := wholePositiveInt64(seconds.Min)
				maxVal, okMax := wholePositiveInt64(seconds.Max)
				stepVal, okStep := wholePositiveInt64(seconds.Step)
				if !okMin || !okMax || !okStep {
					continue
				}
				if stepVal != nil && *stepVal == 1 && minVal != nil {
					stepVal = nil
				}
				item.Seconds = &workbenchapi.AgentSeconds{Min: minVal, Max: maxVal, Step: stepVal}
			}
		}
		result = append(result, item)
	}
	return result, nil
}

func wholePositiveInt64(v *float64) (*int64, bool) {
	if v == nil {
		return nil, true
	}
	f := *v
	if math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 || math.Trunc(f) != f || f > math.MaxInt64 {
		return nil, false
	}
	n := int64(f)
	return &n, true
}

func mapTaskToWorkbenchError(err error) error {
	switch {
	case errors.Is(err, taskapi.ErrFingerprintMismatch):
		return fmt.Errorf("%w: %w", workbenchapi.ErrFingerprintMismatch, err)
	case errors.Is(err, taskapi.ErrChargeLimitExceeded), errors.Is(err, billingapi.ErrInsufficientCredits):
		return fmt.Errorf("%w: %w", workbenchapi.ErrChargeLimitExceeded, err)
	case errors.Is(err, taskapi.ErrDenied):
		return fmt.Errorf("%w: %w", workbenchapi.ErrDenied, err)
	case errors.Is(err, taskapi.ErrNotFound):
		return fmt.Errorf("%w: %w", workbenchapi.ErrNotFound, err)
	case errors.Is(err, taskapi.ErrConflict), errors.Is(err, taskapi.ErrActiveTaskLimitExceeded):
		return fmt.Errorf("%w: %w", workbenchapi.ErrConflict, err)
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, taskapi.ErrRetryCapUnavailable),
		errors.Is(err, taskapi.ErrMediaRecoveryRefunded):
		return fmt.Errorf("%w: %w", workbenchapi.ErrInvalid, err)
	default:
		return fmt.Errorf("%w: %w", workbenchapi.ErrUnavailable, err)
	}
}

// workbenchAccessGate delegates the administrator decision to identity. It is
// not a local role check: identity rechecks live account status and capability.
type workbenchAccessGate struct {
	identity interface {
		Authorize(ctx context.Context, principal identityapi.Principal, request identityapi.AccessRequest) error
	}
	now func() time.Time
}

func (g *workbenchAccessGate) AllowAdmin(ctx context.Context, principal workbenchapi.Principal) error {
	if g == nil || g.identity == nil {
		return fmt.Errorf("%w: identity access gate is not wired", workbenchapi.ErrDenied)
	}
	if principal.Role != "admin" {
		return fmt.Errorf("%w: administrator role is required", workbenchapi.ErrDenied)
	}
	subject := identityPrincipalFromWorkbench(principal)
	if err := g.identity.Authorize(ctx, subject, identityapi.AccessRequest{
		Kind: "settings", Capability: identityapi.Capability("admin"), Owners: []string{principal.UserID},
	}); err != nil {
		return fmt.Errorf("%w: %w", workbenchapi.ErrDenied, err)
	}
	return nil
}

type workbenchResourceGate struct {
	assets interface {
		Resource(ctx context.Context, userID, resourceID string) (assetsapi.Resource, error)
	}
}

func (g *workbenchResourceGate) CheckReference(ctx context.Context, userID, resourceID, kind string) error {
	if g == nil || g.assets == nil {
		return fmt.Errorf("%w: asset resource gate is not wired", workbenchapi.ErrUnavailable)
	}
	resource, err := g.assets.Resource(ctx, userID, resourceID)
	if err != nil {
		if errors.Is(err, assetsapi.ErrNotFound) {
			return fmt.Errorf("%w: resource is not owned by the caller", workbenchapi.ErrDenied)
		}
		return fmt.Errorf("%w: %v", workbenchapi.ErrUnavailable, err)
	}
	if !strings.EqualFold(strings.TrimSpace(resource.Kind), strings.TrimSpace(kind)) {
		return fmt.Errorf("%w: referenced resource kind mismatch", workbenchapi.ErrInvalid)
	}
	return nil
}

type workbenchFeatureGate struct {
	policy interface {
		Get(ctx context.Context, key string) (policysettingsapi.Setting, bool, error)
	}
}

func (g *workbenchFeatureGate) Enabled(ctx context.Context, key string) (bool, error) {
	if g == nil || g.policy == nil {
		return false, errors.New("policysettings gate is not wired")
	}
	setting, ok, err := g.policy.Get(ctx, key)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, fmt.Errorf("required feature setting %q is missing", key)
	}
	var enabled bool
	if err := json.Unmarshal(setting.Value, &enabled); err != nil {
		return false, fmt.Errorf("feature setting %q is not a boolean", key)
	}
	return enabled, nil
}

// resolveRequestPrincipal is the session-cookie/Bearer resolver shared by the
// W1 HTTP surfaces. It only resolves; each capability still authorizes.
func resolveRequestPrincipal(auth interface {
	ResolveSession(ctx context.Context, token string) (identityapi.Principal, error)
}, r *http.Request) (identityapi.Principal, error) {
	if auth == nil {
		return identityapi.Principal{}, errors.New("identity is not wired")
	}
	const bearer = "Bearer "
	if header := r.Header.Get("Authorization"); strings.HasPrefix(header, bearer) {
		token := strings.TrimSpace(strings.TrimPrefix(header, bearer))
		if token != "" {
			if principal, err := auth.ResolveSession(r.Context(), token); err == nil && principal.UserID != "" {
				return principal, nil
			}
		}
	}
	cookie, err := r.Cookie(identitysession.CookieName)
	if err != nil || cookie.Value == "" {
		return identityapi.Principal{}, errors.New("no session cookie")
	}
	principal, err := auth.ResolveSession(r.Context(), cookie.Value)
	if err != nil || principal.UserID == "" {
		return identityapi.Principal{}, errors.New("invalid session")
	}
	return principal, nil
}

func workbenchPrincipalResolver(auth interface {
	ResolveSession(ctx context.Context, token string) (identityapi.Principal, error)
}) func(r *http.Request) (workbenchapi.Principal, error) {
	return func(r *http.Request) (workbenchapi.Principal, error) {
		principal, err := resolveRequestPrincipal(auth, r)
		if err != nil {
			return workbenchapi.Principal{}, err
		}
		return workbenchPrincipalFromIdentity(principal), nil
	}
}

func workbenchPrincipalFromIdentity(p identityapi.Principal) workbenchapi.Principal {
	return p
}

func identityPrincipalFromWorkbench(p workbenchapi.Principal) identityapi.Principal {
	return p
}

func taskPrincipalFromWorkbench(p workbenchapi.Principal) taskapi.Principal {
	return p
}

// taskapi.Principal and identityapi.Principal are the same type alias
// (foundation/identity.Principal): no projection needed.
func taskPrincipalFromIdentity(p identityapi.Principal) taskapi.Principal {
	return p
}

// strconvInt parses a JSON number or string into an int64 for option projection.
func numericInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		if math.Trunc(typed) != typed {
			return 0, false
		}
		return int64(typed), true
	case json.Number:
		n, err := typed.Int64()
		return n, err == nil
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		return n, err == nil
	default:
		return 0, false
	}
}

// workbenchTargetResolver owns the workbench target's owner and ownership
// epoch. A workbench target is the caller's own workspace ("workbench" kind,
// ID = user ID) at epoch 1; identity only authenticates the resulting control
// grant and does not know workbench semantics.
type workbenchTargetResolver struct{}

func (workbenchTargetResolver) ResolveTarget(_ context.Context, principal taskapi.Principal, target taskapi.Target) (string, int64, error) {
	switch target.Kind {
	case "workbench", "agent", "agent.run", "agent.model_step",
		// Owner-bound business targets created by the non-Canvas domains. The
		// domain authorized its concrete work/job before submitting the task;
		// this resolver only binds the control grant to the authenticated owner.
		"drama":
	default:
		return "", 0, fmt.Errorf("workbench target resolver: unsupported kind %q", target.Kind)
	}
	id := strings.TrimSpace(target.ID)
	if id == "" || id != principal.UserID {
		return "", 0, errors.New("workbench target resolver: target is not owned by the caller")
	}
	return principal.UserID, 1, nil
}
