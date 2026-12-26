package assembly_test

import (
	"testing"

	"bashart/backend/capability/task"
	taskapi "bashart/backend/capability/task/api"
	taskcontract "bashart/backend/capability/task/api/contracttest"
	"bashart/backend/modules/workbench"
	workbenchapi "bashart/backend/modules/workbench/api"
	workbenchcontract "bashart/backend/modules/workbench/api/contracttest"
)

func TestTaskAndWorkbenchContractSuites(t *testing.T) {
	t.Run("task", func(t *testing.T) {
		taskcontract.Run(t, func(deps taskapi.Deps) (taskapi.ControlPlane, error) {
			return task.New(deps)
		})
	})
	t.Run("task-overview", func(t *testing.T) {
		taskcontract.RunOverview(t, func(deps taskapi.Deps) (*task.Module, error) {
			return task.New(deps)
		})
	})
	t.Run("workbench", func(t *testing.T) {
		workbenchcontract.Run(t, func(deps workbenchapi.Deps) (workbenchapi.Service, error) {
			return workbench.New(deps)
		})
	})
}
