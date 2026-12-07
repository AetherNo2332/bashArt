package timeline

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// 时间线渲染：把前端 TimelineProject 快照（tracks/clips 平铺，见
// web/src/types/timeline.ts TimelineProject v2）展开为可执行的 ffmpeg 步骤。
// 与前端 timeline-to-ffmpeg.ts 保持同一数据流：trim（按 sourceStartMs 裁切）
// → 空隙补黑场静音 → concat。字幕不烧录（依赖 libass），单独产出 SRT。
//
// 输入布局统一为「每个片段两个输入：视频源 + 音频源」，空隙展开为独立
// 黑场片段，因此第 i 个片段的视频输入为 2i、音频输入为 2i+1。

type RenderClip struct {
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	TrackID          string  `json:"trackId"`
	StartMs          int64   `json:"startMs"`
	DurationMs       int64   `json:"durationMs"`
	SourceStartMs    int64   `json:"sourceStartMs"`
	SourceDurationMs int64   `json:"sourceDurationMs"`
	Volume           float64 `json:"volume"`
	Text             string  `json:"text"`
	// FadeIn/FadeOut 是片段首尾的纯色淡入淡出（短剧黑场、闪白转场）；为 0 时是硬切。
	FadeInMs     int64  `json:"fadeInMs,omitempty"`
	FadeInColor  string `json:"fadeInColor,omitempty"`
	FadeOutMs    int64  `json:"fadeOutMs,omitempty"`
	FadeOutColor string `json:"fadeOutColor,omitempty"`
	DirectMedia  *struct {
		ID         string `json:"id"`
		Kind       string `json:"kind"`
		StorageKey string `json:"storageKey"`
	} `json:"directMedia"`
}

type RenderTrack struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Visible *bool  `json:"visible"`
	Muted   bool   `json:"muted"`
}

type RenderProject struct {
	Version    int           `json:"version"`
	Tracks     []RenderTrack `json:"tracks"`
	Clips      []RenderClip  `json:"clips"`
	DurationMs int64         `json:"durationMs"`
	// Width/Height 为输出画布尺寸；缺省按 1920x1080 横屏输出。
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
	// Fit 是画面适配输出画幅的方式：auto（默认，见 RenderSegmentFit）、pad（留边）、crop（裁切铺满）。
	Fit string `json:"fit,omitempty"`
}

type RenderSource struct {
	ResourceID string
	Clip       RenderClip
	Path       string
	Ext        string
	// HasAudio 由 ffprobe 探测得到；无音轨的媒体改为静音源，避免 map 失败。
	HasAudio bool
	// Width/Height 是来源画面的显示尺寸（探测优先，其次资源记录）；0 表示未知，按留边处理。
	Width  int
	Height int
	// AIGC 是来源文件容器里原有的 AIGC 隐式标识（原样字符串），没有时为空。
	AIGC string
}

// RenderSegment 是渲染序列中的一段；Kind 为 video/image 表示媒体片段，
// gap 表示补黑场静音的空隙段（无 Source）。
type RenderSegment struct {
	Kind       string
	DurationMs int64
	GapMs      int64
	Clip       RenderClip
	Source     *RenderSource
}

type RenderPlan struct {
	Segments []RenderSegment
	// AudioOverlays 是音频轨上的独立片段（配音、音乐），在主序列拼接后按 startMs 混入。
	AudioOverlays []RenderSegment
	SubtitleSRT   string
	HasMedia      bool
	Width         int
	Height        int
	// Fit 是归一化后的适配模式（auto/pad/crop）。
	Fit string
	// PropagateID 写入成片 AIGC 标识的传播内容编号，取渲染任务 ID。
	PropagateID string
}

