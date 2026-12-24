package channeladmin

import (
	"context"
	"net/url"
	"strings"

	"bashart/backend/capability/channeladmin/api"
)

// displayBaseURL strips userinfo, query and fragment from a stored channel
// base URL, keeping only scheme + host (+ path). It returns "" for an empty or
// unparseable value; credentials are never part of the returned string.
func displayBaseURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// projectCallLogs applies the list/detail read-time projections in at most one
// batch read per axis: channel names (local model_channels store), user display
// names, billing order snapshots and — detail-only — task facts. It returns the
// projected entries. A nil optional port leaves its projection fields empty; a
// non-nil port or store error propagates to the caller instead of being
// silently downgraded.
func (m *Module) projectCallLogs(ctx context.Context, entries []api.ApiCallLog, withTaskFacts bool) ([]api.ApiCallLog, error) {
	if len(entries) == 0 {
		return entries, nil
	}

	// Channel names: local store read through the narrow extension port.
	channelNames, err := m.channelNamesByIDs(ctx, entries)
	if err != nil {
		return nil, err
	}
	for i := range entries {
		if name := channelNames[entries[i].ChannelID]; name != "" {
			entries[i].ChannelName = name
		}
	}

	// User display names.
	if m.userNames != nil {
		ids := dedupNonEmpty(callLogField(entries, func(e api.ApiCallLog) string { return e.UserID }))
		names, err := m.userNames.DisplayNamesByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if name := names[entries[i].UserID]; name != "" {
				entries[i].UserDisplayName = name
			}
		}
	}

	// Billing order snapshots. Missing orders leave every billing pointer nil.
	if m.billingOrders != nil {
		ids := dedupNonEmpty(callLogField(entries, func(e api.ApiCallLog) string { return e.BillingOrderID }))
		orders, err := m.billingOrders.BillingOrdersByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if order, ok := orders[entries[i].BillingOrderID]; ok {
				projectBilling(&entries[i], order)
			}
		}
	}

	// Task facts are detail-only; the list axis never projects them.
	if withTaskFacts && m.taskFacts != nil {
		ids := dedupNonEmpty(callLogField(entries, func(e api.ApiCallLog) string { return e.TaskID }))
		facts, err := m.taskFacts.TaskFactsByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for i := range entries {
			if fact, ok := facts[entries[i].TaskID]; ok {
				projectTaskFacts(&entries[i], fact)
			}
		}
	}

	return entries, nil
}

// channelNamesByIDs reads the local channel display names through the narrow
// store extension. A store that does not implement the extension (the existing
// in-memory fakes) yields an empty map rather than a failure.
func (m *Module) channelNamesByIDs(ctx context.Context, entries []api.ApiCallLog) (map[string]string, error) {
	store, ok := m.store.(api.CallLogChannelNameStore)
	if !ok {
		return map[string]string{}, nil
	}
	ids := dedupNonEmpty(callLogField(entries, func(e api.ApiCallLog) string { return e.ChannelID }))
	return store.ChannelNamesByIDs(ctx, ids)
}

// projectBilling applies one billing order snapshot to a call log. The order
// hold (reserved) and the order status always project; the usage-derived
// amounts and token snapshot project only when the order reports
// UsageAvailable=true. Unknown stays nil: nothing is fabricated as 0.
//
// CostMicrocredits is deliberately left nil: the billing snapshot has no cost
// source yet (hold / settled actual / refunded only; a refund is not a cost).
// It is filled by the assembly adapter after billing exposes a cost snapshot
// field; neither the hold, the settled actual charge nor the refund is mapped
// onto it here.
func projectBilling(entry *api.ApiCallLog, order api.BillingOrderProjection) {
	status := order.Status
	entry.BillingStatus = &status
	reserved := order.ReservedMicrocredits
	entry.ReservedMicrocredits = &reserved
	usage := order.UsageAvailable
	entry.UsageAvailable = &usage
	if !order.UsageAvailable {
		return
	}
	actual := order.ActualMicrocredits
	entry.ActualMicrocredits = &actual
	in := order.InputTokens
	entry.InputTokens = &in
	out := order.OutputTokens
	entry.OutputTokens = &out
	cached := order.CachedTokens
	entry.CachedTokens = &cached
	cacheWrite := order.CacheWriteTokens
	entry.CacheWriteTokens = &cacheWrite
}

// projectTaskFacts applies the task snapshot to the detail row. An empty
// string leaves the corresponding pointer nil; PollCount projects even when
// zero because a resolved task with no poll attempt is a real fact.
func projectTaskFacts(entry *api.ApiCallLog, fact api.TaskCallLogFacts) {
	if fact.TaskStatus != "" {
		entry.TaskStatus = &fact.TaskStatus
	}
	if fact.MediaStage != "" {
		entry.MediaStage = &fact.MediaStage
	}
	if fact.ProviderStatus != "" {
		entry.ProviderStatus = &fact.ProviderStatus
	}
	poll := fact.PollCount
	entry.PollCount = &poll
}

func callLogField(entries []api.ApiCallLog, pick func(api.ApiCallLog) string) []string {
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		out = append(out, pick(entry))
	}
	return out
}

// dedupNonEmpty trims, drops empty entries and removes duplicates while
// preserving first-seen order.
func dedupNonEmpty(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
