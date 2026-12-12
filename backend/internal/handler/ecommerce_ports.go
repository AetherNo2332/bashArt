package handler

import (
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

// Each consumer receives only its identity and operation contracts. Legacy
// dynamic results are serialized by the composition boundary, not aliased maps.
type EcommerceSkillInstallPort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	InstallEcommerceSkillUpload(*model.User, *multipart.FileHeader) error
	InstallEcommerceSkillGitHub(context.Context, *model.User, string, string) error
	RenameEcommerceSkill(*model.User, string, string) error
}
type EcommerceCatalogPort interface {
	CurrentUserReader
	EcommerceDownloadResources(string, []string) ([]model.Resource, error)
	WriteEcommerceDownload(context.Context, string, []model.Resource, io.Writer) error
	EcommerceIndustryCategoriesRaw(*model.User, string, string, int, int) (json.RawMessage, error)
	EcommerceManagedSkillsRaw(*model.User) (json.RawMessage, error)
}
type EcommercePlanningPort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	SetEcommerceManagedSkillEnabled(*model.User, string, bool) error
	CreateEcommercePlanningTaskRaw(string, string, json.RawMessage, string, string) (*model.Task, error)
}
type EcommerceOrchestrationPort interface {
	CurrentUserReader
	EcommerceAgentSettingRaw() (json.RawMessage, error)
	EcommerceOrchestrationSetting(*model.User) (ecommerceagent.OrchestrationSetting, error)
}
type EcommerceCreativePort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	UpdateEcommerceOrchestrationSetting(*model.User, ecommerceagent.OrchestrationSetting) (ecommerceagent.OrchestrationSetting, error)
	RecommendEcommerceCreativeDirectionsRaw(context.Context, string, ecommerceagent.DirectionsRequest) (json.RawMessage, error)
}
type EcommerceKnowledgePort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	SelectEcommerceCreativeStyleRaw(context.Context, string, string, ecommerceagent.EcommerceStyleChoice) (json.RawMessage, error)
	EcommerceKnowledgeStatsRaw() (json.RawMessage, error)
	SyncEcommerceKnowledgeRaw(context.Context, *model.User) (json.RawMessage, error)
	SetEcommerceKnowledgeSourceEnabled(*model.User, string, bool) error
	EcommerceKnowledgeEntryPageRaw(*model.User, string, string, int, int) (json.RawMessage, error)
}
type EcommerceReviewPort interface {
	CurrentUserReader
	ReviewEcommerceKnowledgeEntry(*model.User, string, string) error
}
type EcommerceProjectPort interface {
	CurrentUserReader
	EcommerceSkillPrompt(string, []string) (string, error)
	EcommerceProjectPage(string, int, int) ([]model.EcommerceProject, int64, error)
	DeleteEcommerceProjects(string, ecommercecatalog.DeleteProjectsRequest) (int64, error)
	CreateEcommerceProject(string) (*model.EcommerceProject, error)
	EcommerceProjectView(string, string, bool) (*model.EcommerceProject, error)
	SaveEcommerceProject(string, string, ecommercecatalog.SaveProjectRequest) (*model.EcommerceProject, error)
}
type EcommerceRoundPort interface {
	CurrentUserReader
	EcommerceRoundPage(string, string, int, int) (*ecommercecatalog.RoundPageResult, error)
	ConvertEcommerceRounds(string, string, int64) (*model.EcommerceProject, ecommercecatalog.RoundConversion, error)
	UpdateEcommerceRoundImage(string, string, string, string, ecommercecatalog.RoundImageUpdateRequest) (*ecommercecatalog.RoundView, error)
}

// EcommerceAgentEvent preserves the SSE wire without exporting dynamic Data.
type EcommerceAgentEvent struct {
	Event          string          `json:"event"`
	TaskID         string          `json:"task_id,omitempty"`
	ConversationID string          `json:"conversation_id,omitempty"`
	Answer         string          `json:"answer,omitempty"`
	Data           json.RawMessage `json:"data,omitempty"`
}
type EcommerceAgentPlanningPort interface {
	CurrentUserReader
	QuoteEcommerceAgentRaw(string, ecommerceagent.Request) (json.RawMessage, error)
	AnalyzeEcommerceAgent(context.Context, string, ecommerceagent.Request) (*ecommerceagent.Analysis, error)
	HelpWriteEcommerceAgentRaw(context.Context, string, string, string, string) (json.RawMessage, error)
	GenerateEcommerceAgentRaw(context.Context, string, ecommerceagent.Request, func(EcommerceAgentEvent) error) (json.RawMessage, error)
}
type EcommerceAgentStreamPort interface {
	CurrentUserReader
	GenerateEcommerceAgentRaw(context.Context, string, ecommerceagent.Request, func(EcommerceAgentEvent) error) (json.RawMessage, error)
}
type EcommerceAgentCanvasPort interface {
	CurrentUserReader
	SaveEcommerceAgentCanvasRaw(string, string, json.RawMessage) (*model.EcommerceAgentCanvasVersion, error)
	EcommerceAgentCanvasRaw(string, string) (json.RawMessage, error)
}
type EcommerceAgentTaskPort interface {
	CurrentUserReader
	EcommerceAgentTaskRaw(string, string) (json.RawMessage, error)
	LatestEcommerceAgentProjectTaskRaw(string, string) (json.RawMessage, error)
	CancelEcommerceAgentRaw(string, string) (json.RawMessage, error)
}
type EcommercePorts struct {
	Skills        EcommerceSkillInstallPort
	Catalog       EcommerceCatalogPort
	Planning      EcommercePlanningPort
	Orchestration EcommerceOrchestrationPort
	Creative      EcommerceCreativePort
	Knowledge     EcommerceKnowledgePort
	Review        EcommerceReviewPort
	Projects      EcommerceProjectPort
	Rounds        EcommerceRoundPort
	AgentPlanning EcommerceAgentPlanningPort
	AgentStream   EcommerceAgentStreamPort
	AgentCanvas   EcommerceAgentCanvasPort
	AgentTasks    EcommerceAgentTaskPort
}

func step13Unavailable() error {
	return kernel.NewAppError(http.StatusServiceUnavailable, "服务暂不可用")
}

func step13PortGuard(port any) gin.HandlerFunc {
	return func(c *gin.Context) {
		if arkPortMissing(port) {
			failService(c, step13Unavailable())
			c.Abort()
			return
		}
		if ready, ok := port.(interface{ Ready() error }); ok {
			if err := ready.Ready(); err != nil {
				failService(c, err)
				c.Abort()
				return
			}
		}
		c.Next()
	}
}
