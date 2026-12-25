// axis: channeladmin.calllog-projection | root: none

package api

import (
	"context"
	"time"
)

// ---- Call-log time window (shared by list / stats / analytics / export) ----

const (
	// CallLogMaxWindow bounds the accepted read window: a wider window is a
	// caller error (ErrInvalidCallLog, HTTP 400). It is an advisory upper bound
	// on the read range, not a structural split threshold.
	CallLogMaxWindow = 366 * 24 * time.Hour
	// CallLogDefaultWindow is the default read range when the caller supplies
	// neither From nor To: the near 30 UTC hours ending at now.
	CallLogDefaultWindow = 30 * 24 * time.Hour
)

// ---- Billing order read-time projection (B6/B7) ----

// BillingOrderProjection is the narrow billing order snapshot the channeladmin
// read axis projects onto a call log. It is owned by this capability: the
// assembly adapter maps the injected billing module onto it, so channeladmin
// never imports a billing implementation or table. Amounts are microcredits as
// plain int64 numbers, matching the billing admin surface wire encoding; nil
// DTO fields in ApiCallLog mean "unknown / no projection", never a fabricated 0.
//
// The billing Order exposes hold (reserved), the settled actual charge and the
// refunded amount, plus a read-time derived cost projection. RefundedMicrocredits
// is a refund, not a cost, and must never be mapped onto the cost column. The
// CostMicrocredits field below carries that billing-derived cost projection; nil
// means unknown and is filled only by the assembly adapter from the billing
// Order's CostMicrocredits projection.
type BillingOrderProjection struct {
	OrderID              string
	Status               string
	UsageAvailable       bool
	ReservedMicrocredits int64
	ActualMicrocredits   int64
	CostMicrocredits     *int64
	InputTokens          int64
	OutputTokens         int64
	CachedTokens         int64
	CacheWriteTokens     int64
}

// BillingOrderReader resolves billing orders by id in one batch. Missing orders
// are omitted from the returned map; a read failure propagates to the caller
// (the read axis does not silently downgrade to an empty projection).
type BillingOrderReader interface {
	BillingOrdersByIDs(ctx context.Context, ids []string) (map[string]BillingOrderProjection, error)
}

// ---- Task facts read-time projection (B5, detail only) ----

// TaskCallLogFacts is the narrow task snapshot projected onto one call-log
// detail row. Fields stay empty when the task facts port is unwired or the
// task id is unknown; the projection never fabricates a status.
type TaskCallLogFacts struct {
	TaskStatus     string
	MediaStage     string
	ProviderStatus string
	PollCount      int
}

// TaskFactsReader resolves task facts by task id in one batch. Unknown task ids
// are omitted from the returned map; a read failure propagates to the caller.
type TaskFactsReader interface {
	TaskFactsByIDs(ctx context.Context, taskIDs []string) (map[string]TaskCallLogFacts, error)
}

// CallLogUserNameReader resolves user display names by user id in one batch.
// Unknown users are omitted from the returned map; a read failure propagates
// to the caller. An empty display name falls back to the user id on the read
// axis.
type CallLogUserNameReader interface {
	DisplayNamesByIDs(ctx context.Context, userIDs []string) (map[string]string, error)
}

// CallLogChannelNameStore is a narrow extension of Store so the existing
// in-memory fakes keep compiling; the module type-asserts this port before
// calling it. It reads the local model_channels display names only and never
// selects credential columns.
type CallLogChannelNameStore interface {
	ChannelNamesByIDs(ctx context.Context, ids []string) (map[string]string, error)
}

// ---- Model name read-time projection (P8) ----

// ModelNameProjection is the narrow catalog model fact snapshot projected onto
// one call-log row at read time. It is owned by this capability: the assembly
// adapter maps the injected logicalmodel directory onto it, so channeladmin
// never imports a logicalmodel implementation or table. It carries only the
// stable catalog facts id/code/name; no price or capability fact rides along.
type ModelNameProjection struct {
	ID   string
	Code string
	Name string
}

// CallLogModelNameReader resolves catalog code/name facts by model id in one
// batch. Unknown ids are omitted from the returned slice; a read failure
// propagates to the caller (the read axis does not silently downgrade to an
// empty projection).
type CallLogModelNameReader interface {
	ModelNamesByIDs(ctx context.Context, ids []string) ([]ModelNameProjection, error)
}
