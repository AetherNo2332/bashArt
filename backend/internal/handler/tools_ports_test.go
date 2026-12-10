package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/auth"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/tools"

	"github.com/gin-gonic/gin"
)

var _ ToolPort = (*tools.Service)(nil)

type toolUserReaderStub struct {
	cookie string
	err    error
}

func (s *toolUserReaderStub) CurrentUser(cookie string) (*model.User, error) {
	s.cookie = cookie
	if s.err != nil {
		return nil, s.err
	}
	return &model.User{ID: "alice"}, nil
}

type toolPortStub struct {
	calls    []string
	userID   string
	toolID   int64
	favorite bool
	list     tools.ToolListRequest
	mutation tools.ToolMutationRequest
	err      error
}

func (s *toolPortStub) List(userID string, req tools.ToolListRequest) (*tools.ToolList, error) {
	s.calls = append(s.calls, "list")
	s.userID, s.list = userID, req
	return &tools.ToolList{Tools: []tools.ToolSummary{{ID: 7, Label: "sample"}}}, s.err
}

func (s *toolPortStub) Detail(userID string, toolID int64) (*tools.ToolItem, error) {
	s.calls = append(s.calls, "detail")
	s.userID, s.toolID = userID, toolID
	return &tools.ToolItem{ID: toolID, Prompt: "film"}, s.err
}

func (s *toolPortStub) Create(userID string, req tools.ToolMutationRequest) (*tools.ToolItem, error) {
	s.calls = append(s.calls, "create")
	s.userID, s.mutation = userID, req
	return &tools.ToolItem{ID: 7, Cover: req.Cover, ExtraInfo: req.ExtraInfo, Prompt: req.Prompt}, s.err
}

func (s *toolPortStub) SetFavorite(userID string, toolID int64, favorite bool) (*tools.ToolItem, error) {
	s.calls = append(s.calls, "favorite")
	s.userID, s.toolID, s.favorite = userID, toolID, favorite
	return &tools.ToolItem{ID: toolID, Favorited: favorite}, s.err
}

func (s *toolPortStub) Delete(userID string, toolID int64) error {
	s.calls = append(s.calls, "delete")
	s.userID, s.toolID = userID, toolID
	return s.err
}

func serveToolPortRequest(users CurrentUserReader, port ToolPort, method, path, body string) *httptest.ResponseRecorder {
	router := gin.New()
	RegisterToolRoutes(router.Group("/api"), users, port)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: "tool-session"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestToolRoutesUseNarrowPorts(t *testing.T) {
	cases := []struct {
		method string
		path   string
		body   string
		call   string
	}{
		{http.MethodGet, "/api/tools?page=2&pageSize=3&scope=custom&type=style&tag=film&search=scene", "", "list"},
		{http.MethodGet, "/api/tools/7", "", "detail"},
		{http.MethodPost, "/api/tools", `{"type":"style","label":"sample","prompt":"film","cover":"/api/resources/cover/file","mediaUrl":"/api/resources/media/file","extraInfo":["/api/resources/extra/file"],"visibility":"private","ownerId":"bob"}`, "create"},
		{http.MethodPost, "/api/tools/7/favorite", "", "favorite"},
		{http.MethodDelete, "/api/tools/7/favorite", "", "favorite"},
		{http.MethodDelete, "/api/tools/7", "", "delete"},
	}
	for _, tc := range cases {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			users, port := &toolUserReaderStub{}, &toolPortStub{}
			response := serveToolPortRequest(users, port, tc.method, tc.path, tc.body)
			if response.Code != http.StatusOK || !reflect.DeepEqual(port.calls, []string{tc.call}) || port.userID != "alice" {
				t.Fatalf("status = %d, calls = %v, user = %q, body = %s", response.Code, port.calls, port.userID, response.Body)
			}
			if users.cookie != "tool-session" {
				t.Fatalf("identity cookie = %q", users.cookie)
			}
			switch tc.call {
			case "list":
				want := tools.ToolListRequest{Page: 2, PageSize: 3, Scope: "custom", Type: "style", Tag: "film", Search: "scene"}
				if port.list != want {
					t.Fatalf("list request = %+v, want %+v", port.list, want)
				}
			case "create":
				want := tools.ToolMutationRequest{
					Type: "style", Label: "sample", Prompt: "film", Visibility: "private",
					Cover: "/api/resources/cover/file", MediaURL: "/api/resources/media/file",
					ExtraInfo: []string{"/api/resources/extra/file"},
				}
				if !reflect.DeepEqual(port.mutation, want) {
					t.Fatalf("mutation = %+v, want %+v", port.mutation, want)
				}
				var envelope struct {
					Code int            `json:"code"`
					Data tools.ToolItem `json:"data"`
				}
				if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil ||
					envelope.Code != 0 || envelope.Data.ID != 7 || envelope.Data.Cover != want.Cover || envelope.Data.Prompt != want.Prompt {
					t.Fatalf("response = %s, error = %v", response.Body, err)
				}
			default:
				if port.toolID != 7 || port.favorite != (tc.method == http.MethodPost) {
					t.Fatalf("tool ID = %d, favorite = %v", port.toolID, port.favorite)
				}
			}
		})
	}
}

