package service

import (
	"yingce/backend/internal/app"
	dramadomain "yingce/backend/internal/drama"
)

// 短剧请求契约与模型目录在 internal/drama；导出与写出归档仍由 app 拥有。
type (
	CreateDramaRequest            = dramadomain.CreateDramaRequest
	UpdateDramaSettingsRequest    = dramadomain.UpdateDramaSettingsRequest
	UpdateDramaShotRequest        = dramadomain.UpdateDramaShotRequest
	UpdateDramaSegmentRequest     = dramadomain.UpdateSegmentRequest
	DramaSegmentView              = dramadomain.SegmentView
	UpdateDramaCastRequest        = dramadomain.UpdateDramaCastRequest
	SetDramaCastVoiceRequest      = dramadomain.SetDramaCastVoiceRequest
	DramaCastLookRequest          = dramadomain.DramaCastLookRequest
	DramaEstimateRequest          = dramadomain.DramaEstimateRequest
	GenerateDramaSegmentsRequest  = dramadomain.GenerateDramaSegmentsRequest
	DramaListRequest              = dramadomain.DramaListRequest
	RegenerateDramaCastsRequest   = dramadomain.RegenerateDramaCastsRequest
	ReleaseDramaMediaRequest      = dramadomain.ReleaseDramaMediaRequest
	AddDramaEpisodeRequest        = dramadomain.AddDramaEpisodeRequest
	UpdateDramaChapterRequest     = dramadomain.UpdateDramaChapterRequest
	ProduceDramaChaptersRequest   = dramadomain.ProduceDramaChaptersRequest
	UpdateDramaEpisodeRequest     = dramadomain.UpdateDramaEpisodeRequest
	InsertDramaShotRequest        = dramadomain.InsertDramaShotRequest
	SetDramaCastImageRequest      = dramadomain.SetDramaCastImageRequest
	AdoptDramaSegmentVideoRequest = dramadomain.AdoptDramaSegmentVideoRequest
	DramaCanvasAssetsRequest      = dramadomain.DramaCanvasAssetsRequest
	DramaArchive                  = app.DramaArchive
	DramaJianyingDraftRequest     = app.DramaJianyingDraftRequest
	DramaAssetPackageRequest      = app.DramaAssetPackageRequest
	DramaAssetSchemeCatalog       = app.DramaAssetSchemeCatalog
	DramaSummary                  = dramadomain.DramaSummary
	DramaDraftView                = dramadomain.DramaDraftView
	DramaModelCatalog             = dramadomain.DramaModelCatalog
	DramaEstimate                 = dramadomain.DramaEstimate
	DramaEpisodeDetail            = dramadomain.DramaEpisodeDetail
	DramaJobDetail                = dramadomain.DramaJobDetail
	DramaJobView                  = dramadomain.JobView
	DramaChapterRef               = dramadomain.DramaChapterRef
	ProduceDramaChaptersResult    = dramadomain.ProduceDramaChaptersResult
)
