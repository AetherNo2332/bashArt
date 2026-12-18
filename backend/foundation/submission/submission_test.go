package submission

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func sample() Submission {
	return Submission{
		Kind:       "image.generate",
		OwnerScope: "user-1",
		Content: Content{
			Text: "a cat [参考图 1]",
			Parts: []Part{
				{Kind: PartText, Text: "a cat "},
				{Kind: PartRef, RefIndex: 1},
			},
		},
		Settings: Settings{Values: []Setting{
			{Key: "model", Kind: SettingString, String: "image-logical"},
			{Key: "ratio", Kind: SettingEnum, Enum: "1:1"},
			{Key: "seed", Kind: SettingNumber, Number: 42},
			{Key: "nsfw", Kind: SettingBool, Bool: true},
		}},
		Refs: []Ref{
			{Index: 1, Kind: RefImage, Role: "style", Media: Media{AssetID: "asset-1", Version: 2}, Label: "参考图 1"},
		},
	}
}

func TestFreezeIsDeterministic(t *testing.T) {
	a, err := Freeze(sample())
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	b, err := Freeze(sample())
	if err != nil {
		t.Fatalf("Freeze second: %v", err)
	}
	if a.Fingerprint == "" || a.Fingerprint != b.Fingerprint {
		t.Fatalf("fingerprint not deterministic: %q vs %q", a.Fingerprint, b.Fingerprint)
	}
	if err := Validate(a); err != nil {
		t.Fatalf("Validate(frozen): %v", err)
	}
	// A semantic change must change the fingerprint.
	changed := sample()
	changed.Settings.Values[2].Number = 43
	fp, err := ComputeFingerprint(changed)
	if err != nil {
		t.Fatalf("ComputeFingerprint(changed): %v", err)
	}
	if fp == a.Fingerprint {
		t.Fatal("fingerprint did not change when settings changed")
	}
}

func TestValidateRejectsBrokenInvariants(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Submission)
		want   string
	}{
		{"empty kind", func(s *Submission) { s.Kind = " " }, "kind is required"},
		{"empty owner", func(s *Submission) { s.OwnerScope = "" }, "ownerScope is required"},
		{"ref gap", func(s *Submission) { s.Refs[0].Index = 2 }, "contiguous"},
		{"unknown ref kind", func(s *Submission) { s.Refs[0].Kind = "hologram" }, "not declared"},
		{"part unknown kind", func(s *Submission) { s.Content.Parts[0].Kind = "blob" }, "unknown kind"},
		{"part ref missing", func(s *Submission) { s.Content.Parts[1].RefIndex = 9 }, "missing ref"},
		{"setting duplicate", func(s *Submission) { s.Settings.Values[1].Key = "model" }, "duplicated"},
		{"setting blank key", func(s *Submission) { s.Settings.Values[0].Key = "" }, "key is required"},
		{"setting bad kind", func(s *Submission) { s.Settings.Values[0].Kind = "bytes" }, "unknown kind"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := sample()
			tc.mutate(&s)
			err := Validate(s)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate error = %v, want containing %q", err, tc.want)
			}
		})
	}
}

func TestValidateRejectsTamperedFingerprint(t *testing.T) {
	s, err := Freeze(sample())
	if err != nil {
		t.Fatalf("Freeze: %v", err)
	}
	s.Content.Text = "a dog [参考图 1]"
	if err := Validate(s); err == nil || !strings.Contains(err.Error(), "fingerprint") {
		t.Fatalf("tampered fingerprint accepted: %v", err)
	}
}

func TestSettingValueProjection(t *testing.T) {
	if got := (Setting{Kind: SettingString, String: "m"}).Value(); got != "m" {
		t.Fatalf("string = %v", got)
	}
	if got := (Setting{Kind: SettingNumber, Number: 3}).Value(); got != float64(3) {
		t.Fatalf("number = %v", got)
	}
	if got := (Setting{Kind: SettingBool, Bool: true}).Value(); got != true {
		t.Fatalf("bool = %v", got)
	}
	if got := (Setting{Kind: SettingEnum, Enum: "1:1"}).Value(); got != "1:1" {
		t.Fatalf("enum = %v", got)
	}
}

// TestOutOfDomainShapeHasNoCanvasFieldNames guards AGENTS.md §8.4: the generic
// snapshot (and every nested type, including JSON tags) must never carry canvas
// semantics. A field named after a canvas concept is a leak even if unused.
func TestOutOfDomainShapeHasNoCanvasFieldNames(t *testing.T) {
	forbidden := []string{"nodeid", "slotid", "canvasid", "scopeid", "edge"}
	var walk func(typ reflect.Type, seen map[reflect.Type]bool)
	walk = func(typ reflect.Type, seen map[reflect.Type]bool) {
		if typ.Kind() != reflect.Struct || seen[typ] {
			return
		}
		seen[typ] = true
		for i := 0; i < typ.NumField(); i++ {
			f := typ.Field(i)
			names := []string{strings.ToLower(f.Name), strings.ToLower(strings.Split(f.Tag.Get("json"), ",")[0])}
			for _, name := range names {
				for _, bad := range forbidden {
					if strings.Contains(name, bad) {
						t.Errorf("submission.%s.%s leaks canvas field name %q", typ.Name(), f.Name, bad)
					}
				}
			}
			walk(f.Type, seen)
			if f.Type.Kind() == reflect.Slice || f.Type.Kind() == reflect.Ptr {
				walk(f.Type.Elem(), seen)
			}
		}
	}
	for _, typ := range []reflect.Type{
		reflect.TypeOf(Submission{}), reflect.TypeOf(Ref{}), reflect.TypeOf(Media{}),
		reflect.TypeOf(Setting{}), reflect.TypeOf(Settings{}), reflect.TypeOf(Content{}), reflect.TypeOf(Part{}),
	} {
		walk(typ, map[reflect.Type]bool{})
	}
}

// TestFoundationPackageImportsOnlyStdlib guards that this pure contract never
// gains an IO or business dependency.
func TestFoundationPackageImportsOnlyStdlib(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, file, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", file, err)
		}
		for _, imp := range parsed.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(strings.Split(path, "/")[0], ".") || strings.HasPrefix(path, "bashart/") {
				t.Errorf("%s imports %q: foundation/submission must stay pure stdlib", file, path)
			}
		}
	}
}
