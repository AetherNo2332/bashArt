package message

import (
	"context"

	"yingce/backend/internal/model"
)

// HostPorts adapts composition callbacks to the admission and scope ports.
// Every field is required; a nil callback fails closed through Service.Ready.
type HostPorts struct {
	PrepareFn   func(context.Context, string, Request, string, string) (Admission, error)
	FrozenFn    func(*model.CloudAgentExecution) (Request, error)
	NormalizeFn func(string, *Request) error
	AuthorizeFn func(string, Request) (string, error)
	ValidateFn  func(*Request, bool) error
}

var _ AdmissionPort = HostPorts{}
var _ ScopePort = HostPorts{}

func (p HostPorts) PrepareMessageRun(ctx context.Context, userID string, request Request, parentID, origin string) (Admission, error) {
	return p.PrepareFn(ctx, userID, request, parentID, origin)
}

func (p HostPorts) FrozenRunRequest(run *model.CloudAgentExecution) (Request, error) {
	return p.FrozenFn(run)
}

func (p HostPorts) NormalizeAgentRequestScope(userID string, request *Request) error {
	return p.NormalizeFn(userID, request)
}

func (p HostPorts) AuthorizeMessage(userID string, request Request) (string, error) {
	return p.AuthorizeFn(userID, request)
}

func (p HostPorts) ValidateRequest(request *Request, inherited bool) error {
	return p.ValidateFn(request, inherited)
}
