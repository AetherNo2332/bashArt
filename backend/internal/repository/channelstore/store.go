// Package channelstore adapts repository channel persistence to the provider
// catalog store port. Decoding the catalog creation wire and encoding the
// public model projection stay here so the channeladmin capability never
// imports repository.
package channelstore

import (
	"encoding/json"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
)

// Store implements channeladmin.CatalogStore on top of one repository handle.
type Store struct{ repo *repository.Repository }

var _ channeladmin.CatalogStore = Store{}

// New returns a store over repo, which must be non-nil.
func New(repo *repository.Repository) Store { return Store{repo: repo} }

func (s Store) CatalogProviderChannelCounts() ([]channeladmin.CatalogCount, error) {
	values, err := s.repo.CatalogProviderChannelCounts()
	if err != nil {
		return nil, err
	}
	rows := make([]channeladmin.CatalogCount, 0, len(values))
	for id, n := range values {
		rows = append(rows, channeladmin.CatalogCount{ProviderID: id, Count: n})
	}
	return rows, nil
}

func (s Store) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}

func (s Store) CreateCatalogChannel(raw json.RawMessage) error {
	c, m, t, err := channeladmin.DecodeCatalogCreation(raw)
	if err != nil {
		return err
	}
	return s.repo.CreateDuplicatedSystemChannel(&c, m, t)
}

func (s Store) ChannelModels(id string, disabled bool) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModels(id, disabled)
	if err != nil {
		return nil, err
	}
	return channeladmin.EncodeCatalogModels(rows)
}
