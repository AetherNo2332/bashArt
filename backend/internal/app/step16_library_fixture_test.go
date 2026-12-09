package app

import (
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"yingce/backend/internal/assets"
	libraryapp "yingce/backend/internal/assets/library/application"
	"yingce/backend/internal/canvas"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
	"yingce/backend/internal/repository"
)

type step16LibraryStore struct{ repo *repository.Repository }
type step16LibraryMappedError struct{ cause error }

func (e step16LibraryMappedError) Error() string        { return e.cause.Error() }
func (e step16LibraryMappedError) Unwrap() error        { return e.cause }
func (e step16LibraryMappedError) Is(target error) bool { return target == libraryapp.ErrNotFound }
func step16LibraryError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return step16LibraryMappedError{err}
	}
	return err
}

var _ libraryapp.Store = step16LibraryStore{}

func (s step16LibraryStore) UserAssetsPage(user string, page, size int, f assets.UserAssetPageFilter) ([]model.Asset, int64, error) {
	return s.repo.UserAssetsPage(user, page, size, repository.UserAssetPageFilter{Kind: f.Kind, Category: f.Category, FolderID: f.FolderID, Uncategorized: f.Uncategorized, Status: f.Status, Query: f.Query})
}
func (s step16LibraryStore) UserAssetFacets(user, status string) ([]libraryapp.Facet, []libraryapp.Facet, []libraryapp.Facet, error) {
	a, b, c, e := s.repo.UserAssetFacets(user, status)
	return step16LibraryFacets(a), step16LibraryFacets(b), step16LibraryFacets(c), e
}
func step16LibraryFacets(rows []repository.UserAssetFacetRow) []libraryapp.Facet {
	out := make([]libraryapp.Facet, 0, len(rows))
	for _, r := range rows {
		out = append(out, libraryapp.Facet{Key: r.Key, Count: r.Count})
	}
	return out
}
func (s step16LibraryStore) AssetFolders(user string) ([]model.AssetFolder, error) {
	return s.repo.AssetFolders(user)
}
func (s step16LibraryStore) AssetFolderForUser(user, id string) (*model.AssetFolder, error) {
	v, e := s.repo.AssetFolderForUser(user, id)
	return v, step16LibraryError(e)
}
func (s step16LibraryStore) AssetFolderNameExists(user, key, exclude string) (bool, error) {
	return s.repo.AssetFolderNameExists(user, key, exclude)
}
func (s step16LibraryStore) NextAssetFolderPosition(user string) (int, error) {
	return s.repo.NextAssetFolderPosition(user)
}
func (s step16LibraryStore) CreateAssetFolder(v *model.AssetFolder) error {
	return s.repo.CreateAssetFolder(v)
}
func (s step16LibraryStore) UpdateAssetFolder(v *model.AssetFolder) error {
	return s.repo.UpdateAssetFolder(v)
}
func (s step16LibraryStore) DeleteAssetFolder(user, id string) error {
	return step16LibraryError(s.repo.DeleteAssetFolder(user, id))
}
func (s step16LibraryStore) MoveUserAssetsToFolder(user string, ids []string, folder string) error {
	return step16LibraryError(s.repo.MoveUserAssetsToFolder(user, ids, folder))
}

type step16LibraryProjection struct{ svc *Service }

func (h step16LibraryProjection) ListPayload(asset model.Asset) json.RawMessage {
	return canvas.ClientAssetListPayload(asset)
}
func (h step16LibraryProjection) CharacterPayload(userID string, asset model.Asset, raw json.RawMessage) json.RawMessage {
	if h.svc == nil || h.svc.ProjectRuntime == nil {
		return raw
	}
	card, err := h.svc.ProjectRuntime.CharacterCard(userID, &asset)
	if err != nil {
		return raw
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(raw, &payload); err != nil || payload == nil {
		return raw
	}
	var data map[string]json.RawMessage
	if err := json.Unmarshal(payload["data"], &data); err != nil || data == nil {
		data = make(map[string]json.RawMessage)
	}
	fields := struct {
		Definition            json.RawMessage `json:"definition"`
		Version               int             `json:"version"`
		VisualStatus          string          `json:"visualStatus"`
		VoiceStatus           string          `json:"voiceStatus"`
		CoverStorageKey       string          `json:"coverStorageKey,omitempty"`
		VoiceName             *string         `json:"voiceName,omitempty"`
		VoiceSampleStorageKey string          `json:"voiceSampleStorageKey,omitempty"`
	}{Definition: card.Definition, Version: card.Version, VisualStatus: card.VisualStatus, VoiceStatus: card.VoiceStatus}
	if cover := characterCoverResourceID(card); cover != "" {
		fields.CoverStorageKey = "resource:" + cover
	}
	if card.Voice != nil {
		fields.VoiceName = &card.Voice.Profile.Name
		if card.Voice.Profile.SampleResourceID != "" {
			fields.VoiceSampleStorageKey = "resource:" + card.Voice.Profile.SampleResourceID
		}
	}
	patch, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	var updates map[string]json.RawMessage
	if err := json.Unmarshal(patch, &updates); err != nil {
		return raw
	}
	for key, value := range updates {
		data[key] = value
	}
	payload["data"], err = json.Marshal(data)
	if err != nil {
		return raw
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return raw
	}
	return encoded
}

func characterCoverResourceID(card projectapp.CharacterCardSummary) string {
	for _, role := range []string{"turnaround_sheet", "primary", "front"} {
		for _, representation := range card.Representations {
			if representation.Role == role && representation.ResourceID != "" {
				return representation.ResourceID
			}
		}
	}
	return ""
}

func newStep16LibraryRuntime(repo *repository.Repository, svc *Service) (*libraryapp.Service, error) {
	if repo == nil || svc == nil {
		return nil, libraryapp.ErrUnavailable
	}
	return libraryapp.New(step16LibraryStore{repo}, step16LibraryProjection{svc}, svc.ResourceStorageLocker())
}

func (s *Service) UserAssetsPage(user string, page, size int, filter assets.UserAssetPageFilter) (assets.UserAssetPage, error) {
	if s.LibraryApplication == nil {
		value, err := newStep16LibraryRuntime(s.repo, s)
		if err != nil {
			return assets.UserAssetPage{}, err
		}
		s.LibraryApplication = value
	}
	raw, err := s.LibraryApplication.UserAssetsPageRaw(user, page, size, filter)
	if err != nil {
		return assets.UserAssetPage{}, err
	}
	var value assets.UserAssetPage
	err = json.Unmarshal(raw, &value)
	return value, err
}
