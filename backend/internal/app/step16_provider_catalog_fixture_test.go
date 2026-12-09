package app

import (
	"context"
	"encoding/json"
	"testing"
	"time"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/outbound"
	"yingce/backend/internal/providercatalog"
	"yingce/backend/internal/repository"
)

type step16CatalogStore struct{ repo *repository.Repository }

func (s step16CatalogStore) CatalogProviderChannelCounts() ([]channeladmin.CatalogCount, error) {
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
func (s step16CatalogStore) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}
func (s step16CatalogStore) CreateCatalogChannel(raw json.RawMessage) error {
	c, m, t, err := channeladmin.DecodeCatalogCreation(raw)
	if err != nil {
		return err
	}
	return s.repo.CreateDuplicatedSystemChannel(&c, m, t)
}
func (s step16CatalogStore) ChannelModels(id string, disabled bool) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModels(id, disabled)
	if err != nil {
		return nil, err
	}
	return channeladmin.EncodeCatalogModels(rows)
}
func newStep16ProviderCatalog(repo *repository.Repository, runtime *channeladmin.Runtime, dataDir string) (*channeladmin.CatalogService, error) {
	if repo == nil {
		return nil, channeladmin.ErrRuntimeUnavailable
	}
	return channeladmin.NewCatalog(step16CatalogStore{repo}, runtime, providercatalog.NewSource(dataDir, outbound.OutboundHTTPClient(15*time.Second)))
}

func injectStep16CatalogTestRuntime(t *testing.T, s *Service, source *providercatalog.Source) {
	t.Helper()
	value, err := channeladmin.NewCatalog(step16CatalogStore{s.repo}, s.ChannelRuntime, source)
	if err != nil {
		t.Fatal(err)
	}
	s.ProviderCatalogApplication = value
}
func (s *Service) InstallProviderCatalog(ctx context.Context, actor *model.User, id string, req providercatalog.InstallRequest) (*channeladmin.PublicChannel, error) {
	raw, err := s.ProviderCatalogApplication.InstallProviderCatalogRaw(ctx, actor, id, req)
	if err != nil {
		return nil, err
	}
	var value channeladmin.PublicChannel
	err = json.Unmarshal(raw, &value)
	return &value, err
}
