package logicalmodel

import (
	"time"

	"yingce/backend/internal/model"
)

func (s *Runtime) publicModelAvailability(channels []PublicChannelCatalog, now time.Time) (map[availabilityKey]*PublicModelAvailability, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	trendFrom := dayStart.AddDate(0, 0, -6)
	channelIDs, known := availabilityQueryScope(channels)
	result := make(map[availabilityKey]*PublicModelAvailability, len(known))
	if len(channelIDs) == 0 || len(known) == 0 {
		return result, nil
	}
	if cached := s.cachedModelAvailability(); cached != nil {
		return cached, nil
	}
	logs, err := s.repo.PublicModelAvailabilityLogs(AvailabilityFilter{From: trendFrom, To: now, ChannelIDs: channelIDs})
	if err != nil {
		return nil, err
	}
	statistics := aggregateModelAvailability(logs, known, trendFrom, now)
	for key := range known {
		result[key] = projectModelAvailability(key, statistics, trendFrom, now)
	}
	s.modelAvailabilityMu.Lock()
	s.modelAvailabilityCache = result
	s.modelAvailabilityAt = time.Now()
	s.modelAvailabilityMu.Unlock()
	return result, nil
}

func availabilityQueryScope(channels []PublicChannelCatalog) ([]string, map[availabilityKey]struct{}) {
	channelIDs := make([]string, 0, len(channels))
	known := make(map[availabilityKey]struct{})
	for _, channel := range channels {
		if channel.ID == "" {
			continue
		}
		channelIDs = append(channelIDs, channel.ID)
		for _, item := range channel.Models {
			known[availabilityKey{channelID: channel.ID, modelKey: item.ModelKey}] = struct{}{}
		}
	}
	return channelIDs, known
}

func (s *Runtime) cachedModelAvailability() map[availabilityKey]*PublicModelAvailability {
	// 30 秒 TTL 缓存，避免每次模型目录请求都全量扫描 api_call_logs。
	s.modelAvailabilityMu.RLock()
	defer s.modelAvailabilityMu.RUnlock()
	if s.modelAvailabilityCache != nil && time.Since(s.modelAvailabilityAt) < 30*time.Second {
		cached := make(map[availabilityKey]*PublicModelAvailability, len(s.modelAvailabilityCache))
		for k, v := range s.modelAvailabilityCache {
			cached[k] = v
		}
		return cached
	}
	return nil
}

func recentModelAvailability(logs []model.ApiCallLog, known map[availabilityKey]struct{}) map[availabilityKey][]bool {
	// 从趋势数据逆序遍历导出最近结果，避免第二次全表扫描。
	recentMap := make(map[availabilityKey][]bool)
	for i := len(logs) - 1; i >= 0; i-- {
		log := logs[i]
		key := availabilityKey{channelID: log.ChannelID, modelKey: log.Model}
		if _, ok := known[key]; !ok {
			continue
		}
		if len(recentMap[key]) < 10 {
			recentMap[key] = append(recentMap[key], log.Status == model.ApiCallStatusSucceeded)
		}
	}
	return recentMap
}

type modelAvailabilityStatistics struct {
	recent map[availabilityKey][]bool
	last24 map[availabilityKey]*availabilityAccumulator
	trend  []map[availabilityKey]*availabilityAccumulator
}

func aggregateModelAvailability(logs []model.ApiCallLog, known map[availabilityKey]struct{}, from, now time.Time) modelAvailabilityStatistics {
	statistics := modelAvailabilityStatistics{
		recent: recentModelAvailability(logs, known),
		last24: make(map[availabilityKey]*availabilityAccumulator),
		trend:  make([]map[availabilityKey]*availabilityAccumulator, 7),
	}
	for index := range statistics.trend {
		statistics.trend[index] = make(map[availabilityKey]*availabilityAccumulator)
	}
	for _, log := range logs {
		key := availabilityKey{channelID: log.ChannelID, modelKey: log.Model}
		if _, ok := known[key]; !ok {
			continue
		}
		if !log.CreatedAt.Before(now.Add(-24 * time.Hour)) {
			addAvailabilityLog(statistics.last24, key, log)
		}
		segment := int(log.CreatedAt.Sub(from) / (24 * time.Hour))
		if segment >= 0 && segment < len(statistics.trend) {
			addAvailabilityLog(statistics.trend[segment], key, log)
		}
	}
	return statistics
}

