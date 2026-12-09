package handler

import (
	"context"
	"encoding/json"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
	diagnosticpersist "yingce/backend/internal/observability/persistence"
	"yingce/backend/internal/production"
	"yingce/backend/internal/repository"
	"yingce/backend/internal/service"
	"yingce/backend/internal/shortplay"
	shortplaypersist "yingce/backend/internal/shortplay/persistence"
	taskapp "yingce/backend/internal/task/application"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

var _ ShortplayPort = (*shortplay.Service)(nil)
var _ DiagnosticPort = (*observability.DiagnosticService)(nil)

type supportTestTaskHost struct{ *service.Service }

var _ shortplayadapter.AdmissionHost = supportTestTaskHost{}

// Use the installed transaction adapter: only it can unwrap the task store's
// concrete transaction port into the repository used by shortplay's effect.
func (h supportTestTaskHost) CreateTaskWithCommit(user string, raw json.RawMessage, effect shortplayadapter.TaskCreatedEffect) (*model.Task, error) {
	if h.Service == nil || h.TaskApplication == nil || h.TaskHookAdapter == nil || effect == nil {
		return nil, taskapp.ErrUnavailable
	}
	var intent taskapp.TaskIntent
	if err := json.Unmarshal(raw, &intent); err != nil {
		return nil, err
	}
	applied := false
	afterCreate := h.TaskHookAdapter(func(tx *repository.Repository, task *model.Task) error {
		if tx == nil || task == nil {
			return taskapp.ErrUnavailable
		}
		if err := effect(tx, task); err != nil {
			return err
		}
		applied = true
		return nil
	})
	if afterCreate == nil {
		return nil, taskapp.ErrUnavailable
	}
	task, err := h.TaskApplication.CreateTask(user, intent, taskapp.SubmissionAuthority{AfterTaskCreate: afterCreate})
	if err != nil {
		return nil, err
	}
	if !applied || task == nil {
		return nil, taskapp.ErrUnavailable
	}
	return task, nil
}

type supportTestBrand struct{ host *service.Service }

func (b supportTestBrand) DiagnosticBrand() (observability.DiagnosticBrand, error) {
	name, slug := b.host.DiagnosticBrandIdentity()
	return observability.DiagnosticBrand{Name: name, Slug: slug}, nil
}

type supportTestRuntime struct {
	host   *service.Service
	canvas shortplay.CanvasCommitter
}

func (r supportTestRuntime) Canvas() shortplay.CanvasCommitter { return r.canvas }
func (r supportTestRuntime) ModelOptions(u, c string) ([]shortplay.ModelOption, error) {
	return r.host.ShortplayModelOptions(u, c)
}
func (r supportTestRuntime) RequireModel(u, c string, m shortplay.ModelChoice) error {
	return r.host.RequireShortplayModel(u, c, m)
}
func (r supportTestRuntime) ImageRequest(m shortplay.ModelChoice, a, b string) shortplay.ImageRequest {
	return r.host.ShortplayImageRequest(m, a, b)
}
func (r supportTestRuntime) WritingSkill(u string, ref *shortplay.SkillRef) (*production.WritingSkill, error) {
	return r.host.ShortplayWritingSkill(u, ref)
}
func (r supportTestRuntime) SubmitTaskForJob(job *model.ShortplayJob, u string, req shortplay.TaskRequest, payload string) (*model.Task, error) {
	return (shortplay.Submission{Tasks: r}).SubmitTaskForJob(job, u, req, payload)
}
func (r supportTestRuntime) Submit(userID, shortplayID string, req shortplay.TaskRequest, effect shortplay.TaskCreatedEffect) (*model.Task, error) {
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return (shortplayadapter.Admission{Host: supportTestTaskHost{Service: r.host}}).Submit(userID, shortplayID, raw, func(tx shortplayadapter.CreationTxPort, row *model.Task) error {
		return effect(tx, row)
	})
}
func (r supportTestRuntime) RunWorker(fn func(context.Context)) { r.host.WorkerRuntime().GoLoop(fn) }
func (r supportTestRuntime) IsDraining() bool                   { return r.host.WorkerRuntime().IsDraining() }

func injectSupportTestDomains(t *testing.T, repo *repository.Repository, host *service.Service) {
	t.Helper()
	if repo == nil {
		return
	}
	if host.ShortplayService == nil {
		cmds, _, err := host.CanvasCommandServicesStrict()
		if err != nil {
			t.Fatal(err)
		}
		runtime := supportTestRuntime{host: host, canvas: shortplaypersist.Canvas{Commands: cmds, Repository: repo}}
		domain, err := shortplay.NewService(shortplay.ServiceOptions{Store: shortplaypersist.Store{Repository: repo}, Runtime: runtime})
		if err != nil {
			t.Fatal(err)
		}
		host.ShortplayService = domain
	}
	if host.DiagnosticService == nil {
		domain, err := observability.NewDiagnosticService(observability.DiagnosticOptions{Store: diagnosticpersist.Store{Repository: repo}, Brand: supportTestBrand{host}})
		if err != nil {
			t.Fatal(err)
		}
		host.DiagnosticService = domain
	}
}

func TestSupportRoutesMissingDomainsFailClosed(t *testing.T) {
	users := &agentCurrentUserStub{user: &model.User{ID: "owner", Status: model.UserStatusActive}}
	for _, typedNil := range []bool{false, true} {
		router := gin.New()
		var plays ShortplayPort
		var diagnostics DiagnosticPort
		if typedNil {
			plays = (*shortplay.Service)(nil)
			diagnostics = (*observability.DiagnosticService)(nil)
		}
		registerShortplayRoutes(router.Group("/api"), users, plays)
		RegisterDiagnosticsRoutes(router.Group("/api"), users, diagnostics)
		for _, route := range []struct{ method, path string }{
			{http.MethodGet, "/api/shortplays"},
			{http.MethodPost, "/api/diagnostics/preview"},
			{http.MethodPost, "/api/diagnostics/export"},
		} {
			request := httptest.NewRequest(route.method, route.path, strings.NewReader(`{}`))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != http.StatusInternalServerError {
				t.Fatalf("typedNil=%v %s = %d %s", typedNil, route.path, response.Code, response.Body.String())
			}
			if response.Header().Get("Content-Disposition") != "" || response.Header().Get("X-Diagnostic-Bundle-ID") != "" {
				t.Fatal("failed export sent success headers")
			}
		}
	}
}
