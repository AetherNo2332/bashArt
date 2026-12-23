package node

import (
	"reflect"
	"testing"

	"bashart/backend/modules/canvas/api"
)

// reconcileFields is the declaration surface used by the pure-function tests.
// It mirrors the A keys plus a few B keys so the tests can prove B keys never
// leak into writes / notes.
func reconcileFields() []Field {
	return []Field{
		enumSetting(KeyRatio, "settings.ratio", []string{"1:1", "16:9", "4:3"}, "1:1"),
		settingField(KeySize, "settings.size", KindString, ""),
		settingField(KeyDuration, "settings.duration", KindNumber, ""),
		settingField(KeyQuality, "settings.quality", KindString, ""),
		settingField(KeyVoice, "settings.voice", KindString, ""),
		settingField(KeyMaxOutputs, "settings.maxOutputs", KindNumber, ""),
		countField(),
		enumSetting(KeySizeSource, "settings.sizeSource", []string{"default", "manual", "reference"}, "default"),
		settingField(KeyModel, "settings.model", KindString, ""),
	}
}

func requiredNoDefaultField(key string) Field {
	return Field{
		Key:      key,
		Path:     "settings." + key,
		Domain:   DomainSetting,
		Kind:     KindString,
		Control:  ControlText,
		Required: true,
		Readers:  readAll,
		Writers:  writeAll,
	}
}

func optionCap(values []string, def string) OptionCapability {
	return OptionCapability{Values: values, Default: def}
}

func TestCapabilitySettingKeys(t *testing.T) {
	want := []string{
		"ratio", "size", "duration", "resolution",
		"quality", "voice", "maxOutputs", "references",
	}
	got := CapabilitySettingKeys()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("A-class keys = %v, want %v", got, want)
	}
	for _, b := range []string{KeySizeSource, KeyCount, KeyModel, KeyPrompt, KeyOutputs} {
		if isCapabilitySettingKey(b) {
			t.Errorf("B-class key %q must not be a capability setting key", b)
		}
	}
	// The returned slice is fresh: a caller must not be able to mutate the set.
	got[0] = "mutated"
	if CapabilitySettingKeys()[0] != "ratio" {
		t.Error("CapabilitySettingKeys leaked its backing slice")
	}
}

