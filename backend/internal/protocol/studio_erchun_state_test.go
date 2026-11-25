package protocol

import (
	"context"
	"testing"
)

func TestStudioErchunStageMapping(t *testing.T) {
	a := officialPackageAdapter(t, "studio-erchun-seedance-series.yingce-plugin", "erchun-sd-94b846d410c8")
	for _, c := range []struct {
		raw    string
		status Status
		stage  string
	}{
		{`{"id":"same-task","status":"queued"}`, StatusPending, "上游排队中"},
		{`{"id":"same-task","status":"in_progress"}`, StatusProcessing, "上游生成中"},
		{`{"id":"same-task","status":"completed"}`, StatusSucceeded, "上游已完成，正在同步结果"},
		{`{"id":"same-task","status":"failed","error":{"message":"provider failure"}}`, StatusFailed, "正在同步上游状态"},
	} {
		got, err := a.ParsePoll(context.Background(), PollContext{TaskID: "same-task"}, []byte(c.raw))
		if err != nil || got.Status != c.status || got.Stage != c.stage || got.TaskID != "same-task" {
			t.Fatalf("state=%#v err=%v", got, err)
		}
		if got.Status == StatusFailed && got.Message != "provider failure" {
			t.Fatal("provider failure lost")
		}
	}
}
