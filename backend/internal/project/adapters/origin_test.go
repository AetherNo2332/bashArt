package adapters

import (
	"encoding/json"
	"errors"
	"testing"

	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	projectapp "yingce/backend/internal/project/application"
)

const originCanvasUnavailable = "角色形象来源画布不可访问或缺少节点标识"

type fakeOriginReader struct {
	project     *model.CanvasProject
	document    json.RawMessage
	projectErr  error
	documentErr error

	userID   string
	canvasID string
}

func (r *fakeOriginReader) CanvasProjectForUser(userID, canvasID string) (*model.CanvasProject, error) {
	r.userID, r.canvasID = userID, canvasID
	return r.project, r.projectErr
}

func (r *fakeOriginReader) CanvasDocumentJSON(*model.CanvasProject) (json.RawMessage, error) {
	return r.document, r.documentErr
}

func originDocument(nodes string) json.RawMessage {
	return json.RawMessage(`{"nodes":[` + nodes + `]}`)
}

func TestOriginValidatorFailsClosedWithoutOrigin(t *testing.T) {
	host := New(Options{})
	if err := host.ValidateCharacterRepresentationOrigin("user", "canvas", "node", "resource"); !errors.Is(err, projectapp.ErrUnavailable) {
		t.Fatalf("nil origin = %v, want ErrUnavailable", err)
	}
}

func TestOriginValidatorForwardsUserAndCanvas(t *testing.T) {
	reader := &fakeOriginReader{
		project:  &model.CanvasProject{ID: "canvas", UserID: "user"},
		document: originDocument(`{"id":"node","metadata":{"storageKey":"resource:resource"}}`),
	}
	host := New(Options{Origin: reader})
	if err := host.ValidateCharacterRepresentationOrigin("user-1", "canvas-1", "node", "resource"); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if reader.userID != "user-1" || reader.canvasID != "canvas-1" {
		t.Fatalf("reader saw user %q canvas %q", reader.userID, reader.canvasID)
	}
}

func TestOriginValidatorAcceptsMatchingNodeResource(t *testing.T) {
	reader := &fakeOriginReader{
		project:  &model.CanvasProject{ID: "canvas", UserID: "user"},
		document: originDocument(`{"id":"other","metadata":{"storageKey":"resource:other"}},{"id":"node","metadata":{"storageKey":"resource:resource"}}`),
	}
	host := New(Options{Origin: reader})
	if err := host.ValidateCharacterRepresentationOrigin("user", "canvas", "node", "resource"); err != nil {
		t.Fatalf("validate: %v", err)
	}
}

func TestOriginValidatorRejectsNodeResourceMismatch(t *testing.T) {
	cases := map[string]json.RawMessage{
		"different resource": originDocument(`{"id":"node","metadata":{"storageKey":"resource:other"}}`),
		"missing node":       originDocument(`{"id":"other","metadata":{"storageKey":"resource:resource"}}`),
	}
	for name, document := range cases {
		t.Run(name, func(t *testing.T) {
			host := New(Options{Origin: &fakeOriginReader{
				project:  &model.CanvasProject{ID: "canvas", UserID: "user"},
				document: document,
			}})
			err := host.ValidateCharacterRepresentationOrigin("user", "canvas", "node", "resource")
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != 400 || err.Error() != "角色形象来源节点与资源不一致" {
				t.Fatalf("mismatch = %v, want 400 node/resource mismatch", err)
			}
		})
	}
}

func TestOriginValidatorWrapsReaderErrorsAndKeepsCause(t *testing.T) {
	failure := errors.New("canvas storage unavailable")
	cases := map[string]*fakeOriginReader{
		"project read": {
			projectErr: failure,
		},
		"document read": {
			project:     &model.CanvasProject{ID: "canvas", UserID: "user"},
			documentErr: failure,
		},
	}
	for name, reader := range cases {
		t.Run(name, func(t *testing.T) {
			host := New(Options{Origin: reader})
			err := host.ValidateCharacterRepresentationOrigin("user", "canvas", "node", "resource")
			var appErr *kernel.AppError
			if !errors.As(err, &appErr) || appErr.Status != 400 || err.Error() != originCanvasUnavailable {
				t.Fatalf("wrap = %v, want 400 canvas unavailable", err)
			}
			if !errors.Is(err, failure) {
				t.Fatalf("cause chain lost: %v", err)
			}
		})
	}
}