func TestToolRoutesRejectAnonymousBeforeDomainCalls(t *testing.T) {
	cases := []struct{ method, path string }{
		{http.MethodGet, "/api/tools"},
		{http.MethodGet, "/api/tools/7"},
		{http.MethodPost, "/api/tools"},
		{http.MethodPost, "/api/tools/7/favorite"},
		{http.MethodDelete, "/api/tools/7/favorite"},
		{http.MethodDelete, "/api/tools/7"},
	}
	for _, tc := range cases {
		users := &toolUserReaderStub{err: kernel.Unauthorized("请先登录")}
		port := &toolPortStub{}
		response := serveToolPortRequest(users, port, tc.method, tc.path, "{")
		if response.Code != http.StatusUnauthorized || len(port.calls) != 0 ||
			!strings.Contains(response.Body.String(), "请先登录") {
			t.Fatalf("%s %s status = %d, calls = %v, body = %s", tc.method, tc.path, response.Code, port.calls, response.Body)
		}
	}
}

func TestToolRoutesRejectInvalidInputBeforeDomainCalls(t *testing.T) {
	cases := []struct{ method, path, body string }{
		{http.MethodGet, "/api/tools?page=bad", ""},
		{http.MethodGet, "/api/tools/0", ""},
		{http.MethodGet, "/api/tools/9223372036854775808", ""},
		{http.MethodDelete, "/api/tools/-1", ""},
		{http.MethodPost, "/api/tools/bad/favorite", ""},
		{http.MethodDelete, "/api/tools/0/favorite", ""},
		{http.MethodPost, "/api/tools", "{"},
		{http.MethodPost, "/api/tools", `{"prompt":"` + strings.Repeat("a", 64<<10) + `"}`},
	}
	for _, tc := range cases {
		port := &toolPortStub{}
		response := serveToolPortRequest(&toolUserReaderStub{}, port, tc.method, tc.path, tc.body)
		if response.Code != http.StatusBadRequest || len(port.calls) != 0 {
			t.Fatalf("%s %s status = %d, calls = %v, body = %s", tc.method, tc.path, response.Code, port.calls, response.Body)
		}
	}
}

func TestToolRoutesPreserveDomainErrorProjection(t *testing.T) {
	cases := []struct {
		method string
		path   string
		body   string
		err    error
		status int
	}{
		{http.MethodPost, "/api/tools", `{}`, kernel.BadAuthRequest("预览资源尚未上传完成"), http.StatusBadRequest},
		{http.MethodGet, "/api/tools/7", "", kernel.NotFound("工具不存在"), http.StatusNotFound},
		{http.MethodDelete, "/api/tools/7", "", kernel.Forbidden("无权删除"), http.StatusForbidden},
	}
	for _, tc := range cases {
		port := &toolPortStub{err: tc.err}
		response := serveToolPortRequest(&toolUserReaderStub{}, port, tc.method, tc.path, tc.body)
		if response.Code != tc.status || !strings.Contains(response.Body.String(), tc.err.Error()) {
			t.Fatalf("status = %d, body = %s", response.Code, response.Body)
		}
	}
}
