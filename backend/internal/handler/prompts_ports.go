package handler

import (
	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type AdminPromptPort interface {
	AdminPromptTemplates(*model.User) ([]model.PromptTemplate, []service.PromptOperationDefinition, error)
	CreatePromptTemplate(*model.User, service.PromptTemplateRequest) (*model.PromptTemplate, error)
	UpdatePromptTemplate(*model.User, string, service.PromptTemplateRequest) (*model.PromptTemplate, error)
	DeletePromptTemplate(*model.User, string) error
}

type UserPromptPort interface {
	UserPromptPreferences(*model.User) ([]service.UserPromptPreference, error)
	UpdateUserPromptCustomization(*model.User, string, service.UserPromptCustomizationRequest) (*model.UserPromptCustomization, error)
	ResetUserPromptCustomization(*model.User, string) error
}

type StyleProfilePort interface {
	ListStyleProfiles(string) ([]model.StyleProfile, error)
	CreateStyleProfile(string, service.StyleProfileRequest) (model.StyleProfile, error)
	UpdateStyleProfile(string, string, service.StyleProfileRequest) (model.StyleProfile, error)
	SetStyleProfileFavorite(string, string, bool) error
	TouchStyleProfile(string, string) error
	DeleteStyleProfile(string, string) error
}

type PromptsPorts struct {
	Admin AdminPromptPort
	User  UserPromptPort
	Style StyleProfilePort
}
