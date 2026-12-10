package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/provider"
	taskruntime "yingce/backend/internal/task/runtime"
	"yingce/backend/internal/timeline"
	"yingce/backend/internal/transcode"
)

const renderFfmpegEnv = "CANVAS_FFMPEG_PATH"

// processTimelineRender 执行时间线渲染：按快照把引用的媒体落盘 →
// ffprobe 探测音轨 → ffmpeg concat 合成 → 产物写入资源存储。
// 渲染是本地重编码，不经模型路由与计费；失败一律落明确终态。
func (s *Service) ProcessTimelineRender(task *model.Task, ctx context.Context) error {
	if err := s.ready(); err != nil {
		return err
	}
	ffmpegBin, err := RenderFFmpegBinary()
	if err != nil {
		return s.FailTimelineTask(task, "合成环境不可用", err.Error())
	}
	var input timelineRenderInput
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return s.FailTimelineTask(task, "合成输入无效", "任务缺少有效的时间线快照")
	}
	plan := timeline.BuildRenderPlan(input.Timeline)
	if !plan.HasMedia {
		return s.FailTimelineTask(task, "合成输入无效", "时间线没有可渲染的媒体片段")
	}

	if err := s.progress(task, "准备媒体…", 10); err != nil {
		return err
	}
	workDir, cleanup, err := MaterializeRenderSources(ctx, s.media, task.UserID, &plan)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return s.FailTimelineTask(task, "准备合成素材失败", "准备合成素材失败："+RenderFailureReason(err))
	}
	if err := s.executeRender(ctx, task, &plan, ffmpegBin, workDir); err != nil {
		return s.handleStageError(task, err)
	}

	if err := s.progress(task, "写入资源…", 85); err != nil {
		return err
	}
	payload, err := s.saveRender(task, workDir, plan)
	if err != nil {
		return s.handleStageError(task, err)
	}
	task.Status = model.TaskStatusSucceeded
	task.Stage = "渲染完成"
	task.Progress = 100
	task.ResultJSON = string(payload)
	completedAt := time.Now()
	task.CompletedAt = &completedAt
	if err := s.store.SaveCompletion(task, model.TaskStatusRunning); err != nil {
		return fmt.Errorf("写入渲染完成态失败: %w", err)
	}
	s.logInfo(task.UserID, task.ID, fmt.Sprintf("时间线渲染完成，时长 %.1fs", float64(planDurationMs(plan))/1000), "")
	return nil
}

func RenderSaveFailureMessage(err error) string {
	step := "保存成片失败"
	var writeErr *resource.ObjectWriteError
	if errors.As(err, &writeErr) {
		if writeErr.Provider == "local" {
			step = "写入服务器本地存储失败"
		} else {
			step = "上传对象存储（OSS/S3）失败"
		}
	}
	reason := strings.TrimRight(renderFailureReasonWithFallback(err, "存储返回未分类的错误，请管理员检查存储配置及资源记录"), "。.")
	return "视频已合成，但" + step + "：" + reason + "。已有镜头无需重新生成；请处理保存问题后重试合成。"
}

func RenderFailureReason(err error) string {
	return renderFailureReasonWithFallback(err, truncateRunes(taskruntime.RedactUpstreamAddress(provider.SafeLogError(err)), 300))
}

func renderFailureReasonWithFallback(err error, fallback string) string {
	var networkErr net.Error
	var pathErr *os.PathError
	var appErr *kernel.AppError
	switch {
	case err == nil:
		return "存储未返回有效的成片记录"
	case errors.As(err, &appErr) && strings.TrimSpace(appErr.Message) != "":
		// 业务错误的文案本来就给用户看（如账号文件容量不足），比“未分类的存储错误”更能说明怎么处理。
		return strings.TrimSpace(appErr.Message)
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "传输连接意外中断（EOF），请检查服务器到存储服务的网络连接"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &networkErr) && networkErr.Timeout():
		return "请求超时，请检查网络连接及存储服务是否可用"
	case errors.Is(err, syscall.ENOSPC):
		return "服务器磁盘空间不足，请清理空间"
	case errors.Is(err, os.ErrPermission):
		return "文件访问权限不足，请检查存储目录权限"
	case errors.As(err, &pathErr):
		return renderFailureReasonWithFallback(pathErr.Err, fallback)
	case strings.Contains(strings.ToLower(err.Error()), "database is locked"):
		// SQLite 驱动的原文通常带错误码后缀，如 “database is locked (5) (SQLITE_BUSY)”。
		return "数据库正忙，请稍后重试"
	default:
		return fallback
	}
}

