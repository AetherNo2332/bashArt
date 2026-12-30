package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"bashart/backend/foundation/toolapi"
	workbenchapi "bashart/backend/modules/workbench/api"
)

func TestMenuSixModels(t *testing.T) {
	min, max, step := int64(2), int64(10), int64(2)
	models := make([]workbenchapi.AgentModel, 6)
	for i := range models {
		models[i] = workbenchapi.AgentModel{Code: "video-" + string(rune('a'+i)), Resolutions: []string{"720p"}, Seconds: &workbenchapi.AgentSeconds{Min: &min, Max: &max, Step: &step}}
	}
	models[0].Seconds = &workbenchapi.AgentSeconds{Values: []int64{3, 5}}
	models[1].Resolutions = []string{"720p", "1080p"}
	models[1].Name = "Studio"
	for _, tc := range []struct {
		r     string
		n     int64
		count int
	}{
		{"", 0, 6}, {"720p", 5, 1}, {"720p", 6, 5}, {"1080P", 4, 1}, {"4k", 4, 0}, {"", 12, 0}, {"", 1, 0},
	} {
		query := modelQuery{Kind: "video", Resolution: tc.r}
		if tc.n != 0 {
			query.Duration = &tc.n
		}
		raw, err := json.Marshal(query.menu(models))
		if err != nil || len(raw) > 600 {
			t.Fatalf("menu length %d: %v", len(raw), err)
		}
		var out struct {
			Models map[string]workbenchapi.AgentModel
			Reason string
		}
		if err := json.Unmarshal(raw, &out); err != nil || len(out.Models) != tc.count || (tc.count == 0) != (out.Reason != "") {
			t.Fatalf("%+v: %s", tc, raw)
		}
		if tc.r == "1080P" && (out.Models["video-b"].Name != "Studio" || strings.Contains(string(raw), "720p")) {
			t.Fatal(string(raw))
		}
	}
}

func TestMenuShortErrors(t *testing.T) {
	huge := strings.Repeat("sensitive", 300)
	var q modelQuery
	if err := decode([]byte(`{"`+huge+`":true}`), &q); err == nil || len(err.Error()) > 64 {
		t.Fatal("unbounded decoder error")
	}
	err := classify(&toolapi.Error{Class: toolapi.ErrInternal, Message: huge})
	if len(err.Error()) > 64 {
		t.Fatal("unbounded service error")
	}
}
