package adminstore

import (
	"yingce/backend/internal/assets/adminstorage"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

var _ adminstorage.Store = (*Store)(nil)

func (s *Store) AdminResources(f adminstorage.AdminResourceFilter) ([]model.Resource, int64, error) {
	return s.Repository.AdminResources(repository.AdminResourceFilter(f))
}

func (s *Store) UsersByIDs(ids []string) ([]model.User, error) {
	rows, err := s.Repository.UsersByIDs(ids)
	if err != nil {
		return nil, err
	}
	out := make([]model.User, 0, len(rows))
	for _, user := range rows {
		out = append(out, user)
	}
	return out, nil
}

func (s *Store) Resource(id string) (*model.Resource, error) {
	v, err := s.Repository.Resource(id)
	return v, mapNotFound(err, adminstorage.ErrNotFound)
}

func (s *Store) ResourceStorageSummary() (adminstorage.ResourceStorageSummary, error) {
	v, err := s.Repository.ResourceStorageSummary()
	return adminstorage.ResourceStorageSummary(v), err
}

func (s *Store) ResourceKindStats() ([]adminstorage.ResourceKindStat, error) {
	rows, err := s.Repository.ResourceKindStats()
	if err != nil {
		return nil, err
	}
	out := make([]adminstorage.ResourceKindStat, len(rows))
	for i, row := range rows {
		out[i] = adminstorage.ResourceKindStat(row)
	}
	return out, nil
}

func (s *Store) ResourceProviderStats() ([]adminstorage.ResourceProviderStat, error) {
	rows, err := s.Repository.ResourceProviderStats()
	if err != nil {
		return nil, err
	}
	out := make([]adminstorage.ResourceProviderStat, len(rows))
	for i, row := range rows {
		out[i] = adminstorage.ResourceProviderStat(row)
	}
	return out, nil
}

func (s *Store) ResourceOffloadSummary() (adminstorage.ResourceOffloadSummary, error) {
	v, err := s.Repository.ResourceOffloadSummary()
	return adminstorage.ResourceOffloadSummary(v), err
}

func (s *Store) ResourceReferenceSnapshot(user, exclude string, ids []string) (adminstorage.ResourceReferenceSnapshot, error) {
	rows, err := s.Repository.ResourceReferenceSnapshot(user, exclude, ids)
	if err != nil {
		return adminstorage.ResourceReferenceSnapshot{}, err
	}
	out := adminstorage.ResourceReferenceSnapshot{
		Documents: make([]adminstorage.ResourceReferenceDocument, len(rows.Documents)),
		Direct:    make([]adminstorage.ResourceDirectReference, len(rows.Direct)),
	}
	for i, row := range rows.Documents {
		out.Documents[i] = adminstorage.ResourceReferenceDocument(row)
	}
	for i, row := range rows.Direct {
		out.Direct[i] = adminstorage.ResourceDirectReference(row)
	}
	return out, nil
}

func (s *Store) AnnouncementResourceReferences(ids []string) ([]adminstorage.ResourceDirectReference, error) {
	rows, err := s.Repository.AnnouncementResourceReferences(ids)
	if err != nil {
		return nil, err
	}
	out := make([]adminstorage.ResourceDirectReference, len(rows))
	for i, row := range rows {
		out[i] = adminstorage.ResourceDirectReference(row)
	}
	return out, nil
}

func (s *Store) DeleteAdminResources(rows []model.Resource, jobs []model.ResourceDeletionJob, events []model.AdminAuditEvent) error {
	err := s.Repository.DeleteAdminResources(rows, jobs, events)
	return mapBoundary(err, []boundaryPair{
		{repository.ErrAdminResourceDeleteChanged, adminstorage.ErrAdminResourceDeleteChanged},
		{repository.ErrAdminResourceStillReferenced, adminstorage.ErrAdminResourceStillReferenced},
		{repository.ErrCanvasHistoryResourceReferenced, adminstorage.ErrCanvasHistoryResourceReferenced},
	})
}
