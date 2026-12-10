package application

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"yingce/backend/internal/model"
	"yingce/backend/internal/timeline"
)

type timelineTranscriptionInput struct {
	ResourceID string `json:"resourceId"`
	Language   string `json:"language"`
}

const whisperLangEnv = "CANVAS_WHISPER_BASE_URL"

// processTimelineTranscription 执行时间线字幕转写：
// 读取资源 -> 本地 ffmpeg 预处理为 16k 单声道 wav -> 本地 whisper.cpp 识别 ->
// 结果写回任务（segments + srt）。任何失败都落到任务终态并携带用户可读原因。
func (s *Service) ProcessTimelineTranscription(task *model.Task, ctx context.Context) error {
	if err := s.ready(); err != nil {
		return err
	}
	baseURL := strings.TrimSpace(os.Getenv(whisperLangEnv))
	if baseURL == "" {
		return s.FailTimelineTask(task, "转写失败", "未配置本地转写服务：请设置 CANVAS_WHISPER_BASE_URL 指向 whisper.cpp 服务")
	}
	var input timelineTranscriptionInput
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil || strings.TrimSpace(input.ResourceID) == "" {
		return s.FailTimelineTask(task, "转写失败", "任务缺少有效的资源引用")
	}
	if err := s.effects.RequireTranscription(); err != nil {
		return s.FailTimelineTask(task, "转写失败", "字幕转写暂未开放")
	}
	s.logInfo(task.UserID, task.ID, "时间线转写任务开始", "")

	resource, reader, err := s.media.OpenResource(task.UserID, input.ResourceID)
	if err != nil || reader == nil {
		return s.FailTimelineTask(task, "转写失败", "无法读取待转写媒体，可能已被删除")
	}
	defer reader.Close()
	if resource == nil || !IsTranscribableMime(resource.MimeType) {
		return s.FailTimelineTask(task, "转写失败", "仅支持音视频文件转写")
	}

	if err := s.progress(task, "等待转写服务", 15); err != nil {
		return err
	}
	wavPath, cleanup, err := PrepareWhisperWav(ctx, reader, resource.MimeType)
	if cleanup != nil {
		defer cleanup()
	}
	if err != nil {
		return s.FailTimelineTask(task, "转写失败", err.Error())
	}
	if err := s.progress(task, "正在转写…", 40); err != nil {
		return err
	}

	client := timeline.NewWhisperClient(baseURL)
	segments, language, err := client.Transcribe(ctx, wavPath, input.Language)
	if err != nil {
		return s.FailTimelineTask(task, "转写失败", err.Error())
	}
	if err := s.progress(task, "整理字幕…", 80); err != nil {
		return err
	}

	result := timeline.TranscriptionResult{
		Segments: segments,
		SRT:      timeline.BuildSRT(segments),
		Language: language,
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return s.FailTimelineTask(task, "转写失败", "转写结果序列化失败")
	}
	task.Status = model.TaskStatusSucceeded
	task.Stage = "转写完成"
	task.Progress = 100
	task.ResultJSON = string(payload)
	completedAt := time.Now()
	task.CompletedAt = &completedAt
	if err := s.store.SaveCompletion(task, model.TaskStatusRunning); err != nil {
		// 冲突/租约已失效时不覆盖他人终态，交由上层判定。
		return fmt.Errorf("写入转写完成态失败: %w", err)
	}
	s.logInfo(task.UserID, task.ID, fmt.Sprintf("时间线转写完成，段落 %d", len(segments)), "")
	return nil
}

func (s *Service) FailTimelineTask(task *model.Task, stage string, message string) error {
	if err := s.ready(); err != nil {
		return err
	}
	done, err := s.store.UpdateTerminal(task.ID, task.LeaseOwner, model.TaskStatusRunning, model.TaskStatusFailed, stage, message, time.Now())
	if err != nil {
		return fmt.Errorf("写入时间线任务失败态失败: %w", err)
	}
	if !done {
		return fmt.Errorf("时间线任务状态或租约已变化：%w", ErrTaskStateConflict)
	}
	s.logInfo(task.UserID, task.ID, fmt.Sprintf("%s: %s", stage, message), "")
	return nil
}

func (s *Service) progress(task *model.Task, stage string, progress int) error {
	if err := s.store.UpdateProgress(task.ID, task.LeaseOwner, stage, progress); err != nil {
		return fmt.Errorf("更新转写进度失败: %w", err)
	}
	return nil
}

func (s *Service) logInfo(userID string, taskID string, message string, extra string) {
	s.effects.Log(userID, taskID, "info", message, extra)
}

func IsTranscribableMime(mime string) bool {
	return strings.HasPrefix(mime, "video/") || strings.HasPrefix(mime, "audio/")
}

// PrepareWhisperWav 将媒体流经本地 ffmpeg 转为 whisper.cpp 期望的
// 16k 单声道 PCM wav；返回临时文件路径与清理函数。
func PrepareWhisperWav(ctx context.Context, reader io.Reader, mime string) (string, func(), error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return "", nil, fmt.Errorf("音频预处理依赖未安装（需要 ffmpeg）")
	}
	tmpDir, err := os.MkdirTemp("", "yingce-whisper-*")
	if err != nil {
		return "", nil, fmt.Errorf("创建临时目录失败: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(tmpDir) }
	inPath := filepath.Join(tmpDir, "input"+ExtForMime(mime))
	inFile, err := os.Create(inPath)
	if err != nil {
		cleanup()
		return "", nil, fmt.Errorf("写入待转写媒体失败: %w", err)
	}
	if _, err := io.Copy(inFile, reader); err != nil {
		inFile.Close()
		cleanup()
		return "", nil, fmt.Errorf("读取待转写媒体失败: %w", err)
	}
	if err := inFile.Close(); err != nil {
		cleanup()
		return "", nil, fmt.Errorf("关闭临时文件失败: %w", err)
	}
	wavPath := filepath.Join(tmpDir, "audio16k.wav")
	cmd := exec.CommandContext(ctx, "ffmpeg", "-nostdin", "-y", "-i", inPath, "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wavPath)
	output, runErr := cmd.CombinedOutput()
	if runErr != nil {
		cleanup()
		detail := strings.TrimSpace(string(output))
		if len(detail) > 400 {
			detail = detail[len(detail)-400:]
		}
		return "", nil, fmt.Errorf("音频预处理失败（ffmpeg）: %s", detail)
	}
	return wavPath, cleanup, nil
}

func ExtForMime(mime string) string {
	switch {
	case strings.HasPrefix(mime, "video/mp4"), strings.HasPrefix(mime, "audio/mp4"):
		return ".mp4"
	case strings.HasPrefix(mime, "video/webm"), strings.HasPrefix(mime, "audio/webm"):
		return ".webm"
	case strings.HasPrefix(mime, "video/quicktime"):
		return ".mov"
	case strings.HasPrefix(mime, "audio/mpeg"), strings.HasPrefix(mime, "audio/mp3"):
		return ".mp3"
	case strings.HasPrefix(mime, "audio/wav"), strings.HasPrefix(mime, "audio/x-wav"), strings.HasPrefix(mime, "audio/wave"):
		return ".wav"
	case strings.HasPrefix(mime, "audio/flac"):
		return ".flac"
	case strings.HasPrefix(mime, "audio/aac"):
		return ".aac"
	case strings.HasPrefix(mime, "audio/ogg"), strings.HasPrefix(mime, "video/ogg"):
		return ".ogg"
	default:
		return ".bin"
	}
}
