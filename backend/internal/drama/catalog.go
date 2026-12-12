package drama

import "yingce/backend/internal/model"

// Model catalog, estimate and release contracts. They describe what the
// settings UI may pick and what one generation request carries; the quoting and
// capability resolution stay behind the app ports.

// UpdateDramaShotRequest 修改镜头的剧本内容；镜头只是撰写视频提示词的素材，修改后本段提示词标记过期。
type UpdateDramaShotRequest struct {
	Speaker     *string `json:"speaker"`
	Dialogue    *string `json:"dialogue"`
	Action      *string `json:"action"`
	ShotSize    *string `json:"shotSize"`
	Camera      *string `json:"camera"`
	ImagePrompt *string `json:"imagePrompt"`
	VideoPrompt *string `json:"videoPrompt"`
	// Transition 是进入本镜头的转场；DurationSeconds 手动设置镜头时长。
	Transition      *string  `json:"transition"`
	DurationSeconds *float64 `json:"durationSeconds"`
}

// SetDramaCastVoiceRequest 为角色指定声音：VoiceProfileID 从声音库选，SampleResourceID 是刚上传或录制的样本音频
// （按 VoiceName 登记到声音库，同一样本重复使用同一条）。RestyleSegments 让引用该角色的剧情段视频重新生成。
type SetDramaCastVoiceRequest struct {
	VoiceProfileID   string `json:"voiceProfileId"`
	SampleResourceID string `json:"sampleResourceId"`
	VoiceName        string `json:"voiceName"`
	RestyleSegments  bool   `json:"restyleSegments"`
}

// DramaCastLookRequest 新增或修改一套角色造型：LookName 造型名，Appearance 这套造型的外观，
// FromChapter / ToChapter 默认适用的原著章节号（从 1 起，0 或 nil 表示该端不限）。
type DramaCastLookRequest struct {
	LookName        string  `json:"lookName"`
	Appearance      string  `json:"appearance"`
	ImagePrompt     *string `json:"imagePrompt"`
	FromChapter     *int    `json:"fromChapter"`
	ToChapter       *int    `json:"toChapter"`
	RestyleSegments bool    `json:"restyleSegments"`
}

type UpdateDramaCastRequest struct {
	Name              *string   `json:"name"`
	Aliases           *[]string `json:"aliases"`
	Appearance        *string   `json:"appearance"`
	Description       *string   `json:"description"`
	VoiceInstructions *string   `json:"voiceInstructions"`
	Locked            *bool     `json:"locked"`
}

// RegenerateDramaCastsRequest 重新生成指定类别的参考图；RestyleSegments 联动引用该设定的剧情段。
type RegenerateDramaCastsRequest struct {
	Kind            string `json:"kind"`
	RestyleSegments bool   `json:"restyleSegments"`
}

// GenerateDramaSegmentsRequest 显式请求剧情段视频重生成；VideoModel 为空沿用作品或段的模型。
type GenerateDramaSegmentsRequest struct {
	Segments   []int        `json:"segments"`
	VideoModel *ModelChoice `json:"videoModel"`
}

// DramaListRequest 是作品列表的分页与筛选条件；status 为空表示全部。
type DramaListRequest struct {
	Page     int
	PageSize int
	Query    string
	Status   string
}

type DramaListItem struct {
	Project         model.Project `json:"project"`
	Status          string        `json:"status"`
	Stage           string        `json:"stage"`
	PauseReason     string        `json:"pauseReason"`
	EpisodeCount    int64         `json:"episodeCount"`
	DoneCount       int64         `json:"doneCount"`
	CoverResourceID string        `json:"coverResourceId,omitempty"`
	// CoverResourceIDs 是前几张角色参考图，卡片拼成封面；CoverResourceID 保留第一张。
	CoverResourceIDs  []string `json:"coverResourceIds,omitempty"`
	AspectRatio       string   `json:"aspectRatio"`
	StyleName         string   `json:"styleName,omitempty"`
	SpentMicrocredits int64    `json:"spentMicrocredits"`
	// HeldMicrocredits 是尚未结算订单的冻结额，口径同 DramaProductionView。
	HeldMicrocredits int64  `json:"heldMicrocredits"`
	UpdatedAt        string `json:"updatedAt"`
	// HasDraftForm 表示草稿保存了创建页表单，打开时回到创建页继续编辑。
	HasDraftForm bool `json:"hasDraftForm,omitempty"`
}

