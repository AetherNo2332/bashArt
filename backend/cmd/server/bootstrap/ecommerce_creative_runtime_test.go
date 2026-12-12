package bootstrap

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"testing"
	"yingce/backend/internal/ecommerceagent"
)

func TestEcommerceCreativeErrorPreservesSingleCause(t *testing.T) {
	cause := fmt.Errorf("query failed: %w", gorm.ErrRecordNotFound)
	mapped := mapEcommerceCreativeError(cause)
	if mapped.Error() != cause.Error() || errors.Unwrap(mapped) != cause {
		t.Fatal("original text or single cause changed")
	}
	if !errors.Is(mapped, gorm.ErrRecordNotFound) || !errors.Is(mapped, ecommerceagent.ErrCreativeNotFound) {
		t.Fatal("missing source or domain sentinel")
	}
	other := errors.New("database offline")
	if mapEcommerceCreativeError(other) != other || mapEcommerceCreativeError(nil) != nil {
		t.Fatal("unrelated error changed")
	}
}
