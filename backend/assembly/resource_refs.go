package assembly

import (
	"context"
	"errors"

	feedbackapi "bashart/backend/capability/feedback/api"
	canvasapi "bashart/backend/modules/canvas/api"
	dramaapi "bashart/backend/modules/drama/api"
)

// resourceReferences is the composition-root adapter behind
// assetsapi.RefChecker: the real cross-domain projection that lets
// capability/assets deletion arbitration ask every assembled business domain
// whether a stored resource is still referenced. assets must not import
// business domains, so the dependency is inverted here (AGENTS.md §5 injection
// edge): assets only sees the one-method RefChecker, and assembly knows which
// domains own durable resource references.
//
// Sources wired here:
//   - canvas: live node runtime.outputs[] (a produced resource is recorded in
//     Output.AssetID by the task-result writeback);
//   - drama: reference bindings, cuts, job pinned refs, export artifacts and
//     package manifests (source/zip resource ids);
//   - feedback: attachment resource ids of every submitted item (the capability
//     stores ids only, never a payload).
//
// The checker only answers "is it referenced". Ownership and delete
// authorization stay in capability/assets, which resolves the resource under
// the caller's owner before asking; a resource id is globally unique, so any
// owner's live document still naming it must keep the bytes. Any source error
// is returned untouched: the assets deletion arbiter maps it to
// ErrStoreUnavailable and fails closed without touching objects or rows.
//
// A Slice1-only graph has no drama domain; BuildPlatform attaches it once the
// drama module exists. attachDrama runs synchronously during construction,
// before the graph serves requests, and the field is read-only afterwards.
type resourceReferences struct {
	canvas   canvasapi.ResourceReferenceCheck
	drama    dramaapi.ResourceReferenceCheck
	feedback feedbackapi.ResourceReferenceCheck
}

// newResourceReferences builds the default checker for a graph that has canvas
// wired. A nil canvas is a wiring error: BuildSlice1 always builds canvas
// before assets, and silently skipping it would turn the data-integrity gate
// off.
func newResourceReferences(canvas canvasapi.ResourceReferenceCheck) (*resourceReferences, error) {
	if canvas == nil {
		return nil, errors.New("assembly.assets.refs: canvas reference projection is not wired")
	}
	return &resourceReferences{canvas: canvas}, nil
}

// attachDrama adds the drama projection once BuildPlatform has constructed the
// drama module (it is built after the Slice1 assets module because it depends
// on it).
func (r *resourceReferences) attachDrama(drama dramaapi.ResourceReferenceCheck) {
	if r != nil {
		r.drama = drama
	}
}

// attachFeedback adds the feedback projection. The feedback module is built
// before assets, so BuildSlice1 attaches it synchronously.
func (r *resourceReferences) attachFeedback(feedback feedbackapi.ResourceReferenceCheck) {
	if r != nil {
		r.feedback = feedback
	}
}

// Referenced reports whether any assembled consumer document still names the
// resource. Source errors are returned as-is and are never turned into false.
func (r *resourceReferences) Referenced(ctx context.Context, resourceID string) (bool, error) {
	if r == nil || r.canvas == nil {
		return false, errors.New("assembly.assets.refs: reference checker is not wired")
	}
	referenced, err := r.canvas.ResourceReferenced(ctx, resourceID)
	if err != nil {
		return false, err
	}
	if referenced {
		return true, nil
	}
	if r.drama == nil {
		return false, nil
	}
	referenced, err = r.drama.ResourceReferenced(ctx, resourceID)
	if err != nil {
		return false, err
	}
	if referenced {
		return true, nil
	}
	if r.feedback == nil {
		return false, nil
	}
	referenced, err = r.feedback.ResourceReferenced(ctx, resourceID)
	if err != nil {
		return false, err
	}
	return referenced, nil
}
