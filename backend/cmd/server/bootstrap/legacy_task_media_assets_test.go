package bootstrap

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"testing"
	"time"

	"yingce/backend/internal/assets"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func TestTaskMediaMirrorLifecycle(t *testing.T) {
	svc, db, _, owner := newAdminStorageDeleteTestService(t)
	injectStep16MediaFixture(t, svc)
	task := model.Task{ID: "media-task", UserID: owner.ID, OwnerKind: "user", Status: model.TaskStatusSucceeded, Type: "canvas_image"}
	outputID := generationMediaAssetID(task.ID, 0)
	sealed, err := svc.sealTaskMedia(&task, assets.MediaDescriptor{ResourceID: outputID}, assets.DirectPlan{
		URL: "https://media.example.test/photo.png", ExpiresAt: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"mode": "image", "images": []map[string]any{{"mediaDescriptor": sealed}}})
	if err != nil {
		t.Fatal(err)
	}
	task.ResultJSON = string(raw)
	if err := db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	assertMediaErrorStatus[string](t, http.StatusGone)(svc.BrowserTaskMediaKey(owner.ID, task.ID, outputID))
	assertMediaErrorStatus[string](t, http.StatusNotFound)(svc.BrowserTaskMediaKey("other-user", task.ID, outputID))
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	upload := func(userID string) (*assets.MediaDescriptor, error) {
		return svc.MirrorTaskMedia(userID, task.ID, outputID, bytes.NewReader(imageBytes.Bytes()), int64(imageBytes.Len()))
	}
	assertMediaErrorStatus[*assets.MediaDescriptor](t, http.StatusForbidden)(upload(owner.ID))
	assertMediaErrorStatus[*assets.MediaDescriptor](t, http.StatusNotFound)(upload("other-user"))
	rule := assets.MediaSyncRule{Scope: assets.MediaSyncResource, ID: outputID, Enabled: true}
	assertMediaErrorStatus[*bool](t, http.StatusNotFound)(svc.TaskMediaSyncRule("other-user", task.ID, rule, true))
	if _, err := svc.TaskMediaSyncRule(owner.ID, task.ID, rule, true); err != nil {
		t.Fatal(err)
	}
	mirror, err := upload(owner.ID)
	if err != nil || mirror == nil || mirror.Origin != assets.MediaOriginStore || mirror.Sealed != nil {
		t.Fatalf("upload = %+v, err = %v", mirror, err)
	}
	if retry, err := upload(owner.ID); err != nil || retry == nil || retry.ResourceID != mirror.ResourceID {
		t.Fatalf("retry = %+v, err = %v", retry, err)
	}
	resource, stream, err := svc.OpenResource(owner.ID, mirror.ResourceID)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(stream)
	_ = stream.Close()
	if err != nil || !bytes.Equal(data, imageBytes.Bytes()) || resource.IngestMode != model.ResourceIngestModeDirectMirror {
		t.Fatalf("read mirror: mode = %s, bytes = %d, err = %v", resource.IngestMode, len(data), err)
	}
	assertMirrorUsage(t, svc, owner.ID, int64(imageBytes.Len()))
	if state, err := svc.DirectOutputMediaState(owner.ID, outputID, ""); err != nil || state.Descriptor == nil || state.Descriptor.ResourceID != mirror.ResourceID {
		t.Fatalf("cross-device mirror = %+v, err = %v", state, err)
	}
	if _, err := svc.DirectOutputMediaState("other-user", outputID, ""); !isAppErrorStatus(err, http.StatusNotFound) {
		t.Fatalf("foreign state lookup: %v", err)
	}
	rule.Enabled = false
	if _, err := svc.TaskMediaSyncRule(owner.ID, task.ID, rule, true); err != nil {
		t.Fatal(err)
	}
	assertMediaErrorStatus[*assets.MediaDescriptor](t, http.StatusForbidden)(upload(owner.ID))
	assertMediaErrorStatus[*assets.MediaDescriptor](t, http.StatusNotFound)(svc.TaskMediaMirror("other-user", task.ID, outputID, true))
	if got, err := svc.TaskMediaMirror(owner.ID, task.ID, outputID, false); err != nil || got == nil || got.ResourceID != mirror.ResourceID {
		t.Fatalf("mirror after disable = %+v, err = %v", got, err)
	}
	assertMirrorUsage(t, svc, owner.ID, int64(imageBytes.Len()))
	for range 2 {
		if got, err := svc.TaskMediaMirror(owner.ID, task.ID, outputID, true); got == nil || got.Origin != assets.MediaOriginCleaned || err != nil {
			t.Fatalf("delete = %+v, err = %v", got, err)
		}
	}
	assertMirrorUsage(t, svc, owner.ID, 0)
	if got, err := svc.TaskMediaMirror(owner.ID, task.ID, outputID, false); got == nil || got.Origin != assets.MediaOriginCleaned || err != nil {
		t.Fatalf("mirror after delete = %+v, err = %v", got, err)
	}
	assertMediaErrorStatus[*assets.MediaDescriptor](t, http.StatusGone)(upload(owner.ID))
	if state, err := svc.DirectOutputMediaState(owner.ID, outputID, ""); err != nil || state.Descriptor == nil || state.Descriptor.Origin != assets.MediaOriginCleaned {
		t.Fatalf("cross-page state = %+v, err = %v", state, err)
	}
}

