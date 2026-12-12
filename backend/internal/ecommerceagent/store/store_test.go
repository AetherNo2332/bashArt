package store

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"

	"yingce/backend/internal/ecommerceagent"
	agentapp "yingce/backend/internal/ecommerceagent/application"
	"yingce/backend/internal/repository"
)

func TestMapErrorMapsAgentSentinels(t *testing.T) {
	tests := []struct {
		name  string
		cause error
		want  error
	}{
		{"record not found", gorm.ErrRecordNotFound, agentapp.ErrNotFound},
		{"insufficient credits", repository.ErrInsufficientCredits, agentapp.ErrInsufficientCredits},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cause := fmt.Errorf("%s: %w", tt.name, tt.cause)
			mapped := MapError(cause)
			if !errors.Is(mapped, tt.want) || !errors.Is(mapped, cause) {
				t.Fatalf("mapped error = %v, want %v with cause", mapped, tt.want)
			}
		})
	}
	unrelated := errors.New("database offline")
	if got := MapError(unrelated); got != unrelated {
		t.Fatalf("unrelated error changed: %v", got)
	}
	if MapError(nil) != nil {
		t.Fatal("nil error changed")
	}
}

func TestMapCreativeErrorPreservesSingleCause(t *testing.T) {
	cause := fmt.Errorf("query failed: %w", gorm.ErrRecordNotFound)
	mapped := MapCreativeError(cause)
	if mapped.Error() != cause.Error() || errors.Unwrap(mapped) != cause {
		t.Fatal("original text or single cause changed")
	}
	if !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, ecommerceagent.ErrCreativeNotFound) {
		t.Fatal("missing source or domain sentinel")
	}
	other := errors.New("database offline")
	if MapCreativeError(other) != other || MapCreativeError(nil) != nil {
		t.Fatal("unrelated error changed")
	}
}

func TestNewTaskCreateHookNil(t *testing.T) {
	if got := NewTaskCreateHook(nil); got != nil {
		t.Fatalf("nil binding hook produced %v", got)
	}
}
