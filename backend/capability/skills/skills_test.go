package skills

import (
	"testing"

	"bashart/backend/capability/skills/api/contracttest"
)

func TestContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (contracttest.Contract, error) {
		return New(deps)
	})
}
