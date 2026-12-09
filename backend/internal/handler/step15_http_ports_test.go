package handler

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	cpapp "yingce/backend/internal/creationplatform/application"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type testStep15HTTP struct {
	*service.Service
	available func() bool
}

func (h *testStep15HTTP) Ready() error {
	if h == nil || h.Service == nil {
		return kernel.NewAppError(503, "服务暂不可用")
	}
	if h.available != nil && !h.available() {
		return kernel.NewAppError(503, "领域服务未配置")
	}
	return nil
}
func (h *testStep15HTTP) CurrentUser(cookie string) (*model.User, error) {
	if e := h.Ready(); e != nil {
		return nil, e
	}
	return h.Service.CurrentUser(cookie)
}
func testStep15JSON(value any, err error) (json.RawMessage, error) {
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}
func testStep15Decode(raw json.RawMessage, value any, message string) error {
	if err := binding.JSON.BindBody(raw, value); err != nil {
		if message == "" {
			message = err.Error()
		}
		return kernel.WrapAppError(400, message, err)
	}
	return nil
}

func testStep15HTTPPorts(svc *service.Service) Step15Ports {
	h := &testStep15HTTP{Service: svc}
	appearance := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.AppearanceRuntime != nil }}
	creation := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.CreationApplication != nil }}
	drama := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.DramaApplication != nil }}
	project := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ProjectRuntime != nil && svc.ProjectLegacy != nil }}
	resources := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ResourceService != nil }}
	reads := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ResourceService != nil && svc.StorageApplication != nil }}
	settings := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.OSSSettings != nil }}
	response := &testStep15HTTP{Service: svc, available: func() bool { return svc != nil && svc.ResponseInterceptionService != nil }}
	return Step15Ports{
		Appearance:   AppearancePorts{Settings: appearance, Avatar: appearance, Live2D: appearance},
		Creation:     creation,
		Drama:        DramaHTTPPorts{Project: drama, Lifecycle: drama, Chapter: drama, Episode: drama, Segment: drama, Canvas: drama, Export: drama, Cast: drama, Voice: drama},
		ProjectUnits: project, ProjectWorkflow: project, LibTV: h, TapNow: h, RunningHub: h,
		UserResources: UserResourceHTTPPorts{Access: resources, Settings: settings, Read: reads, Import: resources, Delivery: resources, Files: resources},
		Response:      response,
	}
}

func (h *testStep15HTTP) UploadAgentAvatarBundleRaw(actor *model.User, file *multipart.FileHeader) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.UploadAgentAvatarBundle(actor, file))
}

func (h *testStep15HTTP) UploadLive2DRaw(actor *model.User, file *multipart.FileHeader) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.UploadLive2D(actor, file))
}

func (h *testStep15HTTP) ImportLibTVRaw(userID, canvasID, value string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ImportLibTV(userID, canvasID, value))
}

func (h *testStep15HTTP) ImportTapNowRaw(userID, canvasID, value string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ImportTapNow(userID, canvasID, value))
}

func (h *testStep15HTTP) FetchRunningHubAppInfoRaw(ctx context.Context, req service.RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.FetchRunningHubAppInfo(ctx, req))
}

func (h *testStep15HTTP) FetchRunningHubWorkflowInfoRaw(ctx context.Context, req service.RunningHubWorkflowFetchRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.FetchRunningHubWorkflowInfo(ctx, req))
}

func (h *testStep15HTTP) ListCreationRunsRaw(userID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.ListCreationRuns(userID))
}

func (h *testStep15HTTP) GetCreationRunRaw(userID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.GetCreationRun(userID, id))
}

func (h *testStep15HTTP) CreationCanvasSnapshotRaw(userID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.CreationCanvasSnapshot(userID, id))
}

func (h *testStep15HTTP) CreateCreationRunRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.CreateCreationRun(userID, req))
}

func (h *testStep15HTTP) PrepareCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.PrepareCreationSubmission(userID, id, req))
}

func (h *testStep15HTTP) ApproveCreationSubmissionsRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.ApproveCreationSubmissions(userID, id, req))
}

func (h *testStep15HTTP) RefreshCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.RefreshCreationSubmission(userID, id, req))
}

func (h *testStep15HTTP) ExecuteCreationSubmissionRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.ExecuteCreationSubmission(userID, id, req))
}

func (h *testStep15HTTP) CreateRunCanvasRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.CreateRunCanvas(userID, id, req))
}

func (h *testStep15HTTP) CommitCreationCanvasRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.CommitCreationCanvas(userID, id, req))
}

