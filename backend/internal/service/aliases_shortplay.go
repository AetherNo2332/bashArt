package service

import "yingce/backend/internal/shortplay"

// shortplay 工作台的稳定再导出面：类型定义只在 internal/shortplay 一处，
// handler 与页面合同不直接依赖 app 的透传别名。
type (
	CreateShortplayRequest         = shortplay.CreateShortplayRequest
	CreateShortplayChapter         = shortplay.EpisodeInput
	UpdateShortplaySettingsRequest = shortplay.UpdateSettingsRequest
	ShortplaySummary               = shortplay.ShortplaySummary
	ShortplayEpisodeSummary        = shortplay.EpisodeSummary
	ShortplayListItem              = shortplay.ShortplayListItem
	ShortplayDetail                = shortplay.ShortplayDetail
	ShortplaySettingsUpdateResult  = shortplay.SettingsUpdateResult
	UpsertShortplayAssetRequest    = shortplay.UpsertAssetRequest
	ShortplayAssetSummary          = shortplay.AssetSummary
	ShortplayExtractQueueResult    = shortplay.ExtractQueueResult
)
