package application

import (
	"context"
	"encoding/json"
	"io"
	"time"
	"yingce/backend/internal/model"
)

type Store interface {
	CompareAndSwapEcommerceSkill(key, previous, next string) (bool, error)
	ConvertEcommerceProjectRounds(userID, projectID string, expectedRevision int64) (*model.EcommerceProject, int, error)
	CreateEcommerceProject(project *model.EcommerceProject) error
	CreateEcommerceRecommendation(item *model.EcommerceCreativeRecommendation) error
	DeleteEcommerceProjects(userID string, ids []string, all bool, expectedTotal int64) (int64, error)
	EcommerceDirectionsTask(userID, projectID string, since time.Time) (*TaskFacts, error)
	EcommerceProject(userID, id string) (*model.EcommerceProject, error)
	EcommerceProjectPage(userID string, page, pageSize int) ([]model.EcommerceProject, int64, error)
	EcommerceProjects(userID string) ([]model.EcommerceProject, error)
	EcommerceRecommendation(userID, id string) (*model.EcommerceCreativeRecommendation, error)
	EcommerceRound(userID, projectID, roundID string) (*model.EcommerceRound, error)
	EcommerceRoundCount(userID, projectID string) (int64, error)
	EcommerceRoundCoverTaskIDs(userID, projectID string, limit int) ([]string, error)
	EcommerceRoundPage(userID, projectID string, limit, before int) ([]model.EcommerceRound, int64, error)
	EcommerceRoundStats(userID, projectID string) (int64, int64, error)
	ResourceForUser(userID string, id string) (*model.Resource, error)
	SaveEcommerceProject(project *model.EcommerceProject, expectedRevision int64) error
	SaveEcommerceProjectRounds(project *model.EcommerceProject, expectedRevision int64, opts RoundsSaveOptions) error
	SaveSystemSetting(setting *model.SystemSetting) error
	SelectEcommerceRecommendationDirection(userID, id, directionID string) error
	SystemSettingOptional(key string) (*model.SystemSetting, error)
	SystemSettingsWithPrefix(prefix string, limit int) ([]model.SystemSetting, error)
	TaskForUser(userID string, id string) (*TaskFacts, error)
	UpdateEcommerceRoundImage(userID, projectID, roundID, imageID string, update RoundImageUpdate) (*model.EcommerceRound, bool, error)
}

type StoreTxPort interface {
	SystemSettingOptional(string) (*model.SystemSetting, error)
	SaveSystemSetting(*model.SystemSetting) error
	AppendAdminAudit(*model.AdminAuditEvent) error
}

type TxRunner func(func(StoreTxPort) error) error

type RoundsSaveOptions struct {
	RoundMode     bool
	AdvanceRound  bool
	ActiveRoundID string
}
type RoundImageUpdate struct {
	ExpectedVersion int64
	Image           *model.EcommercePlanTask
	Remove          bool
}

type SkillDetail struct {
	IsAdded                           bool
	Status                            int
	VersionID, ContentHash, SkillName string
}
type SkillFile struct {
	Content string
	Binary  bool
}
type SkillPath struct{ Path string }
type SkillDiscoverRequest struct{ URL, Ref, Subdir string }
type SkillCandidate struct{ Subdir, Name string }
type SkillDiscovery struct {
	SourceURL, SourceRef, SourceCommit string
	Skills                             []SkillCandidate
}
type SkillPort interface {
	SkillDetail(string, string) (*SkillDetail, error)
	SkillPackageFile(string, string, string) (*SkillFile, error)
	SkillPackageFiles(string, string) ([]SkillPath, error)
	DiscoverGitHubSkills(context.Context, string, SkillDiscoverRequest) (*SkillDiscovery, error)
}

type TaskFacts struct {
	ID, Type, InputJSON string
	Status              model.TaskStatus
}

type AuditInput struct {
	Actor                                 *model.User
	Action, TargetType, TargetID, Summary string
	Metadata                              json.RawMessage
}

type KnowledgeRetrieval struct {
	Category       string
	Selected       []model.EcommerceKnowledgeEntry
	SourcesBlocked bool
}

type Host struct {
	RequireFeature    func() error
	RequireAdmin      func(*model.User) error
	NewID             func() string
	OpenResource      func(string, string) (*model.Resource, io.ReadCloser, error)
	Skills            SkillPort
	RetrieveKnowledge func(json.RawMessage) (*KnowledgeRetrieval, error)
	NewAudit          func(AuditInput) (*model.AdminAuditEvent, error)
	RunLoop           func(func(context.Context)) bool
}
