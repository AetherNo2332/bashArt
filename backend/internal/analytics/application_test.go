package analytics

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
)

// Unused methods remain absent at runtime: embedded nil interfaces panic if a
// denied request reaches a store, making authorization ordering observable.
type applicationProbeStore struct {
	OverviewStore
	LogStore
	PricingStore
	ActivityStore
	log           *model.ApiCallLog
	media         TaskMedia
	resource      *model.Resource
	taskReads     int
	resourceReads int
	exportReads   int
	saved         *model.ModelPricing
	pricingError  error
	pricing       *model.ModelPricing
}

func (s *applicationProbeStore) APICallLog(string) (*model.ApiCallLog, error) { return s.log, nil }
func (s *applicationProbeStore) TaskMedia(string) (TaskMedia, error) {
	s.taskReads++
	return s.media, nil
}
func (s *applicationProbeStore) ResourceForUser(owner, id string) (*model.Resource, error) {
	s.resourceReads++
	return s.resource, nil
}
func (s *applicationProbeStore) ExportAPICallLogs(LogFilter, int) ([]model.ApiCallLog, error) {
	s.exportReads++
	return nil, errors.New("unexpected export")
}
func (s *applicationProbeStore) ModelPricingByID(string) (*model.ModelPricing, error) {
	return s.pricing, s.pricingError
}
func (s *applicationProbeStore) SaveModelPricing(row *model.ModelPricing) error {
	s.saved = row
	return s.pricingError
}

type applicationProbeMedia struct {
	calls   int
	purpose assets.AccessPurpose
}

func (h *applicationProbeMedia) OpenStoredResourceRange(string, *model.Resource, string) (*assets.ResourceStream, error) {
	h.calls++
	return &assets.ResourceStream{}, nil
}
func (h *applicationProbeMedia) PrepareStoredResourceDelivery(_ string, _ *model.Resource, options assets.AccessOptions, _ string) (*assets.ResourceDelivery, error) {
	h.calls++
	h.purpose = options.Purpose
	return &assets.ResourceDelivery{}, nil
}