func assertMediaErrorStatus[T any](t *testing.T, want int) func(T, error) {
	t.Helper()
	return func(_ T, err error) {
		t.Helper()
		if !isAppErrorStatus(err, want) {
			t.Fatalf("want status %d, err = %v", want, err)
		}
	}
}

func assertMirrorUsage(t *testing.T, svc *Host, userID string, want int64) {
	t.Helper()
	got, err := svc.repo.UserStoredFileBytes(userID)
	if err != nil || got != want {
		t.Fatalf("storage usage = %d, want %d, err = %v", got, want, err)
	}
}

func TestTaskMediaAssetPurgeBlocksRestoration(t *testing.T) {
	svc, _, _, owner := newAdminStorageDeleteTestService(t)
	injectStep16MediaFixture(t, svc)
	asset := model.Asset{ID: assets.GenerationOutputID("task", 0), UserID: owner.ID, Kind: "image", PayloadJSON: `{"metadata":{"taskId":"task","outputIndex":0}}`}
	if err := svc.repo.UpsertAsset(&asset); err != nil {
		t.Fatal(err)
	}
	if err := svc.deleteUserAssetWithResources(owner.ID, asset.ID, true); err != nil {
		t.Fatal(err)
	}
	if state, err := svc.repo.TaskMediaState(owner.ID, "task", asset.ID); err != nil || state != assets.MediaStateCleaned {
		t.Fatalf("state = %q, err = %v", state, err)
	}
	if err := svc.repo.UpsertAsset(&asset); !errors.Is(err, repository.ErrTaskMediaCleaned) {
		t.Fatalf("stale upsert: %v", err)
	}
	if err := svc.repo.ReplaceAssets(owner.ID, []model.Asset{asset}); !errors.Is(err, repository.ErrTaskMediaCleaned) {
		t.Fatalf("stale replacement: %v", err)
	}
}

func TestTaskMediaSyncScopePrecedence(t *testing.T) {
	svc, db, _, owner := newAdminStorageDeleteTestService(t)
	injectStep16MediaFixture(t, svc)
	for _, row := range []any{
		&model.Project{ID: "project", UserID: owner.ID, Name: "Media project"},
		&model.CanvasProject{ID: "canvas", UserID: owner.ID, ProjectID: "project"},
		&model.Task{ID: "task", UserID: owner.ID, OwnerKind: "user", ProjectID: "canvas", Type: "canvas_image", Status: model.TaskStatusSucceeded,
			ResultJSON: `{"mode":"image","images":[{"mediaDescriptor":{"origin":"direct","resourceId":"output","sealed":{}}}]}`},
	} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	scopes, err := svc.TaskMediaScopes(owner.ID, "task")
	if err != nil || scopes.ProjectID != "project" || scopes.CanvasID != "canvas" {
		t.Fatalf("scopes = %+v, err = %v", scopes, err)
	}
	task, err := svc.repo.TaskForUser(owner.ID, "task")
	if err != nil {
		t.Fatal(err)
	}
	for _, rule := range []assets.MediaSyncRule{
		{Scope: assets.MediaSyncProject, ID: "project", Enabled: true},
		{Scope: assets.MediaSyncCanvas, ID: "canvas", Enabled: false},
		{Scope: assets.MediaSyncResource, ID: "output", Enabled: true},
	} {
		if _, err := svc.TaskMediaSyncRule(owner.ID, task.ID, rule, true); err != nil {
			t.Fatal(err)
		}
		if enabled, err := svc.TaskMediaRuntime.TaskMediaSyncEnabled(task, "output"); err != nil || enabled != rule.Enabled {
			t.Fatalf("%s precedence = %v, err = %v", rule.Scope, enabled, err)
		}
		if rule.Scope != assets.MediaSyncResource {
			batch, err := svc.TaskMediaSyncBatch(owner.ID, task.ID, rule, "")
			if err != nil || len(batch.Items) != 1 || batch.Items[0].OutputID != "output" {
				t.Fatalf("%s backfill = %+v, err = %v", rule.Scope, batch, err)
			}
		}
	}
}
