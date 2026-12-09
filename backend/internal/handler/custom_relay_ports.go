package handler

// CustomRelayMessagePort projects user-visible errors without changing upstream
// request bytes, successful response bodies or stream delivery.
type CustomRelayMessagePort interface {
	UserFacingErrorMessage(error) string
	InterceptResponseText(string) string
}

type CustomRelayPorts struct {
	Identity CurrentUserReader
	Messages CustomRelayMessagePort
}
