package bootstrap

import (
	"errors"
	"testing"
	"yingce/backend/internal/kernel"
)

func TestStep17PortClassificationPreservesCauseAndPublicMessage(t *testing.T) {
	kind := errors.New("internal classification")
	cause := kernel.BadAuthRequest("请先回答当前问题")
	wrapped := step17Classify(kind, cause)
	if wrapped.Error() != cause.Error() || !errors.Is(wrapped, kind) || !errors.Is(wrapped, cause) {
		t.Fatalf("classification changed cause/text: %v", wrapped)
	}
	var typed *kernel.AppError
	if !errors.As(wrapped, &typed) || typed != cause {
		t.Fatal("classification lost original typed error")
	}
	if step17Classify(kind, nil) != nil {
		t.Fatal("nil cause became an error")
	}
}
