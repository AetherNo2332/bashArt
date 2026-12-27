package assembly

import (
	"context"
	"errors"
	"testing"

	assetsapi "bashart/backend/capability/assets/api"
	"bashart/backend/capability/channeladmin/api"
	taskapi "bashart/backend/capability/task/api"
)

type fakeCallLogTasks struct {
	snapshots map[string]taskapi.TaskSnapshot
}

func (f *fakeCallLogTasks) ReadTask(_ context.Context, id string) (taskapi.TaskSnapshot, error) {
	snap, ok := f.snapshots[id]
	if !ok {
		return taskapi.TaskSnapshot{}, taskapi.ErrNotFound
	}
	return snap, nil
}

type fakeCallLogAssets struct {
	resources map[string]assetsapi.Resource
	blobs     map[string][]byte
}

func (f *fakeCallLogAssets) Resource(_ context.Context, userID, id string) (assetsapi.Resource, error) {
	res, ok := f.resources[id]
	if !ok {
		return assetsapi.Resource{}, assetsapi.ErrNotFound
	}
	if res.UserID != userID {
		return assetsapi.Resource{}, assetsapi.ErrNotFound
	}
	return res, nil
}

func (f *fakeCallLogAssets) ReadResourceAsAdmin(_ context.Context, id string) (assetsapi.Resource, []byte, error) {
	res, ok := f.resources[id]
	if !ok {
		return assetsapi.Resource{}, nil, assetsapi.ErrNotFound
	}
	return res, f.blobs[id], nil
}

func newMediaSource(tasks *fakeCallLogTasks, assets *fakeCallLogAssets) callLogMediaSource {
	return callLogMediaSource{tasks: tasks, assets: assets}
}

func TestCallLogMediaLocatePrefersOutputRole(t *testing.T) {
	tasks := &fakeCallLogTasks{snapshots: map[string]taskapi.TaskSnapshot{
		"t1": {UserID: "u1", Resources: []taskapi.TaskResource{
			{ID: "r1", Kind: "image", Role: "input", Name: "input.png"},
			{ID: "r2", Kind: "image", Role: "output", Name: "output.png"},
		}},
	}}
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{
		"r1": {ID: "r1", UserID: "u1", Kind: "image"},
		"r2": {ID: "r2", UserID: "u1", Kind: "image"},
	}}
	src := newMediaSource(tasks, assets)

	ref, err := src.LocateLogMedia(context.Background(), api.ApiCallLog{TaskID: "t1", Capability: "image", UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if ref.ResourceID != "r2" || ref.Name != "output.png" {
		t.Fatalf("ref = %+v", ref)
	}
	if ref.UserID != "u1" {
		t.Fatalf("owner = %q", ref.UserID)
	}
}

func TestCallLogMediaLocateFallsBackToFirstMedia(t *testing.T) {
	tasks := &fakeCallLogTasks{snapshots: map[string]taskapi.TaskSnapshot{
		"t1": {UserID: "u1", Resources: []taskapi.TaskResource{
			{ID: "r3", Kind: "audio", Role: "input", Name: "voice.mp3"},
			{ID: "r1", Kind: "image", Role: "input", Name: "image.png"},
		}},
	}}
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{
		"r3": {ID: "r3", UserID: "u1", Kind: "audio"},
	}}
	src := newMediaSource(tasks, assets)

	ref, err := src.LocateLogMedia(context.Background(), api.ApiCallLog{TaskID: "t1", Capability: "audio", UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if ref.ResourceID != "r3" || ref.Kind != "audio" {
		t.Fatalf("ref = %+v", ref)
	}
}

func TestCallLogMediaLocateRejectsOwnerMismatch(t *testing.T) {
	tasks := &fakeCallLogTasks{snapshots: map[string]taskapi.TaskSnapshot{
		"t1": {UserID: "u2", Resources: []taskapi.TaskResource{{ID: "r1", Kind: "image", Role: "output"}}},
	}}
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{
		"r1": {ID: "r1", UserID: "u2", Kind: "image"},
	}}
	src := newMediaSource(tasks, assets)

	_, err := src.LocateLogMedia(context.Background(), api.ApiCallLog{TaskID: "t1", Capability: "image", UserID: "u1"})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("owner mismatch = %v, want ErrNotFound", err)
	}
}

func TestCallLogMediaLocateRejectsMissingTask(t *testing.T) {
	tasks := &fakeCallLogTasks{snapshots: map[string]taskapi.TaskSnapshot{}}
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{}}
	src := newMediaSource(tasks, assets)

	_, err := src.LocateLogMedia(context.Background(), api.ApiCallLog{TaskID: "t1", Capability: "image", UserID: "u1"})
	if !errors.Is(err, taskapi.ErrNotFound) {
		t.Fatalf("missing task = %v, want taskapi.ErrNotFound", err)
	}
}

func TestCallLogMediaLocateRejectsNonMediaCapability(t *testing.T) {
	tasks := &fakeCallLogTasks{snapshots: map[string]taskapi.TaskSnapshot{}}
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{}}
	src := newMediaSource(tasks, assets)

	_, err := src.LocateLogMedia(context.Background(), api.ApiCallLog{TaskID: "t1", Capability: "text", UserID: "u1"})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("non-media capability = %v", err)
	}
}

func TestCallLogMediaLocateRejectsNoMediaResource(t *testing.T) {
	tasks := &fakeCallLogTasks{snapshots: map[string]taskapi.TaskSnapshot{
		"t1": {UserID: "u1", Resources: []taskapi.TaskResource{
			{ID: "r9", Kind: "document", Role: "input", Name: "spec.pdf"},
		}},
	}}
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{}}
	src := newMediaSource(tasks, assets)

	_, err := src.LocateLogMedia(context.Background(), api.ApiCallLog{TaskID: "t1", Capability: "image", UserID: "u1"})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("no media resource = %v", err)
	}
}

func TestCallLogMediaReadHappyPath(t *testing.T) {
	assets := &fakeCallLogAssets{
		resources: map[string]assetsapi.Resource{
			"r2": {ID: "r2", UserID: "u1", Kind: "image"},
		},
		blobs: map[string][]byte{"r2": []byte("bytes")},
	}
	src := newMediaSource(&fakeCallLogTasks{}, assets)

	data, err := src.ReadLogMedia(context.Background(), api.LogMediaRef{ResourceID: "r2", UserID: "u1"})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "bytes" {
		t.Fatalf("data = %q", data)
	}
}

func TestCallLogMediaReadRejectsOwnerMismatch(t *testing.T) {
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{
		"r2": {ID: "r2", UserID: "u2", Kind: "image"},
	}}
	src := newMediaSource(&fakeCallLogTasks{}, assets)

	_, err := src.ReadLogMedia(context.Background(), api.LogMediaRef{ResourceID: "r2", UserID: "u1"})
	if !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("owner mismatch = %v, want ErrNotFound", err)
	}
}

func TestCallLogMediaReadMissingResource(t *testing.T) {
	assets := &fakeCallLogAssets{resources: map[string]assetsapi.Resource{}}
	src := newMediaSource(&fakeCallLogTasks{}, assets)

	_, err := src.ReadLogMedia(context.Background(), api.LogMediaRef{ResourceID: "r9", UserID: "u1"})
	if !errors.Is(err, assetsapi.ErrNotFound) {
		t.Fatalf("missing resource = %v", err)
	}
}
