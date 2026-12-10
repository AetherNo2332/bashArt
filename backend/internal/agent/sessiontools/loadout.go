package sessiontools

import (
	"errors"
	"slices"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = errors.New("Agent tool runtime is not configured")

type Loadout struct {
	Names, Advertised []string
	Save              func(*model.CloudAgentExecution) error
}
type LoadoutPorts struct {
	Snapshot func(*model.CloudAgentExecution) (Loadout, error)
	Mutate   func(*model.CloudAgentExecution, func(*model.CloudAgentExecution) error) error
	Reload   func(userID, runID string) (*model.CloudAgentExecution, error)
	Conflict func(error) bool
}

func Refresh(ports LoadoutPorts, run *model.CloudAgentExecution) (*model.CloudAgentExecution, error) {
	if run == nil || ports.Snapshot == nil || ports.Mutate == nil || ports.Reload == nil || ports.Conflict == nil {
		return nil, ErrUnavailable
	}
	owner := run.LeaseOwner
	for attempt := 0; attempt < 4; attempt++ {
		switch run.Status {
		case "completed", "failed", "rejected", "cancelled":
			return run, nil
		}
		if run.LeaseOwner != owner {
			return nil, leaseLost()
		}
		view, err := ports.Snapshot(run)
		if err != nil {
			return nil, err
		}
		if slices.Equal(view.Names, view.Advertised) {
			return run, nil
		}
		if view.Save == nil {
			return nil, ErrUnavailable
		}
		var updated *model.CloudAgentExecution
		err = ports.Mutate(run, func(current *model.CloudAgentExecution) error {
			if current.LeaseOwner != owner {
				return leaseLost()
			}
			if err := view.Save(current); err != nil {
				return err
			}
			updated = current
			return nil
		})
		if err == nil {
			return updated, nil
		}
		if !ports.Conflict(err) {
			return nil, err
		}
		run, err = ports.Reload(run.UserID, run.ID)
		if err != nil {
			return nil, err
		}
		if run == nil {
			return nil, ErrUnavailable
		}
	}
	return nil, &kernel.AppError{Status: 409, Code: 409, Message: "Agent 正在更新，请重新读取工具快照"}
}
func leaseLost() error {
	return kernel.AgentLeaseLost("Agent 租约已变化，请重新读取工具快照")
}
