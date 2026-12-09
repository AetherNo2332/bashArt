package health

import (
	"sort"
	"strconv"
	"time"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

const adminModelHealthRecentLimit = 10

type availabilityKey struct{ channelID, modelKey string }
type AdminChannelModelHealth struct {
	ChannelID        string     `json:"channelId"`
	ModelKey         string     `json:"modelKey"`
	Requests24h      int        `json:"requests24h"`
	Succeeded24h     int        `json:"succeeded24h"`
	Failed24h        int        `json:"failed24h"`
	SuccessRate24h   *float64   `json:"successRate24h"`
	Requests7d       int        `json:"requests7d"`
	SuccessRate7d    *float64   `json:"successRate7d"`
	P95DurationMs24h int64      `json:"p95DurationMs24h"`
	RecentResults    []bool     `json:"recentResults"`
	LastErrorCode    string     `json:"lastErrorCode,omitempty"`
	LastFailedAt     *time.Time `json:"lastFailedAt,omitempty"`
	LastCalledAt     *time.Time `json:"lastCalledAt,omitempty"`
}

type AdminChannelModelHealthReport struct {
	Items      []AdminChannelModelHealth `json:"items"`
	ComputedAt time.Time                 `json:"computedAt"`
	// Truncated 为 true 表示 7 天内记录超过读取上限，7 天指标只覆盖最新的部分记录。
	Truncated bool `json:"truncated"`
}

// AdminChannelModelListItem 在渠道模型上附加所属渠道，用于跨渠道搜索。
// BuildReport 要求 logs 按时间倒序（最新在前）。
func BuildReport(logs []model.ApiCallLog, now time.Time) *AdminChannelModelHealthReport {
	type accumulator struct {
		item      AdminChannelModelHealth
		success7d int
		durations []int64
	}
	items := map[availabilityKey]*accumulator{}
	dayAgo := now.Add(-24 * time.Hour)
	for _, log := range logs {
		key := availabilityKey{channelID: log.ChannelID, modelKey: log.Model}
		acc := items[key]
		if acc == nil {
			acc = &accumulator{item: AdminChannelModelHealth{ChannelID: log.ChannelID, ModelKey: log.Model, RecentResults: []bool{}}}
			items[key] = acc
		}
		succeeded := log.Status == model.ApiCallStatusSucceeded
		acc.item.Requests7d++
		if succeeded {
			acc.success7d++
		}
		if acc.item.LastCalledAt == nil {
			calledAt := log.CreatedAt.UTC()
			acc.item.LastCalledAt = &calledAt
		}
		if len(acc.item.RecentResults) < adminModelHealthRecentLimit {
			acc.item.RecentResults = append(acc.item.RecentResults, succeeded)
		}
		if !succeeded && acc.item.LastFailedAt == nil {
			failedAt := log.CreatedAt.UTC()
			acc.item.LastFailedAt = &failedAt
			acc.item.LastErrorCode = kernel.FirstNonEmpty(log.ErrorCode, statusCodeErrorCode(log.StatusCode))
		}
		if log.CreatedAt.Before(dayAgo) {
			continue
		}
		acc.item.Requests24h++
		acc.durations = append(acc.durations, log.DurationMs)
		if succeeded {
			acc.item.Succeeded24h++
		} else {
			acc.item.Failed24h++
		}
	}
	report := &AdminChannelModelHealthReport{Items: make([]AdminChannelModelHealth, 0, len(items)), ComputedAt: now}
	for _, acc := range items {
		// 最近结果按时间正序输出，最右侧为最新一次调用，与用户端一致。
		for left, right := 0, len(acc.item.RecentResults)-1; left < right; left, right = left+1, right-1 {
			acc.item.RecentResults[left], acc.item.RecentResults[right] = acc.item.RecentResults[right], acc.item.RecentResults[left]
		}
		acc.item.SuccessRate24h = optionalFraction(acc.item.Succeeded24h, acc.item.Requests24h)
		acc.item.SuccessRate7d = optionalFraction(acc.success7d, acc.item.Requests7d)
		acc.item.P95DurationMs24h = percentile(acc.durations, 0.95)
		report.Items = append(report.Items, acc.item)
	}
	sort.Slice(report.Items, func(i, j int) bool {
		if report.Items[i].ChannelID == report.Items[j].ChannelID {
			return report.Items[i].ModelKey < report.Items[j].ModelKey
		}
		return report.Items[i].ChannelID < report.Items[j].ChannelID
	})
	return report
}

// optionalFraction 返回 0–1 的成功率，与用户端可用率字段一致；没有样本时为 nil。
func optionalFraction(value int, total int) *float64 {
	if total == 0 {
		return nil
	}
	result := float64(value) / float64(total)
	return &result
}

func statusCodeErrorCode(statusCode int) string {
	if statusCode <= 0 {
		return ""
	}
	return "HTTP " + strconv.Itoa(statusCode)
}

func percentile(values []int64, q float64) int64 { return analytics.Percentile(values, q) }
