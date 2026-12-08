package billing

import (
	"time"

	"yingce/backend/internal/billing/credit"
	"yingce/backend/internal/billing/order"
	"yingce/backend/internal/billing/video"
	"yingce/backend/internal/model"
)

// VideoTokenEstimate is the video Token estimate DTO.
type VideoTokenEstimate = video.VideoTokenEstimate

// Dimensions is the billed pixel size of a video estimate.
type Dimensions = video.Dimensions

// ReferenceVideoUsage describes the reference videos attached to a request.
type ReferenceVideoUsage = video.ReferenceVideoUsage

// EstimateArkVideoTokenUsage computes the video Token estimate for a task input.
func EstimateArkVideoTokenUsage(input map[string]any) (*VideoTokenEstimate, error) {
	return video.EstimateArkVideoTokenUsage(input)
}

// VideoReferenceMillis sums the reference-video durations declared on the input.
func VideoReferenceMillis(raw any) (int64, bool, error) {
	return video.VideoReferenceMillis(raw)
}

// ArkVideoBillingDimensions resolves the billed pixel size of a request.
func ArkVideoBillingDimensions(resolution string, ratio string, modelName string) (Dimensions, bool, error) {
	return video.ArkVideoBillingDimensions(resolution, ratio, modelName)
}

// VideoPixelDimensions parses an explicit "WxH" size.
func VideoPixelDimensions(size string) (Dimensions, bool) {
	return video.VideoPixelDimensions(size)
}

// VideoScaledDimensions derives dimensions from a generic resolution tier.
func VideoScaledDimensions(resolution string, ratio string) (Dimensions, bool, error) {
	return video.VideoScaledDimensions(resolution, ratio)
}

// ReferenceVideoUsageFromInput reads reference videos from task input.
func ReferenceVideoUsageFromInput(input map[string]any, processingKey string) ReferenceVideoUsage {
	return video.ReferenceVideoUsageFromInput(input, processingKey)
}

// ReferenceVideoResourceID extracts the stored resource ID from a reference.
func ReferenceVideoResourceID(media map[string]any) string {
	return video.ReferenceVideoResourceID(media)
}

// TokenEstimateWithoutReferences recomputes the estimate for generated duration only.
func TokenEstimateWithoutReferences(estimate *VideoTokenEstimate) *VideoTokenEstimate {
	return video.TokenEstimateWithoutReferences(estimate)
}

// ReferenceVideoBillingEstimate applies the model's reference-video billing switch.
func ReferenceVideoBillingEstimate(item *model.ChannelModel, capability string, estimate *VideoTokenEstimate) (*VideoTokenEstimate, bool) {
	return video.ReferenceVideoBillingEstimate(item, capability, estimate)
}

// ReferenceVideoPricedTier returns the tier a reference-video request uses.
func ReferenceVideoPricedTier(tier *model.ChannelModelPriceTier) (*model.ChannelModelPriceTier, error) {
	return video.ReferenceVideoPricedTier(tier)
}

// CreditPolicy is the persisted global credit policy.
type CreditPolicy = credit.Policy

// PublicCreditPolicy is the user-facing credit policy projection.
type PublicCreditPolicy = credit.PublicPolicy

// CreditScale is the internal microcredit multiplier.
const CreditScale int64 = credit.CreditScale

// CreditPolicySettingKey is the system-setting key for the global policy.
const CreditPolicySettingKey = credit.PolicySettingKey

// WalletSummary is the user wallet page DTO.
type WalletSummary = credit.WalletSummary

// RedeemBatchPage is the administrator redemption-batch page DTO.
type RedeemBatchPage = credit.RedeemBatchPage

// AdminRedeemCodeDetail is an administrator redemption-code row.
type AdminRedeemCodeDetail = credit.AdminRedeemCodeDetail

// AdminRedeemCodePage is the administrator redemption-code page DTO.
type AdminRedeemCodePage = credit.AdminRedeemCodePage

// RedeemCodeRow is the storage-neutral redemption-code row.
type RedeemCodeRow = credit.RedeemCodeRow

// CreateRedeemBatchRequest is the administrator redemption-batch input.
type CreateRedeemBatchRequest = credit.CreateRedeemBatchRequest

// CreateRedeemBatchResult is the administrator redemption-batch result.
type CreateRedeemBatchResult = credit.CreateRedeemBatchResult

// AdminCreditAdjustmentRequest is the administrator credit-adjustment input.
type AdminCreditAdjustmentRequest = credit.AdminCreditAdjustmentRequest

// TokenEstimate is the billing aggregate reserved before provider usage exists.
type TokenEstimate = order.TokenEstimate

// OrderQuote is an already-priced order amount and immutable pricing snapshot.
type OrderQuote = order.Quote

// BillingOrderDraftInput contains order-level facts only. The composition layer
// attaches any consumer/task reference after the draft is built.
type BillingOrderDraftInput = order.DraftInput

// BillingAutoRefundSetting controls automatic release of reserved credits.
type BillingAutoRefundSetting = order.BillingAutoRefundSetting

// StaleReviewSummary is the log-safe stale-order projection.
type StaleReviewSummary = order.StaleReviewSummary