// BuildRenderPlan 挑选可见视频/图片轨片段按 startMs 排序，并把片段之间的
// 空隙展开为黑场段，使渲染序列在时间轴上连续。
func BuildRenderPlan(project RenderProject) RenderPlan {
	visible := map[string]bool{}
	muted := map[string]bool{}
	for _, track := range project.Tracks {
		visible[track.ID] = track.Visible == nil || *track.Visible
		muted[track.ID] = track.Muted
	}
	clips := make([]RenderClip, 0, len(project.Clips))
	overlays := make([]RenderSegment, 0)
	for _, clip := range project.Clips {
		if !visible[clip.TrackID] || clip.DurationMs <= 0 {
			continue
		}
		if clip.Kind == "audio" {
			if !muted[clip.TrackID] {
				if _, ok := MediaResourceID(clip); ok {
					overlays = append(overlays, RenderSegment{Kind: "audio", DurationMs: clip.DurationMs, Clip: clip})
				}
			}
			continue
		}
		if clip.Kind != "video" && clip.Kind != "image" {
			continue
		}
		if muted[clip.TrackID] {
			// 静音轨的画面仍参与拼接，声音由静音源替代。
			clip.Volume = -1
		}
		clips = append(clips, clip)
	}
	sort.SliceStable(overlays, func(i, j int) bool { return overlays[i].Clip.StartMs < overlays[j].Clip.StartMs })
	sort.SliceStable(clips, func(i, j int) bool {
		if clips[i].StartMs == clips[j].StartMs {
			return clips[i].ID < clips[j].ID
		}
		return clips[i].StartMs < clips[j].StartMs
	})

	plan := RenderPlan{SubtitleSRT: BuildRenderSubtitleSRT(project), AudioOverlays: overlays, Width: renderWidth, Height: renderHeight, Fit: NormalizeRenderFit(project.Fit)}
	if project.Width >= 16 && project.Height >= 16 && project.Width <= 4096 && project.Height <= 4096 {
		// libx264 yuv420p 要求偶数尺寸。
		plan.Width, plan.Height = project.Width&^1, project.Height&^1
	}
	cursor := int64(0)
	for _, clip := range clips {
		if gap := clip.StartMs - cursor; gap > 0 {
			plan.Segments = append(plan.Segments, RenderSegment{Kind: "gap", DurationMs: gap, GapMs: gap})
		}
		plan.Segments = append(plan.Segments, RenderSegment{Kind: clip.Kind, DurationMs: clip.DurationMs, Clip: clip})
		cursor = clip.StartMs + clip.DurationMs
	}
	for _, seg := range plan.Segments {
		if _, ok := MediaResourceID(seg.Clip); ok {
			plan.HasMedia = true
			break
		}
	}
	return plan
}

// MediaResourceID 从片段的 directMedia.storageKey（resource:<id>）还原资源 ID。
func MediaResourceID(clip RenderClip) (string, bool) {
	if clip.DirectMedia == nil {
		return "", false
	}
	key := strings.TrimSpace(clip.DirectMedia.StorageKey)
	if !strings.HasPrefix(key, "resource:") {
		return "", false
	}
	id := strings.TrimSpace(strings.TrimPrefix(key, "resource:"))
	return id, id != ""
}

func BuildRenderSubtitleSRT(project RenderProject) string {
	subtitle := make([]RenderClip, 0, len(project.Clips))
	for _, clip := range project.Clips {
		if clip.Kind != "subtitle" || strings.TrimSpace(clip.Text) == "" || clip.DurationMs <= 0 {
			continue
		}
		subtitle = append(subtitle, clip)
	}
	sort.SliceStable(subtitle, func(i, j int) bool {
		if subtitle[i].StartMs == subtitle[j].StartMs {
			return subtitle[i].ID < subtitle[j].ID
		}
		return subtitle[i].StartMs < subtitle[j].StartMs
	})
	if len(subtitle) == 0 {
		return ""
	}
	var out strings.Builder
	for i, clip := range subtitle {
		fmt.Fprintf(&out, "%d\n%s --> %s\n%s\n\n",
			i+1,
			formatSRTTimestamp(clip.StartMs),
			formatSRTTimestamp(clip.StartMs+clip.DurationMs),
			strings.TrimSpace(clip.Text))
	}
	return out.String()
}