type DramaModelOption struct {
	Choice     ModelChoice `json:"choice"`
	Capability string      `json:"capability"`
	Label      string      `json:"label"`
	PriceLabel string      `json:"priceLabel"`
	// MaxVideoSeconds 仅视频模型：单次最长生成秒数，0 表示未声明。
	MaxVideoSeconds int `json:"maxVideoSeconds,omitempty"`
	MaxAudios       int `json:"maxAudios"`
	// MinReferenceImages 仅视频模型：模型要求的最少参考图数（含首帧），0 表示不强制参考图。
	MinReferenceImages int `json:"minReferenceImages,omitempty"`
	// TailFrameChain 仅视频模型：是否支持图生视频，可用于“尾帧续接”；不支持的模型只能并行出片。
	TailFrameChain bool `json:"tailFrameChain,omitempty"`
	// VideoRatios 仅视频模型：能准确给出的作品画幅；不含作品画幅的模型不能用于该作品。
	VideoRatios []string `json:"videoRatios,omitempty"`
	// GenerateAudio 仅视频模型：是否同步生成对白与音效；false 时段视频没有声音。
	GenerateAudio *bool `json:"generateAudio,omitempty"`
	// VideoResolutions 仅视频模型：作品可指定的分辨率档位（如 720p、1080p）与模型默认档位；为空表示模型不提供可选分辨率。
	VideoResolutions       []string `json:"videoResolutions,omitempty"`
	DefaultVideoResolution string   `json:"defaultVideoResolution,omitempty"`
	// 以下仅图片模型：可指定的参考图分辨率档位、默认档位，以及能按默认档位准确出图的参考图画幅。
	ImageResolutions       []string `json:"imageResolutions,omitempty"`
	DefaultImageResolution string   `json:"defaultImageResolution,omitempty"`
	ImageRatios            []string `json:"imageRatios,omitempty"`
}

// DramaModelUnavailable 是平台目录里有、但短剧流水线无法使用的模型及原因，前端置灰展示而不是隐藏。
type DramaModelUnavailable struct {
	Choice ModelChoice `json:"choice"`
	Reason string      `json:"reason"`
}

type DramaModelCatalog struct {
	Defaults    Models                             `json:"defaults"`
	Options     map[string][]DramaModelOption      `json:"options"`
	Unavailable map[string][]DramaModelUnavailable `json:"unavailable"`
}

type DramaEstimateRequest struct {
	ChapterCount int      `json:"chapterCount"`
	WordCount    int      `json:"wordCount"`
	Settings     Settings `json:"settings"`
	// EpisodeMode 为 chapter 时每章一集，集数等于章节数。
	EpisodeMode string `json:"episodeMode"`
}

// DramaEstimate 的 Videos 是剧情段数（一段一次视频调用），Images 是参考图数。
type DramaEstimate struct {
	Episodes          int    `json:"episodes"`
	Shots             int    `json:"shots"`
	Images            int    `json:"images"`
	Videos            int    `json:"videos"`
	TextCalls         int    `json:"textCalls"`
	MinMicrocredits   int64  `json:"minMicrocredits"`
	MaxMicrocredits   int64  `json:"maxMicrocredits"`
	SampleMicrocredit int64  `json:"sampleMicrocredits"`
	Priced            bool   `json:"priced"`
	Note              string `json:"note"`
	DurationMinutes   int    `json:"durationMinutes"`
}

// ReleaseDramaMediaRequest 在手动模式下放行生成：assets 只放行参考图，episodes 放行指定集，all 放行全部。
type ReleaseDramaMediaRequest struct {
	Target     string   `json:"target"`
	EpisodeIDs []string `json:"episodeIds"`
}
