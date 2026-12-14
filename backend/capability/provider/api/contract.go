// Package api is the narrow contract of capability/provider: the neutral Fetch
// request/response values and the outbound executor. Protocol adapter DTOs live
// in capability/protocol/api; provider's non-contract packages alias them.
package api

import "context"

// FetchRequest is the transport-neutral upstream request handed to the injected
// Fetch port. foundation/outbound is adapted to this shape only in assembly/.
type FetchRequest struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    []byte
}

// FetchResponse is the neutral upstream response.
type FetchResponse struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// ExecuteRequest is the trusted adapter's call to the neutral transport.
type ExecuteRequest struct {
	BaseURL      string
	Spec         RequestSpec
	ExtraHeaders map[string]string
}

// RequestSpec mirrors protocol.RequestSpec for the executor boundary without
// importing another capability's api package (the contract-edge guard forbids
// api -> api imports). The assembly adapter converts the two value shapes.
type RequestSpec struct {
	Method      string
	Path        string
	Headers     map[string]string
	Query       map[string][]string
	ContentType string
	Body        any
	Files       []RequestFilePart
}

// RequestFilePart mirrors the protocol multipart part declaration.
type RequestFilePart struct {
	Name      string
	Filename  string
	MIMEType  string
	Reference MediaReference
}

// MediaReference is the transport-facing minimal reference shape.
type MediaReference struct {
	ID       string
	URL      string
	DataURL  string
	Kind     string
	Role     string
	MIMEType string
}

// ExecuteResult is the bounded, redacted upstream response.
type ExecuteResult struct {
	Status  int
	Headers map[string]string
	Body    []byte
}

// Executor is the provider capability's neutral execution surface.
type Executor interface {
	Execute(ctx context.Context, request ExecuteRequest) (ExecuteResult, error)
}
