package affiliate

import (
	"testing"

	"bashart/backend/capability/affiliate/api/contracttest"
)

func TestAffiliateContractThroughModule(t *testing.T) {
	contracttest.Run(t, New)
}
