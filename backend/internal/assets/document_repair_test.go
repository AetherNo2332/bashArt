package assets

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"
)

func TestRepairAssetDocumentPreservesUnknownValues(t *testing.T) {
	now := time.Date(2026, 12, 9, 12, 0, 0, 1, time.FixedZone("local", 8*60*60))
	raw := json.RawMessage(`{"id":9007199254740993,"data":{"width":"1","height":0,"storageKey":"resource:r1","counter":18446744073709551615,"optional":null},"metadata":{"projectIds":["p0",9,""],"opaque":{"n":9007199254740995}},"other":[null,1.234567890123456789,1e30]}`)
	repair := AssetDocumentRepair{Width: 1920, Height: 1080, Project: &AssetProjectRepair{ID: "p1", Name: "项目"}}
	got, changed, err := RepairAssetDocumentPayload(raw, repair, now)
	if err != nil || !changed {
		t.Fatalf("repair: changed=%v err=%v", changed, err)
	}
	for _, fragment := range []string{`9007199254740993`, `18446744073709551615`, `9007199254740995`, `1.234567890123456789`, `1e30`, `"optional":null`, `"width":1920`, `"height":1080`, `"projectIds":["p0","p1"]`, `"projectName":"项目"`, `"updatedAt":"2026-12-09T04:00:00.000000001Z"`} {
		if !bytes.Contains(got, []byte(fragment)) {
			t.Fatalf("repair lost %s: %s", fragment, got)
		}
	}
	again, changed, err := RepairAssetDocumentPayload(got, repair, now.Add(time.Hour))
	if err != nil || changed || !bytes.Equal(again, got) {
		t.Fatalf("idempotency: changed=%v err=%v payload=%s", changed, err, again)
	}
}

func TestRepairAssetDocumentDimensionPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, raw     string
		width, height int
		key           string
		changed       bool
	}{
		{"valid dimensions", `{"data":{"width":2,"height":"3"}}`, 1920, 1080, "", false},
		{"one unknown replaces both", `{"data":{"width":640,"height":1}}`, 1920, 1080, "", true},
		{"null dimension", `{"data":{"width":null,"height":null}}`, 1920, 1080, "", true},
		{"missing data", `{}`, 1920, 1080, "", false},
		{"null data", `{"data":null}`, 1920, 1080, "", false},
		{"bad data", `{"data":[]}`, 1920, 1080, "", false},
		{"invalid target", `{"data":{"width":1,"height":1}}`, 0, 1080, "", false},
		{"other resource", `{"data":{"storageKey":"resource:r2","width":1}}`, 1920, 1080, "resource:r1", false},
		{"matching resource trims whitespace", `{"data":{"storageKey":" resource:r1 ","width":1}}`, 1920, 1080, "resource:r1", true},
		{"null document", `null`, 1920, 1080, "", false},
		{"malformed document", `{`, 1920, 1080, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := json.RawMessage(tc.raw)
			got, changed, err := RepairAssetDocumentPayload(raw, AssetDocumentRepair{Width: tc.width, Height: tc.height, MatchStorageKey: tc.key}, time.Now())
			if err != nil || changed != tc.changed {
				t.Fatalf("changed=%v want=%v err=%v", changed, tc.changed, err)
			}
			if !changed && !bytes.Equal(got, raw) {
				t.Fatalf("no-op rewrote document: %s", got)
			}
		})
	}
}

func TestRepairAssetDocumentProjectPolicy(t *testing.T) {
	for _, tc := range []struct {
		name, raw, want string
		changed         bool
	}{
		{"existing ownership", `{"metadata":{"projectIds":["p1"],"projectName":"现有"}}`, `"projectName":"现有"`, false},
		{"retain name", `{"metadata":{"projectIds":["p0"],"projectName":"现有"}}`, `"projectName":"现有"`, true},
		{"null metadata", `{"metadata":null}`, `"projectIds":["p1"]`, true},
		{"fill name", `{"metadata":{"projectIds":["p1"],"projectName":" "}}`, `"projectName":"新名"`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, changed, err := RepairAssetDocumentPayload(json.RawMessage(tc.raw), AssetDocumentRepair{Project: &AssetProjectRepair{ID: "p1", Name: "新名"}}, time.Now())
			if err != nil || changed != tc.changed || !bytes.Contains(got, []byte(tc.want)) {
				t.Fatalf("changed=%v err=%v payload=%s", changed, err, got)
			}
		})
	}
}
