package channelstore

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/repository"
)

func TestMapRuntimeStoreErrorKeepsChannelSentinels(t *testing.T) {
	cases := []struct {
		cause  error
		target error
	}{
		{gorm.ErrRecordNotFound, channeladmin.ErrChannelNotFound},
		{repository.ErrChannelModelPriceConflict, channeladmin.ErrPriceConflict},
		{repository.ErrChannelOrderChanged, channeladmin.ErrOrderChanged},
	}
	for _, item := range cases {
		mapped := mapRuntimeStoreError(item.cause)
		if !errors.Is(mapped, item.target) || !errors.Is(mapped, item.cause) {
			t.Fatalf("mapRuntimeStoreError(%v) = %v, want both %v and cause", item.cause, mapped, item.target)
		}
	}
	plain := errors.New("plain")
	if mapped := mapRuntimeStoreError(plain); mapped != plain {
		t.Fatalf("plain error changed: %v", mapped)
	}
}
