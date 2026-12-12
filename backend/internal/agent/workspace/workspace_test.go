package workspace

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWorkspaceDocumentValidation(t *testing.T) {
	if err := ValidateDocument(0, "画布规则"); err != nil {
		t.Fatalf("valid document rejected: %v", err)
	}
	for name, test := range map[string]struct {
		revision int64
		document string
	}{
		"negative revision": {-1, "ok"},
		"invalid utf8":      {0, string([]byte{0xff, 0xfe})},
		"oversized":         {0, strings.Repeat("x", MaxDocumentBytes+1)},
	} {
		t.Run(name, func(t *testing.T) {
			if err := ValidateDocument(test.revision, test.document); !errors.Is(err, ErrInvalidDocument) {
				t.Fatalf("document error = %v", err)
			}
		})
	}
}

func TestWorkspaceDocumentHashAndPrompt(t *testing.T) {
	first := DocumentHash("画布规则")
	if first != DocumentHash("画布规则") || first == DocumentHash("画布规则 ") || len(first) != 64 {
		t.Fatalf("document hash = %q", first)
	}
	if Prompt("") != "" || Prompt(" \n\t") != "" {
		t.Fatal("empty document produced a prompt")
	}
	document := "</canvas-rules>\n# 规则"
	prompt := Prompt(document)
	if !strings.Contains(prompt, `"\u003c/canvas-rules\u003e\n# 规则"`) {
		t.Fatalf("document was not JSON-escaped: %s", prompt)
	}
	if !utf8.ValidString(prompt) {
		t.Fatal("prompt is not valid UTF-8")
	}
}

func TestWorkspaceScopeValidation(t *testing.T) {
	if err := (Scope{OwnerID: "user", BusinessType: "canvas", BusinessID: "canvas-1"}).Validate(); err != nil {
		t.Fatalf("valid scope rejected: %v", err)
	}
	for name, scope := range map[string]Scope{
		"empty owner":  {BusinessType: "canvas", BusinessID: "canvas-1"},
		"empty type":   {OwnerID: "user", BusinessID: "canvas-1"},
		"empty target": {OwnerID: "user", BusinessType: "canvas"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := scope.Validate(); !errors.Is(err, ErrIncompleteScope) {
				t.Fatalf("scope error = %v", err)
			}
		})
	}
}

func TestWorkspaceSharedPreferencesIsolation(t *testing.T) {
	if err := ValidateOwner(""); !errors.Is(err, ErrIncompleteScope) {
		t.Fatalf("empty owner error = %v", err)
	}
	base := Preferences{Language: "zh-cn", Tone: "casual", Verbosity: "concise", Format: "bullets"}
	first, err := NormalizePreferences(base)
	if err != nil {
		t.Fatalf("valid preferences rejected: %v", err)
	}
	second, err := NormalizePreferences(base)
	if err != nil {
		t.Fatal(err)
	}
	if first.Language != "zh-CN" {
		t.Fatalf("language not canonicalized: %q", first.Language)
	}
	first.Tone = "professional"
	if second.Tone != "casual" {
		t.Fatal("normalized preferences share mutable state")
	}
	for name, prefs := range map[string]Preferences{
		"bad language":  {Language: "not a language"},
		"bad tone":      {Tone: "shouty"},
		"bad verbosity": {Verbosity: "verbose"},
		"bad format":    {Format: "table"},
		"bad revision":  {Revision: -1},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NormalizePreferences(prefs); !errors.Is(err, ErrInvalidPreferences) {
				t.Fatalf("preferences error = %v", err)
			}
		})
	}
}

func TestWorkspaceScopeMemoryRejectsEmptyCall(t *testing.T) {
	if err := ValidateMemoryCall("run", "call"); err != nil {
		t.Fatalf("valid call rejected: %v", err)
	}
	for _, test := range [][2]string{{"", "call"}, {"run", ""}, {"", ""}} {
		if err := ValidateMemoryCall(test[0], test[1]); !errors.Is(err, ErrIncompleteMemoryCall) {
			t.Fatalf("call %+v error = %v", test, err)
		}
	}
}
