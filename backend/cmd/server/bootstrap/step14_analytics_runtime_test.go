package bootstrap

import (
	"encoding/json"
	"errors"
	"testing"
	"yingce/backend/internal/analytics"
	"yingce/backend/internal/model"
)

func TestStep14AnalyticsRuntimeRejectsMissingHost(t *testing.T) {
	if _, err := newStep14AnalyticsRuntime(nil, nil); !errors.Is(err, analytics.ErrUnavailable) {
		t.Fatalf("missing runtime=%v", err)
	}
	if _, err := (step14AnalyticsMedia{}).OpenStoredResourceRange("owner", &model.Resource{}, ""); !errors.Is(err, analytics.ErrUnavailable) {
		t.Fatalf("missing resource=%v", err)
	}
}

func TestStep14AnalyticsFailureSemanticsPreservesLargeNumericCode(t *testing.T) {
	semantics := step14AnalyticsSemantics()
	code, message := semantics.FailureDetails(json.RawMessage(`{"error":{"code":9007199254740993,"message":"invalid size"}}`))
	if code != "9007199254740993" || message != "invalid size" {
		t.Fatalf("provider failure=%q %q", code, message)
	}
}

func TestStep14AnalyticsFilterPreservesSelectionAndPaging(t *testing.T) {
	ids := []string{"a", "b"}
	filter := analytics.LogFilter{Filter: analytics.Filter{UserID: "owner", ChannelID: "historical", Capability: "image"}, RecordType: "all", Keyword: "needle", Status: "failed", IDs: ids, Page: 3, Limit: 200}
	actual := analyticsStoreLogFilter(filter)
	if actual.UserID != "owner" || actual.ChannelID != "historical" || actual.Capability != "image" || actual.RecordType != "all" || actual.Keyword != "needle" || actual.Status != "failed" || actual.Page != 3 || actual.Limit != 200 || len(actual.IDs) != 2 || &actual.IDs[0] != &ids[0] {
		t.Fatalf("filter=%+v", actual)
	}
}
