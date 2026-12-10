package channeladmin

import (
	"context"
	"encoding/json"
)

// ModelTestRequest carries the deliberately task-free provider probe. Capability
// profiles travel separately because generation.Input excludes them from JSON.
type ModelTestRequest struct {
	UserID          string
	ChannelID       string
	Capability      string
	Model           string
	VideoSeconds    int
	ProxyURL        string
	Input           json.RawMessage
	ImageCapability json.RawMessage
	VideoCapability json.RawMessage
}

// ModelTestPort executes one real provider request with the existing runtime's
// analytics, concurrency and circuit policy. It must not create a task or order.
type ModelTestPort interface {
	RunAdminModelTest(context.Context, ModelTestRequest) error
}
