package handler

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/feedback"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newTestFeedbackHandler(t *testing.T) (*gin.Engine, *model.User, *model.User) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open("file::memory:?cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.UserFeedback{}, &model.AuthSession{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	repo := repository.New(db)
	// These routes need only persisted sessions and feedback, not the full host.
	identity := auth.New(repo, nil, nil)
	t.Cleanup(func() { sqlDB, _ := db.DB(); _ = sqlDB.Close() })

	admin := &model.User{ID: "admin_u1", Username: "admin", Role: "admin", Status: "active", CreatedAt: time.Now()}
	user := &model.User{ID: "normal_u1", Username: "normal", Email: "normal@example.com", Role: "user", Status: "active", CreatedAt: time.Now()}

	if err := db.Create(admin).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(user).Error; err != nil {
		t.Fatal(err)
	}

	// Create sessions
	db.Create(&model.AuthSession{ID: "sess_admin", UserID: admin.ID, TokenHash: auth.HashToken("admin-tok"), CreatedAt: time.Now(), ExpiresAt: time.Now().Add(24 * time.Hour)})
	db.Create(&model.AuthSession{ID: "sess_user", UserID: user.ID, TokenHash: auth.HashToken("user-tok"), CreatedAt: time.Now(), ExpiresAt: time.Now().Add(24 * time.Hour)})

	r := gin.New()
	api := r.Group("/api")
	RegisterFeedbackRoutes(api, FeedbackPorts{Identity: identity, Feedback: feedback.New(feedbackHTTPTestStore{Repository: repo}, nil)})

	return r, admin, user
}

