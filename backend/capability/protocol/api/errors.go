package api

import "errors"

// ErrInvalidMetadata reports missing or invalid adapter metadata.
var ErrInvalidMetadata = errors.New("protocol: adapter metadata requires id and version")

// ErrDuplicateAdapter reports a duplicate id or legacy alias.
var ErrDuplicateAdapter = errors.New("protocol: adapter id or alias is already registered")

// ErrInvalidManifest reports a malformed or incomplete declarative manifest.
var ErrInvalidManifest = errors.New("protocol: invalid manifest")
