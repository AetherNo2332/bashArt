package bootstrap

import (
	"errors"
	"fmt"
	"gorm.io/gorm"
	"testing"
	"yingce/backend/internal/announcement"
	"yingce/backend/internal/referral"
	"yingce/backend/internal/repository"
)

type productStoreTestError struct{ cause error }

func (e *productStoreTestError) Error() string { return "store diagnostic: " + e.cause.Error() }
func (e *productStoreTestError) Unwrap() error { return e.cause }

func TestProductStoreMappingPreservesCause(t *testing.T) {
	cases := []struct {
		name           string
		convert        func(error) error
		source, domain error
	}{
		{"announcement missing", announcementStoreError, gorm.ErrRecordNotFound, announcement.ErrNotFound},
		{"announcement draft", announcementStoreError, repository.ErrAnnouncementImageDraftUnavailable, announcement.ErrImageDraftUnavailable},
		{"announcement reference", announcementStoreError, repository.ErrAnnouncementImageReferenced, announcement.ErrImageReferenced},
		{"referral missing", referralStoreError, gorm.ErrRecordNotFound, referral.ErrNotFound},
		{"referral collision", referralStoreError, repository.ErrReferralCodeTaken, referral.ErrCodeTaken},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diagnostic := &productStoreTestError{cause: tc.source}
			original := fmt.Errorf("persistence operation: %w", diagnostic)
			mapped := tc.convert(original)
			if mapped.Error() != original.Error() {
				t.Fatalf("error text changed: %q", mapped.Error())
			}
			if !errors.Is(mapped, tc.domain) || !errors.Is(mapped, tc.source) {
				t.Fatal("domain or persistence sentinel lost")
			}
			var found *productStoreTestError
			if !errors.As(mapped, &found) || found != diagnostic {
				t.Fatal("original diagnostic error lost")
			}
		})
	}
	original := errors.New("unmapped")
	for _, convert := range []func(error) error{announcementStoreError, referralStoreError} {
		if convert(nil) != nil || convert(original) != original {
			t.Fatal("unmapped error changed")
		}
	}
}

func TestProductRuntimeMissingDependencies(t *testing.T) {
	domains := newProductSupportRuntime(nil, nil)
	if _, err := domains.Announcement.ActiveBannerAnnouncements(); err == nil {
		t.Fatal("announcement missing store accepted")
	}
	if _, err := domains.Feedback.MyFeedbacks(nil); err == nil {
		t.Fatal("feedback missing store accepted")
	}
	if _, err := domains.Referral.ReferralAvailable(nil); err == nil {
		t.Fatal("referral missing store accepted")
	}
}