func TestFeedbackHTTPEndpoints(t *testing.T) {
	r, _, _ := newTestFeedbackHandler(t)

	// 1. Submit feedback
	payload := map[string]any{
		"type":        "bug",
		"title":       "测试反馈标题",
		"content":     "测试反馈正文内容描述详细信息",
		"contact":     "test@user.com",
		"attachments": "[]",
		"environment": "{}",
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/feedbacks", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "open_ai_canvas_session", Value: "sess_user.user-tok"})
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	var submitResp struct {
		Code int                `json:"code"`
		Data model.UserFeedback `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &submitResp); err != nil {
		t.Fatalf("decode submit response: %v", err)
	}
	if submitResp.Data.ID == "" || submitResp.Data.Title != "测试反馈标题" {
		t.Fatalf("unexpected feedback data: %+v", submitResp.Data)
	}

	// 2. User gets my feedbacks
	reqMy := httptest.NewRequest(http.MethodGet, "/api/feedbacks/my", nil)
	reqMy.AddCookie(&http.Cookie{Name: "open_ai_canvas_session", Value: "sess_user.user-tok"})
	wMy := httptest.NewRecorder()
	r.ServeHTTP(wMy, reqMy)

	if wMy.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", wMy.Code, wMy.Body.String())
	}

	// 3. Admin gets feedbacks
	reqAdmin := httptest.NewRequest(http.MethodGet, "/api/admin/feedbacks", nil)
	reqAdmin.AddCookie(&http.Cookie{Name: "open_ai_canvas_session", Value: "sess_admin.admin-tok"})
	wAdmin := httptest.NewRecorder()
	r.ServeHTTP(wAdmin, reqAdmin)

	if wAdmin.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", wAdmin.Code, wAdmin.Body.String())
	}

	// 4. Admin reply & patch
	patchPayload := map[string]any{
		"status":     "resolved",
		"adminReply": "已处理完毕",
	}
	patchBody, _ := json.Marshal(patchPayload)
	reqPatch := httptest.NewRequest(http.MethodPatch, "/api/admin/feedbacks/"+submitResp.Data.ID, bytes.NewReader(patchBody))
	reqPatch.Header.Set("Content-Type", "application/json")
	reqPatch.AddCookie(&http.Cookie{Name: "open_ai_canvas_session", Value: "sess_admin.admin-tok"})
	wPatch := httptest.NewRecorder()
	r.ServeHTTP(wPatch, reqPatch)

	if wPatch.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", wPatch.Code, wPatch.Body.String())
	}

	// 5. Admin archive feedback
	reqArchive := httptest.NewRequest(http.MethodPost, "/api/admin/feedbacks/"+submitResp.Data.ID+"/archive", nil)
	reqArchive.AddCookie(&http.Cookie{Name: "open_ai_canvas_session", Value: "sess_admin.admin-tok"})
	wArchive := httptest.NewRecorder()
	r.ServeHTTP(wArchive, reqArchive)

	if wArchive.Code != http.StatusOK {
		t.Fatalf("expected 200 on archive, got %d: %s", wArchive.Code, wArchive.Body.String())
	}

	// 6. Admin query with archived=true
	reqArchivedList := httptest.NewRequest(http.MethodGet, "/api/admin/feedbacks?archived=true", nil)
	reqArchivedList.AddCookie(&http.Cookie{Name: "open_ai_canvas_session", Value: "sess_admin.admin-tok"})
	wArchivedList := httptest.NewRecorder()
	r.ServeHTTP(wArchivedList, reqArchivedList)

	if wArchivedList.Code != http.StatusOK {
		t.Fatalf("expected 200 on query archived list, got %d: %s", wArchivedList.Code, wArchivedList.Body.String())
	}
}

type feedbackHTTPTestStore struct{ *repository.Repository }

func (s feedbackHTTPTestStore) ListAllFeedbacks(f feedback.FeedbackFilter) ([]model.UserFeedback, int64, error) {
	return s.Repository.ListAllFeedbacks(repository.FeedbackFilter{Type: f.Type, Status: f.Status, Keyword: f.Keyword, Archived: f.Archived, Page: f.Page, Limit: f.Limit})
}

// The embedded interfaces would panic if a typed nil reaches an actual call.
type productNilIdentity struct{ CurrentUserReader }
type productNilAnnouncement struct{ AnnouncementPort }
type productNilFeedback struct{ FeedbackPort }
type productNilReferral struct{ ReferralPort }

func TestProductRoutesRejectTypedNilPorts(t *testing.T) {
	var identity *productNilIdentity
	var announcements *productNilAnnouncement
	var feedbackPort *productNilFeedback
	var referralPort *productNilReferral
	cases := []struct {
		name, path string
		register   func(*gin.RouterGroup)
	}{
		{"announcement identity", "/announcements", func(r *gin.RouterGroup) {
			RegisterAnnouncementRoutes(r, AnnouncementPorts{Identity: identity, Announcements: &productNilAnnouncement{}}, nil)
		}},
		{"announcement domain", "/banner-announcements", func(r *gin.RouterGroup) {
			RegisterAnnouncementRoutes(r, AnnouncementPorts{Identity: &productNilIdentity{}, Announcements: announcements}, nil)
		}},
		{"feedback identity", "/feedbacks/my", func(r *gin.RouterGroup) {
			RegisterFeedbackRoutes(r, FeedbackPorts{Identity: identity, Feedback: &productNilFeedback{}})
		}},
		{"feedback domain", "/feedbacks/my", func(r *gin.RouterGroup) {
			RegisterFeedbackRoutes(r, FeedbackPorts{Identity: &productNilIdentity{}, Feedback: feedbackPort})
		}},
		{"referral identity", "/referral", func(r *gin.RouterGroup) {
			RegisterReferralRoutes(r, ReferralPorts{Identity: identity, Referral: &productNilReferral{}})
		}},
		{"referral domain", "/referral", func(r *gin.RouterGroup) {
			RegisterReferralRoutes(r, ReferralPorts{Identity: &productNilIdentity{}, Referral: referralPort})
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := gin.New()
			tc.register(r.Group("/api"))
			response := httptest.NewRecorder()
			r.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api"+tc.path, nil))
			if response.Code != http.StatusServiceUnavailable {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
		})
	}
}
