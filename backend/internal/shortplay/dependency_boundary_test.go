package shortplay

import "testing"

type boundaryStore struct{ Store }
type boundaryRuntime struct {
	Runtime
	canvas CanvasCommitter
}

func (r *boundaryRuntime) Canvas() CanvasCommitter { return r.canvas }

type boundaryCanvas struct{ CanvasCommitter }
type boundarySubmitter struct{ TaskSubmitter }

func TestShortplayTypedNilDependenciesFailClosed(t *testing.T) {
	var store *boundaryStore
	var runtime *boundaryRuntime
	var canvas *boundaryCanvas
	if _, err := NewService(ServiceOptions{Store: store}); err == nil {
		t.Fatal("typed nil store accepted")
	}
	goodStore := &boundaryStore{}
	if _, err := NewService(ServiceOptions{Store: goodStore, Runtime: runtime}); err == nil {
		t.Fatal("typed nil runtime accepted")
	}
	if err := (&Service{store: store}).available(); err == nil {
		t.Fatal("typed nil store available")
	}
	if err := (&Service{store: goodStore, runtime: runtime}).runtimeAvailable(); err == nil {
		t.Fatal("typed nil runtime available")
	}
	if err := (&Service{store: goodStore, runtime: &boundaryRuntime{canvas: canvas}}).runtimeAvailable(); err == nil {
		t.Fatal("typed nil canvas available")
	}
	domain := &Service{store: goodStore, runtime: &boundaryRuntime{canvas: &boundaryCanvas{}}}
	for _, ports := range []struct {
		store  Store
		canvas CanvasCommitter
	}{
		{store, &boundaryCanvas{}}, {goodStore, canvas}, {nil, &boundaryCanvas{}}, {goodStore, nil},
	} {
		if _, err := domain.WithStore(ports.store, ports.canvas); err == nil {
			t.Fatal("missing scoped dependency accepted")
		}
	}
	if _, err := (&Service{store: goodStore, runtime: runtime}).WithStore(goodStore, &boundaryCanvas{}); err == nil {
		t.Fatal("typed nil parent runtime accepted")
	}
	// Read/preview services deliberately have no execution runtime.
	if _, err := NewService(ServiceOptions{Store: goodStore}); err != nil {
		t.Fatalf("read-only construction = %v", err)
	}
	var tasks *boundarySubmitter
	if _, err := (Submission{Tasks: tasks}).SubmitTaskForJob(nil, "", TaskRequest{}, ""); err == nil {
		t.Fatal("typed nil submitter accepted")
	}
}
