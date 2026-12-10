package transcode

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
)

const playbackPersistAttempts = 3

type ResourcePersister interface{ SaveResource(*model.Resource) error }

func (s *PlaybackService) maybeStartPlaybackTranscode(resource *model.Resource) {
	if !s.available() {
		return
	}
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
	if NeedsPlaybackTranscode(ProbeCodec(src)) {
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

func markPlaybackNone(s *PlaybackService, resource *model.Resource) {
	if resource.PlaybackStatus == model.PlaybackStatusNone {
		return
	}
	previous := resource.PlaybackStatus
	resource.PlaybackStatus = model.PlaybackStatusNone
	if err := PersistPlaybackResource(s.repo, resource, "mark_none"); err != nil {
		resource.PlaybackStatus = previous
	}
}

func (s *PlaybackService) runPlaybackTranscode(userID string, resourceID string, src string) {
	// 转码 goroutine 意外 panic 时把状态落 failed，避免 processing 卡死到下次重启。
	defer func() {
		if r := recover(); r != nil {
			if res, err := s.repo.ResourceForUser(userID, resourceID); err == nil && res != nil {
				res.PlaybackStatus = model.PlaybackStatusFailed
				res.PlaybackError = ClipText(fmt.Sprintf("转码 panic：%v", r), 1000)
				_ = PersistPlaybackResource(s.repo, res, "panic")
			}
		}
	}()
	status := model.PlaybackStatusFailed
	objectKey := ""
	var errText string
	objectName := PlaybackObjectKey(resourceID)
	dst := PlaybackPath(s.dataDir, objectName)
	// 副本已存在且为 H.264（上次转码完成但回写随进程崩溃丢失）：直接置 ready 不重转。
	if ProbeCodec(dst) == CodecH264 {
		status = model.PlaybackStatusReady
		objectKey = objectName
	} else if artifact, err := EnsurePlaybackCopy(context.Background(), TranscodeRequest{
		SourcePath:      src,
		DestinationPath: dst,
	}); err != nil {
		errText = ClipText(err.Error(), 1000)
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
	_ = PersistPlaybackResource(s.repo, res, "transcode_complete")
}

func PersistPlaybackResource(saver ResourcePersister, resource *model.Resource, context string) error {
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

func ClipText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

func (s *PlaybackService) OpenResourcePlaybackRange(userID string, resourceID string) (*assets.ResourceStream, error) {
	if !s.available() {
		return nil, ErrPlaybackRuntimeUnavailable
	}
	resource, err := s.repo.ResourceForUser(userID, resourceID)
	if err != nil {
		return nil, err
	}
	if resource == nil || !PlaybackReady(PlaybackState{
		Local:         resource.Provider == "local",
		ResourceReady: resource.Status == model.ResourceStatusReady,
		ArtifactReady: resource.PlaybackStatus == model.PlaybackStatusReady,
		ObjectKey:     resource.PlaybackObjectKey,
	}) {
		return nil, ErrPlaybackNotReady
	}
	body, err := os.Open(PlaybackPath(s.dataDir, resource.PlaybackObjectKey))
	if err != nil {
		return nil, err
	}
	playback := *resource
	playback.MimeType = "video/mp4"
	playback.ObjectKey = filepath.Join(PlaybackDirName, resource.PlaybackObjectKey)
	size := int64(0)
	if st, err := body.Stat(); err == nil {
		size = st.Size()
	}
	return &assets.ResourceStream{Resource: &playback, Body: body, StatusCode: http.StatusOK, ContentLength: size, AcceptRanges: "bytes"}, nil
}

func (s *PlaybackService) BackfillPlaybackTranscodes() {
	if !s.available() {
		return
	}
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

func (s *PlaybackService) MaybeStartPlaybackTranscode(resource *model.Resource) {
	s.maybeStartPlaybackTranscode(resource)
}
