package policysettings

import (
	"testing"

	"bashart/backend/capability/policysettings/api"
	"bashart/backend/capability/policysettings/api/contracttest"
)

// TestContract runs the capability's own shared contract suite against Module,
// so the public behaviour is proven by the same test any future implementation
// (the SQL store behind a fake DB, a different deployment) has to pass.
func TestContract(t *testing.T) {
	contracttest.Run(t, func(deps contracttest.Deps) (api.Store, error) {
		return New(deps)
	})
}
