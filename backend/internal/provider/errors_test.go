package provider

import (
	"errors"
	"net/http"
	"testing"

	"yingce/backend/internal/generation"
)

func TestErrorMappingKeepsStableUserText(t *testing.T) {
	httpErr := HTTPError{StatusCode: http.StatusUnauthorized, Body: `{"message":"requested resource not granted"}`}
	if got := httpErr.Error(); got != VolcengineSpeechResourceDeniedMessage {
		t.Fatalf("HTTPError.Error() = %q", got)
	}
	if got := SafeLogError(httpErr); got != "上游 HTTP 401" {
		t.Fatalf("SafeLogError() = %q, want status summary", got)
	}
	if got := SafeLogError(nil); got != "" {
		t.Fatalf("SafeLogError(nil) = %q", got)
	}
	code, message, failed := ResponseBusinessFailure([]byte(`{"code":4001,"message":"bad input"}`))
	if !failed || code != "4001" || message != "bad input" {
		t.Fatalf("ResponseBusinessFailure = (%q, %q, %v)", code, message, failed)
	}
	if _, _, failed := ResponseBusinessFailure([]byte(`{"code":0}`)); failed {
		t.Fatal("successful payload must not be reported as business failure")
	}
}

func TestErrorDetailRejectsSecretsAndHTML(t *testing.T) {
	if got := ErrorDetail(`{"error":{"message":"api key sk-secret"}}`); got != "" {
		t.Fatalf("secret detail = %q, want empty", got)
	}
	if got := ErrorDetail(`<html>gateway</html>`); got != "" {
		t.Fatalf("html detail = %q, want empty", got)
	}
	if got := ErrorDetail(`{"message":"unsupported parameter"}`); got != "unsupported parameter" {
		t.Fatalf("plain detail = %q", got)
	}
}

func TestErrorTypeAliasesSupportErrorsAs(t *testing.T) {
	var target HTTPError
	err := error(HTTPError{StatusCode: http.StatusBadGateway})
	if !errors.As(err, &target) || target.StatusCode != http.StatusBadGateway {
		t.Fatalf("errors.As() failed: %+v", target)
	}
	if _, ok := PayloadErrorCategory("insufficient balance"); !ok {
		t.Fatal("quota payload must be categorized")
	}
	if _, ok := PayloadErrorCategory(""); ok {
		t.Fatal("empty payload must not be categorized")
	}
	if got := UserFacingErrorMessage(generation.StatePendingError{TaskID: "t1"}); got == "" {
		t.Fatal("pending error should have user-facing text")
	}
}
