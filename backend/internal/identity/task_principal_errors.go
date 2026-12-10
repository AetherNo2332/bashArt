package identity

import "errors"

var ErrTaskPrincipalUnavailable = errors.New("task principal: repository is unavailable")
var ErrTaskPrincipalAccount = errors.New("task principal: active account is required")
