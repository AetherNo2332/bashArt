package drama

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

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

// tailDownloadTimeout is the ceiling for reading the segment video before the
// tail frame is extracted; a timeout becomes a retryable failure instead of a
// job that stays generating forever.
const tailDownloadTimeout = 3 * time.Minute

// MediaOptions binds tail-frame extraction to the resource owner, the ffmpeg
// locator, the audio probe and the upload owner. The domain keeps the download,
// extraction, probe and upload sequence.
type MediaOptions struct {
	OpenResource func(string, string) (*model.Resource, io.ReadCloser, error)
	FFmpegBinary func() (string, error)
	ProbeAudio   func(context.Context, string) (bool, error)
	UploadTail   func(string, *model.Resource, io.ReadSeeker, int64) (string, error)
}

// Media implements MediaPort over the narrow options above.
type Media struct{ options MediaOptions }

func NewMedia(options MediaOptions) (*Media, error) {
	for _, value := range []any{options.OpenResource, options.FFmpegBinary, options.ProbeAudio, options.UploadTail} {
		if jobPortMissing(value) {
			return nil, ErrTaskControlUnavailable
		}
	}
	return &Media{options: options}, nil
}

var _ MediaPort = (*Media)(nil)

func (m *Media) ready() error {
	if m == nil || jobPortMissing(m.options.OpenResource) || jobPortMissing(m.options.FFmpegBinary) || jobPortMissing(m.options.ProbeAudio) || jobPortMissing(m.options.UploadTail) {
		return ErrTaskControlUnavailable
	}
	return nil
}

func (m *Media) OpenResource(userID, resourceID string) (*model.Resource, io.ReadCloser, error) {
	if err := m.ready(); err != nil {
		return nil, nil, err
	}
	return m.options.OpenResource(userID, resourceID)
}

func (m *Media) ExtractTail(userID, resourceID string) (string, error) {
	if err := m.ready(); err != nil {
		return "", err
	}
	var tail string
	err := m.withVideoFile(userID, resourceID, func(resource *model.Resource, input string) error {
		var saveErr error
		tail, saveErr = m.saveTailFrame(userID, resource, input)
		return saveErr
	})
	return tail, err
}

// InspectVideo downloads the video once, extracts the tail frame and probes the
// duration and audio track; used when adopting a canvas video as a segment.
func (m *Media) InspectVideo(userID string, resource *model.Resource) (VideoFacts, error) {
	if err := m.ready(); err != nil {
		return VideoFacts{}, err
	}
	if resource == nil {
		return VideoFacts{}, errors.New("视频资源不可用")
	}
	facts := VideoFacts{DurationMs: resource.DurationMs}
	err := m.withVideoFile(userID, resource.ID, func(opened *model.Resource, input string) error {
		tail, err := m.saveTailFrame(userID, opened, input)
		if err != nil {
			return err
		}
		facts.TailResourceID = tail
		if probed := transcode.ProbeDurationMs(input); probed > 0 {
			facts.DurationMs = probed
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if hasAudio, probeErr := m.options.ProbeAudio(ctx, input); probeErr == nil {
			facts.HasAudio = &hasAudio
		}
		return nil
	})
	return facts, err
}

// withVideoFile downloads the video resource to a temporary file before handing
// it to fn; object-store reads have a timeout guard.
func (m *Media) withVideoFile(userID, resourceID string, fn func(resource *model.Resource, input string) error) error {
	resource, body, err := m.OpenResource(userID, resourceID)
	if err != nil {
		return err
	}
	defer body.Close()
	// The object-store read may stall: close the stream on timeout so io.Copy
	// returns instead of blocking the whole scheduler loop on one video.
	var stalled atomic.Bool
	watchdog := time.AfterFunc(tailDownloadTimeout, func() {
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
			return fmt.Errorf("读取段视频超时（%d 秒），可稍后点“重新处理”", int(tailDownloadTimeout.Seconds()))
		}
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	return fn(resource, input)
}

// saveTailFrame uses ffmpeg to grab the last frame of the local video and saves
// it as an image resource.
func (m *Media) saveTailFrame(userID string, resource *model.Resource, input string) (string, error) {
	ffmpegBin, err := m.options.FFmpegBinary()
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
	return m.options.UploadTail(userID, resource, image, info.Size())
}
