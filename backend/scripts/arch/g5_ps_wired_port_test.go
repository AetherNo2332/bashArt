package main

import "testing"

func wiredPortFixture() map[string]string {
	return map[string]string{
		"capability/foo/api/policy.go": `package api

// KeyFooEnabled is the foo feature switch key.
const KeyFooEnabled = "foo.enabled"
`,
		"assembly/specs.go": `package assembly

import fooapi "example.test/backend/capability/foo/api"

var specs = []KeySpec{
	{Key: fooapi.KeyFooEnabled, Kind: "bool"},
}
`,
	}
}

func TestG5PSWiredPort_RedsOnUnwiredKeyAndGoesGreenWhenWired(t *testing.T) {
	// Declared + catalogued, but nothing reads or injects the key: a dead
	// switch. A const alias re-export (facade) and a contracttest fixture are
	// not wiring either.
	files := wiredPortFixture()
	files["capability/foo/facade.go"] = `package foo

import fooapi "example.test/backend/capability/foo/api"

const KeyFooEnabled = fooapi.KeyFooEnabled
`
	files["capability/foo/api/contracttest/contracttest.go"] = `package contracttest

import fooapi "example.test/backend/capability/foo/api"

var Fixture = fooapi.KeyFooEnabled
`
	got := runRule(t, rulePSWiredPort, files)
	wantFinding(t, got, "never read or injected")
	wantFinding(t, got, `"foo.enabled"`)

	// Writing the real consumer (an assembly injection closure) goes green.
	files["assembly/wire.go"] = `package assembly

import fooapi "example.test/backend/capability/foo/api"

func fooEnabled() string { return fooapi.KeyFooEnabled }
`
	wantClean(t, runRule(t, rulePSWiredPort, files))
}

func TestG5PSWiredPort_RedsOnUncataloguedKeyAndGoesGreenWhenCatalogued(t *testing.T) {
	// Declared and read, but no KeySpec anywhere: the key can never be valid at
	// construction.
	files := map[string]string{
		"capability/foo/api/policy.go": `package api

const KeyFooEnabled = "foo.enabled"
`,
		"modules/foo/use.go": `package foo

import fooapi "example.test/backend/capability/foo/api"

func Read() string { return fooapi.KeyFooEnabled }
`,
	}
	got := runRule(t, rulePSWiredPort, files)
	wantFinding(t, got, "no catalogue entry")
	wantFinding(t, got, `"foo.enabled"`)

	// Adding the policysettings built-in KeySpec catalogue entry goes green.
	files["capability/policysettings/specs.go"] = `package policysettings

import fooapi "example.test/backend/capability/foo/api"

func builtin() []KeySpec {
	return []KeySpec{{Key: fooapi.KeyFooEnabled, Kind: "bool"}}
}
`
	wantClean(t, runRule(t, rulePSWiredPort, files))
}