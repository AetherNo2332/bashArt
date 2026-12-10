package handler

import (
	"context"
	"yingce/backend/internal/auth"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/inspirations"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/skills"
)

type CurrentUserReader interface {
	CurrentUser(cookie string) (*model.User, error)
}

type CanvasEventsPort interface {
	CanvasEventPage(context.Context, *model.User, string, int64, string, int) (canvas.CanvasEventPage, error)
}

type SkillCurationPort interface {
	SkillCuration(actor *model.User, admin bool) (*skills.SkillCuration, error)
	UpdateSkillCuration(actor *model.User, req skills.SkillCurationUpdate, requestID string) (*skills.SkillCuration, error)
}

type UserSubmapPresetPort interface {
	ListUserSubmapPresets(userID string) ([]model.UserSubmapPreset, error)
	CreateUserSubmapPreset(userID string, req canvas.UserSubmapPresetRequest) (model.UserSubmapPreset, error)
	UpdateUserSubmapPreset(userID, id string, req canvas.UserSubmapPresetRequest) (model.UserSubmapPreset, error)
	DeleteUserSubmapPreset(userID, id string) error
}

type InspirationFeedPort interface {
	Feed() (*inspirations.Feed, error)
	AdminStatus(*model.User) (*inspirations.AdminStatus, error)
	UpdateSettings(*model.User, inspirations.SettingsUpdate) (*inspirations.AdminStatus, error)
	SyncNow(context.Context, *model.User) (*inspirations.AdminStatus, error)
}

type RuntimePolicyReader interface {
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

type RejectedLoginRecorder interface {
	RecordRejectedLogin(string, auth.LoginContext, int) error
}

// CanvasAPIPorts contains the domain routes assembled outside the app bridge.
type CanvasAPIPorts struct {
	Final             Step15Ports
	Admin             Step14Ports
	Ecommerce         EcommercePorts
	Resources         ResourcePorts
	Ark               ArkPorts
	Payment           PaymentPorts
	Finance           FinancePorts
	Announcement      AnnouncementPorts
	Feedback          FeedbackPorts
	Referral          ReferralPorts
	Shortplay         ShortplayPort
	Diagnostics       DiagnosticPort
	Agent             AgentPorts
	TaskRead          TaskReadPorts
	TaskWrite         TaskWritePorts
	SystemProxy       SystemProxyPorts
	Plugins           PluginPorts
	Projects          ProjectPorts
	Library           LibraryPorts
	CustomRelay       CustomRelayPorts
	Platform          PlatformPorts
	Prompts           PromptsPorts
	UserData          UserDataPorts
	CanvasHistory     CanvasHistoryPort
	CanvasShots       CanvasShotMigrationPort
	CanvasShares      CanvasSharePort
	CanvasRealtime    CanvasRealtimePort
	CanvasCLI         CanvasCLIPort
	Auth              AuthPorts
	Workbench         WorkbenchPorts
	CanvasEvents      CanvasEventsPort
	Tools             ToolPort
	Skills            SkillsPort
	AdminSkills       AdminSkillsPort
	PoseLibrary       PoseLibraryPort
	Notifications     NotificationPorts
	InspirationFeed   InspirationFeedPort
	SkillCuration     SkillCurationPort
	UserSubmapPresets UserSubmapPresetPort
}
