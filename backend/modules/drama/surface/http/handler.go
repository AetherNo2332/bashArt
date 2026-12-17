// Package http projects the Drama module onto its REST surface. It carries no
// business rule: authentication comes from the trusted Principal resolver and
// every invariant stays in the module and its invariant subpackages.
package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"bashart/backend/modules/drama/api"
)

const maxBody = 1 << 20

type service interface {
	CreateWork(ctx context.Context, caller api.Caller, req api.CreateWorkRequest) (api.Work, error)
	GetWork(ctx context.Context, caller api.Caller, workID string) (api.WorkDetail, error)
	ListWorks(ctx context.Context, caller api.Caller) ([]api.Work, error)
	UpdateSettings(ctx context.Context, caller api.Caller, req api.UpdateSettingsRequest) (api.Work, error)
	BindProject(ctx context.Context, caller api.Caller, workID, projectID string) (api.Work, error)
	ImportChapters(ctx context.Context, caller api.Caller, req api.ImportChaptersRequest) (api.ImportResult, error)
	AutoSplitEpisodes(ctx context.Context, caller api.Caller, req api.AutoSplitRequest) ([]api.Episode, error)
	CreateEpisodes(ctx context.Context, caller api.Caller, req api.CreateEpisodesRequest) ([]api.Episode, error)
	ListEpisodes(ctx context.Context, caller api.Caller, workID string) ([]api.Episode, error)
	SaveScript(ctx context.Context, caller api.Caller, req api.SaveScriptRequest) (api.Version, error)
	SaveParagraphs(ctx context.Context, caller api.Caller, req api.SaveParagraphsRequest) ([]api.Paragraph, error)
	SaveParagraphScript(ctx context.Context, caller api.Caller, req api.SaveParagraphScriptRequest) (api.Version, error)
	SaveStoryboard(ctx context.Context, caller api.Caller, req api.SaveStoryboardRequest) (api.Version, error)
	SavePrompt(ctx context.Context, caller api.Caller, req api.SavePromptRequest) (api.Version, error)
	BindReferences(ctx context.Context, caller api.Caller, req api.BindReferencesRequest) ([]api.ReferenceBinding, error)
	RecordCut(ctx context.Context, caller api.Caller, req api.RecordCutRequest) (api.Cut, error)
	ComposeEpisode(ctx context.Context, caller api.Caller, workID, episodeID string) (api.Cut, error)
	AdvanceEpisode(ctx context.Context, caller api.Caller, req api.AdvanceEpisodeRequest) (api.Episode, error)
	ConfirmEpisode(ctx context.Context, caller api.Caller, req api.ConfirmRequest) (api.Confirmation, api.Episode, error)
	StartWork(ctx context.Context, caller api.Caller, workID string) (api.Work, error)
	PauseWork(ctx context.Context, caller api.Caller, workID string) (api.Work, error)
	ResumeWork(ctx context.Context, caller api.Caller, workID string) (api.Work, error)
	RestartEpisode(ctx context.Context, caller api.Caller, workID, episodeID string) (api.Episode, error)
	EpisodeContext(ctx context.Context, caller api.Caller, workID, episodeID string) (api.EpisodeContext, error)
	EnqueueJob(ctx context.Context, caller api.Caller, req api.EnqueueJobRequest) (api.Job, error)
	Dispatch(ctx context.Context, caller api.Caller, workID string) (api.DispatchResult, error)
	ApplyJobResult(ctx context.Context, caller api.Caller, req api.JobResultRequest) (api.JobResultOutcome, error)
	RetryShot(ctx context.Context, caller api.Caller, workID, shotID string) (api.Job, error)
	RetryJob(ctx context.Context, caller api.Caller, workID, jobID string) (api.Job, error)
	ReconcileWork(ctx context.Context, caller api.Caller, workID string) ([]api.JobResultOutcome, error)
	AdvanceWork(ctx context.Context, caller api.Caller, workID string) (api.WorkAdvance, error)
	StartExport(ctx context.Context, caller api.Caller, manifest api.PackageManifest) (api.Package, error)
	GetPackage(ctx context.Context, caller api.Caller, packageID string) (api.Package, error)
	ListPackages(ctx context.Context, caller api.Caller, workID string) ([]api.Package, error)
	PackageArtifacts(ctx context.Context, caller api.Caller, packageID string) ([]api.ExportArtifact, error)
	ImportWork(ctx context.Context, caller api.Caller, manifest api.PackageManifest) (api.Package, api.Work, error)
}

// Deps is the surface's complete dependency statement.
type Deps struct {
	Service   service
	Principal func(r *http.Request) (api.Caller, error)
}

// Handler serves /api/drama routes.
type Handler struct {
	service   service
	principal func(r *http.Request) (api.Caller, error)
	mux       *http.ServeMux
}

// New validates the surface dependencies and builds the route table.
func New(deps Deps) (*Handler, error) {
	if deps.Service == nil || deps.Principal == nil {
		return nil, errors.New("drama/http: Service and Principal are required")
	}
	h := &Handler{service: deps.Service, principal: deps.Principal, mux: http.NewServeMux()}
	h.routes()
	return h, nil
}

