package app

import (
	dramadomain "yingce/backend/internal/drama"
)

// 短剧设置、契约与模型选择是 internal/drama 的领域类型；app 只保留前端 JSON 兼容的类型名。
type (
	DramaModelChoice              = dramadomain.ModelChoice
	DramaModels                   = dramadomain.Models
	DramaTextThinking             = dramadomain.TextThinking
	DramaSkillRef                 = dramadomain.SkillRef
	DramaSettings                 = dramadomain.Settings
	dramaBibleMeta                = dramadomain.BibleMeta
	DramaJobView                  = dramadomain.JobView
	DramaChapterInput             = dramadomain.DramaChapterInput
	CreateDramaRequest            = dramadomain.CreateDramaRequest
	DramaDraftForm                = dramadomain.DramaDraftForm
	DramaDraftView                = dramadomain.DramaDraftView
	ProduceDramaChaptersRequest   = dramadomain.ProduceDramaChaptersRequest
	ProduceDramaChaptersResult    = dramadomain.ProduceDramaChaptersResult
	AddDramaEpisodeRequest        = dramadomain.AddDramaEpisodeRequest
	UpdateDramaChapterRequest     = dramadomain.UpdateDramaChapterRequest
	UpdateDramaEpisodeRequest     = dramadomain.UpdateDramaEpisodeRequest
	InsertDramaShotRequest        = dramadomain.InsertDramaShotRequest
	SetDramaCastImageRequest      = dramadomain.SetDramaCastImageRequest
	AdoptDramaSegmentVideoRequest = dramadomain.AdoptDramaSegmentVideoRequest
	DramaCanvasAssetsRequest      = dramadomain.DramaCanvasAssetsRequest
	DramaCanvasAssetInput         = dramadomain.DramaCanvasAssetInput
	DramaTakeView                 = dramadomain.DramaTakeView
	DramaDialogueCheck            = dramadomain.DramaDialogueCheck
	UpdateDramaSettingsRequest    = dramadomain.UpdateDramaSettingsRequest
	DramaProductionView           = dramadomain.DramaProductionView
	DramaEpisodeStats             = dramadomain.DramaEpisodeStats
	DramaEpisodeRow               = dramadomain.DramaEpisodeRow
	DramaInboxItem                = dramadomain.DramaInboxItem
	DramaJobAttempt               = dramadomain.DramaJobAttempt
	DramaJobTaskView              = dramadomain.DramaJobTaskView
	DramaJobAttemptView           = dramadomain.DramaJobAttemptView
	DramaJobDetail                = dramadomain.DramaJobDetail
	DramaSummary                  = dramadomain.DramaSummary
	DramaChapterRef               = dramadomain.DramaChapterRef
	DramaEpisodeDetail            = dramadomain.DramaEpisodeDetail
	UpdateDramaShotRequest        = dramadomain.UpdateDramaShotRequest
	SetDramaCastVoiceRequest      = dramadomain.SetDramaCastVoiceRequest
	DramaCastLookRequest          = dramadomain.DramaCastLookRequest
	UpdateDramaCastRequest        = dramadomain.UpdateDramaCastRequest
	RegenerateDramaCastsRequest   = dramadomain.RegenerateDramaCastsRequest
	GenerateDramaSegmentsRequest  = dramadomain.GenerateDramaSegmentsRequest
	DramaListRequest              = dramadomain.DramaListRequest
	DramaListItem                 = dramadomain.DramaListItem
	DramaModelOption              = dramadomain.DramaModelOption
	DramaModelUnavailable         = dramadomain.DramaModelUnavailable
	DramaModelCatalog             = dramadomain.DramaModelCatalog
	DramaEstimateRequest          = dramadomain.DramaEstimateRequest
	DramaEstimate                 = dramadomain.DramaEstimate
	ReleaseDramaMediaRequest      = dramadomain.ReleaseDramaMediaRequest
	DramaSegmentView              = dramadomain.SegmentView
	DramaSegmentRequest           = dramadomain.SegmentRequest
	DramaSegmentAudioReference    = dramadomain.SegmentAudioReference
	DramaSegmentReference         = dramadomain.SegmentReference
	UpdateDramaSegmentRequest     = dramadomain.UpdateSegmentRequest
)

const (
	DramaStepBible  = dramadomain.StepBible
	DramaStepPlan   = dramadomain.StepPlan
	DramaStepScript = dramadomain.StepScript
	DramaStepPrompt = dramadomain.StepPrompt
)

// 生成节奏：manual 先只跑文本（作品圣经、分集、剧本、分镜与视频提示词），用户确认后再生成参考图与视频；
// auto 一路跑到成片。
const (
	DramaMediaManual = dramadomain.MediaManual
	DramaMediaAuto   = dramadomain.MediaAuto
)

// 审阅方式：sample 先完整做出第 1 集样片，确认后其余集才生成视频；every 每集生成视频前确认视频提示词；
// auto 不打断。
const (
	DramaReviewSample = dramadomain.ReviewSample
	DramaReviewEvery  = dramadomain.ReviewEvery
	DramaReviewAuto   = dramadomain.ReviewAuto
)

// 剧情段视频衔接方式：tail_frame 第 2 段起用上一段视频的最后一帧做首帧，同集各段按顺序生成；
// parallel 每段只按角色/场景参考图独立生成，同集各段同时提交，适合按班次批量出片的渠道。
const (
	DramaContinuityTailFrame = dramadomain.ContinuityTailFrame
	DramaContinuityParallel  = dramadomain.ContinuityParallel
)

// 分集方式：auto 由文本模型把小说章节规划成集；chapter 每章就是一集。
const (
	DramaEpisodeModeAuto    = dramadomain.EpisodeModeAuto
	DramaEpisodeModeChapter = dramadomain.EpisodeModeChapter
)

const (
	dramaMaxChaptersPerEpisode = dramadomain.MaxChaptersPerEpisode
	dramaMaxReferenceLimit     = dramadomain.MaxReferenceLimit
)

func parseDramaSettings(raw string) DramaSettings { return dramadomain.ParseSettings(raw) }

func encodeDramaSettings(settings DramaSettings) string { return dramadomain.EncodeSettings(settings) }

func parseDramaBibleMeta(raw string) dramaBibleMeta { return dramadomain.ParseBibleMeta(raw) }
