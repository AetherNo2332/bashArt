package tools

import (
	"errors"
	"reflect"
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

type previewToolRepository struct {
	Repository
	created *model.Tool
}

func (r *previewToolRepository) CreateTool(tool *model.Tool) (*model.Tool, error) {
	r.created = tool
	tool.ID = 123
	return tool, nil
}

type previewResourceReader struct {
	resource *model.Resource
	err      error
	users    []string
	ids      []string
}

func (r *previewResourceReader) ResourceForUser(userID, id string) (*model.Resource, error) {
	r.users = append(r.users, userID)
	r.ids = append(r.ids, id)
	return r.resource, r.err
}

func previewToolRequest() ToolMutationRequest {
	return ToolMutationRequest{Type: ToolTypeStyle, Label: "style", Prompt: "film", Visibility: ToolVisibilityPrivate}
}

func setPreviewField(req *ToolMutationRequest, field, value string) {
	switch field {
	case "cover":
		req.Cover = value
	case "mediaUrl":
		req.MediaURL = value
	case "extraInfo":
		req.ExtraInfo = []string{" ", value}
	}
}

func TestCreateToolPreviewRejectsBeforeWriting(t *testing.T) {
	lookupErr := errors.New("resource unavailable")
	cases := []struct {
		name        string
		value       string
		visibility  string
		status      model.ResourceStatus
		lookupErr   error
		wantErr     error
		wantLookups int
	}{
		{
			name: "external URL", value: "https://example.test/preview.png",
			wantErr: kernel.BadAuthRequest("工具预览仅支持本人上传的资源"),
		},
		{
			name: "resource read error", value: "/api/resources/preview/file",
			lookupErr: lookupErr, wantErr: lookupErr, wantLookups: 1,
		},
		{
			name: "unfinished upload", value: "/api/resources/preview/file",
			status: model.ResourceStatus("uploading"), visibility: ToolVisibilityPublic,
			wantErr: kernel.BadAuthRequest("预览资源尚未上传完成"), wantLookups: 1,
		},
		{
			name: "public private preview", value: "/api/resources/preview/file",
			status: model.ResourceStatusReady, visibility: ToolVisibilityPublic,
			wantErr: kernel.BadAuthRequest("公开工具暂不支持私人预览资源，请移除预览或改为私有"), wantLookups: 1,
		},
	}
	for _, field := range []string{"cover", "mediaUrl", "extraInfo"} {
		for _, tc := range cases {
			t.Run(field+"/"+tc.name, func(t *testing.T) {
				repo := &previewToolRepository{}
				resources := &previewResourceReader{resource: &model.Resource{Status: tc.status}, err: tc.lookupErr}
				req := previewToolRequest()
				req.Visibility = tc.visibility
				req.Type = "invalid"
				setPreviewField(&req, field, tc.value)
				item, err := New(repo, resources).Create("alice", req)
				assertPreviewError(t, err, tc.wantErr)
				if item != nil || repo.created != nil || len(resources.ids) != tc.wantLookups {
					t.Fatalf("item = %+v, created = %+v, lookups = %v", item, repo.created, resources.ids)
				}
				for _, userID := range resources.users {
					if userID != "alice" {
						t.Fatalf("resource lookup user = %q", userID)
					}
				}
			})
		}
	}
}

func assertPreviewError(t *testing.T, got, want error) {
	t.Helper()
	var wantAppErr *kernel.AppError
	if !errors.As(want, &wantAppErr) {
		if got != want {
			t.Fatalf("error = %v, want original %v", got, want)
		}
		return
	}
	var gotAppErr *kernel.AppError
	if !errors.As(got, &gotAppErr) || gotAppErr.Status != wantAppErr.Status || gotAppErr.Message != wantAppErr.Message {
		t.Fatalf("error = %v, want status %d message %q", got, wantAppErr.Status, wantAppErr.Message)
	}
}

func TestCreateToolRejectsBlankUserBeforePreviewLookup(t *testing.T) {
	for _, userID := range []string{"", " \t\n"} {
		repo := &previewToolRepository{}
		resources := &previewResourceReader{}
		req := previewToolRequest()
		req.Cover = "/api/resources/preview/file"
		item, err := New(repo, resources).Create(userID, req)
		assertPreviewError(t, err, kernel.Unauthorized("请先登录"))
		if item != nil || repo.created != nil || len(resources.ids) != 0 {
			t.Fatalf("item = %+v, created = %+v, lookups = %v", item, repo.created, resources.ids)
		}
	}
}

func TestCreateToolValidatesAllPrivatePreviewsInOrder(t *testing.T) {
	repo := &previewToolRepository{}
	resources := &previewResourceReader{resource: &model.Resource{Status: model.ResourceStatusReady}}
	req := previewToolRequest()
	req.Visibility = ""
	req.Cover = " /api/resources/cover/file "
	req.MediaURL = "https://host.example/api/resources/media/file?variant=original"
	req.ExtraInfo = []string{" ", "/api/resources/extra/file"}
	item, err := New(repo, resources).Create("alice", req)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(resources.ids, []string{"cover", "media", "extra"}) ||
		!reflect.DeepEqual(resources.users, []string{"alice", "alice", "alice"}) {
		t.Fatalf("resource lookups = %v, users = %v", resources.ids, resources.users)
	}
	if item.OwnerID != "alice" || item.Visibility != ToolVisibilityPrivate || item.Cover != "/api/resources/cover/file" ||
		item.MediaURL != req.MediaURL || !reflect.DeepEqual(item.ExtraInfo, []string{"/api/resources/extra/file"}) {
		t.Fatalf("created tool = %+v", item)
	}
}

func TestCreateToolAllowsPublicToolWithoutPreviews(t *testing.T) {
	repo := &previewToolRepository{}
	resources := &previewResourceReader{}
	req := previewToolRequest()
	req.Visibility = ToolVisibilityPublic
	req.Cover, req.MediaURL, req.ExtraInfo = " ", "\t", []string{"\n"}
	item, err := New(repo, resources).Create("alice", req)
	if err != nil || item == nil || item.Visibility != ToolVisibilityPublic || len(resources.ids) != 0 {
		t.Fatalf("item = %+v, error = %v, lookups = %v", item, err, resources.ids)
	}
}
