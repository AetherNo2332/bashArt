package handler

import (
	"encoding/json"

	"yingce/backend/internal/model"
	"yingce/backend/internal/service"
)

type PluginAccessPort interface {
	CurrentUserReader
	RequireAdmin(*model.User) error
	RequirePluginForUser(string, string) error
}

type PluginManagementPort interface {
	PluginStatesForUser(*model.User) (map[string]service.PluginStateView, error)
	WorkflowPluginStatusesForUser(string) (map[string]string, error)
	AdminPluginStates(*model.User) (map[string]service.AdminPluginStateView, error)
	PluginsRaw() (json.RawMessage, error)
	SetPluginPlatformAvailability(*model.User, string, bool) (service.AdminPluginStateView, error)
	PluginsForUserRaw(*model.User) (json.RawMessage, error)
	PluginProviderCatalogRaw(string, string, bool) (json.RawMessage, error)
	InstallPluginForAdminRaw(*model.User, []byte, string) (json.RawMessage, error)
	PluginPackage(string) ([]byte, string, error)
	SetUserPluginEnabled(*model.User, string, bool) (service.PluginStateView, error)
	UninstallPluginForAdmin(*model.User, string) error
}

type EaglePort interface {
	EagleLibrary(string) (*service.EagleLibrary, error)
	EagleItems(string, service.EagleItemQuery) ([]service.EagleItem, error)
	OpenEagleItemFile(string, string) (*service.EagleFile, error)
	OpenEagleItemThumbnail(string, string) (*service.EagleFile, error)
	AddEagleItem(string, service.EagleAddItemRequest) (*service.EagleCreatedItem, error)
	CreateEagleFolder(string, string, string) error
}

type PluginPorts struct {
	Access     PluginAccessPort
	Management PluginManagementPort
	Eagle      EaglePort
}
