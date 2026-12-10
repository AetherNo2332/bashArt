package handler

import (
	"github.com/gin-gonic/gin"
)

func resourceFileHandler(svc ResourceFilePort) gin.HandlerFunc {
	return func(c *gin.Context) {
		if arkPortMissing(svc) {
			failService(c, step13Unavailable())
			return
		}
		if ready, ok := svc.(interface{ Ready() error }); ok {
			if err := ready.Ready(); err != nil {
				failService(c, err)
				return
			}
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		options := resourceAccessOptions(c)
		if err := authorizeResourceFileLink(c, svc, &options); err != nil {
			failService(c, err)
			return
		}
		if tryServeResourceTranscoded(c, svc, user.ID, c.Param("id")) {
			return
		}
		delivery, err := svc.PrepareResourceDelivery(user.ID, c.Param("id"), options, c.GetHeader("Range"))
		if err != nil {
			failService(c, err)
			return
		}
		serveResourceDelivery(c, delivery, "private, no-cache", "")
	}
}
