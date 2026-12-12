package adminstore

import (
	"reflect"
	"sync"

	"yingce/backend/internal/analytics/recording"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/repository"
	taskmod "yingce/backend/internal/task"
)

// QuotaHost supplies the storage lock and runtime resource policy that gate a
// new API call log.
type QuotaHost interface {
	ResourceStorageLocker() sync.Locker
	RuntimePolicy() (platform.RuntimePolicySetting, error)
}

// QuotaAdapter binds an existing lock and policy reader without owning either.
type QuotaAdapter struct {
	Locker sync.Locker
	Policy func() (platform.RuntimePolicySetting, error)
}

func (a QuotaAdapter) ResourceStorageLocker() sync.Locker { return a.Locker }
func (a QuotaAdapter) RuntimePolicy() (platform.RuntimePolicySetting, error) {
	return a.Policy()
}

// SaveLogWithinQuota preserves the original quota error as opaque: callers must
// not infer storage contents or limits from it.
func SaveLogWithinQuota(repo *repository.Repository, host QuotaHost, log model.ApiCallLog) error {
	policy, err := host.RuntimePolicy()
	if err != nil {
		return err
	}
	locker := host.ResourceStorageLocker()
	if nilQuotaValue(locker) {
		return recording.ErrUnavailable
	}
	locker.Lock()
	defer locker.Unlock()
	usage, err := repo.UserStorageUsage(log.UserID)
	if err != nil {
		return err
	}
	size := int64(len(log.Path) + len(log.Model) + len(log.ProviderRequestID) + len(log.ErrorCode) + len(log.Error) + len(log.UpstreamURL) + len(log.RequestContentType) + len(log.RequestBody) + len(log.ResponseBody))
	if err := taskmod.ValidateAPICallLogQuota(usage, size, policy.Resource); err != nil {
		return err
	}
	return repo.Create(&log)
}

func nilQuotaValue(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Pointer, reflect.Func, reflect.Interface, reflect.Map, reflect.Slice, reflect.Chan:
		return v.IsNil()
	}
	return false
}