// formatSRTTimestamp 将毫秒时间格式化为 SRT 时间戳 hh:mm:ss,mmm。
func formatSRTTimestamp(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	hours := ms / 3600000
	minutes := (ms % 3600000) / 60000
	seconds := (ms % 60000) / 1000
	millis := ms % 1000
	return fmt.Sprintf("%02d:%02d:%02d,%03d", hours, minutes, seconds, millis)
}

const (
	renderWidth      = 1920
	renderHeight     = 1080
	renderFPS        = 30
	renderSampleRate = 44100
)

// Size 返回实际输出尺寸；未显式设置时回退到 1920x1080。
func (plan RenderPlan) Size() (int, int) {
	if plan.Width > 0 && plan.Height > 0 {
		return plan.Width, plan.Height
	}
	return renderWidth, renderHeight
}

// BuildRenderFFmpegArgs 依据渲染计划生成 ffmpeg 参数（工作目录内相对路径）。
// 每段固定两个输入：视频源与音频源，末尾 concat 为单路输出；
// 音频轨片段作为额外输入在拼接后按起点延迟混入。
func BuildRenderFFmpegArgs(plan RenderPlan, target string) []string {
	if len(plan.Segments) == 0 {
		return nil
	}
	width, height := plan.Size()
	black := fmt.Sprintf("color=c=black:s=%dx%d:r=%d", width, height, renderFPS)
	silence := fmt.Sprintf("anullsrc=r=%d:cl=stereo", renderSampleRate)
	args := []string{"-nostdin", "-y"}
	for _, seg := range plan.Segments {
		seconds := fmt.Sprintf("%.3f", float64(seg.DurationMs)/1000)
		switch {
		case seg.Kind == "gap" || seg.Source == nil:
			args = append(args, "-f", "lavfi", "-t", seconds, "-i", black, "-f", "lavfi", "-t", seconds, "-i", silence)
		case seg.Kind == "image":
			args = append(args, "-loop", "1", "-t", seconds, "-i", seg.Source.Path, "-f", "lavfi", "-t", seconds, "-i", silence)
		default:
			for range 2 {
				// 音频输入复用同一媒体文件；无音轨时改用静音源（见下方滤镜）。
				if seg.Clip.SourceStartMs > 0 {
					args = append(args, "-ss", fmt.Sprintf("%.3f", float64(seg.Clip.SourceStartMs)/1000))
				}
				args = append(args, "-t", seconds, "-i", seg.Source.Path)
			}
		}
	}
	overlayBase := len(plan.Segments) * 2
	overlays := make([]RenderSegment, 0, len(plan.AudioOverlays))
	for _, overlay := range plan.AudioOverlays {
		if overlay.Source == nil {
			continue
		}
		if overlay.Clip.SourceStartMs > 0 {
			args = append(args, "-ss", fmt.Sprintf("%.3f", float64(overlay.Clip.SourceStartMs)/1000))
		}
		args = append(args, "-t", fmt.Sprintf("%.3f", float64(overlay.DurationMs)/1000), "-i", overlay.Source.Path)
		overlays = append(overlays, overlay)
	}

	filters := make([]string, 0, len(plan.Segments)*2+len(overlays)+2)
	labels := make([]string, 0, len(plan.Segments)*2)
	for i, seg := range plan.Segments {
		videoIn, audioIn := 2*i, 2*i+1
		videoLabel, audioLabel := fmt.Sprintf("v%d", i), fmt.Sprintf("a%d", i)
		duration := float64(seg.DurationMs) / 1000
		// tpad 用最后一帧补足短于片段时长的素材，trim 再裁到精确时长，保证音画时间轴对齐。
		scale := RenderFitFilter(RenderSegmentFit(plan.Fit, seg.Source, width, height), width, height)
		filters = append(filters, fmt.Sprintf("[%d:v]fps=%d,%s,setsar=1,tpad=stop_mode=clone:stop_duration=%.3f,trim=duration=%.3f,setpts=PTS-STARTPTS%s[%s]", videoIn, renderFPS, scale, duration, duration, RenderFadeFilters(seg.Clip, duration), videoLabel))
		silent := seg.Source != nil && seg.Kind != "image" && (!seg.Source.HasAudio || seg.Clip.Volume < 0)
		if silent {
			silentLabel := fmt.Sprintf("silent%d", i)
			filters = append(filters, fmt.Sprintf("%s[%s]", silence, silentLabel))
			filters = append(filters, fmt.Sprintf("[%s]atrim=0:%.3f,asetpts=N/SR/TB[%s]", silentLabel, duration, audioLabel))
		} else {
			volume := 1.0
			if seg.Clip.Volume > 0 {
				volume = seg.Clip.Volume
			}
			filters = append(filters, fmt.Sprintf("[%d:a]aformat=sample_fmts=fltp:sample_rates=%d:channel_layouts=stereo,volume=%.3f,apad,atrim=0:%.3f,asetpts=N/SR/TB[%s]",
				audioIn, renderSampleRate, volume, duration, audioLabel))
		}
		labels = append(labels, videoLabel, audioLabel)
	}
	var concatInputs strings.Builder
	for _, label := range labels {
		fmt.Fprintf(&concatInputs, "[%s]", label)
	}
	audioOut := "aout"
	if len(overlays) > 0 {
		audioOut = "abase"
	}
	filters = append(filters, fmt.Sprintf("%sconcat=n=%d:v=1:a=1[vout][%s]", concatInputs.String(), len(plan.Segments), audioOut))
	if len(overlays) > 0 {
		var mixInputs strings.Builder
		mixInputs.WriteString("[abase]")
		for i, overlay := range overlays {
			volume := 1.0
			if overlay.Clip.Volume > 0 {
				volume = overlay.Clip.Volume
			}
			delay := overlay.Clip.StartMs
			if delay < 0 {
				delay = 0
			}
			label := fmt.Sprintf("o%d", i)
			filters = append(filters, fmt.Sprintf("[%d:a]aformat=sample_fmts=fltp:sample_rates=%d:channel_layouts=stereo,volume=%.3f,adelay=%d|%d[%s]",
				overlayBase+i, renderSampleRate, volume, delay, delay, label))
			fmt.Fprintf(&mixInputs, "[%s]", label)
		}
		// amix 会按输入数衰减音量，混音后乘回，保证配音响度不随片段数量变化。
		filters = append(filters, fmt.Sprintf("%samix=inputs=%d:duration=first:dropout_transition=0,volume=%d[aout]", mixInputs.String(), len(overlays)+1, len(overlays)+1))
	}

	args = append(args,
		"-filter_complex", strings.Join(filters, ";"),
		"-map", "[vout]", "-map", "[aout]",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "128k",
		// 不继承任何来源的容器元数据，只写本次合成的 AIGC 隐式标识与说明；use_metadata_tags 让 mp4
		// 以 mdta 键保存自定义的 AIGC 字段（默认的 iTunes 元数据会丢弃未知键）。
		"-map_metadata", "-1",
		"-metadata", "AIGC="+RenderAIGCJSON(plan),
		"-metadata", "comment="+AIGCComment,
		"-movflags", "+faststart+use_metadata_tags",
		"-t", fmt.Sprintf("%.3f", PlanTotalSeconds(plan)),
		target,
	)
	return args
}

