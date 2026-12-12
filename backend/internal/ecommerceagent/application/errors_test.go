package application

import (
	"errors"
	"fmt"
	"testing"

	"yingce/backend/internal/assets/resource"
	"yingce/backend/internal/ecommerceagent"
)

type missingRecordAdapterError struct {
	cause  error
	target error
}

func (e missingRecordAdapterError) Error() string        { return e.cause.Error() }
func (e missingRecordAdapterError) Unwrap() error        { return e.cause }
func (e missingRecordAdapterError) Is(target error) bool { return target == e.target }

func TestIsNotFoundPreservesOwnerAndAdapterErrors(t *testing.T) {
	cause := errors.New("store missing record")
	for _, target := range []error{ErrNotFound, ecommerceagent.ErrCreativeNotFound, resource.ErrNotFound} {
		t.Run(target.Error(), func(t *testing.T) {
			adapted := missingRecordAdapterError{cause: cause, target: target}
			for _, err := range []error{
				target,
				fmt.Errorf("operation: %w", target),
				fmt.Errorf("request: %w", adapted),
				errors.Join(errors.New("additional context"), target),
			} {
				if !IsNotFound(err) {
					t.Fatalf("missing-record identity lost: %v", err)
				}
			}
			wrapped := fmt.Errorf("request: %w", adapted)
			if !errors.Is(wrapped, cause) || !errors.Is(wrapped, target) {
				t.Fatalf("adapter must preserve cause and domain identity: %v", wrapped)
			}
			if IsNotFound(errors.New(target.Error())) {
				t.Fatal("matching text must not grant a missing-record identity")
			}
		})
	}
	for _, err := range []error{nil, cause, ErrUnavailable, ErrInsufficientCredits} {
		if IsNotFound(err) {
			t.Fatalf("unrelated error classified as missing: %v", err)
		}
	}
}