// timelineRenderOutput 是渲染任务写入 ResultJSON 的完整结构：在 timelineRenderResult 的字段之外
// 记录输出画幅、请求的适配模式、写入成片的 AIGC 标识，以及逐片段的来源与实际适配方式。
// 读取方（如短剧成片）仍按 timelineRenderResult 解码，新增字段对其透明。
type timelineRenderOutput struct {
	timelineRenderResult
	Width   int                           `json:"width"`
	Height  int                           `json:"height"`
	Fit     string                        `json:"fit"`
	AIGC    string                        `json:"aigc,omitempty"`
	Sources []timeline.RenderSourceRecord `json:"sources,omitempty"`
}

// renderAIGCTagMaxBytes 限制从来源文件读取的 AIGC 标签长度；超长视为无效，不写入结果。
const renderAIGCTagMaxBytes = 4096

func planDurationMs(plan timeline.RenderPlan) int64 {
	var total int64
	for _, seg := range plan.Segments {
		total += seg.DurationMs
	}
	return total
}

func RenderFFmpegBinary() (string, error) {
	if configured := strings.TrimSpace(os.Getenv(renderFfmpegEnv)); configured != "" {
		return configured, nil
	}
	path, err := exec.LookPath("ffmpeg")
	if err != nil {
		return "", fmt.Errorf("后端未安装 ffmpeg（安装后重试，或通过 %s 指定路径）", renderFfmpegEnv)
	}
	return path, nil
}

// renderSourceFile 是落盘后的一份来源媒体及其探测结果，同资源的多个片段共用。
type renderSourceFile struct {
	path          string
	width, height int
	aigc          string
}

// materializeRenderSources 把计划中每个媒体片段对应的资源下载到临时目录，
// 同资源复用同一份本地文件；返回工作目录与清理函数。
// 每份文件探测一次显示尺寸（决定裁切还是留边）与容器 AIGC 标签；探测不可用时沿用资源记录的尺寸。
func MaterializeRenderSources(ctx context.Context, media MediaPort, userID string, plan *timeline.RenderPlan) (string, func(), error) {
	tmpDir, err := os.MkdirTemp("", "yingce-render-*")
	if err != nil {
		return "", nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	cache := map[string]renderSourceFile{}
	segments := make([]*timeline.RenderSegment, 0, len(plan.Segments)+len(plan.AudioOverlays))
	for i := range plan.Segments {
		segments = append(segments, &plan.Segments[i])
	}
	for i := range plan.AudioOverlays {
		segments = append(segments, &plan.AudioOverlays[i])
	}
	for _, seg := range segments {
		resourceID, ok := timeline.MediaResourceID(seg.Clip)
		if !ok {
			// 无可用媒体引用时渲染为黑场段，保证时间轴连续。
			continue
		}
		entry, cached := cache[resourceID]
		if !cached {
			resource, reader, err := media.OpenResource(userID, resourceID)
			if err != nil || reader == nil || resource == nil {
				if reader != nil {
					_ = reader.Close()
				}
				cleanup()
				return "", nil, fmt.Errorf("无法读取时间线引用的媒体，可能已被删除")
			}
			// 扩展名决定 ffmpeg 的解复用器；图片以 .mp4 命名会让 -loop 输入失败。
			ext := ExtForMime(resource.MimeType)
			if strings.HasPrefix(resource.MimeType, "image/") {
				ext = "." + strings.TrimPrefix(strings.SplitN(resource.MimeType, ";", 2)[0], "image/")
			}
			path := filepath.Join(tmpDir, fmt.Sprintf("src-%d%s", len(cache), ext))
			file, err := os.Create(path)
			if err != nil {
				reader.Close()
				cleanup()
				return "", nil, fmt.Errorf("写入临时媒体失败: %w", err)
			}
			if _, err := io.Copy(file, reader); err != nil {
				file.Close()
				reader.Close()
				cleanup()
				return "", nil, fmt.Errorf("读取时间线媒体失败: %w", err)
			}
			file.Close()
			reader.Close()
			entry = renderSourceFile{path: path, width: max(resource.Width, 0), height: max(resource.Height, 0)}
			if info, probeErr := transcode.ProbeFile(ctx, path); probeErr == nil {
				if info.Width > 0 && info.Height > 0 {
					entry.width, entry.height = info.Width, info.Height
				}
				if tag := transcode.ProbeTag(info.Tags, "AIGC"); len(tag) <= renderAIGCTagMaxBytes {
					entry.aigc = tag
				}
			}
			cache[resourceID] = entry
		}
		seg.Source = &timeline.RenderSource{ResourceID: resourceID, Clip: seg.Clip, Path: entry.path, Ext: filepath.Ext(entry.path), Width: entry.width, Height: entry.height, AIGC: entry.aigc}
	}
	return tmpDir, cleanup, nil
}

// ProbeHasAudioStream 用 ffprobe 判断媒体是否含音轨，供滤镜图选择静音回退。