const (
	RenderFitAuto = "auto"
	RenderFitPad  = "pad"
	RenderFitCrop = "crop"
	// renderCropAspectTolerance：来源与输出宽高比的相对差 |srcW/srcH ÷ dstW/dstH − 1| 不超过 3% 时裁切铺满，
	// 只裁掉极窄的边（768×1344 → 1080×1920 约裁 1.6%）；超过时留边，避免裁掉主体。前端预览按同一规则。
	renderCropAspectTolerance = 0.03
)

func NormalizeRenderFit(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case RenderFitPad:
		return RenderFitPad
	case RenderFitCrop:
		return RenderFitCrop
	default:
		return RenderFitAuto
	}
}

// RenderSegmentFit 决定片段画面如何适配输出画幅：pad/crop 为调用方强制；auto 按宽高比相对差选择，
// 来源尺寸未知（含黑场段）一律留边。
func RenderSegmentFit(mode string, source *RenderSource, width int, height int) string {
	switch mode {
	case RenderFitPad, RenderFitCrop:
		return mode
	}
	if source == nil || source.Width <= 0 || source.Height <= 0 || width <= 0 || height <= 0 {
		return RenderFitPad
	}
	ratio := (float64(source.Width) / float64(source.Height)) / (float64(width) / float64(height))
	if math.Abs(ratio-1) <= renderCropAspectTolerance {
		return RenderFitCrop
	}
	return RenderFitPad
}

