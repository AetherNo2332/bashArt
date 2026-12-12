// Package pluginstore adapts repository plugin-state persistence to the
// plugin application store port.
package pluginstore

import (
	"yingce/backend/internal/model"
	pluginapp "yingce/backend/internal/plugincenter/application"
	"yingce/backend/internal/repository"
)

// Store implements pluginapp.Store on top of one repository handle.
type Store struct{ *repository.Repository }

var _ pluginapp.Store = Store{}

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) Store { return Store{Repository: repo} }

func (s Store) EnabledPluginUserCounts() ([]pluginapp.UserCount, error) {
	values, err := s.Repository.EnabledPluginUserCounts()
	if err != nil {
		return nil, err
	}
	rows := make([]pluginapp.UserCount, 0, len(values))
	for id, n := range values {
		rows = append(rows, pluginapp.UserCount{PluginID: id, Count: n})
	}
	return rows, nil
}

func (s Store) PluginPlatformState(pluginID string) (*model.PluginPlatformState, error) {
	return s.Repository.PluginPlatformState(pluginID)
}

func (s Store) UserPluginState(userID, pluginID string) (*model.UserPluginState, error) {
	return s.Repository.UserPluginState(userID, pluginID)
}

func (s Store) SaveUserPluginState(state *model.UserPluginState) error {
	return s.Repository.SaveUserPluginState(state)
}

func (s Store) SavePluginPlatformState(state *model.PluginPlatformState) error {
	return s.Repository.SavePluginPlatformState(state)
}

func (s Store) DeleteUserPluginStates(pluginID string) error {
	return s.Repository.DeleteUserPluginStates(pluginID)
}

func (s Store) DeletePluginPlatformState(pluginID string) error {
	return s.Repository.DeletePluginPlatformState(pluginID)
}

func (s Store) ActivePaymentOrderCountForPlugin(pluginID, pluginVersion string) (int64, error) {
	return s.Repository.ActivePaymentOrderCountForPlugin(pluginID, pluginVersion)
}
