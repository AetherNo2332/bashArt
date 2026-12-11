package channelstore

import (
	"encoding/json"
	"errors"
	"time"

	"gorm.io/gorm"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// RuntimeStore implements channeladmin.StorePort on top of one repository
// handle. It owns the persistence error mapping and the state wire so the
// channeladmin capability never decodes repository rows itself.
type RuntimeStore struct{ repo *repository.Repository }

var _ channeladmin.StorePort = RuntimeStore{}

// NewRuntimeStore returns a store over repo, which must be non-nil.
func NewRuntimeStore(repo *repository.Repository) RuntimeStore {
	return RuntimeStore{repo: repo}
}

type runtimeStoreError struct{ cause, domain error }

func (e runtimeStoreError) Error() string        { return e.cause.Error() }
func (e runtimeStoreError) Unwrap() error        { return e.cause }
func (e runtimeStoreError) Is(target error) bool { return target == e.domain }

func mapRuntimeStoreError(err error) error {
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		return runtimeStoreError{err, channeladmin.ErrChannelNotFound}
	case errors.Is(err, repository.ErrChannelModelPriceConflict):
		return runtimeStoreError{err, channeladmin.ErrPriceConflict}
	case errors.Is(err, repository.ErrChannelOrderChanged):
		return runtimeStoreError{err, channeladmin.ErrOrderChanged}
	default:
		return err
	}
}

func (s RuntimeStore) NextPrefixedID(prefix string) (string, error) {
	return s.repo.NextPrefixedID(prefix)
}

func (s RuntimeStore) ChannelModels(id string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModels(id, all)
	if err != nil {
		return nil, mapRuntimeStoreError(err)
	}
	return channeladmin.EncodeCatalogModels(rows)
}

func (s RuntimeStore) ChannelModelsByIDs(ids []string) (json.RawMessage, error) {
	rows, err := s.repo.ChannelModelsByIDs(ids)
	if err != nil {
		return nil, mapRuntimeStoreError(err)
	}
	return channeladmin.EncodeCatalogModels(rows)
}

func (s RuntimeStore) SystemChannels(all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannels(all)
	if err != nil {
		return nil, mapRuntimeStoreError(err)
	}
	return channeladmin.EncodeChannelStates(rows)
}

func (s RuntimeStore) SystemChannelsByIDs(ids []string, all bool) (json.RawMessage, error) {
	rows, err := s.repo.SystemChannelsByIDs(ids, all)
	if err != nil {
		return nil, mapRuntimeStoreError(err)
	}
	return channeladmin.EncodeChannelStates(rows)
}

func (s RuntimeStore) AdminSystemChannel(id string) (json.RawMessage, error) {
	row, err := s.repo.AdminSystemChannel(id)
	if err != nil {
		return nil, mapRuntimeStoreError(err)
	}
	if row == nil {
		return nil, channeladmin.ErrChannelNotFound
	}
	return channeladmin.EncodeChannelState(*row)
}

func (s RuntimeStore) UpdateChannelModelSalePrices(raw json.RawMessage) error {
	rows, err := channeladmin.DecodeChannelModels(raw)
	if err != nil {
		return err
	}
	return mapRuntimeStoreError(s.repo.UpdateChannelModelSalePrices(rows))
}

func (s RuntimeStore) UpdateChannelModelProtocols(raw json.RawMessage) error {
	rows, err := channeladmin.DecodeChannelModels(raw)
	if err != nil {
		return err
	}
	return mapRuntimeStoreError(s.repo.UpdateChannelModelProtocols(rows))
}

func (s RuntimeStore) CreateMissingChannelModels(raw json.RawMessage) (int64, error) {
	rows, err := channeladmin.DecodeChannelModels(raw)
	if err != nil {
		return 0, err
	}
	n, err := s.repo.CreateMissingChannelModels(rows)
	return n, mapRuntimeStoreError(err)
}

func (s RuntimeStore) SyncChannelModelNames(id string, now time.Time) error {
	return mapRuntimeStoreError(s.repo.SyncChannelModelNames(id, now))
}

func (s RuntimeStore) SaveChannelOrder(id string, ids, expected []string) error {
	return mapRuntimeStoreError(s.repo.SaveChannelOrder(id, ids, expected))
}

func (s RuntimeStore) AppendChannelAudit(record channeladmin.AuditRecord) error {
	event, err := channeladmin.NewAdminAuditEvent(&model.User{ID: record.ActorID}, record.Action, record.TargetType, record.TargetID, record.Summary, record.Metadata)
	if err != nil {
		return err
	}
	return s.repo.AppendAdminAudit(event)
}
