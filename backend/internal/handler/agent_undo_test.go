package handler

import "testing"

// Agent/后端运行造成的画布修改不再可由客户端撤销：旧路由必须保持未注册。
func TestAgentRunUndoRouteRemoved(t *testing.T) {
	call, _, _ := workspaceHTTPFixture(t)
	for _, authenticated := range []bool{false, true} {
		w := call("POST", "/api/agent/runs/run-any/undo", `{}`, authenticated)
		if w.Code != 404 {
			t.Fatalf("authenticated=%v: removed undo route returned %d %s", authenticated, w.Code, w.Body)
		}
	}
}