// ResolveBillingRequest is the single-order administrator resolution input.
type ResolveBillingRequest = order.ResolveBillingRequest

// ResolveBillingBatchRequest is the batch administrator resolution input.
type ResolveBillingBatchRequest = order.ResolveBillingBatchRequest

// ResolveBillingBatchFailure identifies one failed batch item.
type ResolveBillingBatchFailure = order.ResolveBillingBatchFailure

// ResolveBillingBatchResult reports per-order batch outcomes.
type ResolveBillingBatchResult = order.ResolveBillingBatchResult

// BillingOrderPage is the administrator billing-order page DTO.
type BillingOrderPage = order.BillingOrderPage

// DefaultCreditPolicy returns the fail-safe credit policy.
func DefaultCreditPolicy() CreditPolicy {
	return credit.DefaultPolicy()
}

// ValidateCreditPolicy validates policy bounds.
func ValidateCreditPolicy(policy CreditPolicy) error {
	return credit.ValidatePolicy(policy)
}

// LoadCreditPolicy reads and validates the persisted policy.
func LoadCreditPolicy(store credit.SettingStore) (CreditPolicy, error) {
	return credit.LoadPolicy(store)
}

// SaveCreditPolicy validates and persists the policy.
func SaveCreditPolicy(store credit.SettingStore, actorID string, policy CreditPolicy) (CreditPolicy, error) {
	return credit.SavePolicy(store, actorID, policy)
}

// CreditAmount applies credit pricing with checked integer arithmetic.
func CreditAmount(unitPrice int64, quantity int64, multiplierBPS int64) (int64, error) {
	return credit.Amount(unitPrice, quantity, multiplierBPS)
}

// NewRedeemCode creates a new redemption code.
func NewRedeemCode() (string, error) {
	return credit.NewRedeemCode()
}

// HashRedeemCode hashes a normalized redemption code.
func HashRedeemCode(code string) string {
	return credit.HashRedeemCode(code)
}

// BuildRedeemBatch creates a redemption batch before persistence.
func BuildRedeemBatch(req CreateRedeemBatchRequest, actorID string, now time.Time, newID func() string, encrypt func(string) (string, error)) (model.RedeemBatch, []model.RedeemCode, []string, error) {
	return credit.BuildRedeemBatch(req, actorID, now, newID, encrypt)
}

// BuildAdminRedeemCodePage maps rows into the public administrator projection.
func BuildAdminRedeemCodePage(batch model.RedeemBatch, rows []RedeemCodeRow, plainCodes []string, page int, limit int, total int64, now time.Time) AdminRedeemCodePage {
	return credit.BuildAdminRedeemCodePage(batch, rows, plainCodes, page, limit, total, now)
}

// LoadWallet assembles a wallet page through the narrow wallet port.
func LoadWallet(store credit.WalletStore, userID string, entryType string, page int, limit int, policy PublicCreditPolicy, sanitizeNote func(string) string) (*WalletSummary, error) {
	return credit.LoadWallet(store, userID, entryType, page, limit, policy, sanitizeNote)
}

// GrantSignupBonus grants the configured signup reward idempotently.
func GrantSignupBonus(store credit.RewardStore, userID string, amount int64) error {
	return credit.GrantSignupBonus(store, userID, amount)
}

// GrantCheckinBonus grants the UTC-day check-in reward idempotently.
func GrantCheckinBonus(store credit.RewardStore, userID string, amount int64, now time.Time) (*model.CreditAccount, bool, error) {
	return credit.GrantCheckinBonus(store, userID, amount, now)
}

// CreditCheckedInToday reports whether the UTC-day check-in key exists.
func CreditCheckedInToday(store credit.RewardStore, userID string, now time.Time) (bool, error) {
	return credit.CheckedInToday(store, userID, now)
}

// ValidateCreditCostPricing validates administrator cost fields.
func ValidateCreditCostPricing(capability string, billingMode string, cost model.CreditCostPricing) error {
	return credit.ValidateCostPricing(capability, billingMode, cost)
}

// SnapshotCreditCost copies the active cost price into an order draft.
func SnapshotCreditCost(order *model.BillingOrder, tier *model.ChannelModelPriceTier, quantity int64, videoFormulaTokens int64) {
	credit.SnapshotCost(order, tier, quantity, videoFormulaTokens)
}

// BillingCreditCost computes settled cost from the immutable order snapshot.
func BillingCreditCost(order model.BillingOrder) (*int64, error) {
	return credit.BillingCost(order)
}

// EstimateTaskTokens estimates text input and output tokens.
func EstimateTaskTokens(input map[string]any) TokenEstimate {
	return order.EstimateTaskTokens(input)
}

// EstimateTaskBillingTokens estimates a task by capability.
func EstimateTaskBillingTokens(input map[string]any, capability string) TokenEstimate {
	return order.EstimateTaskBillingTokens(input, capability)
}

// EstimateProxyTokens estimates a proxy request body.
func EstimateProxyTokens(body []byte) TokenEstimate {
	return order.EstimateProxyTokens(body)
}

