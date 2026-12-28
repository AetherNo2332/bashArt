package api

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

// expectedActions is the closed audit-action vocabulary owned by the identity
// capability. It is the completeness list: any Action* constant added or removed
// in action.go must update this list, and the AST scan fails until it does.
var expectedActions = map[string]string{
	"ActionRegister":          "identity.register",
	"ActionLoginSuccess":      "identity.login_success",
	"ActionLoginFailure":      "identity.login_failure",
	"ActionOAuthLogin":        "identity.oauth_login",
	"ActionOAuthBind":         "identity.oauth_bind",
	"ActionLogout":            "identity.logout",
	"ActionAdminCreate":       "identity.admin.create",
	"ActionAdminUpdate":       "identity.admin.update",
	"ActionAdminDisable":      "identity.admin.disable",
	"ActionAvatarPreset":      "identity.avatar_preset",
	"ActionSignupHookFailure": "identity.signup_hook_failure",
}

// TestActionConstants_ClosedVocabulary parses action.go and pins the exact set
// and spelling of the exported Action* constants, so a drift between the
// registered names and their string values fails the build.
func TestActionConstants_ClosedVocabulary(t *testing.T) {
	const source = "action.go"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, source, nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse %s: %v", source, err)
	}
	got := map[string]string{}
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			valueSpec, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, name := range valueSpec.Names {
				if !strings.HasPrefix(name.Name, "Action") {
					continue
				}
				literal, ok := valueSpec.Values[i].(*ast.BasicLit)
				if !ok || literal.Kind != token.STRING {
					t.Fatalf("constant %s is not a plain string literal", name.Name)
				}
				got[name.Name] = strings.Trim(literal.Value, `"`)
			}
		}
	}
	if !reflectDeepEqual(got, expectedActions) {
		t.Fatalf("action vocabulary = %v, want closed set %v", got, expectedActions)
	}
}

func reflectDeepEqual(got, want map[string]string) bool {
	if len(got) != len(want) {
		return false
	}
	for name, value := range want {
		if got[name] != value {
			return false
		}
	}
	return true
}

// TestNameProjection_Masked keeps the first rune of each visible name and
// redacts the rest; empty values stay empty.
func TestNameProjection_Masked(t *testing.T) {
	cases := []struct {
		in, want NameProjection
	}{
		{
			NameProjection{UserName: "alice", DisplayName: "Alice Wonderland", Account: "alice@example.com"},
			NameProjection{UserName: "a**", DisplayName: "A**", Account: "a**"},
		},
		{
			NameProjection{UserName: "爱丽丝", DisplayName: "", Account: "  "},
			NameProjection{UserName: "爱**", DisplayName: "", Account: ""},
		},
		{
			NameProjection{},
			NameProjection{},
		},
	}
	for _, tc := range cases {
		if got := tc.in.Masked(); got != tc.want {
			t.Fatalf("Masked(%+v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

// TestAgreementLimits_Validate pins the rune bounds (60 title / 20000 content)
// by rune count, not bytes; an empty title or content is accepted, and a
// violation is api.ErrInvalid.
func TestAgreementLimits_Validate(t *testing.T) {
	limits := AgreementLimits{}
	overTitle := strings.Repeat("界", AgreementMaxTitleRunes+1)
	atTitle := strings.Repeat("界", AgreementMaxTitleRunes)
	overContent := strings.Repeat("界", AgreementMaxContentRunes+1)
	atContent := strings.Repeat("界", AgreementMaxContentRunes)

	if err := limits.Validate("", ""); err != nil {
		t.Fatalf("empty title/content rejected: %v", err)
	}
	if err := limits.Validate(atTitle, atContent); err != nil {
		t.Fatalf("boundary-length text rejected: %v", err)
	}
	if err := limits.Validate(overTitle, atContent); !errors.Is(err, ErrInvalid) {
		t.Fatalf("title over limit = %v, want ErrInvalid", err)
	}
	if err := limits.Validate(atTitle, overContent); !errors.Is(err, ErrInvalid) {
		t.Fatalf("content over limit = %v, want ErrInvalid", err)
	}
	// Multibyte text must be counted by rune, not byte length.
	if utf8.RuneCountInString(atTitle) != AgreementMaxTitleRunes || utf8.RuneCountInString(atTitle) == len(atTitle) {
		t.Fatal("test fixture is not multibyte")
	}
}

// TestAPIFiles_CarryAxisDeclaration pins that every production file in this
// package opens with the axis declaration line (the axis anchor lives in the
// file header, no second center mapping table).
func TestAPIFiles_CarryAxisDeclaration(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read api dir: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		first := strings.TrimSpace(strings.SplitN(string(raw), "\n", 2)[0])
		if !strings.HasPrefix(first, "// axis:") {
			t.Fatalf("%s first line %q does not carry the axis declaration", name, first)
		}
	}
}