func (h *testStep15HTTP) ChangeCreationRunRaw(userID, id, action string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req cpapp.CreationRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.CreationApplication.ChangeCreationRun(userID, id, action, req))
}

func (h *testStep15HTTP) CreateProjectUnitRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateProjectUnitRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.CreateProjectUnit(userID, projectID, req))
}

func (h *testStep15HTTP) ProjectUnitSummariesRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.ProjectUnitSummaries(userID, projectID))
}

func (h *testStep15HTTP) GetProjectUnitRaw(userID, projectID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.GetProjectUnit(userID, projectID, id))
}

func (h *testStep15HTTP) ProjectUnitWorkspaceRaw(userID, projectID, id string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.ProjectUnitWorkspace(userID, projectID, id))
}

func (h *testStep15HTTP) ImportProjectUnitsRaw(userID, projectID string, raw json.RawMessage) ([]model.ProjectUnit, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ImportProjectUnitsRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return h.Service.ProjectRuntime.ImportProjectUnits(userID, projectID, req)
}

func (h *testStep15HTTP) ReorderProjectUnitsRaw(userID, projectID string, raw json.RawMessage) ([]string, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReorderProjectUnitsRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	if err := h.Service.ProjectRuntime.ReorderProjectUnits(userID, projectID, req); err != nil {
		return nil, err
	}
	return req.UnitIDs, nil
}

func (h *testStep15HTTP) UpdateProjectUnitRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateProjectUnitRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.UpdateProjectUnit(userID, projectID, id, req))
}

func (h *testStep15HTTP) LinkCanvasUnitRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.LinkCanvasUnitRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.LinkCanvasUnit(userID, projectID, req))
}

func (h *testStep15HTTP) ProjectCanvasesPageRaw(userID, projectID string, page, pageSize int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.ProjectCanvasesPage(userID, projectID, page, pageSize))
}

func (h *testStep15HTTP) CreateUnitWorkflowRaw(userID, projectID, unitID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.CreateUnitWorkflow(userID, projectID, unitID))
}

func (h *testStep15HTTP) UpdateWorkflowStepRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateWorkflowStepRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.UpdateWorkflowStep(userID, projectID, id, req))
}

func (h *testStep15HTTP) RegisterTaskOutputRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.RegisterTaskOutputRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.RegisterTaskOutput(userID, projectID, id, req))
}

func (h *testStep15HTTP) CreateProjectShotRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateProjectShotRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectLegacy.CreateProjectShot(userID, projectID, req))
}

func (h *testStep15HTTP) ReplaceProjectUnitShotsRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReplaceProjectUnitShotsRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectLegacy.ReplaceProjectUnitShots(userID, projectID, id, req))
}

func (h *testStep15HTTP) CreateShotRevisionRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, nil, err
	}
	var req service.ShotRevisionInput
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, nil, err
	}
	shot, revision, err := h.Service.ProjectLegacy.CreateShotRevision(userID, projectID, id, req)
	if err != nil {
		return nil, nil, err
	}
	a, err := json.Marshal(shot)
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(revision)
	return a, b, err
}

func (h *testStep15HTTP) LinkShotAssetRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.LinkShotAssetRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectLegacy.LinkShotAsset(userID, projectID, id, req))
}

func (h *testStep15HTTP) CreateProjectAssetCandidatesRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateAssetCandidatesRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectLegacy.CreateProjectAssetCandidates(userID, projectID, req))
}

func (h *testStep15HTTP) ProjectAssetCandidatesPageRaw(userID, projectID string, page, pageSize int, unitID, status, category, query string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.ProjectAssetCandidatesPage(userID, projectID, page, pageSize, unitID, status, category, query))
}

func (h *testStep15HTTP) ConfirmProjectAssetCandidateRaw(userID, projectID, id string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ConfirmProjectAssetCandidateRequest
	if err := testStep15Decode(raw, &req, ""); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.ProjectRuntime.ConfirmProjectAssetCandidate(userID, projectID, id, req))
}

func (h *testStep15HTTP) DeleteProjectShot(userID, projectID, id string) error {
	if err := h.Ready(); err != nil {
		return err
	}
	return h.Service.ProjectLegacy.DeleteProjectShot(userID, projectID, id)
}

func (h *testStep15HTTP) UnlinkShotAsset(userID, projectID, id, referenceID string) error {
	if err := h.Ready(); err != nil {
		return err
	}
	return h.Service.ProjectLegacy.UnlinkShotAsset(userID, projectID, id, referenceID)
}

func (h *testStep15HTTP) ListDramasRaw(userID string, req service.DramaListRequest) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.ListDramas(userID, req))
}

