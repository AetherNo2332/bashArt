package main

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin/binding"
	"mime/multipart"
	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/handler"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type contentHTTP struct {
	*bootstrap.Host
	available func() bool
}

func (h *contentHTTP) Ready() error {
	if h == nil || h.Host == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	if h.available != nil && !h.available() {
		return kernel.NewAppError(503, "领域服务未配置")
	}
	return nil
}
func (h *contentHTTP) CurrentUser(cookie string) (*model.User, error) {
	if e := h.Ready(); e != nil {
		return nil, e
	}
	return h.Host.CurrentUser(cookie)
}
func contentHTTPJSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func decodeContentHTTPJSON(raw json.RawMessage, value any, message string) error {
	if err := binding.JSON.BindBody(raw, value); err != nil {
		if message == "" {
			message = err.Error()
		}
		return kernel.WrapAppError(400, message, err)
	}
	return nil
}

func newContentHTTPPorts(svc *bootstrap.Host) handler.Step15Ports {
	h := &contentHTTP{Host: svc}
	appearance := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.AppearanceRuntime != nil }}
	creation := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.CreationApplication != nil }}
	drama := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.DramaApplication != nil }}
	project := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.ProjectRuntime != nil && svc.ProjectLegacy != nil }}
	resources := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.ResourceService != nil }}
	reads := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.ResourceService != nil && svc.StorageApplication != nil }}
	settings := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.OSSSettings != nil }}
	response := &contentHTTP{Host: svc, available: func() bool { return svc != nil && svc.ResponseInterceptionService != nil }}
	return handler.Step15Ports{
		Appearance:   handler.AppearancePorts{Settings: appearance, Avatar: appearance, Live2D: appearance},
		Creation:     creation,
		Drama:        handler.DramaHTTPPorts{Project: drama, Lifecycle: drama, Chapter: drama, Episode: drama, Segment: drama, Canvas: drama, Export: drama, Cast: drama, Voice: drama},
		ProjectUnits: project, ProjectWorkflow: project, LibTV: h, TapNow: h, RunningHub: h,
		UserResources: handler.UserResourceHTTPPorts{Access: resources, Settings: settings, Read: reads, Import: resources, Delivery: resources, Files: resources},
		Response:      response,
	}
}

func (h *contentHTTP) UploadAgentAvatarBundleRaw(actor *model.User, file *multipart.FileHeader) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.UploadAgentAvatarBundle(actor, file))
}

func (h *contentHTTP) UploadLive2DRaw(actor *model.User, file *multipart.FileHeader) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.UploadLive2D(actor, file))
}

func (h *contentHTTP) ImportLibTVRaw(userID, canvasID, value string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ImportLibTV(userID, canvasID, value))
}

func (h *contentHTTP) ImportTapNowRaw(userID, canvasID, value string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.ImportTapNow(userID, canvasID, value))
}

func (h *contentHTTP) FetchRunningHubAppInfoRaw(ctx context.Context, req service.RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.FetchRunningHubAppInfo(ctx, req))
}

func (h *contentHTTP) FetchRunningHubWorkflowInfoRaw(ctx context.Context, req service.RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return contentHTTPJSON(h.Host.FetchRunningHubWorkflowInfo(ctx, req))
}

var (
	_ handler.AppearanceSettingHTTPPort = (*contentHTTP)(nil)
	_ handler.AvatarBundleHTTPPort      = (*contentHTTP)(nil)
	_ handler.Live2DHTTPPort            = (*contentHTTP)(nil)
	_ handler.CreationHTTPPort          = (*contentHTTP)(nil)
	_ handler.ProjectUnitHTTPPort       = (*contentHTTP)(nil)
	_ handler.ProjectWorkflowHTTPPort   = (*contentHTTP)(nil)
	_ handler.DramaProjectHTTPPort      = (*contentHTTP)(nil)
	_ handler.DramaLifecycleHTTPPort    = (*contentHTTP)(nil)
	_ handler.DramaChapterHTTPPort      = (*contentHTTP)(nil)
	_ handler.DramaEpisodeHTTPPort      = (*contentHTTP)(nil)
	_ handler.DramaSegmentHTTPPort      = (*contentHTTP)(nil)
	_ handler.DramaCanvasHTTPPort       = (*contentHTTP)(nil)
	_ handler.DramaExportHTTPPort       = (*contentHTTP)(nil)
	_ handler.DramaCastHTTPPort         = (*contentHTTP)(nil)
	_ handler.DramaVoiceHTTPPort        = (*contentHTTP)(nil)
	_ handler.LibTVHTTPPort             = (*contentHTTP)(nil)
	_ handler.TapNowHTTPPort            = (*contentHTTP)(nil)
	_ handler.RunningHubHTTPPort        = (*contentHTTP)(nil)
)
