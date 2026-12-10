package mediaflow

import (
	"context"
	"encoding/json"
	"yingce/backend/internal/identity"
	"yingce/backend/internal/model"
)

// StoryboardTaskHost is bound to the caller's transaction before registration.
type StoryboardTaskHost interface {
	Register(*model.CloudAgentExecution, string, Plan, *model.Task) error
	PrepareInput(context.Context, identity.Principal, json.RawMessage, json.RawMessage) (json.RawMessage, error)
	Materialize(*model.Task) error
}

// StoryboardTasksAvailable rejects typed nil implementations at composition boundaries.
func StoryboardTasksAvailable(host StoryboardTaskHost) bool { return !missing(host) }