// RenderFitFilter 返回缩放到输出画幅的滤镜：crop 先等比放大到覆盖画幅再居中裁切，pad 等比缩小后居中补黑边。
func RenderFitFilter(fit string, width int, height int) string {
	if fit == RenderFitCrop {
		return fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d", width, height, width, height)
	}
	return fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", width, height, width, height)
}

// RenderSourceRecord 是成片结果里逐片段的来源记录：画面适配方式与来源文件原有的 AIGC 标识（如有）。
type RenderSourceRecord struct {
	ClipID     string `json:"clipId"`
	ResourceID string `json:"resourceId"`
	Kind       string `json:"kind"`
	Width      int    `json:"width,omitempty"`
	Height     int    `json:"height,omitempty"`
	// Fit 是该画面片段实际采用的适配方式；音频片段为空。
	Fit  string `json:"fit,omitempty"`
	AIGC string `json:"aigc,omitempty"`
}

// RenderSourceRecords 按成片顺序列出画面片段与音频轨片段的来源。
func RenderSourceRecords(plan RenderPlan) []RenderSourceRecord {
	width, height := plan.Size()
	records := make([]RenderSourceRecord, 0, len(plan.Segments)+len(plan.AudioOverlays))
	for _, seg := range plan.Segments {
		if seg.Source == nil {
			continue
		}
		records = append(records, RenderSourceRecord{
			ClipID: seg.Clip.ID, ResourceID: seg.Source.ResourceID, Kind: seg.Kind,
			Width: seg.Source.Width, Height: seg.Source.Height,
			Fit: RenderSegmentFit(plan.Fit, seg.Source, width, height), AIGC: seg.Source.AIGC,
		})
	}
	for _, overlay := range plan.AudioOverlays {
		if overlay.Source == nil {
			continue
		}
		records = append(records, RenderSourceRecord{ClipID: overlay.Clip.ID, ResourceID: overlay.Source.ResourceID, Kind: overlay.Kind, AIGC: overlay.Source.AIGC})
	}
	return records
}

// AIGCImplicitLabel 是 GB 45438-2025 文件元数据隐式标识：扩展字段 AIGC 的值为 JSON，字段名按标准取用。
type AIGCImplicitLabel struct {
	Label             string `json:"Label"`
	ContentProducer   string `json:"ContentProducer"`
	ProduceID         string `json:"ProduceID"`
	ReservedCode1     string `json:"ReservedCode1"`
	ContentPropagator string `json:"ContentPropagator"`
	PropagateID       string `json:"PropagateID"`
	ReservedCode2     string `json:"ReservedCode2"`
}

// AIGCPlatformPropagator 是写入成片 AIGC 标识的传播服务提供者（ContentPropagator）。
// "yingce" 只是默认占位：部署方必须替换为自己登记的服务提供者名称或编码。
const AIGCPlatformPropagator = "yingce"

