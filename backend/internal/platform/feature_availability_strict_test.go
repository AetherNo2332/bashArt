package platform

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/policysettings"
	"yingce/backend/internal/repository"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newFeatureService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	return New(repository.New(db), nil, nil), db
}

func TestFeatureAvailabilityRejectsUnknownField(t *testing.T) {
	svc, db := newFeatureService(t)
	if err := db.Create(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: `{"agentSubagentsEnabled":true}`}).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := svc.FeatureAvailability(); err == nil {
		t.Fatal("unknown field accepted")
	} else {
		var invalid *policysettings.ErrInvalidSetting
		if !errors.As(err, &invalid) || invalid.Field != "agentSubagentsEnabled" {
			t.Fatalf("error = %v", err)
		}
	}
}

func TestFeatureAvailabilityRejectsEmptyAndNull(t *testing.T) {
	for _, raw := range []string{"", "   ", "null"} {
		svc, db := newFeatureService(t)
		if err := db.Create(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: raw}).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := svc.FeatureAvailability(); err == nil {
			t.Fatalf("payload %q accepted", raw)
		}
	}
}

func TestFeatureAvailabilityDefaultsAndCatalog(t *testing.T) {
	svc, _ := newFeatureService(t)
	public, err := svc.FeatureAvailability()
	if err != nil {
		t.Fatal(err)
	}
	if public.Configured || !public.ShortDramaEnabled || public.FrontendModelsEnabled {
		t.Fatalf("defaults = %#v", public)
	}
	if len(public.Catalog) == 0 || public.Revision != 0 {
		t.Fatalf("catalog/revision = %#v / %d", public.Catalog, public.Revision)
	}
}
