package handler

import (
	"net/http"
	"strconv"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/tools"

	"github.com/gin-gonic/gin"
)

// RegisterToolRoutes 注册画布工具 API：查询、收藏、新增、删除。
func RegisterToolRoutes(r *gin.RouterGroup, users CurrentUserReader, toolPort ToolPort) {
	r.GET("/tools", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		page, pageSize, err := parsePaginationQuery(c, 20)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		result, err := toolPort.List(user.ID, tools.ToolListRequest{
			Page:     page,
			PageSize: pageSize,
			Scope:    c.DefaultQuery("scope", "public"),
			Type:     c.Query("type"),
			Tag:      c.Query("tag"),
			Search:   c.Query("search"),
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, result)
	})

	r.GET("/tools/:id", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		toolID, err := parseToolID(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		item, err := toolPort.Detail(user.ID, toolID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, item)
	})

	r.POST("/tools", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<10)
		var req tools.ToolMutationRequest
		if err := c.ShouldBindJSON(&req); err != nil {
			failService(c, kernel.BadAuthRequest("请求体格式无效"))
			return
		}
		item, err := toolPort.Create(user.ID, req)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, item)
	})

	r.POST("/tools/:id/favorite", func(c *gin.Context) {
		setToolFavorite(c, users, toolPort, true)
	})

	r.DELETE("/tools/:id/favorite", func(c *gin.Context) {
		setToolFavorite(c, users, toolPort, false)
	})

	r.DELETE("/tools/:id", func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		toolID, err := parseToolID(c)
		if err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if err := toolPort.Delete(user.ID, toolID); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"deleted": true})
	})
}

func setToolFavorite(c *gin.Context, users CurrentUserReader, toolPort ToolPort, favorite bool) {
	user, err := currentUser(c, users)
	if err != nil {
		failService(c, err)
		return
	}
	toolID, err := parseToolID(c)
	if err != nil {
		fail(c, http.StatusBadRequest, err)
		return
	}
	item, err := toolPort.SetFavorite(user.ID, toolID, favorite)
	if err != nil {
		failService(c, err)
		return
	}
	ok(c, item)
}

func parseToolID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errInvalidToolID
	}
	return id, nil
}

type toolIDError string

func (e toolIDError) Error() string { return string(e) }

const errInvalidToolID = toolIDError("工具 ID 无效")
