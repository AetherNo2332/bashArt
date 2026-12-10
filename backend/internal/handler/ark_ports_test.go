package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"yingce/backend/internal/ark"
	"yingce/backend/internal/model"
)

type unavailableArkOverview struct{}

func (*unavailableArkOverview) ArkPortraitOverview(context.Context, *model.User) (*ark.ArkPortraitOverview, error) {
	panic("missing port must not be invoked")
}

type failedArkOverview struct {
	unavailableArkOverview
	err error
}

func (p *failedArkOverview) Ready() error { return p.err }

func TestArkPortGuardRejectsNilAndTypedNil(t *testing.T) {
	var typedNil *unavailableArkOverview
	for _, port := range []ArkOverviewPort{nil, typedNil, &failedArkOverview{err: ark.ErrUnavailable}} {
		router := gin.New()
		router.GET("/ark", arkPortGuard(port), func(c *gin.Context) { t.Error("unavailable port reached handler") })
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/ark", nil))
		if response.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d", response.Code)
		}
	}
}

func TestArkCurrentUserRejectsMissingIdentity(t *testing.T) {
	if user, err := arkCurrentUser(nil, nil); user != nil || !errors.Is(err, ark.ErrUnavailable) {
		t.Fatalf("missing identity = %v, %v", user, err)
	}
}
