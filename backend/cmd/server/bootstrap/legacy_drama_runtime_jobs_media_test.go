package bootstrap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
	"yingce/backend/internal/drama"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

// dramaTailDownloadTimeout 是抽尾帧前读取段视频的上限；超时转为可重新处理的失败，而不是一直“生成中”。
const legacyFixtureDramaTailDownloadTimeout = 3 * time.Minute

func (s *dramaIntegrationJobs) ExtractTail(userID, resourceID string) (string, error) {
	var tail string
	err := s.withDramaVideoFile(userID, resourceID, func(resource *model.Resource, input string) error {
		var saveErr error
		tail, saveErr = s.saveDramaTailFrame(userID, resource, input)
		return saveErr
	})
	return tail, err
}

// inspectDramaVideo 下载一次视频，抽取尾帧并探测时长与音轨；用于把画布上的视频采用为剧情段。
func (s *dramaIntegrationJobs) InspectVideo(userID string, resource *model.Resource) (drama.VideoFacts, error) {
	if resource == nil {
		return drama.VideoFacts{}, errors.New("视频资源不可用")
	}
	facts := drama.VideoFacts{DurationMs: resource.DurationMs}
	err := s.withDramaVideoFile(userID, resource.ID, func(opened *model.Resource, input string) error {
		tail, err := s.saveDramaTailFrame(userID, opened, input)
		if err != nil {
			return err
		}
		facts.TailResourceID = tail
		if probed := transcode.ProbeDurationMs(input); probed > 0 {
			facts.DurationMs = probed
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if hasAudio, probeErr := s.options.ProbeAudio(ctx, input); probeErr == nil {
			facts.HasAudio = &hasAudio
		}
		return nil
	})
	return facts, err
}

// withDramaVideoFile 把视频资源下载到临时文件后交给 fn；读取对象存储有超时保护。
func (s *dramaIntegrationJobs) withDramaVideoFile(userID, resourceID string, fn func(resource *model.Resource, input string) error) error {
	resource, body, err := s.OpenResource(userID, resourceID)
	if err != nil {
		return err
	}
	defer body.Close()
	// 读取对象存储可能卡住：超时后关闭读取流让 io.Copy 返回，避免一段视频阻塞整个调度循环。
	var stalled atomic.Bool
	watchdog := time.AfterFunc(legacyFixtureDramaTailDownloadTimeout, func() {
		stalled.Store(true)
		_ = body.Close()
	})
	defer watchdog.Stop()
	if !strings.HasPrefix(resource.MimeType, "video/") {
		return errors.New("尾帧来源不是视频")
	}
	dir, err := os.MkdirTemp("", "yingce-drama-tail-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, "input.mp4")
	file, err := os.Create(input)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(file, body)
	watchdog.Stop()
	closeErr := file.Close()
	if copyErr != nil {
		if stalled.Load() {
			return fmt.Errorf("读取段视频超时（%d 秒），可稍后点“重新处理”", int(legacyFixtureDramaTailDownloadTimeout.Seconds()))
		}
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return fn(resource, input)
}

// saveDramaTailFrame 用 ffmpeg 取本地视频的最后一帧并保存为图片资源。
func (s *dramaIntegrationJobs) saveDramaTailFrame(userID string, resource *model.Resource, input string) (string, error) {
	ffmpegBin, err := s.options.FFmpegBinary()
	if err != nil {
		return "", fmt.Errorf("抽取尾帧失败：%w", err)
	}
	dir, err := os.MkdirTemp("", "yingce-drama-tail-out-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	output := filepath.Join(dir, "tail.png")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	// Decode every remaining frame and update the same output, so the saved image is the actual final frame.
	cmd := exec.CommandContext(ctx, ffmpegBin, "-hide_banner", "-loglevel", "error", "-sseof", "-1", "-i", input, "-an", "-update", "1", "-y", output)
	if out, err := cmd.CombinedOutput(); err != nil {
		detail := strings.TrimSpace(string(out))
		if detail == "" {
			detail = err.Error()
		}
		return "", fmt.Errorf("抽取尾帧失败：%s", kernel.TruncateRunes(detail, 400))
	}
	image, err := os.Open(output)
	if err != nil {
		return "", err
	}
	defer image.Close()
	info, err := image.Stat()
	if err != nil {
		return "", err
	}
	saved, err := s.options.Service.UploadResourceFile(userID, "tail.png", info.Size(), "image", resource.Width, resource.Height, 0, image, "drama-tail:"+resource.ID)
	if err != nil {
		return "", err
	}
	return saved.ID, nil
}
