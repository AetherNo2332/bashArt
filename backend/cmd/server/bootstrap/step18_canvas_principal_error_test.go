package bootstrap

import (
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/access/modelaccess"
	"yingce/backend/internal/authz"
	"yingce/backend/internal/kernel"
)

func TestCanvasPrincipalDenialPreservesCause(t *testing.T) {
	for _, cause := range []error{modelaccess.ErrAccountRequired, modelaccess.ErrUnsupportedRole, authz.ErrInvalidUserFacts, authz.ErrAccountNotActive} {
		err := step17CanvasPrincipalError(fmt.Errorf("account projection: %w", cause))
		var public *kernel.AppError
		if !errors.Is(err, cause) || !errors.As(err, &public) || public.Status != 403 {
			t.Fatalf("denial %v: %v", cause, err)
		}
	}
	conflict := kernel.AgentUndoConflict("conflict", nil)
	if step17CanvasPrincipalError(conflict) != conflict {
		t.Fatal("undo conflict identity changed")
	}
	cause := errors.New("database failure")
	if step17CanvasPrincipalError(cause) != cause {
		t.Fatal("unknown failure was reclassified as an account denial")
	}
}