// ServeHTTP routes one /api/drama request.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Handler) routes() {
	m := h.mux
	m.HandleFunc("GET /api/drama/works", h.listWorks)
	m.HandleFunc("POST /api/drama/works", h.createWork)
	m.HandleFunc("GET /api/drama/works/{workID}", h.getWork)
	m.HandleFunc("PUT /api/drama/works/{workID}/settings", h.updateSettings)
	m.HandleFunc("POST /api/drama/works/{workID}/bind-project", h.bindProject)
	m.HandleFunc("POST /api/drama/works/{workID}/chapters/import", h.importChapters)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/auto-split", h.autoSplit)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes", h.createEpisodes)
	m.HandleFunc("GET /api/drama/works/{workID}/episodes", h.listEpisodes)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/script", h.saveScript)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/paragraphs", h.saveParagraphs)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/paragraph-scripts", h.saveParagraphScript)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/storyboard", h.saveStoryboard)
	m.HandleFunc("POST /api/drama/works/{workID}/shots/{shotID}/prompt", h.savePrompt)
	m.HandleFunc("POST /api/drama/works/{workID}/shots/{shotID}/references", h.bindReferences)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/cuts", h.recordCut)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/compose", h.composeEpisode)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/advance", h.advanceEpisode)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/confirm", h.confirmEpisode)
	m.HandleFunc("POST /api/drama/works/{workID}/episodes/{episodeID}/restart", h.restartEpisode)
	m.HandleFunc("GET /api/drama/works/{workID}/episodes/{episodeID}/context", h.episodeContext)
	m.HandleFunc("POST /api/drama/works/{workID}/start", h.startWork)
	m.HandleFunc("POST /api/drama/works/{workID}/pause", h.pauseWork)
	// "stop" is the same durable admission stop as pause: no new dispatch while stopped.
	m.HandleFunc("POST /api/drama/works/{workID}/stop", h.pauseWork)
	m.HandleFunc("POST /api/drama/works/{workID}/resume", h.resumeWork)
	m.HandleFunc("POST /api/drama/works/{workID}/jobs", h.enqueueJob)
	m.HandleFunc("POST /api/drama/works/{workID}/dispatch", h.dispatch)
	m.HandleFunc("POST /api/drama/works/{workID}/reconcile", h.reconcile)
	m.HandleFunc("POST /api/drama/works/{workID}/advance", h.advanceWork)
	m.HandleFunc("POST /api/drama/works/{workID}/jobs/{jobID}/result", h.applyJobResult)
	m.HandleFunc("POST /api/drama/works/{workID}/jobs/{jobID}/retry", h.retryJob)
	m.HandleFunc("POST /api/drama/works/{workID}/shots/{shotID}/retry", h.retryShot)
	m.HandleFunc("POST /api/drama/works/{workID}/exports", h.startExport)
	m.HandleFunc("GET /api/drama/works/{workID}/packages", h.listPackages)
	m.HandleFunc("GET /api/drama/packages/{packageID}", h.getPackage)
	m.HandleFunc("GET /api/drama/packages/{packageID}/artifacts", h.packageArtifacts)
	m.HandleFunc("POST /api/drama/imports", h.importWork)
}

func (h *Handler) caller(w http.ResponseWriter, r *http.Request) (api.Caller, bool) {
	c, err := h.principal(r)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "drama.unauthenticated", err.Error())
		return api.Caller{}, false
	}
	return c, true
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "drama.invalid", "request body is required")
		return false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "drama.invalid", "cannot read request body")
		return false
	}
	if len(body) > maxBody {
		writeError(w, http.StatusRequestEntityTooLarge, "drama.too_large", "request body is too large")
		return false
	}
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "drama.invalid", "invalid request body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": message}})
}

func writeClassified(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "drama.internal"
	switch {
	case errors.Is(err, api.ErrInvalid), errors.Is(err, api.ErrInvalidTransition), errors.Is(err, api.ErrPromptTooShort),
		errors.Is(err, api.ErrPromptTooLong), errors.Is(err, api.ErrCondenseRequired), errors.Is(err, api.ErrLimitExceeded):
		status, code = http.StatusBadRequest, "drama.invalid"
	case errors.Is(err, api.ErrDenied):
		status, code = http.StatusForbidden, "drama.denied"
	case errors.Is(err, api.ErrFeatureDisabled):
		status, code = http.StatusForbidden, "drama.feature_disabled"
	case errors.Is(err, api.ErrNotFound):
		status, code = http.StatusNotFound, "drama.not_found"
	case errors.Is(err, api.ErrConflict), errors.Is(err, api.ErrCrossWork), errors.Is(err, api.ErrShotInFlight),
		errors.Is(err, api.ErrConfirmationRequired), errors.Is(err, api.ErrConfirmationStale),
		errors.Is(err, api.ErrEpisodesLocked), errors.Is(err, api.ErrImportConflict):
		status, code = http.StatusConflict, "drama.conflict"
	case errors.Is(err, api.ErrInsufficientBalance):
		status, code = http.StatusPaymentRequired, "drama.insufficient_balance"
	case errors.Is(err, api.ErrDeferred):
		status, code = http.StatusAccepted, "drama.deferred"
	case errors.Is(err, api.ErrUnavailable):
		status, code = http.StatusServiceUnavailable, "drama.unavailable"
	}
	writeError(w, status, code, err.Error())
}

