package analyticsstore

import (
	"testing"

	"yingce/backend/internal/analytics"
)

func TestLogFilterPreservesSelectionAndPaging(t *testing.T) {
	ids := []string{"a", "b"}
	filter := analytics.LogFilter{Filter: analytics.Filter{UserID: "owner", ChannelID: "historical", Capability: "image"}, RecordType: "all", Keyword: "needle", Status: "failed", IDs: ids, Page: 3, Limit: 200}
	actual := LogFilter(filter)
	if actual.UserID != "owner" || actual.ChannelID != "historical" || actual.Capability != "image" || actual.RecordType != "all" || actual.Keyword != "needle" || actual.Status != "failed" || actual.Page != 3 || actual.Limit != 200 || len(actual.IDs) != 2 || &actual.IDs[0] != &ids[0] {
		t.Fatalf("filter=%+v", actual)
	}
}