func (h *testStep15HTTP) DramaAssetSchemesRaw() (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaAssetSchemes(), nil)
}

func (h *testStep15HTTP) DramaModelCatalogRaw(userID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaModelCatalog(userID))
}

func (h *testStep15HTTP) EstimateDramaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaEstimateRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.EstimateDrama(userID, req))
}

func (h *testStep15HTTP) CreateDramaRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateDramaRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.CreateDrama(userID, req))
}

func (h *testStep15HTTP) DramaDraftRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaDraft(userID, projectID))
}

func (h *testStep15HTTP) SaveDramaDraftRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.CreateDramaRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.SaveDramaDraft(userID, projectID, req))
}

func (h *testStep15HTTP) DramaSummaryRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaSummary(userID, projectID))
}

func (h *testStep15HTTP) UpdateDramaSettingsRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaSettingsRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.UpdateDramaSettings(userID, projectID, req))
}

func (h *testStep15HTTP) SetDramaRunningRaw(userID string, projectID string, running bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.SetDramaRunning(userID, projectID, running))
}

func (h *testStep15HTTP) RetryFailedDramaRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.RetryFailedDrama(userID, projectID))
}

func (h *testStep15HTTP) DramaJobsRaw(userID string, projectID string, limit int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaJobs(userID, projectID, limit))
}

func (h *testStep15HTTP) ReleaseDramaMediaRaw(userID string, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ReleaseDramaMediaRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.ReleaseDramaMedia(userID, projectID, req))
}

func (h *testStep15HTTP) DramaJobDetailRaw(userID string, projectID string, jobID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaJobDetail(userID, projectID, jobID))
}

func (h *testStep15HTTP) RegenerateDramaCastsRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.RegenerateDramaCastsRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.RegenerateDramaCasts(userID, projectID, req))
}

func (h *testStep15HTTP) DramaChapterOutlineRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaChapterOutline(userID, projectID))
}

func (h *testStep15HTTP) ProduceDramaChaptersRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.ProduceDramaChaptersRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.ProduceDramaChapters(userID, projectID, req))
}

func (h *testStep15HTTP) DramaChapterRaw(userID string, projectID string, chapterID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaChapter(userID, projectID, chapterID))
}

func (h *testStep15HTTP) UpdateDramaChapterRaw(userID, projectID, chapterID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaChapterRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.UpdateDramaChapter(userID, projectID, chapterID, req))
}

func (h *testStep15HTTP) AddDramaEpisodeRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.AddDramaEpisodeRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.AddDramaEpisode(userID, projectID, req))
}

func (h *testStep15HTTP) DramaEpisodeDetailRaw(userID string, projectID string, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaEpisodeDetail(userID, projectID, episodeID))
}

func (h *testStep15HTTP) UpdateDramaEpisodeRaw(userID, projectID, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaEpisodeRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.UpdateDramaEpisode(userID, projectID, episodeID, req))
}

func (h *testStep15HTTP) ApproveDramaEpisodeRaw(userID, projectID, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.ApproveDramaEpisode(userID, projectID, episodeID))
}

func (h *testStep15HTTP) RescriptDramaEpisodeRaw(userID string, projectID string, episodeID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.RescriptDramaEpisode(userID, projectID, episodeID))
}

func (h *testStep15HTTP) GenerateDramaSegmentsRaw(userID, projectID, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.GenerateDramaSegmentsRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.GenerateDramaSegments(userID, projectID, episodeID, req))
}

func (h *testStep15HTTP) RequestDramaSegmentPromptsRaw(userID string, projectID string, episodeID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.GenerateDramaSegmentsRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.RequestDramaSegmentPrompts(userID, projectID, episodeID, req))
}

func (h *testStep15HTTP) ReprocessDramaSegmentVideoRaw(userID, projectID, episodeID string, index int) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.ReprocessDramaSegmentVideo(userID, projectID, episodeID, index))
}

func (h *testStep15HTTP) UpdateDramaSegmentRaw(userID string, projectID string, episodeID string, index int, raw json.RawMessage) error {
	if err := h.Ready(); err != nil {
		return err
	}
	var req service.UpdateDramaSegmentRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return err
	}
	return h.Service.DramaApplication.UpdateDramaSegment(userID, projectID, episodeID, index, req)
}

func (h *testStep15HTTP) AdoptDramaSegmentVideoRaw(userID, projectID, episodeID string, index int, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.AdoptDramaSegmentVideoRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.AdoptDramaSegmentVideo(userID, projectID, episodeID, index, req))
}

func (h *testStep15HTTP) DramaCanvasRaw(userID, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaCanvas(userID, projectID))
}

