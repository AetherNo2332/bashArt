package project

import (
	"errors"
	"testing"

	"yingce/backend/internal/model"
)

type fakeFolderStore struct {
	projectErr error
	folders    []model.ProjectAssetFolder
	folder     *model.ProjectAssetFolder
	created    *model.ProjectAssetFolder
	updated    *model.ProjectAssetFolder
	deleteErr  error
}

func (f *fakeFolderStore) ProjectForUser(string, string) (*model.Project, error) {
	if f.projectErr != nil {
		return nil, f.projectErr
	}
	return &model.Project{ID: "project-1"}, nil
}

func (f *fakeFolderStore) AssetFolders(string) ([]model.ProjectAssetFolder, error) {
	return f.folders, nil
}

func (f *fakeFolderStore) AssetFolder(_ string, folderID string) (*model.ProjectAssetFolder, error) {
	if f.folder != nil && f.folder.ID == folderID {
		return f.folder, nil
	}
	return nil, errors.New("folder not found")
}

func (f *fakeFolderStore) CreateAssetFolder(folder *model.ProjectAssetFolder) error {
	f.created = folder
	return nil
}

func (f *fakeFolderStore) UpdateAssetFolder(folder *model.ProjectAssetFolder) error {
	f.updated = folder
	return nil
}

func (f *fakeFolderStore) DeleteAssetFolder(string, string) error {
	return f.deleteErr
}

func folderValidationError(t *testing.T, err error) *ValidationError {
	t.Helper()
	var invalid *ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("error %v is not a validation error", err)
	}
	return invalid
}

func TestAssetFolderServiceCreateUsesDefaultsAndAppendsSibling(t *testing.T) {
	store := &fakeFolderStore{folders: []model.ProjectAssetFolder{{ID: "folder-1", ParentID: "", Position: 4}}}
	service := NewAssetFolderService(store)
	folder, err := service.Create("user-a", "project-1", CreateAssetFolderInput{Name: "  场景  "})
	if err != nil {
		t.Fatal(err)
	}
	if store.created == nil || folder.Name != "场景" || folder.Style != "glass" || folder.Theme != "aurora" || folder.Position != 5 {
		t.Fatalf("folder = %+v created=%+v", folder, store.created)
	}
	if folder.ID == "" || folder.NameKey != "场景" || folder.ProjectID != "project-1" {
		t.Fatalf("folder identity = %+v", folder)
	}
}

func TestAssetFolderServiceRejectsDuplicateSiblingName(t *testing.T) {
	store := &fakeFolderStore{folders: []model.ProjectAssetFolder{{ID: "folder-1", Name: "场景"}}}
	service := NewAssetFolderService(store)
	_, err := service.Create("user-a", "project-1", CreateAssetFolderInput{Name: "场景"})
	if got := folderValidationError(t, err); got.Message != ErrAssetFolderNameConflict.Error() {
		t.Fatalf("duplicate error = %q", got.Message)
	}
	if store.created != nil {
		t.Fatal("duplicate folder must not be persisted")
	}
}

func TestAssetFolderServiceUpdateValidatesMoveAndKeepsDepth(t *testing.T) {
	root := model.ProjectAssetFolder{ID: "root", Name: "root", Position: 1}
	child := model.ProjectAssetFolder{ID: "child", ParentID: "root", Name: "child"}
	store := &fakeFolderStore{folders: []model.ProjectAssetFolder{root, child}, folder: &model.ProjectAssetFolder{ID: "root", Name: "root"}}
	service := NewAssetFolderService(store)
	parent := "child"
	if _, err := service.Update("user-a", "project-1", "root", UpdateAssetFolderInput{ParentID: &parent}); err == nil {
		t.Fatal("moving a folder into its own descendant must fail")
	}
	sibling := ""
	name := "renamed"
	folder, err := service.Update("user-a", "project-1", "root", UpdateAssetFolderInput{Name: &name, ParentID: &sibling, Style: ptr("paper")})
	if err != nil {
		t.Fatal(err)
	}
	if folder.Name != "renamed" || folder.NameKey != "renamed" || folder.Style != "paper" || store.updated == nil || store.updated.ID != "root" {
		t.Fatalf("folder = %+v updated=%+v", folder, store.updated)
	}
}

func TestAssetFolderServicePropagatesOwnershipAndNonEmptyDelete(t *testing.T) {
	owned := errors.New("project not found")
	service := NewAssetFolderService(&fakeFolderStore{projectErr: owned})
	if _, err := service.List("user-b", "project-1"); !errors.Is(err, owned) {
		t.Fatalf("ownership error = %v", err)
	}
	service = NewAssetFolderService(&fakeFolderStore{deleteErr: ErrAssetFolderNotEmpty})
	if err := service.Delete("user-a", "project-1", "folder-1"); !errors.Is(err, ErrAssetFolderNotEmpty) {
		t.Fatalf("delete error = %v", err)
	}
	if folderID, err := service.ResolveID("project-1", nil); err != nil || folderID != "" {
		t.Fatalf("nil folder = %q, %v", folderID, err)
	}
}

func ptr(value string) *string { return &value }
