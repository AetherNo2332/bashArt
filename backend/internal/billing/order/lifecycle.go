package order

import (
	"errors"
	"fmt"
	"strings"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/redact"
)

// ErrBillingReview means an order cannot be safely inferred by a retry flow.
var ErrBillingReview = errors.New("task billing order requires review")

// CanTransition reports the pure ledger edges accepted by the repository state
// fences. Same-state settlement/refund remains idempotent.
func CanTransition(from model.BillingStatus, to model.BillingStatus) bool {
	switch to {
	case model.BillingStatusRunning:
		return from == model.BillingStatusReserved || from == model.BillingStatusRunning
	case model.BillingStatusSettled:
		return from == model.BillingStatusReserved ||
			from == model.BillingStatusRunning ||
			from == model.BillingStatusUncertain ||
			from == model.BillingStatusSettled
	case model.BillingStatusRefunded:
		return from == model.BillingStatusReserved ||
			from == model.BillingStatusRunning ||
			from == model.BillingStatusUncertain ||
			from == model.BillingStatusRefunded
	case model.BillingStatusUncertain:
		return from == model.BillingStatusReserved ||
			from == model.BillingStatusRunning ||
			from == model.BillingStatusUncertain
	default:
		return false
	}
}

// CanResolve reports whether an administrator can settle or refund an order.
func CanResolve(status model.BillingStatus) bool {
	return status == model.BillingStatusUncertain ||
		status == model.BillingStatusRunning ||
		status == model.BillingStatusReserved
}

// LedgerStore is the narrow accounting port used by the state machine.
type LedgerStore interface {
	MarkBillingRunning(orderID string) error
	SettleBillingOrder(orderID string, providerRequestID string) error
	RestoreRefundedBillingOrder(orderID string, providerRequestID string) error
	RefundBillingOrder(orderID string, errorText string) error
	MarkBillingUncertain(orderID string, errorText string) error
	BillingOrder(orderID string) (*model.BillingOrder, error)
}

// ResolutionStore extends the ledger with the manual-resolution record.
type ResolutionStore interface {
	LedgerStore
	RecordBillingResolution(id string, actorUserID string, note string) error
}

// Lifecycle applies billing state-machine rules through LedgerStore.
type Lifecycle struct {
	store LedgerStore
}

// NewLifecycle binds the state machine to a narrow ledger port.
func NewLifecycle(store LedgerStore) *Lifecycle {
	return &Lifecycle{store: store}
}

// MarkRunning moves a non-empty order to running.
func (l *Lifecycle) MarkRunning(orderID string) error {
	if orderID == "" {
		return nil
	}
	return l.store.MarkBillingRunning(orderID)
}

// Settle settles a non-empty order by provider request ID.
func (l *Lifecycle) Settle(orderID string, providerRequestID string) error {
	if orderID == "" {
		return nil
	}
	return l.store.SettleBillingOrder(orderID, providerRequestID)
}

// Order reads an order; an empty ID is an explicit no-op.
func (l *Lifecycle) Order(orderID string) (*model.BillingOrder, error) {
	if orderID == "" {
		return nil, nil
	}
	return l.store.BillingOrder(orderID)
}

// SettleWithAudioDuration uses measured duration when supported by the port and
// otherwise falls back to normal settlement.
func (l *Lifecycle) SettleWithAudioDuration(orderID string, providerRequestID string, durationMs int64) error {
	if orderID == "" {
		return nil
	}
	if store, ok := l.store.(interface {
		SettleBillingOrderWithAudioDuration(string, string, int64) error
	}); ok {
		return store.SettleBillingOrderWithAudioDuration(orderID, providerRequestID, durationMs)
	}
	return l.store.SettleBillingOrder(orderID, providerRequestID)
}

// RestoreRefunded moves a refunded order back to a settleable state.
func (l *Lifecycle) RestoreRefunded(orderID string, providerRequestID string) error {
	if orderID == "" {
		return nil
	}
	return l.store.RestoreRefundedBillingOrder(orderID, providerRequestID)
}

// Refund refunds an order and stores a redacted, bounded reason.
func (l *Lifecycle) Refund(orderID string, errorText string) error {
	if orderID == "" {
		return nil
	}
	return l.store.RefundBillingOrder(orderID, cleanFailureText(errorText))
}

// MarkUncertain preserves reserved funds until an administrator resolves them.
func (l *Lifecycle) MarkUncertain(orderID string, errorText string) error {
	if orderID == "" {
		return nil
	}
	return l.store.MarkBillingUncertain(orderID, cleanFailureText(errorText))
}