func (h *testStep15HTTP) DramaCanvasAssetsRaw(userID, projectID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCanvasAssetsRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaCanvasAssets(userID, projectID, req))
}

func (h *testStep15HTTP) DramaTakesRaw(userID, projectID, ownerID, kind string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaTakes(userID, projectID, ownerID, kind))
}

func (h *testStep15HTTP) UpdateDramaShotRaw(userID, projectID, shotID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaShotRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.UpdateDramaShot(userID, projectID, shotID, req))
}

func (h *testStep15HTTP) InsertDramaShotRaw(userID, projectID, shotID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.InsertDramaShotRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.InsertDramaShot(userID, projectID, shotID, req))
}

func (h *testStep15HTTP) DramaCastsRaw(userID string, projectID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaCasts(userID, projectID))
}

func (h *testStep15HTTP) UpdateDramaCastRaw(userID string, projectID string, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.UpdateDramaCastRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.UpdateDramaCast(userID, projectID, castID, req))
}

func (h *testStep15HTTP) SetDramaCastImageRaw(userID, projectID, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.SetDramaCastImageRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.SetDramaCastImage(userID, projectID, castID, req))
}

func (h *testStep15HTTP) AddDramaCastLookRaw(userID, projectID, castID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCastLookRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.AddDramaCastLook(userID, projectID, castID, req))
}

func (h *testStep15HTTP) UpdateDramaCastLookRaw(userID, projectID, lookID string, raw json.RawMessage) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.DramaCastLookRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.UpdateDramaCastLook(userID, projectID, lookID, req))
}

func (h *testStep15HTTP) DeleteDramaCastLookRaw(userID, projectID, lookID string, restyleSegments bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DeleteDramaCastLook(userID, projectID, lookID, restyleSegments))
}

func (h *testStep15HTTP) SetDramaCastVoiceRaw(userID, projectID, castID string, raw json.RawMessage, clear bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	var req service.SetDramaCastVoiceRequest
	if err := testStep15Decode(raw, &req, "请求格式错误"); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.SetDramaCastVoice(userID, projectID, castID, req, clear))
}

func (h *testStep15HTTP) DramaCastImpactRaw(userID string, projectID string, castID string) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.DramaCastImpact(userID, projectID, castID))
}

func (h *testStep15HTTP) RegenerateDramaCastRaw(userID string, projectID string, castID string, restyleSegments bool) (json.RawMessage, error) {
	if err := h.Ready(); err != nil {
		return nil, err
	}
	return testStep15JSON(h.Service.DramaApplication.RegenerateDramaCast(userID, projectID, castID, restyleSegments))
}

func TestStep15CreationMissingPortFailsClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var typedNil *testStep15HTTP
	for _, port := range []CreationHTTPPort{nil, typedNil, testStep15HTTPPorts(&service.Service{}).Creation} {
		router := gin.New()
		RegisterCreationRoutes(router.Group("/api"), port)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/creation-runs", strings.NewReader("{")))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("missing port status = %d: %s", rec.Code, rec.Body.String())
		}
	}
}

type step15UnauthenticatedCreation struct{ CreationHTTPPort }

func (step15UnauthenticatedCreation) CurrentUser(string) (*model.User, error) {
	return nil, kernel.Unauthorized("请先登录")
}
func TestStep15CreationAuthenticatesBeforeBinding(t *testing.T) {
	router := gin.New()
	RegisterCreationRoutes(router.Group("/api"), step15UnauthenticatedCreation{})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/creation-runs", strings.NewReader("{")))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestStep15RawBoundaryPreservesNumbersAndErrors(t *testing.T) {
	var req cpapp.CreationRequest
	raw := json.RawMessage(`{"state":{"id":9007199254740993},"request":{"input":{"maxOutputTokens":9007199254740993}}}`)
	if err := testStep15Decode(raw, &req, ""); err != nil {
		t.Fatal(err)
	}
	for _, value := range []json.RawMessage{req.State, req.Request.Input} {
		if !strings.Contains(string(value), "9007199254740993") {
			t.Fatalf("lost raw integer: %s", value)
		}
	}
	sentinel := errors.New("owner error")
	if _, err := testStep15JSON(nil, sentinel); err != sentinel {
		t.Fatalf("owner identity lost: %v", err)
	}
	var invalid cpapp.CreationRequest
	err := testStep15Decode(json.RawMessage(`{"revision":"bad"}`), &invalid, "")
	var decodeErr *json.UnmarshalTypeError
	if !errors.As(err, &decodeErr) {
		t.Fatalf("binding cause lost: %v", err)
	}
}