func TestReconcileSettings_DecisionTable(t *testing.T) {
	fields := reconcileFields()
	cases := []struct {
		name       string
		fields     []Field
		current    map[string]string
		cap        Capability
		explicit   map[string]bool
		wantWrites map[string]string
		wantNotes  []Note
	}{
		{
			name:       "unset key stays unset",
			current:    map[string]string{KeyCount: "5"},
			cap:        Capability{Options: map[string]OptionCapability{KeyRatio: optionCap([]string{"1:1"}, "1:1")}},
			wantWrites: map[string]string{},
		},
		{
			name:       "empty value preserved",
			current:    map[string]string{KeyRatio: ""},
			cap:        Capability{Options: map[string]OptionCapability{KeyRatio: optionCap([]string{"1:1"}, "1:1")}},
			wantWrites: map[string]string{},
		},
		{
			name:       "auto preserved",
			current:    map[string]string{KeyRatio: "auto"},
			cap:        Capability{Options: map[string]OptionCapability{KeyRatio: optionCap([]string{"1:1"}, "1:1")}},
			wantWrites: map[string]string{},
		},
		{
			name:       "any preserved",
			current:    map[string]string{KeySize: "any"},
			cap:        Capability{Options: map[string]OptionCapability{KeySize: optionCap([]string{"512x512"}, "512x512")}},
			wantWrites: map[string]string{},
		},
		{
			name:       "supported value kept byte-identical",
			current:    map[string]string{KeyRatio: "16:9"},
			cap:        Capability{Options: map[string]OptionCapability{KeyRatio: optionCap([]string{"1:1", "16:9"}, "1:1")}},
			wantWrites: map[string]string{},
		},
		{
			name:    "unsupported replaced by capability default",
			current: map[string]string{KeyRatio: "4:3"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio: optionCap([]string{"1:1", "16:9"}, "16:9"),
			}},
			wantWrites: map[string]string{KeyRatio: "16:9"},
			wantNotes:  []Note{{Reason: NoteReasonCapabilityReconcile, Field: KeyRatio, From: "4:3", To: "16:9"}},
		},
		{
			name:    "unsupported falls back to node static default",
			current: map[string]string{KeyRatio: "4:3"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio: optionCap([]string{"1:1", "16:9"}, ""),
			}},
			wantWrites: map[string]string{KeyRatio: "1:1"},
			wantNotes:  []Note{{Reason: NoteReasonCapabilityReconcile, Field: KeyRatio, From: "4:3", To: "1:1"}},
		},
		{
			name:    "unsupported with no default and not required clears value",
			current: map[string]string{KeyQuality: "ultra"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyQuality: optionCap([]string{"high"}, ""),
			}},
			wantWrites: map[string]string{KeyQuality: ""},
			wantNotes:  []Note{{Reason: NoteReasonCapabilityReconcile, Field: KeyQuality, From: "ultra", To: ""}},
		},
		{
			name:    "missing required no default",
			fields:  []Field{requiredNoDefaultField(KeyQuality)},
			current: map[string]string{KeyQuality: "ultra"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyQuality: optionCap([]string{"high"}, ""),
			}},
			wantWrites: map[string]string{KeyQuality: ""},
			wantNotes:  []Note{{Reason: NoteReasonMissingRequired, Field: KeyQuality, From: "ultra", To: ""}},
		},
		{
			name:    "explicit value wins and is not reverted",
			current: map[string]string{KeyRatio: "4:3"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio: optionCap([]string{"1:1"}, "1:1"),
			}},
			explicit:   map[string]bool{KeyRatio: true},
			wantWrites: map[string]string{},
		},
		{
			name:    "count never participates even with a capability entry",
			current: map[string]string{KeyCount: "5"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyCount: optionCap([]string{"1"}, "1"),
			}},
			wantWrites: map[string]string{},
		},
		{
			name:    "model and sizeSource are B keys",
			current: map[string]string{KeyModel: "old", KeySizeSource: "manual"},
			cap: Capability{Options: map[string]OptionCapability{
				KeySizeSource: optionCap([]string{"default"}, "default"),
			}},
			wantWrites: map[string]string{},
		},
		{
			name: "sizeSource reference skips size and ratio only",
			current: map[string]string{
				KeySizeSource: "reference", KeyRatio: "4:3", KeySize: "odd", KeyQuality: "ultra",
			},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio:   optionCap([]string{"1:1"}, "1:1"),
				KeySize:    optionCap([]string{"512x512"}, "512x512"),
				KeyQuality: optionCap([]string{"high"}, "high"),
			}},
			wantWrites: map[string]string{KeyQuality: "high"},
			wantNotes:  []Note{{Reason: NoteReasonCapabilityReconcile, Field: KeyQuality, From: "ultra", To: "high"}},
		},
		{
			name:    "sizeSource manual does not skip dimensions",
			current: map[string]string{KeySizeSource: "manual", KeyRatio: "4:3"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio: optionCap([]string{"1:1"}, "1:1"),
			}},
			wantWrites: map[string]string{KeyRatio: "1:1"},
			wantNotes:  []Note{{Reason: NoteReasonCapabilityReconcile, Field: KeyRatio, From: "4:3", To: "1:1"}},
		},
		{
			name:       "empty options is wildcard and preserves everything",
			current:    map[string]string{KeyRatio: "4:3", KeySize: "odd", KeyQuality: "ultra"},
			cap:        Capability{},
			wantWrites: map[string]string{},
		},
		{
			name:    "empty Values means unlimited",
			current: map[string]string{KeyRatio: "4:3"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio: optionCap(nil, "1:1"),
			}},
			wantWrites: map[string]string{},
		},
		{
			name:    "several fallbacks are emitted in sorted field order",
			current: map[string]string{KeyVoice: "male", KeyRatio: "4:3"},
			cap: Capability{Options: map[string]OptionCapability{
				KeyRatio: optionCap([]string{"1:1"}, "1:1"),
				KeyVoice: optionCap([]string{"female"}, "female"),
			}},
			wantWrites: map[string]string{KeyRatio: "1:1", KeyVoice: "female"},
			wantNotes: []Note{
				{Reason: NoteReasonCapabilityReconcile, Field: KeyRatio, From: "4:3", To: "1:1"},
				{Reason: NoteReasonCapabilityReconcile, Field: KeyVoice, From: "male", To: "female"},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fs := fields
			if tc.fields != nil {
				fs = tc.fields
			}
			writes, notes := ReconcileSettings(fs, tc.current, tc.cap, tc.explicit)
			if !reflect.DeepEqual(writes, tc.wantWrites) {
				t.Errorf("writes = %v, want %v", writes, tc.wantWrites)
			}
			if !reflect.DeepEqual(notes, tc.wantNotes) {
				t.Errorf("notes = %v, want %v", notes, tc.wantNotes)
			}
		})
	}
}

func TestReconcileSettings_Idempotent(t *testing.T) {
	fields := reconcileFields()
	current := map[string]string{KeyRatio: "4:3", KeySize: "odd", KeyQuality: "ultra"}
	cap := Capability{Options: map[string]OptionCapability{
		KeyRatio:   optionCap([]string{"1:1"}, "1:1"),
		KeySize:    optionCap([]string{"512x512"}, "512x512"),
		KeyQuality: optionCap([]string{"high"}, "high"),
	}}

	writes1, notes1 := ReconcileSettings(fields, current, cap, nil)
	writes1b, notes1b := ReconcileSettings(fields, current, cap, nil)
	if !reflect.DeepEqual(writes1, writes1b) || !reflect.DeepEqual(notes1, notes1b) {
		t.Fatal("same input must produce the same writes and notes")
	}

	next := make(map[string]string, len(current)+len(writes1))
	for k, v := range current {
		next[k] = v
	}
	for k, v := range writes1 {
		next[k] = v
	}
	writes2, notes2 := ReconcileSettings(fields, next, cap, nil)
	if len(writes2) != 0 || len(notes2) != 0 {
		t.Errorf("second pass must be a no-op, got writes=%v notes=%v", writes2, notes2)
	}
}

