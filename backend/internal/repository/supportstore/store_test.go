package supportstore

import (
	"errors"
	"fmt"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
)

type supportStoreTestError struct{ cause error }

func (e *supportStoreTestError) Error() string { return "store diagnostic: " + e.cause.Error() }
func (e *supportStoreTestError) Unwrap() error { return e.cause }

func TestMapErrorsPreserveCause(t *testing.T) {
	cases := []struct {
		name           string
		convert        func(error) error
		source, domain error
	}{
		{"announcement missing", MapAnnouncementError, gorm.ErrRecordNotFound, announcement.ErrNotFound},
		{"announcement draft", MapAnnouncementError, repository.ErrAnnouncementImageDraftUnavailable, announcement.ErrImageDraftUnavailable},
		{"announcement reference", MapAnnouncementError, repository.ErrAnnouncementImageReferenced, announcement.ErrImageReferenced},
		{"referral missing", MapReferralError, gorm.ErrRecordNotFound, referral.ErrNotFound},
		{"referral collision", MapReferralError, repository.ErrReferralCodeTaken, referral.ErrCodeTaken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diagnostic := &supportStoreTestError{cause: tc.source}
			original := fmt.Errorf("persistence operation: %w", diagnostic)
			mapped := tc.convert(original)
			if mapped.Error() != original.Error() {
				t.Fatalf("error text changed: %q", mapped.Error())
			}
			if !errors.Is(mapped, tc.domain) || !errors.Is(mapped, tc.source) {
				t.Fatal("domain or persistence sentinel lost")
			}
			var found *supportStoreTestError
			if !errors.As(mapped, &found) || found != diagnostic {
				t.Fatal("original diagnostic error lost")
			}
		})
	}
	original := errors.New("unmapped")
	for _, convert := range []func(error) error{MapAnnouncementError, MapReferralError} {
		if convert(nil) != nil || convert(original) != original {
			t.Fatal("unmapped error changed")
		}
	}
}
