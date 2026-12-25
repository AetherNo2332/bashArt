// axis: policysettings.keycatalog | root: KeyDescriptor

package api

import "encoding/json"

// KeyDescriptor is the read-only wire projection of one entry of the immutable
// key catalogue: the key shape, the value kind, the optional seed default and
// the ownership tags derived from the catalogue entry. It carries no validator
// function and never carries a stored policy value.
type KeyDescriptor struct {
	// Key is the exact setting key, or the namespace prefix when Prefix is true.
	Key string `json:"key"`
	// Kind is the value kind validated by the catalogue ("bool", "strings",
	// "int", "json", "string" or "storage").
	Kind string `json:"kind"`
	// Prefix marks a built-in namespaced family (for example "storage.setting.").
	Prefix bool `json:"prefix"`
	// Builtin is true for an entry of builtinKeySpecs and false for a key
	// supplied through Deps.Keys.
	Builtin bool `json:"builtin"`
	// Default is the seed default exactly as declared on the KeySpec; absent
	// when the key has no default and is not seeded.
	Default json.RawMessage `json:"default,omitempty"`
	// Owner names the capability or module the key belongs to; absent when the
	// catalogue entry declares no owner.
	Owner string `json:"owner,omitempty"`
}
