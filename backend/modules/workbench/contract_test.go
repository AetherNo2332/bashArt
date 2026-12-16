package workbench_test

import (
	"testing"

	"bashart/backend/modules/workbench"
	"bashart/backend/modules/workbench/api"
	workbenchcontract "bashart/backend/modules/workbench/api/contracttest"
)

func TestWorkbenchContract(t *testing.T) {
	workbenchcontract.Run(t, func(deps api.Deps) (api.Service, error) {
		return workbench.New(deps)
	})
}
