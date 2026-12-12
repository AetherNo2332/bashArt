package generation

import (
	"errors"
	"net/http"
)

// ProviderRejectedSubmission reports an explicit rejection. Timeouts, throttling
// and server failures can still represent accepted work with upstream charges.
func ProviderRejectedSubmission(err error) bool {
	status := 0
	var upstream HTTPError
	if errors.As(err, &upstream) {
		status = upstream.StatusCode
	} else {
		return false
	}
	switch status {
	case http.StatusRequestTimeout, http.StatusTooEarly, http.StatusTooManyRequests:
		return false
	}
	return status >= 400 && status < 500
}
