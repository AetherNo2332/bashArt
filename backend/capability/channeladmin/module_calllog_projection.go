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
// names, catalog model code/name facts, billing order snapshots and — detail-only
// — task facts. It returns the projected entries. A nil optional port leaves its
// projection fields empty; a non-nil port or store error propagates to the
// caller instead of being silently downgraded.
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

	// Catalog model code/name facts (list + detail). Missing ids are omitted by
	// the port and leave the projection fields empty; no name is fabricated.
	if m.modelNames != nil {
		ids := dedupNonEmpty(callLogField(entries, func(e api.ApiCallLog) string { return e.Model }))
		if len(ids) > 0 {
			projections, err := m.modelNames.ModelNamesByIDs(ctx, ids)
			if err != nil {
				return nil, err
			}
			byID := make(map[string]api.ModelNameProjection, len(projections))
			for _, projection := range projections {
				byID[projection.ID] = projection
			}
			for i := range entries {
				if projection, ok := byID[entries[i].Model]; ok {
					entries[i].ModelName = projection.Name
					entries[i].ModelCode = projection.Code
				}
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

// projectAnalyticsUserNames fills UserDisplayName on the analytics user rows
// in one batch read, mirroring projectCallLogs failure semantics: a nil
// optional port leaves every display name empty; a non-nil port error
// propagates to the caller; a user without a resolved name stays empty and no
// name is fabricated.
func (m *Module) projectAnalyticsUserNames(ctx context.Context, users []api.CallLogUserStat) error {
	if len(users) == 0 || m.userNames == nil {
		return nil
	}
	rawIDs := make([]string, 0, len(users))
	for _, user := range users {
		rawIDs = append(rawIDs, user.UserID)
	}
	names, err := m.userNames.DisplayNamesByIDs(ctx, dedupNonEmpty(rawIDs))
	if err != nil {
		return err
	}
	for i := range users {
		if name := names[users[i].UserID]; name != "" {
			users[i].UserDisplayName = name
		}
	}
	return nil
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
// hold (reserved) and the order status always project; the billing-derived
// cost projection projects independently of the usage gate; the usage-derived
// amounts and token snapshot project only when the order reports
// UsageAvailable=true. Unknown stays nil: nothing is fabricated as 0.
//
// CostMicrocredits carries the billing read-time cost projection. A nil
// projection leaves the entry CostMicrocredits nil; the hold, the settled
// actual charge and the refund are never mapped onto it (a refund is not a
// cost).
func projectBilling(entry *api.ApiCallLog, order api.BillingOrderProjection) {
	status := order.Status
	entry.BillingStatus = &status
	reserved := order.ReservedMicrocredits
	entry.ReservedMicrocredits = &reserved
	usage := order.UsageAvailable
	entry.UsageAvailable = &usage
	if order.CostMicrocredits != nil {
		cost := *order.CostMicrocredits
		entry.CostMicrocredits = &cost
	}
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
