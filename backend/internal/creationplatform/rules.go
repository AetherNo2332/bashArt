package creationplatform

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"
)

// QuoteTTL 是报价的有效期；提交时价格或规格已变化则返回 quote_expired，而不是静默按新价扣费。
const QuoteTTL = 10 * time.Minute

// registeredApplications 是允许写入提交记录的业务标识；未登记的业务 fail closed。
var registeredApplications = map[string]struct{}{
	"canvas": {}, "drama": {}, "ecommerce": {}, "test": {},
}

// RequireCaller 校验受信任调用上下文已经注入身份；空身份一律拒绝。
func RequireCaller(caller Caller) error {
	if strings.TrimSpace(caller.UserID) == "" {
		return NewError(CodeUnauthorized, "请先登录")
	}
	return nil
}

// NormalizeApplication 把合同 application 收敛为数据库记录值；首版只接受登记过的业务。
func NormalizeApplication(value string) (string, error) {
	normalized := strings.TrimSpace(value)
	if _, ok := registeredApplications[normalized]; !ok {
		return "", NewError(CodeInvalidRequest, "未登记的业务 application")
	}
	return normalized, nil
}

// IdempotencyReplay 处理同一幂等作用域的已有记录：同内容返回可回放，异内容返回冲突。
func IdempotencyReplay(existingFingerprint, fingerprint string) error {
	if existingFingerprint != fingerprint {
		return NewError(CodeIdempotencyConflict, "同一幂等键已用于不同内容的请求")
	}
	return nil
}

// QuoteSpecFingerprint 是报价绑定的生成规格：不含幂等键、费用授权、业务标签与追踪 ID，
// 使“先报价、再带 quoteHash 提交”两次计算得到同一签名。
func QuoteSpecFingerprint(req GenerationRequest) string {
	spec := req
	spec.IdempotencyKey, spec.TraceID, spec.Cost, spec.Business = "quote", "", CostAuthorization{}, BusinessRef{}
	return spec.Fingerprint()
}

// QuoteHash 绑定价格签名与生成规格；价格、分组或规格变化后签名不同。
func QuoteHash(priceSignature, specFingerprint string) string {
	encoded, _ := json.Marshal([]string{priceSignature, specFingerprint})
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// PricingFacts 是报价所需的计价事实；HasOrder 为 false 表示免费任务。
type PricingFacts struct {
	HasOrder           bool
	ModelLabel         string
	BillingMode        string
	Quantity           int64
	AmountMicrocredits int64
}

// BuildQuote 用价格签名与计价事实生成报价；金额与计费模式只来自订单快照。
func BuildQuote(req GenerationRequest, priceSignature string, pricing PricingFacts, now time.Time) Quote {
	quote := Quote{
		Capability: req.Capability, ModelLabel: pricing.ModelLabel,
		BillingMode: "free", Quantity: 1, ExpiresAt: now.Add(QuoteTTL),
	}
	if pricing.HasOrder {
		quote.BillingMode, quote.Quantity = pricing.BillingMode, pricing.Quantity
		quote.AmountMicrocredits = pricing.AmountMicrocredits
		quote.Estimated = pricing.BillingMode == "token"
	}
	// 签名已覆盖全部线路的计费配置。随机选线的金额、模式与数量不能成为报价身份，
	// 单次扣费仍由 MaxMicrocredits 独立约束。
	quote.QuoteHash = QuoteHash(priceSignature, QuoteSpecFingerprint(req))
	return quote
}

// WithinCostLimit 判断金额是否在单次费用授权内；上限为空表示不额外设限。
func WithinCostLimit(amountMicrocredits int64, limit *int64) bool {
	return limit == nil || amountMicrocredits <= *limit
}
