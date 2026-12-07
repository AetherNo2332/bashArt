package order

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"yingce/backend/internal/model"
)

// AutoRefundSettingKey is the system-setting key for automatic refunds.
const AutoRefundSettingKey = "billing_auto_refund"

const (
	// AutoRefundInterval is the worker scan interval.
	AutoRefundInterval = time.Minute
	// AutoRefundBatch bounds each scan page.
	AutoRefundBatch = 100
	// AutoRefundNote is the audit note written by the automatic worker.
	AutoRefundNote = "系统自动退回：已开启冻结积分自动退回"
	// BillingReviewStaleAfter is the age at which an open order alerts operations.
	BillingReviewStaleAfter = 15 * time.Minute
)

// BillingAutoRefundSetting controls automatic release of reserved credits.
type BillingAutoRefundSetting struct {
	Enabled   bool       `json:"enabled"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
}

// AutoRefundSettingStore is the narrow setting port for auto-refund policy.
type AutoRefundSettingStore interface {
	SystemSettingOptional(key string) (*model.SystemSetting, error)
	SaveSystemSetting(setting *model.SystemSetting) error
}

// LoadAutoRefundSetting reads the opt-in switch. Missing or malformed values
// fail closed to disabled.
func LoadAutoRefundSetting(store AutoRefundSettingStore) (BillingAutoRefundSetting, error) {
	setting, err := store.SystemSettingOptional(AutoRefundSettingKey)
	if err != nil {
		return BillingAutoRefundSetting{}, err
	}
	if setting == nil {
		return BillingAutoRefundSetting{}, nil
	}
	var value BillingAutoRefundSetting
	if json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return BillingAutoRefundSetting{}, errors.New("自动退回配置格式无效")
	}
	updatedAt := setting.UpdatedAt
	value.UpdatedAt = &updatedAt
	return value, nil
}

// SaveAutoRefundSetting persists only the enabled flag and preserves creation time.
func SaveAutoRefundSetting(store AutoRefundSettingStore, actorID string, enabled bool) error {
	encoded, err := json.Marshal(BillingAutoRefundSetting{Enabled: enabled})
	if err != nil {
		return err
	}
	setting := model.SystemSetting{
		Key:       AutoRefundSettingKey,
		ValueJSON: string(encoded),
		UpdatedBy: actorID,
	}
	current, err := store.SystemSettingOptional(AutoRefundSettingKey)
	if err != nil {
		return err
	}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	return store.SaveSystemSetting(&setting)
}

// AutoRefundAuditSummary returns the administrator audit text for the switch.
func AutoRefundAuditSummary(enabled bool) string {
	if enabled {
		return "开启冻结积分自动退回"
	}
	return "关闭冻结积分自动退回"
}

// AutoRefundEnabled is the fail-closed eligibility gate before scanning.
func AutoRefundEnabled(setting BillingAutoRefundSetting) bool {
	return setting.Enabled
}

// AutoRefundFailure is instance-local load shedding state, never an accounting fact.
type AutoRefundFailure struct {
	Delay   time.Duration
	RetryAt time.Time
}

// FailureBackoff records bounded exponential retry state.
type FailureBackoff struct {
	mu       sync.Mutex
	failures map[string]AutoRefundFailure
	capacity int
}

// NewFailureBackoff creates a bounded retry tracker.
func NewFailureBackoff(capacity int) *FailureBackoff {
	if capacity <= 0 {
		capacity = AutoRefundBatch * 10
	}
	return &FailureBackoff{failures: map[string]AutoRefundFailure{}, capacity: capacity}
}

// RecordFailure doubles the delay up to one hour and evicts the earliest
// retryable entry when capacity is full.
func (b *FailureBackoff) RecordFailure(id string, now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failures == nil {
		b.failures = map[string]AutoRefundFailure{}
	}
	previous, exists := b.failures[id]
	if !exists && len(b.failures) >= b.capacity {
		var oldestID string
		var oldest time.Time
		for key, failure := range b.failures {
			if oldestID == "" || failure.RetryAt.Before(oldest) {
				oldestID, oldest = key, failure.RetryAt
			}
		}
		delete(b.failures, oldestID)
	}
	delay := min(max(previous.Delay*2, 2*time.Minute), time.Hour)
	b.failures[id] = AutoRefundFailure{Delay: delay, RetryAt: now.Add(delay)}
}

// RetryAllowed reports whether an order is outside its cooldown.
func (b *FailureBackoff) RetryAllowed(id string, now time.Time) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	failure, exists := b.failures[id]
	return !exists || !now.Before(failure.RetryAt)
}

// Clear removes a successful order from the failure set.
func (b *FailureBackoff) Clear(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.failures, id)
}

// Reset clears all in-memory backoff state.
func (b *FailureBackoff) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.failures = nil
}

// StaleReviewSummary is the log-safe projection of stale billing orders.
type StaleReviewSummary struct {
	StaleOrders int64
	Reserved    int64
	Running     int64
	Uncertain   int64
	Oldest      *time.Time
}

// FormatStaleReview renders the stable operational audit line.
func FormatStaleReview(summary StaleReviewSummary) (string, bool) {
	total := summary.StaleOrders
	if total <= 0 {
		total = summary.Reserved + summary.Running + summary.Uncertain
	}
	if total <= 0 {
		return "", false
	}
	oldest := ""
	if summary.Oldest != nil {
		oldest = summary.Oldest.UTC().Format(time.RFC3339)
	}
	return fmt.Sprintf("billing review audit stale_orders=%d reserved=%d running=%d uncertain=%d oldest=%s",
		total, summary.Reserved, summary.Running, summary.Uncertain, oldest), true
}
