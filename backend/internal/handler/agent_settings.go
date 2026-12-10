package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterAgentMemoryRoutes 注册用户级 Agent 设置：账户共享偏好与长期记忆文件。
// 旧账户自由文本系统提示词已退役：历史行保留，但不再提供读写路由，也不进入运行提示。
func RegisterAgentMemoryRoutes(r *gin.RouterGroup, users CurrentUserReader, documents AgentMemoryDocumentPort, preferences AgentSharedPreferencesPort) {
	registerAgentMemoryDocumentRoutes(r, users, documents)
	registerAgentSharedPreferences(r, users, preferences)
}

func registerAgentSharedPreferences(r *gin.RouterGroup, users CurrentUserReader, svc AgentSharedPreferencesPort) {
	const path = "/agent/settings/shared-preferences"
	r.GET(path, func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		prefs, err := svc.AgentSharedPreferences(user.ID)
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, prefs)
	})
	r.PUT(path, func(c *gin.Context) {
		user, err := currentUser(c, users)
		if err != nil {
			failService(c, err)
			return
		}
		var input struct {
			Revision  *int64 `json:"revision"`
			Language  string `json:"language"`
			Tone      string `json:"tone"`
			Verbosity string `json:"verbosity"`
			Format    string `json:"format"`
		}
		if err := decodeAgentJSON(c, &input, 1024); err != nil {
			fail(c, http.StatusBadRequest, err)
			return
		}
		if input.Revision == nil {
			fail(c, http.StatusBadRequest, errors.New("缺少 revision"))
			return
		}
		prefs, err := svc.UpdateAgentSharedPreferences(user.ID, service.AgentSharedPreferences{
			Revision: *input.Revision, Language: input.Language, Tone: input.Tone, Verbosity: input.Verbosity, Format: input.Format,
		})
		if err != nil {
			failService(c, err)
			return
		}
		ok(c, prefs)
	})
}

// RegisterAgentMemoryAdminRoutes 注册管理员只读查看记忆文件的接口（权限在 service 校验）。
func RegisterAgentMemoryAdminRoutes(r *gin.RouterGroup, users CurrentUserReader, svc AgentMemoryAdminPort) {
	registerAgentMemoryDocumentAdminRoutes(r, users, svc)
}

func decodeAgentJSON(c *gin.Context, dest any, maxBytes int64) error {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		return err
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("请求必须只包含一个 JSON 对象")
	}
	return nil
}
