package api

import (
	"errors"
	"testing"
)

func sampleInputs() []ReviewInput {
	return []ReviewInput{
		{ID: "av-2", Kind: "image", Version: "2", Fingerprint: "ff-2", ContentType: "image/png"},
		{ID: "av-1", Kind: "image", Version: "1", Fingerprint: "ff-1", ContentType: "image/jpeg"},
	}
}

func sampleSnapshot(source SourceRef, inputs []ReviewInput) ReviewSnapshot {
	return ReviewSnapshot{Source: source, Inputs: inputs, InputFingerprint: FingerprintInputs(inputs)}
}

func TestFingerprintInputsCanonicalAndSensitive(t *testing.T) {
	inputs := sampleInputs()
	reversed := []ReviewInput{inputs[1], inputs[0]}
	if FingerprintInputs(inputs) != FingerprintInputs(reversed) {
		t.Fatal("input fingerprint must depend on the input set, not its order")
	}
	if FingerprintInputs(inputs) == FingerprintInputs(inputs[:1]) {
		t.Fatal("dropping an input must change the fingerprint")
	}
	changed := append([]ReviewInput(nil), inputs...)
	changed[0].Version = "3"
	if FingerprintInputs(changed) == FingerprintInputs(inputs) {
		t.Fatal("a version change must change the fingerprint")
	}
	changed = append([]ReviewInput(nil), inputs...)
	changed[0].Fingerprint = "other"
	if FingerprintInputs(changed) == FingerprintInputs(inputs) {
		t.Fatal("a content fingerprint change must change the fingerprint")
	}
	changed = append([]ReviewInput(nil), inputs...)
	changed[0].ContentType = "image/webp"
	if FingerprintInputs(changed) == FingerprintInputs(inputs) {
		t.Fatal("a content type change must change the fingerprint")
	}
}

func TestValidateSnapshotRules(t *testing.T) {
	requested := SourceRef{Scope: ScopeRef{Type: ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-1", Kind: SourceKindImage}
	snap := sampleSnapshot(SourceRef{Scope: requested.Scope, ObjectID: requested.ObjectID, Kind: requested.Kind, Version: "7"}, sampleInputs())
	if err := ValidateSnapshot(requested, snap); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
	pinned := requested
	pinned.Version = "7"
	if err := ValidateSnapshot(pinned, snap); err != nil {
		t.Fatalf("pinned snapshot rejected: %v", err)
	}
	wrongPin := requested
	wrongPin.Version = "8"
	if err := ValidateSnapshot(wrongPin, snap); !errors.Is(err, ErrInvalid) {
		t.Fatalf("pinned version mismatch = %v, want ErrInvalid", err)
	}
	bad := snap
	bad.InputFingerprint = "sha256:forged"
	if err := ValidateSnapshot(requested, bad); !errors.Is(err, ErrInvalid) {
		t.Fatalf("forged fingerprint = %v, want ErrInvalid", err)
	}
	empty := sampleSnapshot(snap.Source, nil)
	if err := ValidateSnapshot(requested, empty); !errors.Is(err, ErrSourceMissing) {
		t.Fatalf("empty inputs = %v, want ErrSourceMissing", err)
	}
	dup := sampleSnapshot(snap.Source, []ReviewInput{sampleInputs()[0], sampleInputs()[0]})
	if err := ValidateSnapshot(requested, dup); !errors.Is(err, ErrInvalid) {
		t.Fatalf("duplicate inputs = %v, want ErrInvalid", err)
	}
	wrongKind := sampleInputs()
	wrongKind[0].Kind = "video"
	if err := ValidateSnapshot(requested, sampleSnapshot(snap.Source, wrongKind)); !errors.Is(err, ErrInvalid) {
		t.Fatalf("non-image input = %v, want ErrInvalid", err)
	}
	otherScope := requested
	otherScope.Scope = ScopeRef{Type: ScopeTypeAsset, ID: "asset-2"}
	if err := ValidateSnapshot(otherScope, snap); !errors.Is(err, ErrInvalid) {
		t.Fatalf("scope mismatch = %v, want ErrInvalid", err)
	}
}

func TestStaleAndReasons(t *testing.T) {
	source := SourceRef{Scope: ScopeRef{Type: ScopeTypeAsset, ID: "asset-1"}, ObjectID: "asset-1", Kind: SourceKindImage, Version: "1"}
	inputs := sampleInputs()
	current := sampleSnapshot(source, inputs)
	report := CritiqueReport{Source: source, InputFingerprint: current.InputFingerprint, RubricVersion: "v1"}
	if Stale(report, current, "v1") || len(StaleReasons(report, current, "v1")) != 0 {
		t.Fatal("matching report must not be stale")
	}
	newVersion := current
	newVersion.Source.Version = "2"
	if !Stale(report, newVersion, "v1") {
		t.Fatal("source version change must make the report stale")
	}
	reasons := StaleReasons(report, newVersion, "v1")
	if len(reasons) != 1 || reasons[0] != "source_version_changed" {
		t.Fatalf("reasons = %v", reasons)
	}
	newInputs := append([]ReviewInput(nil), inputs...)
	newInputs[0].Fingerprint = "changed"
	changedInput := sampleSnapshot(source, newInputs)
	if !Stale(report, changedInput, "v1") {
		t.Fatal("input fingerprint change must make the report stale")
	}
	if reasons := StaleReasons(report, changedInput, "v1"); len(reasons) != 1 || reasons[0] != "input_changed" {
		t.Fatalf("input reasons = %v", reasons)
	}
	if !Stale(report, current, "v2") {
		t.Fatal("rubric version change must make the report stale")
	}
	if reasons := StaleReasons(report, current, "v2"); len(reasons) != 1 || reasons[0] != "rubric_changed" {
		t.Fatalf("rubric reasons = %v", reasons)
	}
	other := current
	other.Source.ObjectID = "asset-2"
	if reasons := StaleReasons(report, other, "v1"); len(reasons) == 0 || reasons[0] != "source_changed" {
		t.Fatalf("source identity reasons = %v", reasons)
	}
}

func TestForbiddenReference(t *testing.T) {
	for _, text := range []string{"see https://signed.example/x", "data:image/png;base64,AAAA", "Bearer abc", "file:///tmp/x"} {
		if ForbiddenReference(text) == "" {
			t.Fatalf("expected %q to be forbidden", text)
		}
	}
	if ForbiddenReference("主体偏左，建议将焦点移到右侧三分之一处。") != "" {
		t.Fatal("plain prose must be accepted")
	}
}
