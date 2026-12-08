package handler

import (
	"net/http/httptest"
	"testing"

	"yingce/backend/internal/service"

	"github.com/gin-gonic/gin"
)

// 公共读面路由与查询解析（PR189 D1）：路由必须与 openapi.yaml 的
// /canvas-projects/{id}/events 一致；数字解析留在 HTTP 层，合同规则在域层。
// 装配断言走 RegisterCanvasAPI（公开 /api 合同入口，路由已在其中注册）。

func TestCanvasEventsRouteIsRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterCanvasAPI(router.Group("/api"), &service.Service{}, testCanvasAPIPorts(t, nil, &service.Service{}))
	for _, route := range router.Routes() {
		if route.Method == "GET" && route.Path == "/api/canvas-projects/:id/events" {
			return
		}
	}
	t.Fatal("missing route: GET /api/canvas-projects/:id/events")
}

func TestParseCanvasEventsQueryAcceptsContractParameters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest("GET", "/api/canvas-projects/canvas/events?after=7&epoch=epoch-1&limit=50", nil)
	after, epoch, limit, err := parseCanvasEventsQuery(ctx)
	if err != nil || after != 7 || epoch != "epoch-1" || limit != 50 {
		t.Fatalf("parseCanvasEventsQuery = %d %q %d %v", after, epoch, limit, err)
	}
	// 缺省参数按零值透传，由 commands 域回退默认（limit=200）并裁决 epoch 规则。
	// gin Context 会把首次 c.Query 的结果缓存在 queryCache（仅 Context.Reset
	// 清空），单独替换 c.Request 不会失效缓存，故每个子用例用全新 context。
	ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/api/canvas-projects/canvas/events", nil)
	after, epoch, limit, err = parseCanvasEventsQuery(ctx)
	if err != nil || after != 0 || epoch != "" || limit != 0 {
		t.Fatalf("defaults = %d %q %d %v", after, epoch, limit, err)
	}
	ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/api/canvas-projects/canvas/events?after=x", nil)
	if _, _, _, err = parseCanvasEventsQuery(ctx); err == nil {
		t.Fatal("malformed after was accepted")
	}
	ctx, _ = gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/api/canvas-projects/canvas/events?limit=y", nil)
	if _, _, _, err = parseCanvasEventsQuery(ctx); err == nil {
		t.Fatal("malformed limit was accepted")
	}
}
