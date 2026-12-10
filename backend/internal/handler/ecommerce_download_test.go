package handler

import (
	"net/http"
	"testing"

	"yingce/backend/cmd/server/bootstrap"
	"yingce/backend/internal/database"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestEcommerceDownloadHTTPRequiresOwnerBeforeSendingBytes(t *testing.T) {
	router, db, dir := newGitHubSkillHTTPTest(t)
	if err := database.MigrateSchema(db); err != nil {
		t.Fatal(err)
	}
	svc := bootstrap.New(repository.New(db), dir)
	prepareHandlerDomains(t, svc, svc.HostRepository(), dir)
	t.Cleanup(func() { _ = svc.Close() })
	RegisterEcommerceRoutes(router.Group("/api"), testEcommercePorts(svc), svc.Platform())
	githubSkillHTTPRequest(t, router, http.MethodGet, "/api/ecommerce/download?resourceId=foreign", "", false, http.StatusUnauthorized)
	githubSkillHTTPRequest(t, router, http.MethodPost, "/api/ecommerce/download", "", false, http.StatusUnauthorized)
	foreign := model.Resource{ID: "foreign", UserID: "someone-else", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png"}
	if err := db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	githubSkillHTTPRequest(t, router, http.MethodGet, "/api/ecommerce/download?resourceId=foreign", "", true, http.StatusNotFound)
	githubSkillHTTPRequest(t, router, http.MethodGet, "/api/ecommerce/download", "", true, http.StatusBadRequest)
}
