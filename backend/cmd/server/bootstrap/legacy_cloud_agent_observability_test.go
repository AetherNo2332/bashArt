package bootstrap

import (
	"context"
	"testing"
	"time"

	"yingce/backend/internal/correlation"
)

// TestCloudAgentObservabilityKeepsRequestTraceAcrossCheckpoint 守住两件事：
// 建 run 的请求 trace 必须随 checkpoint 冻结（恢复后仍能读回），失败事件必须
// 用它关联回同一次 HTTP 请求，而不是拿实体 run.ID 冒充 trace。
func TestCloudAgentObservabilityKeepsRequestTraceAcrossCheckpoint(t *testing.T) {
	s, _ := agentRunFixture(t)
	ctx := correlation.WithRequest(context.Background(), correlation.IDs{RequestID: "req-agent-trace", TraceID: "trace-agent-trace"})
	view, err := s.CreateCloudAgentRun(ctx, "user", agentTestRequest(), "")
	if err != nil {
		t.Fatalf("建 run 失败: %v", err)
	}
	run, state := reloadPiRun(t, s, view.ID)
	if state.RuntimeTraceID != "trace-agent-trace" || state.RuntimeRequestID != "req-agent-trace" {
		t.Fatalf("checkpoint 未冻结请求关联: trace=%q request=%q", state.RuntimeTraceID, state.RuntimeRequestID)
	}
	if state.RuntimeTraceID == run.ID {
		t.Fatalf("运行 trace 不能回退成实体 ID: %q", state.RuntimeTraceID)
	}

	if err := s.failCloudAgent(run, state, "模拟失败"); err != nil {
		t.Fatalf("记录失败失败: %v", err)
	}
	snapshot := s.observability.Snapshot(15 * time.Minute)
	if len(snapshot.RecentFailures) != 1 {
		t.Fatalf("应有一条失败观测，得到 %d", len(snapshot.RecentFailures))
	}
	failure := snapshot.RecentFailures[0]
	if failure.RunID != run.ID || failure.TraceID != "trace-agent-trace" {
		t.Fatalf("失败观测关联错误: run=%q trace=%q", failure.RunID, failure.TraceID)
	}
}
