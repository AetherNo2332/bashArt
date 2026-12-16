package batch

import (
	"errors"
	"testing"

	"bashart/backend/modules/workbench/api"
)

func TestValidate_Table(t *testing.T) {
	svc, _ := New(Deps{})
	valid := []*api.Batch{nil, {ID: "batch-001", Index: 0, Count: 1}, {ID: "ABCDEFGH", Index: 19, Count: 20}}
	for _, b := range valid {
		if err := svc.Validate(b); err != nil {
			t.Errorf("valid batch %+v rejected: %v", b, err)
		}
	}
	invalid := []*api.Batch{
		{ID: "short", Index: 0, Count: 1},
		{ID: "bad id-001", Index: 0, Count: 1},
		{ID: "batch-001", Index: 0, Count: 0},
		{ID: "batch-001", Index: 0, Count: 21},
		{ID: "batch-001", Index: -1, Count: 1},
		{ID: "batch-001", Index: 1, Count: 1},
	}
	for _, b := range invalid {
		if err := svc.Validate(b); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("invalid batch %+v error=%v", b, err)
		}
	}
}

func TestDecide_ReplayAndConflict(t *testing.T) {
	svc, _ := New(Deps{})
	replay, err := svc.Decide("abc", "abc")
	if err != nil || !replay {
		t.Fatalf("replay=%v err=%v", replay, err)
	}
	if replay, err := svc.Decide("abc", "def"); !errors.Is(err, api.ErrBatchConflict) || replay {
		t.Fatalf("conflict replay=%v err=%v", replay, err)
	}
	if _, err := svc.Decide("", "abc"); !errors.Is(err, api.ErrInvalid) {
		t.Fatalf("empty hash err=%v", err)
	}
}