func TestDefaults_Precedence(t *testing.T) {
	fields := []Field{
		enumSetting(KeyRatio, "settings.ratio", []string{"1:1", "16:9", "4:3"}, "1:1"),
		settingField(KeySize, "settings.size", KindString, "node-size"),
		settingField(KeyDuration, "settings.duration", KindNumber, ""),
		settingField(KeyQuality, "settings.quality", KindString, ""),
		settingField(KeyModel, "settings.model", KindString, "node-model"),
		countField(),
		enumSetting(KeySizeSource, "settings.sizeSource", []string{"default", "manual", "reference"}, "default"),
	}
	cap := Capability{Options: map[string]OptionCapability{
		KeyRatio:    {Default: "16:9"},
		KeySize:     {Default: ""},
		KeyDuration: {Default: "6"},
		KeyQuality:  {},
	}}

	got := Defaults(fields, cap)
	want := map[string]string{
		KeyRatio:    "16:9",
		KeySize:     "node-size",
		KeyDuration: "6",
		KeyQuality:  "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Defaults = %v, want %v", got, want)
	}
	for _, b := range []string{KeyModel, KeyCount, KeySizeSource} {
		if _, ok := got[b]; ok {
			t.Errorf("B-class key %q must not appear in Defaults", b)
		}
	}
}

func TestSizeSourceDeclaration(t *testing.T) {
	wantValues := []string{"default", "manual", "reference"}
	wantWriters := []api.Surface{api.SurfaceUser, api.SurfaceProgram, api.SurfaceAgent}
	for _, typ := range []string{"image", "video"} {
		f, ok := FieldOf(typ, KeySizeSource)
		if !ok {
			t.Errorf("%s: sizeSource declaration missing", typ)
			continue
		}
		if f.Domain != DomainSetting {
			t.Errorf("%s: sizeSource domain = %q, want %q", typ, f.Domain, DomainSetting)
		}
		if f.Kind != KindEnum {
			t.Errorf("%s: sizeSource kind = %q, want %q", typ, f.Kind, KindEnum)
		}
		if f.Control != ControlSelect {
			t.Errorf("%s: sizeSource control = %q, want %q", typ, f.Control, ControlSelect)
		}
		if !reflect.DeepEqual(f.Values, wantValues) {
			t.Errorf("%s: sizeSource values = %v, want %v", typ, f.Values, wantValues)
		}
		if f.Default != "default" {
			t.Errorf("%s: sizeSource default = %q, want default", typ, f.Default)
		}
		if !reflect.DeepEqual(f.Writers, wantWriters) {
			t.Errorf("%s: sizeSource writers = %v, want %v", typ, f.Writers, wantWriters)
		}
	}
	if _, ok := FieldOf("audio", KeySizeSource); ok {
		t.Error("audio must not declare sizeSource")
	}
	for _, k := range CapabilitySettingKeys() {
		if k == KeySizeSource {
			t.Fatal("sizeSource is B-class and must not be in the A-class key set")
		}
	}
}

func TestUnsupportedSettings(t *testing.T) {
	cap := Capability{ModelID: "model-B", Options: map[string]OptionCapability{
		KeyRatio:   optionCap([]string{"1:1", "16:9"}, "1:1"),
		KeyQuality: optionCap([]string{"high"}, "high"),
		KeySize:    optionCap([]string{"1024x1024"}, "1024x1024"),
	}}
	cases := []struct {
		name    string
		current map[string]string
		want    []UnsupportedSetting
	}{
		{"supported kept", map[string]string{KeyRatio: "16:9", KeyQuality: "high"}, nil},
		{"unsupported reported sorted", map[string]string{KeyRatio: "4:3", KeyQuality: "ultra"}, []UnsupportedSetting{{Field: KeyQuality, Value: "ultra"}, {Field: KeyRatio, Value: "4:3"}}},
		{"sentinels preserved", map[string]string{KeyRatio: "auto", KeySize: "any", KeyQuality: ""}, nil},
		{"sizeSource reference skips dimensions but not quality", map[string]string{KeySizeSource: "reference", KeyRatio: "4:3", KeySize: "odd", KeyQuality: "ultra"}, []UnsupportedSetting{{Field: KeyQuality, Value: "ultra"}}},
		{"empty values means unlimited", map[string]string{KeyVoice: "male"}, nil},
		{"undeclared option allowed", map[string]string{KeyDuration: "99"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := UnsupportedSettings(tc.current, cap)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("UnsupportedSettings = %+v, want %+v", got, tc.want)
			}
		})
	}
}
