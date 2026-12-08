package handler

import (
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	"yingce/backend/internal/skills"
)

type CurrentUserReader interface {
	CurrentUser(cookie string) (*model.User, error)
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

// CanvasAPIPorts contains the domain routes assembled outside the app bridge.
type CanvasAPIPorts struct {
	SkillCuration     SkillCurationPort
	UserSubmapPresets UserSubmapPresetPort
}
