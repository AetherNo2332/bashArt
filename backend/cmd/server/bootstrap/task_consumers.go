package bootstrap

import (
	"encoding/json"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository/taskstore"
	taskapp "yingce/backend/internal/task/application"
	ecommerceadapter "yingce/backend/internal/taskadapters/ecommerce"
	shortplayadapter "yingce/backend/internal/taskadapters/shortplay"
)

// taskSupportHost is the support runtime's single host value. The shortplay
// admission adapter owns task transaction bridging; this type only binds the
// shared Host methods and the process task authority that is installed later.
type taskSupportHost struct{ *Host }

var _ supportHost = taskSupportHost{}

func (h taskSupportHost) CreateTaskWithCommit(user string, raw json.RawMessage, effect shortplayadapter.TaskCreatedEffect) (*model.Task, error) {
	if h.Host == nil || h.TaskApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	return shortplayadapter.CreateTaskWithCommit(h.TaskApplication, taskstore.ShortplayCreationTx, user, raw, effect)
}

func createEcommercePlanningTask(svc *Host, user, project string, req taskapp.WireRequest) (*model.Task, error) {
	if svc == nil || svc.TaskApplication == nil || svc.EcommerceCreativeApplication == nil {
		return nil, taskapp.ErrUnavailable
	}
	return ecommerceadapter.CreatePlanningTask(svc.EcommerceCreativeApplication, svc.TaskApplication, user, project, req)
}