func applicationProbeDeps(store *applicationProbeStore, media *applicationProbeMedia) ApplicationDeps {
	return ApplicationDeps{Overview: store, Logs: store, Pricing: store, Activity: store, Media: media,
		RequireAdmin: func(actor *model.User) error {
			if actor == nil || actor.Role != model.UserRoleAdmin {
				return errors.New("denied")
			}
			return nil
		},
		Semantics: ApplicationSemantics{CreditCost: func(model.BillingOrder) (*int64, error) { return nil, nil }, FailureDetails: func(json.RawMessage) (string, string) { return "", "" }, UserFacingError: func(int, string) string { return "failed" }},
	}
}
func TestApplicationRejectsMissingAndTypedNilPorts(t *testing.T) {
	store, media := &applicationProbeStore{}, &applicationProbeMedia{}
	deps := applicationProbeDeps(store, media)
	for _, change := range []func(*ApplicationDeps){
		func(d *ApplicationDeps) { d.Overview = nil }, func(d *ApplicationDeps) { var value *applicationProbeStore; d.Logs = value },
		func(d *ApplicationDeps) { d.Pricing = nil }, func(d *ApplicationDeps) { d.Activity = nil }, func(d *ApplicationDeps) { var value *applicationProbeMedia; d.Media = value },
		func(d *ApplicationDeps) { d.RequireAdmin = nil }, func(d *ApplicationDeps) { d.Semantics.CreditCost = nil }, func(d *ApplicationDeps) { d.Semantics.FailureDetails = nil }, func(d *ApplicationDeps) { d.Semantics.UserFacingError = nil },
	} {
		broken := deps
		change(&broken)
		if _, err := NewApplication(broken); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("missing dependency = %v", err)
		}
	}
	var missing *Application
	if _, err := missing.AdminAnalytics(nil, Query{}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil application = %v", err)
	}
}
func TestApplicationAuthorizesBeforeStoreAccess(t *testing.T) {
	app, err := NewApplication(applicationProbeDeps(&applicationProbeStore{}, &applicationProbeMedia{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.AdminAnalytics(nil, Query{}); err == nil {
		t.Fatal("anonymous analytics accepted")
	}
	if _, err := app.AdminAPICallLogs(nil, LogQuery{}); err == nil {
		t.Fatal("anonymous logs accepted")
	}
	if _, err := app.SaveModelPricing(nil, "", ModelPricingRequest{}); err == nil {
		t.Fatal("anonymous price write accepted")
	}
}
func TestApplicationLogMediaChecksAllOwners(t *testing.T) {
	store := &applicationProbeStore{log: &model.ApiCallLog{TaskID: "task", UserID: "owner", Capability: "image"}, media: TaskMedia{UserID: "other", PreviewResourceID: "asset"}, resource: &model.Resource{ID: "asset", UserID: "owner"}}
	media := &applicationProbeMedia{}
	app, err := NewApplication(applicationProbeDeps(store, media))
	if err != nil {
		t.Fatal(err)
	}
	admin := &model.User{Role: model.UserRoleAdmin}
	if _, err := app.OpenAdminAPICallLogMediaRange(admin, "log", ""); err == nil {
		t.Fatal("foreign task accepted")
	}
	if store.resourceReads != 0 || media.calls != 0 {
		t.Fatal("foreign task reached resource")
	}
	store.media.UserID = "owner"
	store.resource.UserID = "other"
	if _, err := app.OpenAdminAPICallLogMediaRange(admin, "log", ""); err == nil {
		t.Fatal("foreign resource accepted")
	}
	if media.calls != 0 {
		t.Fatal("foreign resource reached delivery")
	}
	store.resource.UserID = "owner"
	if _, err := app.PrepareAdminAPICallLogMediaDelivery(admin, "log", assets.AccessOptions{}, ""); err != nil {
		t.Fatal(err)
	}
	if media.calls != 1 || media.purpose != assets.PurposeDisplay {
		t.Fatalf("delivery=%+v", media)
	}
}
func TestApplicationRejectsInvalidSelectedExportBeforeQuery(t *testing.T) {
	store := &applicationProbeStore{}
	app, err := NewApplication(applicationProbeDeps(store, &applicationProbeMedia{}))
	if err != nil {
		t.Fatal(err)
	}
	admin := &model.User{Role: model.UserRoleAdmin}
	if _, err := app.AdminAPICallLogsCSV(admin, LogQuery{IDs: []string{" "}}); err == nil {
		t.Fatal("empty selection accepted")
	}
	ids := make([]string, 201)
	for i := range ids {
		ids[i] = time.Unix(int64(i), 0).String()
	}
	if _, err := app.AdminAPICallLogsCSV(admin, LogQuery{IDs: ids}); err == nil {
		t.Fatal("oversized selection accepted")
	}
	if store.exportReads != 0 {
		t.Fatal("invalid export reached store")
	}
}
func TestApplicationPricingRetainsCreationTimeAndErrorIdentity(t *testing.T) {
	created := time.Unix(123, 0)
	store := &applicationProbeStore{pricing: &model.ModelPricing{ID: "old", CreatedAt: created}}
	app, err := NewApplication(applicationProbeDeps(store, &applicationProbeMedia{}))
	if err != nil {
		t.Fatal(err)
	}
	row, err := app.SaveModelPricing(&model.User{Role: model.UserRoleAdmin}, "old", ModelPricingRequest{Model: " m ", Capability: " IMAGE ", InputPerMillionMicros: 5})
	if err != nil {
		t.Fatal(err)
	}
	if row.ID != "old" || row.CreatedAt != created || row.Model != "m" || row.Capability != "image" || row.Currency != "USD" {
		t.Fatalf("pricing=%+v", row)
	}
	failure := errors.New("write failed")
	store.pricingError = failure
	if _, err := app.SaveModelPricing(&model.User{Role: model.UserRoleAdmin}, "", ModelPricingRequest{Model: "m", Capability: "image"}); err != failure {
		t.Fatalf("write error identity=%v", err)
	}
}