func respond(w http.ResponseWriter, status int, value any, err error) {
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, status, value)
}

// ---- works ----

func (h *Handler) listWorks(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.ListWorks(r.Context(), caller)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) createWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.CreateWorkRequest
	if !decodeBody(w, r, &req) {
		return
	}
	out, err := h.service.CreateWork(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) getWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.GetWork(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) updateSettings(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.UpdateSettingsRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID = r.PathValue("workID")
	out, err := h.service.UpdateSettings(r.Context(), caller, req)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) bindProject(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
	}
	if !decodeBody(w, r, &req) {
		return
	}
	out, err := h.service.BindProject(r.Context(), caller, r.PathValue("workID"), req.ProjectID)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) importChapters(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.ImportChaptersRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID = r.PathValue("workID")
	out, err := h.service.ImportChapters(r.Context(), caller, req)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) autoSplit(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.AutoSplitRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID = r.PathValue("workID")
	out, err := h.service.AutoSplitEpisodes(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) createEpisodes(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.CreateEpisodesRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID = r.PathValue("workID")
	out, err := h.service.CreateEpisodes(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) listEpisodes(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.ListEpisodes(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) saveScript(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.SaveScriptRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	out, err := h.service.SaveScript(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) saveParagraphs(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.SaveParagraphsRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	out, err := h.service.SaveParagraphs(r.Context(), caller, req)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) saveParagraphScript(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.SaveParagraphScriptRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	out, err := h.service.SaveParagraphScript(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) saveStoryboard(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.SaveStoryboardRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	out, err := h.service.SaveStoryboard(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) savePrompt(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.SavePromptRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.ShotID = r.PathValue("workID"), r.PathValue("shotID")
	out, err := h.service.SavePrompt(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) bindReferences(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.BindReferencesRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.ShotID = r.PathValue("workID"), r.PathValue("shotID")
	out, err := h.service.BindReferences(r.Context(), caller, req)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) recordCut(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.RecordCutRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	out, err := h.service.RecordCut(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) composeEpisode(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.ComposeEpisode(r.Context(), caller, r.PathValue("workID"), r.PathValue("episodeID"))
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) advanceEpisode(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.AdvanceEpisodeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	out, err := h.service.AdvanceEpisode(r.Context(), caller, req)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) confirmEpisode(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.ConfirmRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.EpisodeID = r.PathValue("workID"), r.PathValue("episodeID")
	conf, ep, err := h.service.ConfirmEpisode(r.Context(), caller, req)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"confirmation": conf, "episode": ep})
}

func (h *Handler) restartEpisode(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.RestartEpisode(r.Context(), caller, r.PathValue("workID"), r.PathValue("episodeID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) episodeContext(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.EpisodeContext(r.Context(), caller, r.PathValue("workID"), r.PathValue("episodeID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) startWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.StartWork(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) pauseWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.PauseWork(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) resumeWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.ResumeWork(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) enqueueJob(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.EnqueueJobRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID = r.PathValue("workID")
	out, err := h.service.EnqueueJob(r.Context(), caller, req)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) dispatch(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.Dispatch(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) reconcile(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.ReconcileWork(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) advanceWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.AdvanceWork(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) applyJobResult(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var req api.JobResultRequest
	if !decodeBody(w, r, &req) {
		return
	}
	req.WorkID, req.JobID = r.PathValue("workID"), r.PathValue("jobID")
	out, err := h.service.ApplyJobResult(r.Context(), caller, req)
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) retryShot(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.RetryShot(r.Context(), caller, r.PathValue("workID"), r.PathValue("shotID"))
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) retryJob(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.RetryJob(r.Context(), caller, r.PathValue("workID"), r.PathValue("jobID"))
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) startExport(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var manifest api.PackageManifest
	if !decodeBody(w, r, &manifest) {
		return
	}
	manifest.WorkID = r.PathValue("workID")
	out, err := h.service.StartExport(r.Context(), caller, manifest)
	respond(w, http.StatusCreated, out, err)
}

func (h *Handler) listPackages(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.ListPackages(r.Context(), caller, r.PathValue("workID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) getPackage(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.GetPackage(r.Context(), caller, r.PathValue("packageID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) packageArtifacts(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	out, err := h.service.PackageArtifacts(r.Context(), caller, r.PathValue("packageID"))
	respond(w, http.StatusOK, out, err)
}

func (h *Handler) importWork(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.caller(w, r)
	if !ok {
		return
	}
	var manifest api.PackageManifest
	if !decodeBody(w, r, &manifest) {
		return
	}
	pkg, work, err := h.service.ImportWork(r.Context(), caller, manifest)
	if err != nil {
		writeClassified(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"package": pkg, "work": work})
}