// EstimatedTokens applies the conservative token-count rule.
func EstimatedTokens(value []byte) int64 {
	return order.EstimatedTokens(value)
}

// MaxOutputTokens applies the explicit output bound or the default.
func MaxOutputTokens(payload map[string]any) int64 {
	return order.MaxOutputTokens(payload)
}

// TokenEstimateAmount prices a token estimate.
func TokenEstimateAmount(item *model.ChannelModel, estimate TokenEstimate, multiplierBPS int64) (int64, error) {
	return order.TokenEstimateAmount(item, estimate, multiplierBPS)
}

// BillingQuantity parses a positive duration quantity.
func BillingQuantity(capability string, value any) int64 {
	return order.BillingQuantity(capability, value)
}

// RequestedBillingQuantity returns the preauthorized duration.
func RequestedBillingQuantity(capability string, config map[string]any) int64 {
	return order.RequestedBillingQuantity(capability, config)
}

// ValidateTokenBillingUsage rejects unsupported token orders.
func ValidateTokenBillingUsage(item *model.ChannelModel, tier *model.ChannelModelPriceTier, capability string, estimate TokenEstimate) error {
	return order.ValidateTokenBillingUsage(item, tier, capability, estimate)
}

// BillingOrderQuantity resolves charged quantity and recorded reference duration.
func BillingOrderQuantity(item *model.ChannelModel, tier *model.ChannelModelPriceTier, capability string, requestedQuantity int64, estimate TokenEstimate, referenceBilled bool, references ReferenceVideoUsage) (int64, int64, error) {
	return order.BillingOrderQuantity(item, tier, capability, requestedQuantity, estimate, referenceBilled, references)
}

// SupportsTokenBilling reports whether a capability supports token billing.
func SupportsTokenBilling(capability string) bool {
	return order.SupportsTokenBilling(capability)
}

// BillsReferenceVideo reports whether a reference-video surcharge applies.
func BillsReferenceVideo(item *model.ChannelModel, tier *model.ChannelModelPriceTier, references ReferenceVideoUsage) bool {
	return order.BillsReferenceVideo(item, tier, references)
}

// NewBillingOrderDraft creates a reserved order from an already-priced quote.
func NewBillingOrderDraft(input BillingOrderDraftInput) (*model.BillingOrder, error) {
	return order.NewDraft(input)
}

// NewLifecycle binds the billing state machine to a narrow ledger port.
func NewLifecycle(store order.LedgerStore) *order.Lifecycle {
	return order.NewLifecycle(store)
}

// FailureRequiresReview applies fail-closed retry safety facts.
func FailureRequiresReview(facts order.FailureFacts) bool {
	return order.FailureRequiresReview(facts)
}

// FailureUncertain reports whether an error resembles a broken connection.
func FailureUncertain(err error) bool {
	return order.FailureUncertain(err)
}

// CanTransition reports whether a pure ledger edge is accepted.
func CanTransition(from model.BillingStatus, to model.BillingStatus) bool {
	return order.CanTransition(from, to)
}

// CanResolve reports whether an order can enter manual resolution.
func CanResolve(status model.BillingStatus) bool {
	return order.CanResolve(status)
}

// NormalizeResolveRequest validates administrator resolution input.
func NormalizeResolveRequest(req ResolveBillingRequest) (string, string, error) {
	return order.NormalizeResolveRequest(req)
}

// NormalizeResolveBatchRequest validates and de-duplicates a batch.
func NormalizeResolveBatchRequest(req ResolveBillingBatchRequest) ([]string, string, string, error) {
	return order.NormalizeResolveBatchRequest(req)
}

// LoadBillingAutoRefundSetting reads the opt-in switch.
func LoadBillingAutoRefundSetting(store order.AutoRefundSettingStore) (BillingAutoRefundSetting, error) {
	return order.LoadAutoRefundSetting(store)
}

// SaveBillingAutoRefundSetting persists the opt-in switch.
func SaveBillingAutoRefundSetting(store order.AutoRefundSettingStore, actorID string, enabled bool) error {
	return order.SaveAutoRefundSetting(store, actorID, enabled)
}

// BillingAutoRefundAuditSummary returns the administrator audit text.
func BillingAutoRefundAuditSummary(enabled bool) string {
	return order.AutoRefundAuditSummary(enabled)
}

// FormatStaleReview renders the stable operational audit line.
func FormatStaleReview(summary StaleReviewSummary) (string, bool) {
	return order.FormatStaleReview(summary)
}

// BillingAutoRefundSettingKey is the system-setting key for auto refunds.
const BillingAutoRefundSettingKey = order.AutoRefundSettingKey

// AutoRefundInterval is the automatic-refund worker interval.
const AutoRefundInterval = order.AutoRefundInterval

// AutoRefundBatch is the automatic-refund scan page size.
const AutoRefundBatch = order.AutoRefundBatch

// AutoRefundNote is the automatic-refund audit note.
const AutoRefundNote = order.AutoRefundNote

// BillingReviewStaleAfter is the stale-order alert age.
const BillingReviewStaleAfter = order.BillingReviewStaleAfter
