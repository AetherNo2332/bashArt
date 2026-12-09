package app

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"yingce/backend/internal/assets"

	"yingce/backend/internal/model"
	"yingce/backend/internal/transcode"
)

// 播放副本转码的 app 侧门面：codec 判定、ffmpeg 参数与播放副本路径都在
// internal/transcode；本文件只保留资源状态读写与 HTTP 交付适配。

// ErrPlaybackNotReady 表示资源没有可用的浏览器兼容播放副本（未转码/转码中/失败），
// file 端点应回退 serve 原件。
var ErrPlaybackNotReady = transcode.ErrPlaybackNotReady

const (
	playbackDirName         = transcode.PlaybackDirName
	videoCodecH264          = string(transcode.CodecH264)
	videoCodecH265          = string(transcode.CodecH265)
	videoCodecAV1           = string(transcode.CodecAV1)
	videoCodecVP9           = string(transcode.CodecVP9)
	videoCodecMPEG4         = string(transcode.CodecMPEG4)
	playbackPersistAttempts = 3
)

// probeVideoCodec 解析本地 mp4 的 stsd 首个视频 sample entry fourcc。
// 非 mp4 容器或解析失败返回空串（调用方按“无需转码”处理，前端仍可用原件）。
func probeVideoCodec(path string) string {
	return string(transcode.ProbeCodec(path))
}

// codecFromMoov 保留 app 内测试入口，实际解析在 internal/transcode。
func codecFromMoov(moov []byte) string {
	return string(transcode.CodecFromMoov(moov))
}

// maybeStartPlaybackTranscode 由上传就绪路径调用；H.265/MPEG-4 Part 2 且 ffmpeg 可用时
// 置 processing 并异步转码。其余编码直接标记 none，避免每次上传重复探测。
func (s *Service) maybeStartPlaybackTranscode(resource *model.Resource) {
	if resource == nil || resource.Kind != "video" {
		return
	}
	// 远端存储（OSS 等）不落本地副本：标 none 表示无需转码，前端按原生播放/直链处理，
	// 避免状态留空被当成 processing 无限轮询（markPlaybackNone 幂等）。
	if resource.Provider != "local" || resource.Status != model.ResourceStatusReady {
		if resource.Provider != "local" {
			markPlaybackNone(s, resource)
		}
		return
	}
	if resource.PlaybackStatus != "" && resource.PlaybackStatus != model.PlaybackStatusNone {
		return
	}
	// 不可转码场景（无 ffmpeg）落 none：状态为空会被前端当成 processing 无限轮询，
	// 也会让启动回填每次重试探测。none 表示"无需转码"，按原生播放处理。
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		markPlaybackNone(s, resource)
		return
	}
	src := filepath.Join(s.dataDir, "resources", filepath.FromSlash(resource.ObjectKey))
	if transcode.NeedsPlaybackTranscode(transcode.ProbeCodec(src)) {
		// H.265 与 MPEG-4 Part 2（mp4v）Chromium/Firefox/Edge 均不能解码：
		// H.265 需转 H.264；MPEG-4 Part 2 浏览器不支持，老式/损坏文件只能转码兜底
		// （转码失败会落 failed，前端据此显示终止性错误，不再出现死循环）。
		// 原子抢占（空/none → processing）：并发上传 + 回填、多实例同抢时
		// 仅一个能成功置位，其余直接返回，避免重复转码。
		claimed, err := s.repo.ClaimPlaybackTranscode(resource.ID)
		if err != nil || !claimed {
			return
		}
		resource.PlaybackStatus = model.PlaybackStatusProcessing
		go s.runPlaybackTranscode(resource.UserID, resource.ID, src)
		return
	}
	// H.264 浏览器可直接解码；AV1/VP9 现代浏览器可直接解码，均不需转码；
	// 探针读不出编码（非 mp4 / moov 在尾部 / 加密容器）也无法处理 —— 均标 none，
	// 避免重复探测与前端无限轮询。
	markPlaybackNone(s, resource)
}

// markPlaybackNone 将资源标记为无需播放副本（幂等）。写失败必须可见：空状态会被前端当成 processing 轮询。
func markPlaybackNone(s *Service, resource *model.Resource) {
	if resource.PlaybackStatus == model.PlaybackStatusNone {
		return
	}
	previous := resource.PlaybackStatus
	resource.PlaybackStatus = model.PlaybackStatusNone
	if err := persistPlaybackResource(s.repo, resource, "mark_none"); err != nil {
		resource.PlaybackStatus = previous
	}
}