func projectModelAvailability(key availabilityKey, statistics modelAvailabilityStatistics, from, now time.Time) *PublicModelAvailability {
	primary := statistics.last24[key]
	results := make([]bool, len(statistics.recent[key]))
	copy(results, statistics.recent[key])
	// 将倒序取出的切片反转，使得从左到右表示时间演进（最右侧为最新一次调用）
	for i, j := 0, len(results)-1; i < j; i, j = i+1, j-1 {
		results[i], results[j] = results[j], results[i]
	}
	item := &PublicModelAvailability{
		Trend7d:       make([]PublicModelAvailabilityDay, 0, 7),
		RecentResults: results,
		DataState:     publicAvailabilityState(sampleCount(primary), publicModelAvailabilityMinimumSamples),
		ComputedAt:    now,
	}
	if primary != nil {
		item.SampleCount = primary.total
		if primary.total >= publicModelAvailabilityMinimumSamples {
			item.Rate24h = publicAvailabilityRate(primary)
		}
		if !primary.latest.IsZero() {
			latest := primary.latest.UTC()
			item.DataThrough = &latest
		}
	}
	for index := range statistics.trend {
		bucket := statistics.trend[index][key]
		bucketStart := from.Add(time.Duration(index) * 24 * time.Hour)
		day := projectModelAvailabilityDay(bucketStart, bucket)
		if bucket != nil {
			if item.DataThrough == nil || bucket.latest.After(*item.DataThrough) {
				latest := bucket.latest.UTC()
				item.DataThrough = &latest
			}
		}
		item.Trend7d = append(item.Trend7d, day)
	}
	return item
}

func projectModelAvailabilityDay(start time.Time, bucket *availabilityAccumulator) PublicModelAvailabilityDay {
	day := PublicModelAvailabilityDay{
		Day:         start.UTC().Format("2006-01-02"),
		SampleCount: sampleCount(bucket),
		DataState:   publicAvailabilityState(sampleCount(bucket), publicModelAvailabilityMinimumSamples),
	}
	if bucket != nil && bucket.total >= publicModelAvailabilityMinimumSamples {
		day.Rate = publicAvailabilityRate(bucket)
	}
	return day
}

func addAvailabilityLog(target map[availabilityKey]*availabilityAccumulator, key availabilityKey, log model.ApiCallLog) {
	item := target[key]
	if item == nil {
		item = &availabilityAccumulator{}
		target[key] = item
	}
	item.total++
	if log.Status == model.ApiCallStatusSucceeded {
		item.success++
	}
	if log.CreatedAt.After(item.latest) {
		item.latest = log.CreatedAt
	}
}

func sampleCount(item *availabilityAccumulator) int {
	if item == nil {
		return 0
	}
	return item.total
}

func publicAvailabilityRate(item *availabilityAccumulator) *float64 {
	if item == nil || item.total == 0 {
		return nil
	}
	rate := float64(item.success) / float64(item.total)
	return &rate
}

func publicAvailabilityState(samples int, minimum int) PublicModelAvailabilityDataState {
	switch {
	case samples == 0:
		return PublicModelAvailabilityNoData
	case samples < minimum:
		return PublicModelAvailabilityInsufficient
	default:
		return PublicModelAvailabilityReady
	}
}

func attachPublicModelAvailability(channels []PublicChannelCatalog, availability map[availabilityKey]*PublicModelAvailability) {
	for channelIndex := range channels {
		for modelIndex := range channels[channelIndex].Models {
			item := channels[channelIndex].Models[modelIndex]
			if value := availability[availabilityKey{channelID: channels[channelIndex].ID, modelKey: item.ModelKey}]; value != nil {
				channels[channelIndex].Models[modelIndex].Availability = value
			}
		}
	}
}
