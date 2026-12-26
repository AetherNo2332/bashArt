// axis: assets.api.resource-scope | root: ResourceScope

package api

// ResourceScope is one opaque ownership scope of a resource. Type names the
// scope dimension (for example "project" or "canvas") and ID the owning
// domain's identifier. assets validates only the token shape (Type
// [a-z0-9_-]{1,32}, ID [A-Za-z0-9._-]{1,128}); the meaning belongs to the
// calling domain.
type ResourceScope struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}