const (
	// aigcLabelGenerated 是 Label 取值“1：属于人工智能生成合成内容”。
	aigcLabelGenerated = "1"
	// AIGCComment 写入容器 comment，供不解析 AIGC 字段的播放器与平台识别。
	AIGCComment = "AI生成合成内容"
	// aigcFieldMaxRunes 限制从来源文件转写的字段长度，来源元数据不可信。
	aigcFieldMaxRunes = 256
)

// RenderAIGCLabel 汇总成片的 AIGC 隐式标识：Label 取第一个带标识来源的 Label；平台合成的成片本身就是
// AI 生成合成内容，没有来源标识（或来源未写 Label）时取 "1"。ContentProducer/ProduceID 取第一个写了它们的来源；
// 传播方为本平台，传播编号为渲染任务 ID。ReservedCode 属于各自写入方的校验位，重新编码后不再适用，留空。
func RenderAIGCLabel(plan RenderPlan) AIGCImplicitLabel {
	label := AIGCImplicitLabel{ContentPropagator: AIGCPlatformPropagator, PropagateID: plan.PropagateID}
	sources := make([]*RenderSource, 0, len(plan.Segments)+len(plan.AudioOverlays))
	for _, seg := range plan.Segments {
		sources = append(sources, seg.Source)
	}
	for _, overlay := range plan.AudioOverlays {
		sources = append(sources, overlay.Source)
	}
	for _, source := range sources {
		if source == nil {
			continue
		}
		fields, ok := ParseAIGCTag(source.AIGC)
		if !ok {
			continue
		}
		if label.Label == "" {
			label.Label = AIGCField(fields, "Label")
		}
		if label.ContentProducer == "" && label.ProduceID == "" {
			label.ContentProducer, label.ProduceID = AIGCField(fields, "ContentProducer"), AIGCField(fields, "ProduceID")
		}
	}
	if label.Label == "" {
		label.Label = aigcLabelGenerated
	}
	return label
}

func RenderAIGCJSON(plan RenderPlan) string {
	encoded, err := json.Marshal(RenderAIGCLabel(plan))
	if err != nil {
		return ""
	}
	return string(encoded)
}

// ParseAIGCTag 解析来源文件的 AIGC 标签；不是 JSON 对象时视为没有标识。
func ParseAIGCTag(raw string) (map[string]any, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, false
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil || fields == nil {
		return nil, false
	}
	return fields, true
}

// AIGCField 按字段名（大小写不敏感）读取字符串或数字值，截断到 aigcFieldMaxRunes。
func AIGCField(fields map[string]any, key string) string {
	value, ok := fields[key]
	if !ok {
		for name, candidate := range fields {
			if strings.EqualFold(name, key) {
				value, ok = candidate, true
				break
			}
		}
	}
	if !ok {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return truncateRunes(strings.TrimSpace(typed), aigcFieldMaxRunes)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

// truncateRunes 与 kernel.TruncateRunes 保持同一行为；本包只允许标准库。
func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "..."
}

func PlanTotalSeconds(plan RenderPlan) float64 {
	var total int64
	for _, seg := range plan.Segments {
		total += seg.DurationMs
	}
	return float64(total) / 1000
}

// RenderFadeFilters 生成片段首尾的纯色淡入淡出；颜色只接受白名单，避免拼进滤镜表达式。
func RenderFadeFilters(clip RenderClip, duration float64) string {
	color := func(value string) string {
		if value == "white" {
			return "white"
		}
		return "black"
	}
	var b strings.Builder
	if clip.FadeInMs > 0 {
		fmt.Fprintf(&b, ",fade=t=in:st=0:d=%.3f:color=%s", min(float64(clip.FadeInMs)/1000, duration/2), color(clip.FadeInColor))
	}
	if clip.FadeOutMs > 0 {
		fade := min(float64(clip.FadeOutMs)/1000, duration/2)
		fmt.Fprintf(&b, ",fade=t=out:st=%.3f:d=%.3f:color=%s", duration-fade, fade, color(clip.FadeOutColor))
	}
	return b.String()
}
