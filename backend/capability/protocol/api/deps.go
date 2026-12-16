package api

// Deps is the complete dependency statement of capability/protocol. Adapters
// are explicit values; manifests are parsed once during construction. There is
// no package-level singleton and no post-construction registration hook.
type Deps struct {
	Adapters  []Adapter
	Manifests [][]byte
}
