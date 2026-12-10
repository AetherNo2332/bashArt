package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/model"
	"yingce/backend/internal/timeline"
)

func ProbeHasAudioStream(ctx context.Context, path string) (bool, error) {
	bin, err := exec.LookPath("ffprobe")
	if err != nil {
		return false, fmt.Errorf("媒体探测依赖未安装（需要 ffprobe）")
	}
	cmd := exec.CommandContext(ctx, bin,
		"-v", "error", "-select_streams", "a:0", "-show_entries", "stream=index",
		"-of", "csv=p=0", path)
	output, runErr := cmd.Output()
	if runErr != nil {
		// 探测失败按无音轨处理，渲染仍可产出静音视频。
		return false, nil
	}
	return strings.TrimSpace(string(output)) != "", nil
}

type renderStageError struct{ stage, message string }

func (e *renderStageError) Error() string { return e.message }
func renderStageErrorResult(stage, message string) error {
	return &renderStageError{stage: stage, message: message}
}
func (s *Service) handleStageError(task *model.Task, err error) error {
	var failure *renderStageError
	if errors.As(err, &failure) {
		return s.FailTimelineTask(task, failure.stage, failure.message)
	}
	return err
}
func (s *Service) executeRender(ctx context.Context, task *model.Task, plan *timeline.RenderPlan, ffmpegBin, workDir string) error {
	plan.PropagateID = task.ID
	for _, seg := range plan.Segments {
		if seg.Source == nil || seg.Kind == "image" {
			continue
		}
		hasAudio, probeErr := ProbeHasAudioStream(ctx, seg.Source.Path)
		if probeErr != nil {
			return renderStageErrorResult("检测素材音轨失败", "检测素材音轨失败："+RenderFailureReason(probeErr))
		}
		seg.Source.HasAudio = hasAudio
	}

	args := timeline.BuildRenderFFmpegArgs(*plan, filepath.Join(workDir, "render-output.mp4"))
	if len(args) == 0 {
		return renderStageErrorResult("渲染失败", "无法生成渲染命令")
	}
	if err := s.progress(task, "正在渲染…", 30); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, ffmpegBin, args...)
	cmd.Dir = workDir
	output, runErr := cmd.CombinedOutput()
	if runErr != nil {
		detail := strings.TrimSpace(string(output))
		if len(detail) > 400 {
			detail = detail[len(detail)-400:]
		}
		return renderStageErrorResult("渲染失败", fmt.Sprintf("ffmpeg 渲染失败：%s", detail))
	}

	return nil
}
func (s *Service) saveRender(task *model.Task, workDir string, plan timeline.RenderPlan) ([]byte, error) {
	renderedPath := filepath.Join(workDir, "render-output.mp4")
	file, err := os.Open(renderedPath)
	if err != nil {
		return nil, renderStageErrorResult("读取成片失败", "视频已合成，但读取成片失败："+RenderFailureReason(err))
	}
	defer file.Close()
	stat, err := file.Stat()
	if err != nil {
		return nil, renderStageErrorResult("检查成片失败", "视频已合成，但检查成片文件失败："+RenderFailureReason(err))
	}
	if stat.Size() == 0 {
		return nil, renderStageErrorResult("合成产物为空", "合成输出文件为空，请重试合成")
	}
	durationMs := planDurationMs(plan)
	fileName := fmt.Sprintf("timeline-render-%s.mp4", time.Now().Format("20060102-150405"))
	outWidth, outHeight := plan.Size()
	resource, _, err := s.media.StoreResource(resource.WriteRequest{UserID: task.UserID, Kind: "media", FileName: fileName, MimeType: "video/mp4", Size: stat.Size(), Width: outWidth, Height: outHeight, DurationMs: durationMs}, file)
	if err != nil || resource == nil {
		return nil, renderStageErrorResult("保存成片失败", RenderSaveFailureMessage(err))
	}

	result := timelineRenderOutput{
		timelineRenderResult: timelineRenderResult{
			ResourceID:  resource.ID,
			FileName:    fileName,
			Size:        stat.Size(),
			DurationMs:  durationMs,
			SubtitleSRT: plan.SubtitleSRT,
		},
		Width:   outWidth,
		Height:  outHeight,
		Fit:     plan.Fit,
		AIGC:    timeline.RenderAIGCJSON(plan),
		Sources: timeline.RenderSourceRecords(plan),
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return nil, renderStageErrorResult("登记成片结果失败", "成片已保存，但登记结果失败，请联系管理员检查任务记录")
	}

	return payload, nil
}
func truncateRunes(value string, maximum int) string {
	r := []rune(value)
	if len(r) > maximum {
		return string(r[:maximum])
	}
	return value
}
