package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/sms"

	"github.com/gin-gonic/gin"
)

var _ VerificationPort = (*auth.Service)(nil)
var _ SMSChannelPort = (*sms.Service)(nil)

type notificationIdentityStub struct {
	actor       *model.User
	auditMethod string
	auditStatus int
}

func (s *notificationIdentityStub) CurrentUser(string) (*model.User, error) {
	return s.actor, nil
}
func (s *notificationIdentityStub) RequireAdmin(actor *model.User) error {
	if actor == nil {
		return kernel.Unauthorized("请先登录")
	}
	return kernel.Forbidden("需要管理员权限")
}
func (s *notificationIdentityStub) RecordRejectedLogin(method string, _ auth.LoginContext, status int) error {
	s.auditMethod, s.auditStatus = method, status
	return nil
}

func TestNotificationLoginInvalidJSONRecordsRejectedLoginThroughPort(t *testing.T) {
	identity := &notificationIdentityStub{}
	router := gin.New()
	RegisterNotificationRoutes(router.Group("/api"), NotificationPorts{Identity: identity})
	request := httptest.NewRequest(http.MethodPost, "/api/auth/verification/login", strings.NewReader("{"))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest || identity.auditMethod != "verification" || identity.auditStatus != http.StatusBadRequest {
		t.Fatalf("status = %d, audit method = %q, audit status = %d", response.Code, identity.auditMethod, identity.auditStatus)
	}
}

func TestNotificationAdminRoutesRejectAnonymousAndNonAdmin(t *testing.T) {
	for _, actor := range []*model.User{nil, {ID: "ordinary-user", Role: model.UserRoleUser}} {
		identity := &notificationIdentityStub{actor: actor}
		router := gin.New()
		RegisterNotificationRoutes(router.Group("/api"), NotificationPorts{Identity: identity})
		for _, path := range []string{"/api/admin/settings/auth-policy", "/api/admin/sms/channels", "/api/admin/sms/records"} {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			want := http.StatusForbidden
			if actor == nil {
				want = http.StatusUnauthorized
			}
			if response.Code != want {
				t.Fatalf("path = %s, status = %d, want = %d", path, response.Code, want)
			}
		}
	}
}
