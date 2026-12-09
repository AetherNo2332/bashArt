package main

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin/binding"
	"mime/multipart"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type step15HTTP struct {
	*service.Service
	available func() bool
}

func (h *step15HTTP) Ready() error {
	if h == nil || h.Service == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	if h.available != nil && !h.available() {
		return kernel.NewAppError(503, "领域服务未配置")
	}
	return nil
}
func (h *step15HTTP) CurrentUser(cookie string) (*model.User, error) {
	if e := h.Ready(); e != nil {
		return nil, e
	}
	return h.Service.CurrentUser(cookie)
}
func step15JSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func step15Decode(raw json.RawMessage, value any, message string) error {
	if err := binding.JSON.BindBody(raw, value); err != nil {
		if message == "" {
			message = err.Error()
		}
		return kernel.WrapAppError(400, message, err)
	}
	return nil
}

func newStep15HTTPPorts(svc *service.Service) handler.Step15Ports {
	h := &step15HTTP{Service: svc}
	appearance := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.AppearanceRuntime != nil }}
	creation := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.CreationApplication != nil }}
	drama := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.DramaApplication != nil }}
	project := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ProjectRuntime != nil && svc.ProjectLegacy != nil }}
	resources := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ResourceService != nil }}
	reads := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ResourceService != nil && svc.StorageApplication != nil }}
	settings := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.OSSSettings != nil }}
	response := &step15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ResponseInterceptionService != nil }}
	return handler.Step15Ports{
		Appearance:   handler.AppearancePorts{Settings: appearance, Avatar: appearance, Live2D: appearance},
		Creation:     creation,
		Drama:        handler.DramaHTTPPorts{Project: drama, Lifecycle: drama, Chapter: drama, Episode: drama, Segment: drama, Canvas: drama, Export: drama, Cast: drama, Voice: drama},
		ProjectUnits: project, ProjectWorkflow: project, LibTV: h, TapNow: h, RunningHub: h,
		UserResources: handler.UserResourceHTTPPorts{Access: resources, Settings: settings, Read: reads, Import: resources, Delivery: resources, Files: resources},
		Response:      response,
	}
}

func (h *step15HTTP) UploadAgentAvatarBundleRaw(actor *model.User, file *multipart.FileHeader) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.UploadAgentAvatarBundle(actor, file))
}

func (h *step15HTTP) UploadLive2DRaw(actor *model.User, file *multipart.FileHeader) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.UploadLive2D(actor, file))
}

func (h *step15HTTP) ImportLibTVRaw(userID, canvasID, value string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ImportLibTV(userID, canvasID, value))
}

func (h *step15HTTP) ImportTapNowRaw(userID, canvasID, value string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.ImportTapNow(userID, canvasID, value))
}

func (h *step15HTTP) FetchRunningHubAppInfoRaw(ctx context.Context, req service.RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.FetchRunningHubAppInfo(ctx, req))
}

func (h *step15HTTP) FetchRunningHubWorkflowInfoRaw(ctx context.Context, req service.RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return step15JSON(h.Service.FetchRunningHubWorkflowInfo(ctx, req))
}

var (
	_ handler.AppearanceSettingHTTPPort = (*step15HTTP)(nil)
	_ handler.AvatarBundleHTTPPort      = (*step15HTTP)(nil)
	_ handler.Live2DHTTPPort            = (*step15HTTP)(nil)
	_ handler.CreationHTTPPort          = (*step15HTTP)(nil)
	_ handler.ProjectUnitHTTPPort       = (*step15HTTP)(nil)
	_ handler.ProjectWorkflowHTTPPort   = (*step15HTTP)(nil)
	_ handler.DramaProjectHTTPPort      = (*step15HTTP)(nil)
	_ handler.DramaLifecycleHTTPPort    = (*step15HTTP)(nil)
	_ handler.DramaChapterHTTPPort      = (*step15HTTP)(nil)
	_ handler.DramaEpisodeHTTPPort      = (*step15HTTP)(nil)
	_ handler.DramaSegmentHTTPPort      = (*step15HTTP)(nil)
	_ handler.DramaCanvasHTTPPort       = (*step15HTTP)(nil)
	_ handler.DramaExportHTTPPort       = (*step15HTTP)(nil)
	_ handler.DramaCastHTTPPort         = (*step15HTTP)(nil)
	_ handler.DramaVoiceHTTPPort        = (*step15HTTP)(nil)
	_ handler.LibTVHTTPPort             = (*step15HTTP)(nil)
	_ handler.TapNowHTTPPort            = (*step15HTTP)(nil)
	_ handler.RunningHubHTTPPort        = (*step15HTTP)(nil)
)
