package application

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"yingce/backend/internal/model"
)

func TestAppendProjectLogKeepsTraceAndPersistenceError(t *testing.T) {
	cause := errors.New("write failed")
	detail := strings.Repeat("文", 1400)
	var row *model.TaskLog
	err := AppendProjectLog(ProjectLogPorts{
		Task: func(id string) (*model.Task, error) {
			if id != "task" {
				t.Fatalf("task lookup = %q", id)
			}
			return &model.Task{TraceID: "trace", RequestID: "request"}, nil
		},
		Append: func(value *model.TaskLog) error { row = value; return cause },
	}, "user", "task", "warn", "message", detail)
	if err != cause || row == nil || row.ID == "" || row.UserID != "user" || row.TaskID != "task" || row.TraceID != "trace" || row.RequestID != "request" || row.Level != "warn" || row.Message != "message" {
		t.Fatalf("log = %+v, error = %v", row, err)
	}
	if row.Payload != TruncateLogPayload(detail, 4000) || !utf8.ValidString(row.Payload) {
		t.Fatalf("UTF8/byte truncation changed: %q", row.Payload)
	}
}

func TestAppendProjectLogMetadataIsBestEffort(t *testing.T) {
	for _, taskID := range []string{"", "missing"} {
		for _, lookupErr := range []error{nil, errors.New("read failed")} {
			reads, writes := 0, 0
			err := AppendProjectLog(ProjectLogPorts{
				Task: func(string) (*model.Task, error) { reads++; return nil, lookupErr },
				Append: func(row *model.TaskLog) error {
					writes++
					if row.TraceID != "" || row.RequestID != "" || row.Payload != "detail" {
						t.Fatalf("unexpected metadata: %+v", row)
					}
					return nil
				},
			}, "user", taskID, "info", "message", "detail")
			wantReads := 1
			if taskID == "" {
				wantReads = 0
			}
			if err != nil || reads != wantReads || writes != 1 {
				t.Fatalf("read/write = %d/%d, err = %v", reads, writes, err)
			}
		}
	}
	if err := AppendProjectLog(ProjectLogPorts{}, "", "", "", "", ""); err != ErrUnavailable {
		t.Fatalf("missing dependencies = %v", err)
	}
}
