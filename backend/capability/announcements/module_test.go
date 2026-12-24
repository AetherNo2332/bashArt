package announcements

import (
	"testing"

	"bashart/backend/capability/announcements/api/contracttest"
)

func TestModuleContract(t *testing.T) {
	contracttest.Run(t, New)
}
