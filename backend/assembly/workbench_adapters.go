package assembly

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	assetsapi "bashart/backend/capability/assets/api"
	auditapi "bashart/backend/capability/audit/api"
	"bashart/backend/capability/billing"
	billingapi "bashart/backend/capability/billing/api"
	billingorder "bashart/backend/capability/billing/order"
	billingstore "bashart/backend/capability/billing/store"
	identityapi "bashart/backend/capability/identity/api"
	identitysession "bashart/backend/capability/identity/session"
	policysettingsapi "bashart/backend/capability/policysettings/api"
	providerapi "bashart/backend/capability/provider/api"
	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	taskstore "bashart/backend/capability/task/store"
	"bashart/backend/foundation/errclass"
	"bashart/backend/foundation/outbound"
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
			status, restored, found, err := s.task.TaskFactForOrder(ctx, orderID)
			if err != nil {
				return nil, err
			}
			if found {
				out = append(out, billingapi.Incident{OrderID: orderID, TaskStatus: status, MediaRestored: restored})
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

// taskReserveTx runs billing's order reserve on the task store's open
// transaction. Wrapping the same *sql.Tx makes the reserve, task insert,
// binding insert and idempotency insert one atomic commit.
type taskReserveTx struct {
	dialect    billingstore.Dialect
	now        func() time.Time
	newID      func() (string, error)
	thresholds func(capability string) billingapi.Thresholds
}

func (r *taskReserveTx) Reserve(ctx context.Context, tx *sql.Tx, request taskstore.ReserveRequest) (string, error) {
	txStore, err := billingstore.New(billingstore.Deps{DB: billingstore.WrapTx(tx, r.dialect), Dialect: r.dialect, Now: r.now})
	if err != nil {
		return "", err
	}
	orders, err := billingorder.New(billingorder.Deps{
		Orders: txStore, Ledger: txStore, Inspector: txStore,
		Now: r.now, NewID: r.newID, Thresholds: r.thresholds,
	})
	if err != nil {
		return "", err
	}
	var amount, limit big.Int
	amount.SetInt64(request.Microcredits)
	limit.SetInt64(request.ChargeLimitMicrocredits)
	order, err := orders.Apply(ctx, billingorder.Command{
		Kind: "reserve", UserID: request.UserID, Capability: request.Capability,
		IdempotencyKey: request.IdempotencyKey, Microcredits: amount,
		ChargeLimitSet: request.ChargeLimitSet, ChargeLimitMicrocredits: limit,
		MultiplierBPS: request.MultiplierBPS,
	})
	if err != nil {
		return "", err
	}
	return order.ID, nil
}

// taskBillingAdapter projects the billing capability into task's narrow billing port.
type taskBillingAdapter struct{ billing *billing.Module }

func (a *taskBillingAdapter) Order(ctx context.Context, orderID string) (taskapi.Order, error) {
	order, err := a.billing.Order(ctx, orderID)
	if err != nil {
		return taskapi.Order{}, fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	reserved, err := bigToInt64(order.ReservedMicrocredits)
	if err != nil {
		return taskapi.Order{}, fmt.Errorf("%w: reserved amount: %v", taskapi.ErrBillingUnavailable, err)
	}
	actual, err := bigToInt64(order.ActualMicrocredits)
	if err != nil {
		return taskapi.Order{}, fmt.Errorf("%w: actual amount: %v", taskapi.ErrBillingUnavailable, err)
	}
	refunded, err := bigToInt64(order.RefundedMicrocredits)
	if err != nil {
		return taskapi.Order{}, fmt.Errorf("%w: refunded amount: %v", taskapi.ErrBillingUnavailable, err)
	}
	limit, err := bigToInt64(order.ChargeLimitMicrocredits)
	if err != nil {
		return taskapi.Order{}, fmt.Errorf("%w: charge limit: %v", taskapi.ErrBillingUnavailable, err)
	}
	return taskapi.Order{ID: order.ID, UserID: order.UserID, Capability: order.Capability,
		Status: order.Status, ReservedMicrocredits: reserved, ActualMicrocredits: actual,
		RefundedMicrocredits: refunded, ProviderReqID: order.ProviderReqID,
		ChargeLimitSet: order.ChargeLimitSet, ChargeLimitMicrocredits: limit}, nil
}

func (a *taskBillingAdapter) MarkRunning(ctx context.Context, orderID, providerReqID string) error {
	if _, err := a.billing.MarkRunning(ctx, orderID, providerReqID); err != nil {
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return nil
}

func (a *taskBillingAdapter) Settle(ctx context.Context, orderID string, amountMicrocredits int64) error {
	var amount big.Int
	amount.SetInt64(amountMicrocredits)
	if _, err := a.billing.Settle(ctx, orderID, amount); err != nil {
		if errors.Is(err, billingapi.ErrInsufficientCredits) {
			return fmt.Errorf("%w: %w", taskapi.ErrChargeLimitExceeded, err)
		}
		return fmt.Errorf("%w: %w", taskapi.ErrBillingUnavailable, err)
	}
	return nil
}

func bigToInt64(value big.Int) (int64, error) {
	if !value.IsInt64() {
		return 0, errors.New("amount does not fit int64 microcredits")
	}
	return value.Int64(), nil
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
	handle, err := a.tasks.SubmitForPrincipal(ctx, taskPrincipalFromWorkbench(principal), taskapi.Submission{
		Target:       taskapi.Target{Kind: "workbench", ID: principal.UserID},
		ConsumerKind: "workbench", WorkbenchKind: request.Kind, Application: "workbench",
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
	return workbenchapi.TaskView{TaskID: snapshot.ID, Status: snapshot.Execution.Status,
		Stage: snapshot.Execution.Stage, Progress: snapshot.Execution.Progress,
		BillingStatus: snapshot.Billing.Status, Snapshot: encoded}, nil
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
	case errors.Is(err, taskapi.ErrConflict):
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
	capabilities := make([]string, 0, len(p.Capabilities))
	for _, capability := range p.Capabilities {
		capabilities = append(capabilities, string(capability))
	}
	return workbenchapi.Principal{UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind,
		Actor: p.Actor, Role: p.Role, Status: p.Status, Capabilities: capabilities,
		IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt}
}

func identityPrincipalFromWorkbench(p workbenchapi.Principal) identityapi.Principal {
	out := identityapi.Principal{UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind,
		Actor: p.Actor, Role: p.Role, Status: p.Status, IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt}
	for _, capability := range p.Capabilities {
		out.Capabilities = append(out.Capabilities, identityapi.Capability(capability))
	}
	return out
}

func taskPrincipalFromWorkbench(p workbenchapi.Principal) taskapi.Principal {
	return taskapi.Principal{UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind,
		Actor: p.Actor, Role: p.Role, Status: p.Status, Capabilities: append([]string(nil), p.Capabilities...),
		IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt}
}

func taskPrincipalFromIdentity(p identityapi.Principal) taskapi.Principal {
	capabilities := make([]string, 0, len(p.Capabilities))
	for _, capability := range p.Capabilities {
		capabilities = append(capabilities, string(capability))
	}
	return taskapi.Principal{UserID: p.UserID, SessionID: p.SessionID, OwnerKind: p.OwnerKind,
		Actor: p.Actor, Role: p.Role, Status: p.Status, Capabilities: capabilities,
		IssuedAt: p.IssuedAt, ExpiresAt: p.ExpiresAt}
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