// CheckRetryEligibility fails closed if the order is missing, unreadable or uncertain.
func (l *Lifecycle) CheckRetryEligibility(orderID string) error {
	if strings.TrimSpace(orderID) == "" {
		return nil
	}
	order, err := l.store.BillingOrder(orderID)
	if err != nil {
		return fmt.Errorf("读取任务计费订单失败：%w", err)
	}
	if order == nil {
		return fmt.Errorf("任务计费订单不存在：%s", orderID)
	}
	if order.Status == model.BillingStatusUncertain {
		return ErrBillingReview
	}
	return nil
}

func cleanFailureText(text string) string {
	return kernel.TruncateRunes(redact.UserText(text), 1000)
}

// FailureFacts is the order-level input for retry-safety decisions. Consumer
// identifiers stay outside billing.
type FailureFacts struct {
	OrderUnreadable            bool
	OrderMissing               bool
	OrderUncertain             bool
	ConnectionFailureUncertain bool
	SuccessfulBillableCall     bool
	BillableCallLookupFailed   bool
}

// FailureRequiresReview fails closed on any ambiguous accounting evidence.
func FailureRequiresReview(facts FailureFacts) bool {
	return facts.OrderUnreadable ||
		facts.OrderMissing ||
		facts.OrderUncertain ||
		facts.ConnectionFailureUncertain ||
		facts.SuccessfulBillableCall ||
		facts.BillableCallLookupFailed
}

// FailureUncertain reports whether an error resembles a broken connection.
func FailureUncertain(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	for _, marker := range []string{"524", "timeout", "超时", "deadline exceeded", "context canceled", "connection reset", "unexpected eof", "broken pipe"} {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

// ResolveBillingRequest is the single-order administrator resolution input.
type ResolveBillingRequest struct {
	Action string `json:"action"`
	Note   string `json:"note"`
}

// ResolveBillingBatchRequest is the batch administrator resolution input.
type ResolveBillingBatchRequest struct {
	IDs    []string `json:"ids"`
	Action string   `json:"action"`
	Note   string   `json:"note"`
}

// ResolveBillingBatchFailure identifies one failed item in a partial batch.
type ResolveBillingBatchFailure struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

// ResolveBillingBatchResult reports per-order batch outcomes.
type ResolveBillingBatchResult struct {
	ResolvedCount int                          `json:"resolvedCount"`
	Failed        []ResolveBillingBatchFailure `json:"failed"`
}

// BillingOrderPage is the administrator billing-order page DTO.
type BillingOrderPage struct {
	Orders []model.BillingOrder `json:"orders"`
	Total  int64                `json:"total"`
	Page   int                  `json:"page"`
	Limit  int                  `json:"pageSize"`
}

// NormalizeResolveRequest validates the action and note.
func NormalizeResolveRequest(req ResolveBillingRequest) (string, string, error) {
	note := strings.TrimSpace(req.Note)
	if note == "" {
		return "", "", kernel.BadAuthRequest("请填写核对依据")
	}
	action := strings.TrimSpace(req.Action)
	if action != "settle" && action != "refund" {
		return "", "", kernel.BadAuthRequest("请选择结算或退款")
	}
	return action, note, nil
}

// NormalizeResolveBatchRequest validates and de-duplicates the batch.
func NormalizeResolveBatchRequest(req ResolveBillingBatchRequest) ([]string, string, string, error) {
	action, note, err := NormalizeResolveRequest(ResolveBillingRequest{Action: req.Action, Note: req.Note})
	if err != nil {
		return nil, "", "", err
	}
	seen := make(map[string]struct{}, len(req.IDs))
	ids := make([]string, 0, len(req.IDs))
	for _, rawID := range req.IDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			return nil, "", "", kernel.BadAuthRequest("计费订单 ID 无效")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, "", "", kernel.BadAuthRequest("请选择要处理的计费订单")
	}
	if len(ids) > 100 {
		return nil, "", "", kernel.BadAuthRequest("单次最多处理 100 条计费订单")
	}
	return ids, action, note, nil
}

// Resolve applies a manual settle/refund and records the resolution actor.
func (l *Lifecycle) Resolve(store ResolutionStore, orderID string, actorID string, action string, note string) (*model.BillingOrder, error) {
	current, err := store.BillingOrder(orderID)
	if err != nil {
		return nil, err
	}
	if !CanResolve(current.Status) {
		return nil, kernel.BadAuthRequest("当前订单不需要人工核对")
	}
	switch action {
	case "settle":
		err = l.Settle(orderID, current.ProviderRequestID)
	case "refund":
		err = l.Refund(orderID, note)
	}
	if err != nil {
		return nil, err
	}
	if err := store.RecordBillingResolution(orderID, actorID, kernel.TruncateRunes(note, 500)); err != nil {
		return nil, err
	}
	return store.BillingOrder(orderID)
}