// runPlaybackTranscode 转码本地原件到 playback/<id>.mp4 并回写状态（幂等按 id 重载）。
func (s *Service) runPlaybackTranscode(userID string, resourceID string, src string) {
	// 转码 goroutine 意外 panic 时把状态落 failed，避免 processing 卡死到下次重启。
	defer func() {
		if r := recover(); r != nil {
			if res, err := s.repo.ResourceForUser(userID, resourceID); err == nil && res != nil {
				res.PlaybackStatus = model.PlaybackStatusFailed
				res.PlaybackError = clipText(fmt.Sprintf("转码 panic：%v", r), 1000)
				_ = persistPlaybackResource(s.repo, res, "panic")
			}
		}
	}()
	status := model.PlaybackStatusFailed
	objectKey := ""
	var errText string
	objectName := transcode.PlaybackObjectKey(resourceID)
	dst := transcode.PlaybackPath(s.dataDir, objectName)
	// 副本已存在且为 H.264（上次转码完成但回写随进程崩溃丢失）：直接置 ready 不重转。
	if transcode.ProbeCodec(dst) == transcode.CodecH264 {
		status = model.PlaybackStatusReady
		objectKey = objectName
	} else if artifact, err := transcode.EnsurePlaybackCopy(context.Background(), transcode.TranscodeRequest{
		SourcePath:      src,
		DestinationPath: dst,
	}); err != nil {
		errText = clipText(err.Error(), 1000)
	} else {
		status = model.PlaybackStatusReady
		objectKey = artifact.ObjectKey
	}
	res, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil || res == nil {
		log.Printf("playback transcode persist skipped: resource=%s user=%s lookup_error=%v", resourceID, userID, err)
		return
	}
	res.PlaybackStatus = status
	res.PlaybackObjectKey = objectKey
	res.PlaybackError = errText
	_ = persistPlaybackResource(s.repo, res, "transcode_complete")
}

type resourcePersister interface {
	SaveResource(resource *model.Resource) error
}

func persistPlaybackResource(saver resourcePersister, resource *model.Resource, context string) error {
	var err error
	for attempt := 1; attempt <= playbackPersistAttempts; attempt++ {
		err = saver.SaveResource(resource)
		if err == nil {
			return nil
		}
	}
	log.Printf("playback transcode persist failed: resource=%s context=%s attempts=%d error=%v", resource.ID, context, playbackPersistAttempts, err)
	return err
}

func clipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// OpenResourcePlaybackRange 打开浏览器兼容播放副本（本地 ffmpeg 转码的 H.264）。
// 仅当资源为本地存储且副本 ready 时可用；否则返回 ErrPlaybackNotReady，调用方回退原件。
func (s *Service) OpenResourcePlaybackRange(userID string, resourceID string) (*assets.ResourceStream, error) {
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil {
		return nil, err
	}
	if resource == nil || !transcode.PlaybackReady(transcode.PlaybackState{
		Local:         resource.Provider == "local",
		ResourceReady: resource.Status == model.ResourceStatusReady,
		ArtifactReady: resource.PlaybackStatus == model.PlaybackStatusReady,
		ObjectKey:     resource.PlaybackObjectKey,
	}) {
		return nil, ErrPlaybackNotReady
	}
	body, err := os.Open(transcode.PlaybackPath(s.dataDir, resource.PlaybackObjectKey))
	if err != nil {
		return nil, err
	}
	playback := *resource
	playback.MimeType = "video/mp4"
	playback.ObjectKey = filepath.Join(playbackDirName, resource.PlaybackObjectKey)
	size := int64(0)
	if st, err := body.Stat(); err == nil {
		size = st.Size()
	}
	return &assets.ResourceStream{Resource: &playback, Body: body, StatusCode: http.StatusOK, ContentLength: size, AcceptRanges: "bytes"}, nil
}

// BackfillPlaybackTranscodes 在服务启动后扫描存量本地视频：未判定 codec 的补判定，
// H.265/MPEG-4 Part 2 触发转码、H.264 标记 none；再对旧规则遗留的 none 行做一次
// 有界重判（见 PlaybackNoneVideos）。幂等：maybeStartPlaybackTranscode 先置
// processing/none 再入库，重复扫描不会重复转码。
func (s *Service) BackfillPlaybackTranscodes() {
	// 上次进程可能崩溃在转码中途（状态卡 processing），先重置为待判定。
	_ = s.repo.ResetStuckPlaybackTranscodes()
	for {
		resources, err := s.repo.PlaybackPendingVideos(20)
		if err != nil || len(resources) == 0 {
			break
		}
		for i := range resources {
			s.maybeStartPlaybackTranscode(&resources[i])
		}
	}
	// 旧版本曾把 H.265/MPEG-4 Part 2 误判为浏览器可播并落 none；对存量 none 行
	// 做一次有界重判（H.264 保持 none，H.265/MPEG-4 Part 2 触发转码），使 codec
	// 判定规则的变更覆盖规则变更前已导入的文件。每次启动最多重判 20 条最旧行，
	// 天然收敛且不会重复转码（claim 原子地把 none → processing）。
	legacy, err := s.repo.PlaybackNoneVideos(20)
	if err == nil {
		for i := range legacy {
			s.maybeStartPlaybackTranscode(&legacy[i])
		}
	}
}

func (s *Service) MaybeStartPlaybackTranscode(resource *model.Resource) {
	s.maybeStartPlaybackTranscode(resource)
}
