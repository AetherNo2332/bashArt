package adapters

import (
	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/storage"
)

// QuotaOwner is the process-wide storage quota authority. The composition root
// supplies the host-backed application; nil fails closed.
type QuotaOwner interface {
	ReserveUserUploadQuota(string, int64) (string, error)
	ReserveGeneratedResourceQuota(string, int64) (string, error)
	ReserveRetryUploadQuota(string, int64) (string, error)
	ReleaseUserUploadQuota(string, string, int64)
	ReleaseRetryUploadQuota(string, string, int64)
	CommitUserUploadQuota(string, int64)
	ReleaseChunkUploadSession(string, string) error
}

// Quota implements resource.QuotaPort without owning any accounting state.
type Quota struct{ owner QuotaOwner }

var _ resource.QuotaPort = Quota{}

// NewQuota binds the quota port to the storage application owner.
func NewQuota(owner QuotaOwner) Quota { return Quota{owner: owner} }

func (q Quota) ReserveUpload(id string, n int64) (string, error) {
	if storage.NilPort(q.owner) {
		return "", resource.ErrUnavailable
	}
	return q.owner.ReserveUserUploadQuota(id, n)
}

func (q Quota) ReserveGenerated(id string, n int64) (string, error) {
	if storage.NilPort(q.owner) {
		return "", resource.ErrUnavailable
	}
	return q.owner.ReserveGeneratedResourceQuota(id, n)
}

func (q Quota) ReserveRetry(id string, n int64) (string, error) {
	if storage.NilPort(q.owner) {
		return "", resource.ErrUnavailable
	}
	return q.owner.ReserveRetryUploadQuota(id, n)
}

func (q Quota) ReleaseUpload(id, day string, n int64) {
	if storage.NilPort(q.owner) {
		return
	}
	q.owner.ReleaseUserUploadQuota(id, day, n)
}

func (q Quota) ReleaseRetry(id, day string, n int64) {
	if storage.NilPort(q.owner) {
		return
	}
	q.owner.ReleaseRetryUploadQuota(id, day, n)
}

func (q Quota) CommitUpload(id string, n int64) {
	if storage.NilPort(q.owner) {
		return
	}
	q.owner.CommitUserUploadQuota(id, n)
}

func (q Quota) ReleaseChunkUploadSession(id, reservation string) error {
	if storage.NilPort(q.owner) {
		return resource.ErrUnavailable
	}
	return q.owner.ReleaseChunkUploadSession(id, reservation)
}
