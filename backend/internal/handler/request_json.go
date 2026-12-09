package handler

import (
	"encoding/json"

	"github.com/gin-gonic/gin"
)

// Marshal after binding so the existing request validation and defaults run
// before crossing the port, without exporting legacy map-bearing DTOs.
func marshalHandlerRequest(c *gin.Context, request any) (json.RawMessage, bool) {
	raw, err := json.Marshal(request)
	if err != nil {
		failService(c, err)
		return nil, false
	}
	return raw, true
}
