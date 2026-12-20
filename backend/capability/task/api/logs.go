package api

import (
	"encoding/json"
	"time"
)

// Task log pagination follows the task listing convention: page is 1-based;
// zero takes the default and a negative value is ErrInvalid. A zero page_size
// takes the default; an explicit page_size outside 1..MaxTaskLogPageSize is
// ErrInvalid. A page past the last match is an empty page with the true total,
// never an error.
const (
	DefaultTaskLogPageSize = 50
	MaxTaskLogPageSize     = 200
)

// TaskLogQuery narrows one owner-scoped page of a task's durable run log. The
// log rows are ordered newest first (created_at DESC, id DESC) so the first
// page carries the most recent facts.
type TaskLogQuery struct {
	Page     int `json:"page,omitempty"`
	PageSize int `json:"page_size,omitempty"`
}

// TaskLogEntry is one durable row of the task_logs table. Payload is the
// stored payload_json only when it decodes as JSON and is not the empty object;
// a malformed stored payload never hides the message row. Level is the stored
// vocabulary (info, warn or error for rows written by this project).
type TaskLogEntry struct {
	ID        string          `json:"id"`
	Level     string          `json:"level"`
	Message   string          `json:"message"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
}

// TaskLogPage is one owner-scoped page of task logs. Items is never nil (an
// empty page is []). Total is the number of rows for the task before
// pagination.
type TaskLogPage struct {
	Items    []TaskLogEntry `json:"items"`
	Total    int64          `json:"total"`
	Page     int            `json:"page"`
	PageSize int            `json:"page_size"`
}
