package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	identityapi "bashart/backend/capability/identity/api"
	skillsapi "bashart/backend/capability/skills/api"
	"bashart/backend/foundation/identity"
	"bashart/backend/foundation/toolapi"
)

type fakeSkillsReader struct {
	calls     int
	principal identity.Principal
	skillID   string
	versionID string
	res       skillsapi.SaveSkillFilesResult
	err       error
}

func (f *fakeSkillsReader) ReadSkillVersionFiles(_ context.Context, principal identity.Principal, skillID, versionID string) (skillsapi.SaveSkillFilesResult, error) {
	f.calls++
	f.principal = principal
	f.skillID = skillID
	f.versionID = versionID
	if f.err != nil {
		return skillsapi.SaveSkillFilesResult{}, f.err
	}
	return f.res, nil
}

type fakePrincipals struct {
	calls     int
	userID    string
	principal identity.Principal
	err       error
}

func (f *fakePrincipals) TaskPrincipal(_ context.Context, userID string) (identity.Principal, error) {
	f.calls++
	f.userID = userID
	if f.err != nil {
		return identity.Principal{}, f.err
	}
	return f.principal, nil
}

func newProviderFixture(t *testing.T, files []skillsapi.SkillPackageFile) (*Provider, *fakeSkillsReader, *fakePrincipals) {
	t.Helper()
	reader := &fakeSkillsReader{res: skillsapi.SaveSkillFilesResult{
		SkillID: "sk-1", VersionID: "ver-1", Files: files,
	}}
	principals := &fakePrincipals{principal: identity.Principal{UserID: "alice", Status: "active"}}
	provider, err := New(Deps{Skills: reader, Principals: principals})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return provider, reader, principals
}

func fileReadCall(t *testing.T, args any, pin string) toolapi.Call {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	return toolapi.Call{
		Name:       ToolFileRead,
		Run:        toolapi.RunRef{RunID: "run-1", LeaseID: "lease-1", Surface: "agent", ScopeID: "canvas-1"},
		Caller:     toolapi.PrincipalView{UserID: "alice"},
		Args:       raw,
		VersionPin: pin,
	}
}

func requireToolAPIError(t *testing.T, err error, class toolapi.ErrorClass) *toolapi.Error {
	t.Helper()
	if err == nil {
		t.Fatalf("want toolapi error with class %v, got nil", class)
	}
	var toolErr *toolapi.Error
	if !errors.As(err, &toolErr) || toolErr == nil {
		t.Fatalf("error = %T %v, want *toolapi.Error", err, err)
	}
	if toolErr.Class != class {
		t.Fatalf("error class = %v (%q), want %v", toolErr.Class, toolErr.Message, class)
	}
	if strings.TrimSpace(toolErr.Message) == "" {
		t.Fatal("toolapi error message is empty")
	}
	return toolErr
}

func requireReadResult(t *testing.T, result toolapi.Result) FileReadResult {
	t.Helper()
	if len(result.Content) != 1 || result.Content[0].Kind != "json" {
		t.Fatalf("result content = %+v, want one json fragment", result.Content)
	}
	var out FileReadResult
	if err := json.Unmarshal([]byte(result.Content[0].Text), &out); err != nil {
		t.Fatalf("decode result %q: %v", result.Content[0].Text, err)
	}
	return out
}

func TestProvider_ToolsContract(t *testing.T) {
	specs := (&Provider{}).Tools()
	if len(specs) != 2 {
		t.Fatalf("Tools() = %d specs, want 2", len(specs))
	}
	spec := specs[0]
	if spec.Name != toolapi.Name(ToolFileRead) || ToolFileRead != "skill.file.read" {
		t.Fatalf("tool name = %q, want skill.file.read", spec.Name)
	}
	listSpec := specs[1]
	if listSpec.Name != toolapi.Name(ToolFileList) || ToolFileList != "skill.file.list" {
		t.Fatalf("list tool name = %q, want skill.file.list", listSpec.Name)
	}
	if listSpec.Version != 1 || listSpec.Write || listSpec.Approval != toolapi.ApprovalNone {
		t.Fatalf("list spec version/write/approval = %d/%v/%v", listSpec.Version, listSpec.Write, listSpec.Approval)
	}
	if !reflect.DeepEqual(listSpec.Scopes, []string{"platform", "canvas", "drama", "drama_episode"}) {
		t.Fatalf("list scopes = %v", listSpec.Scopes)
	}
	if !json.Valid(listSpec.InputSchema) || !json.Valid(listSpec.OutputSchema) {
		t.Fatalf("list schemas are not valid JSON: %s / %s", listSpec.InputSchema, listSpec.OutputSchema)
	}
	if spec.Version != 1 || spec.Write || spec.Approval != toolapi.ApprovalNone {
		t.Fatalf("spec version/write/approval = %d/%v/%v", spec.Version, spec.Write, spec.Approval)
	}
	if !reflect.DeepEqual(spec.Surfaces, []string{"agent"}) {
		t.Fatalf("surfaces = %v, want [agent]", spec.Surfaces)
	}
	if !reflect.DeepEqual(spec.Scopes, []string{"platform", "canvas", "drama", "drama_episode"}) {
		t.Fatalf("scopes = %v", spec.Scopes)
	}
	if spec.Cost != (toolapi.CostHint{}) {
		t.Fatalf("cost = %+v, want zero read cost", spec.Cost)
	}
	if !json.Valid(spec.InputSchema) || !json.Valid(spec.OutputSchema) {
		t.Fatalf("schemas are not valid JSON: %s / %s", spec.InputSchema, spec.OutputSchema)
	}
	var input struct {
		Type                 string                    `json:"type"`
		AdditionalProperties *bool                     `json:"additionalProperties"`
		Required             []string                  `json:"required"`
		Properties           map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(spec.InputSchema, &input); err != nil {
		t.Fatalf("decode input schema: %v", err)
	}
	if input.Type != "object" || input.AdditionalProperties == nil || *input.AdditionalProperties {
		t.Fatalf("input schema type/additionalProperties = %q/%v", input.Type, input.AdditionalProperties)
	}
	if !reflect.DeepEqual(input.Required, []string{"skill_id", "path"}) {
		t.Fatalf("input required = %v", input.Required)
	}
	for _, key := range []string{"skill_id", "path", "offset", "limit"} {
		if _, ok := input.Properties[key]; !ok {
			t.Fatalf("input schema is missing property %q", key)
		}
	}
	if input.Properties["limit"]["maximum"] != float64(MaxReadLimit) || input.Properties["limit"]["default"] != float64(DefaultReadLimit) {
		t.Fatalf("limit schema = %v", input.Properties["limit"])
	}
	if input.Properties["offset"]["minimum"] != float64(0) || input.Properties["offset"]["default"] != float64(0) {
		t.Fatalf("offset schema = %v", input.Properties["offset"])
	}
	var output struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(spec.OutputSchema, &output); err != nil {
		t.Fatalf("decode output schema: %v", err)
	}
	wantOutput := []string{"skill_id", "version_id", "path", "offset", "limit", "total_runes", "has_more", "content"}
	if !reflect.DeepEqual(output.Required, wantOutput) {
		t.Fatalf("output required = %v, want %v", output.Required, wantOutput)
	}
}

func TestNew_RequiresSkillsAndPrincipals(t *testing.T) {
	if _, err := New(Deps{Principals: &fakePrincipals{}}); err == nil {
		t.Fatal("New with nil Skills succeeded")
	}
	if _, err := New(Deps{Skills: &fakeSkillsReader{}}); err == nil {
		t.Fatal("New with nil Principals succeeded")
	}
	if p, err := New(Deps{Skills: &fakeSkillsReader{}, Principals: &fakePrincipals{}}); err != nil || p == nil {
		t.Fatalf("New valid deps = (%v, %v)", p, err)
	}
}

func TestInvoke_ReadsPinnedVersionAndPagesByRune(t *testing.T) {
	content := "甲乙丙丁戊己庚辛壬癸"
	files := []skillsapi.SkillPackageFile{
		{Path: "SKILL.md", Content: "# 主说明\n"},
		{Path: "refs/guide.md", Content: content},
	}
	provider, reader, principals := newProviderFixture(t, files)
	result, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{
		"skill_id": "sk-1", "path": "refs/guide.md",
	}, "ver-1"))
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	got := requireReadResult(t, result)
	if got.SkillID != "sk-1" || got.VersionID != "ver-1" || got.Path != "refs/guide.md" {
		t.Fatalf("result identity = %+v", got)
	}
	if got.Offset != 0 || got.Limit != DefaultReadLimit || got.TotalRunes != utf8.RuneCountInString(content) || got.HasMore || got.Content != content {
		t.Fatalf("default page = %+v", got)
	}
	if reader.calls != 1 || reader.skillID != "sk-1" || reader.versionID != "ver-1" {
		t.Fatalf("reader calls/args = %d/%q/%q", reader.calls, reader.skillID, reader.versionID)
	}
	if principals.calls != 1 || principals.userID != "alice" {
		t.Fatalf("principal calls/user = %d/%q", principals.calls, principals.userID)
	}
	if reader.principal.UserID != "alice" || reader.principal.Status != "active" {
		t.Fatalf("resolved principal passed to skills = %+v", reader.principal)
	}

	cases := []struct {
		name        string
		offset      int
		limit       int
		wantContent string
		wantMore    bool
		wantLimit   int
	}{
		{"first_page", 0, 3, "甲乙丙", true, 3},
		{"middle_page", 3, 4, "丁戊己庚", true, 4},
		{"last_partial_page", 8, 5, "壬癸", false, 5},
		{"exact_end_offset", 10, 1, "", false, 1},
		{"beyond_end_offset", 12, 2, "", false, 2},
		{"full_exact_limit", 0, 10, content, false, 10},
		{"one_before_end", 0, 9, "甲乙丙丁戊己庚辛壬", true, 9},
		{"single_rune_page", 4, 1, "戊", true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := map[string]any{"skill_id": "sk-1", "path": "refs/guide.md", "offset": tc.offset, "limit": tc.limit}
			res, err := provider.Invoke(context.Background(), fileReadCall(t, args, "ver-1"))
			if err != nil {
				t.Fatalf("Invoke: %v", err)
			}
			page := requireReadResult(t, res)
			if page.Content != tc.wantContent || page.HasMore != tc.wantMore || page.Offset != tc.offset ||
				page.Limit != tc.wantLimit || page.TotalRunes != 10 || page.Path != "refs/guide.md" {
				t.Fatalf("page = %+v", page)
			}
		})
	}

	// Concatenating every one-rune page reproduces the exact multi-byte content
	// without splitting any rune.
	var rebuilt strings.Builder
	for offset := 0; offset < 10; offset++ {
		res, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{
			"skill_id": "sk-1", "path": "refs/guide.md", "offset": offset, "limit": 1,
		}, "ver-1"))
		if err != nil {
			t.Fatalf("Invoke offset %d: %v", offset, err)
		}
		page := requireReadResult(t, res)
		if utf8.RuneCountInString(page.Content) != 1 || !utf8.ValidString(page.Content) {
			t.Fatalf("offset %d content = %q", offset, page.Content)
		}
		rebuilt.WriteString(page.Content)
		if wantMore := offset < 9; page.HasMore != wantMore {
			t.Fatalf("offset %d has_more = %v, want %v", offset, page.HasMore, wantMore)
		}
	}
	if rebuilt.String() != content {
		t.Fatalf("rebuilt = %q, want %q", rebuilt.String(), content)
	}

	// A 4-byte emoji rune is never split either.
	emojiFiles := []skillsapi.SkillPackageFile{{Path: "notes.txt", Content: "a😀b"}}
	provider2, _, _ := newProviderFixture(t, emojiFiles)
	emojiRes, err := provider2.Invoke(context.Background(), fileReadCall(t, map[string]any{
		"skill_id": "sk-1", "path": "notes.txt", "offset": 1, "limit": 1,
	}, "ver-1"))
	if err != nil {
		t.Fatalf("emoji Invoke: %v", err)
	}
	if got := requireReadResult(t, emojiRes); got.Content != "😀" || got.TotalRunes != 3 || got.HasMore != true {
		t.Fatalf("emoji page = %+v", got)
	}

	// JSON escaping in the file body survives the JSON result envelope.
	quoteFiles := []skillsapi.SkillPackageFile{{Path: "notes.txt", Content: "line \"one\"\n\tline two\\"}}
	provider3, _, _ := newProviderFixture(t, quoteFiles)
	quoteRes, err := provider3.Invoke(context.Background(), fileReadCall(t, map[string]any{
		"skill_id": "sk-1", "path": "notes.txt",
	}, "ver-1"))
	if err != nil {
		t.Fatalf("quote Invoke: %v", err)
	}
	if got := requireReadResult(t, quoteRes); got.Content != quoteFiles[0].Content {
		t.Fatalf("quoted content = %q, want %q", got.Content, quoteFiles[0].Content)
	}
}

func TestInvoke_RejectsInvalidArgumentsAndPaths(t *testing.T) {
	provider, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{
		{Path: "SKILL.md", Content: "# ok\n"},
	})
	longPath := strings.Repeat("a", 998) + ".md"
	if len(longPath) != 1001 {
		t.Fatalf("test path length = %d, want 1001", len(longPath))
	}
	argsCases := []struct {
		name string
		args any
	}{
		{"missing_skill_id", map[string]any{"path": "SKILL.md"}},
		{"blank_skill_id", map[string]any{"skill_id": "   ", "path": "SKILL.md"}},
		{"non_string_skill_id", map[string]any{"skill_id": 5, "path": "SKILL.md"}},
		{"missing_path", map[string]any{"skill_id": "sk-1"}},
		{"blank_path", map[string]any{"skill_id": "sk-1", "path": "  "}},
		{"non_string_path", map[string]any{"skill_id": "sk-1", "path": 7}},
		{"unknown_field", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "version_id": "ver-1"}},
		{"wrong_offset_type", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "offset": "0"}},
		{"negative_offset", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "offset": -1}},
		{"zero_limit", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "limit": 0}},
		{"negative_limit", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "limit": -3}},
		{"limit_above_max", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "limit": MaxReadLimit + 1}},
		{"fractional_limit", map[string]any{"skill_id": "sk-1", "path": "SKILL.md", "limit": 1.5}},
		{"nul_path", map[string]any{"skill_id": "sk-1", "path": "bad\x00name.md"}},
		{"leading_slash", map[string]any{"skill_id": "sk-1", "path": "/etc/passwd.md"}},
		{"backslash", map[string]any{"skill_id": "sk-1", "path": `refs\guide.md`}},
		{"drive_colon", map[string]any{"skill_id": "sk-1", "path": "C:/secret.md"}},
		{"colon_name", map[string]any{"skill_id": "sk-1", "path": "refs/a:b.md"}},
		{"dot_segment", map[string]any{"skill_id": "sk-1", "path": "refs/./guide.md"}},
		{"dotdot_segment", map[string]any{"skill_id": "sk-1", "path": "refs/../SKILL.md"}},
		{"dot_only", map[string]any{"skill_id": "sk-1", "path": "."}},
		{"dotdot_only", map[string]any{"skill_id": "sk-1", "path": ".."}},
		{"empty_segment", map[string]any{"skill_id": "sk-1", "path": "refs//guide.md"}},
		{"trailing_slash", map[string]any{"skill_id": "sk-1", "path": "refs/"}},
		{"git_segment", map[string]any{"skill_id": "sk-1", "path": ".git/config.md"}},
		{"nested_git_segment", map[string]any{"skill_id": "sk-1", "path": "pkg/.git/HEAD.md"}},
		{"uppercase_git_segment", map[string]any{"skill_id": "sk-1", "path": "pkg/.GIT/config.md"}},
		{"path_too_long", map[string]any{"skill_id": "sk-1", "path": longPath}},
		{"control_char_path", map[string]any{"skill_id": "sk-1", "path": "refs/a\x01b.md"}},
	}
	for _, tc := range argsCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := provider.Invoke(context.Background(), fileReadCall(t, tc.args, "ver-1"))
			requireToolAPIError(t, err, toolapi.ErrInvalid)
		})
	}
	for name, raw := range map[string]string{
		"empty_args":  ``,
		"null_args":   `null`,
		"array_args":  `["SKILL.md"]`,
		"string_args": `"SKILL.md"`,
		"trailing":    `{"skill_id":"sk-1","path":"SKILL.md"} {}`,
	} {
		t.Run(name, func(t *testing.T) {
			call := fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "SKILL.md"}, "ver-1")
			call.Args = json.RawMessage(raw)
			_, err := provider.Invoke(context.Background(), call)
			requireToolAPIError(t, err, toolapi.ErrInvalid)
		})
	}
	if reader.calls != 0 || principals.calls != 0 {
		t.Fatalf("invalid args reached principal/reader: %d/%d", principals.calls, reader.calls)
	}

	// A 1000-rune path is accepted by argument validation (and then reported as
	// a missing file, not a path-length error); 1001 Chinese runes are rejected.
	exactPath := strings.Repeat("a", 997) + ".md"
	if utf8.RuneCountInString(exactPath) != MaxReadPathLength {
		t.Fatalf("exact path runes = %d", utf8.RuneCountInString(exactPath))
	}
	_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": exactPath}, "ver-1"))
	te := requireToolAPIError(t, err, toolapi.ErrInvalid)
	if !strings.Contains(te.Message, "was not found") {
		t.Fatalf("1000-rune path error = %q, want not-found classification", te.Message)
	}
	longRunes := strings.Repeat("中", MaxReadPathLength+1)
	_, err = provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": longRunes}, "ver-1"))
	te = requireToolAPIError(t, err, toolapi.ErrInvalid)
	if !strings.Contains(te.Message, "at most") {
		t.Fatalf("1001-rune path error = %q, want length bound", te.Message)
	}
}

func TestInvoke_ReadableExtensionsAndAvailableFilesHint(t *testing.T) {
	files := []skillsapi.SkillPackageFile{
		{Path: "SKILL.md", Content: "# skill\n"},
		{Path: "refs/guide.md", Content: "# guide\n"},
		{Path: "notes.txt", Content: "notes\n"},
		{Path: "data/info.json", Content: `{"a":1}`},
		{Path: "data/table.csv", Content: "a,b\n1,2\n"},
		{Path: "config.yaml", Content: "a: 1\n"},
		{Path: "config.yml", Content: "b: 2\n"},
		{Path: "pages/index.html", Content: "<p>x</p>"},
		{Path: "scripts/tool.py", Content: "print(1)\n"},
		{Path: "image.svg", Content: "<svg></svg>"},
		{Path: "assets/logo.png", Content: "\x89PNG\r\n"},
		{Path: "hidden/.secret.md", Content: "shh\n"},
		{Path: "credentials.json", Content: `{"password":"x"}`},
		{Path: "binary.txt", Content: "a\x00b"},
		{Path: "ctrl.txt", Content: "a\x1bb"},
	}
	provider, reader, _ := newProviderFixture(t, files)

	readable := []string{
		"SKILL.md", "config.yaml", "config.yml", "data/info.json", "data/table.csv",
		"image.svg", "notes.txt", "pages/index.html", "refs/guide.md", "scripts/tool.py",
	}
	for _, path := range readable {
		t.Run("allowed_"+strings.ReplaceAll(path, "/", "_"), func(t *testing.T) {
			res, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": path}, "ver-1"))
			if err != nil {
				t.Fatalf("Invoke %q: %v", path, err)
			}
			if got := requireReadResult(t, res); got.Path != path {
				t.Fatalf("result path = %q, want %q", got.Path, path)
			}
		})
	}
	reader.calls = 0
	checkHint := func(t *testing.T, err error, wantFragment string) {
		t.Helper()
		te := requireToolAPIError(t, err, toolapi.ErrInvalid)
		before, hint, found := strings.Cut(te.Message, "; ")
		if !found {
			t.Fatalf("error = %q, want compact skill.file.list hint", te.Message)
		}
		if !strings.Contains(before, wantFragment) {
			t.Fatalf("error = %q, want fragment %q", te.Message, wantFragment)
		}
		wantHint := fmt.Sprintf("this skill version has %d readable files; use skill.file.list (supports prefix/offset/limit) to browse", len(readable))
		if strings.TrimSpace(hint) != wantHint {
			t.Fatalf("hint = %q, want %q", hint, wantHint)
		}
		for _, hidden := range []string{"assets/logo.png", "hidden/.secret.md", "credentials.json", "binary.txt", "ctrl.txt"} {
			if strings.Contains(hint, hidden) {
				t.Fatalf("hint leaked unreadable path %q: %s", hidden, te.Message)
			}
		}
	}
	t.Run("disallowed_extension", func(t *testing.T) {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "assets/logo.png"}, "ver-1"))
		checkHint(t, err, "not a readable text file")
	})
	t.Run("secret_basename", func(t *testing.T) {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "credentials.json"}, "ver-1"))
		checkHint(t, err, "not a readable text file")
	})
	t.Run("dot_segment", func(t *testing.T) {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "hidden/.secret.md"}, "ver-1"))
		checkHint(t, err, "not a readable text file")
	})
	t.Run("binary_content", func(t *testing.T) {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "binary.txt"}, "ver-1"))
		checkHint(t, err, "not readable text")
	})
	t.Run("control_content", func(t *testing.T) {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "ctrl.txt"}, "ver-1"))
		checkHint(t, err, "not readable text")
	})
	t.Run("missing_file", func(t *testing.T) {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "refs/missing.md"}, "ver-1"))
		checkHint(t, err, "was not found")
	})
	if reader.calls == 0 {
		t.Fatal("readable-path errors should come from an authorized snapshot lookup")
	}

	// Small skill packages (<= maxAvailableFilesHint) list readable paths inline
	// without leaking unreadable/binary/secret files.
	smallProvider, _, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{
		{Path: "SKILL.md", Content: "# ok\n"},
		{Path: "refs/guide.md", Content: "# guide\n"},
		{Path: "credentials.json", Content: `{"password":"x"}`},
		{Path: "assets/logo.png", Content: "\x89PNG"},
	})
	_, err := smallProvider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "missing.md"}, "ver-1"))
	smallErr := requireToolAPIError(t, err, toolapi.ErrInvalid)
	if !strings.Contains(smallErr.Message, "available readable files: SKILL.md, refs/guide.md") || strings.Contains(smallErr.Message, "credentials.json") {
		t.Fatalf("small readable hint error = %q", smallErr.Message)
	}

	// A version without any readable file still answers with an explicit hint.
	emptyProvider, _, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "assets/logo.png", Content: "\x89PNG"}})
	_, err = emptyProvider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "notes.txt"}, "ver-1"))
	te := requireToolAPIError(t, err, toolapi.ErrInvalid)
	if !strings.Contains(te.Message, "no readable files are available") {
		t.Fatalf("empty readable hint error = %q", te.Message)
	}
}

func TestInvoke_AvailableHintIsBounded(t *testing.T) {
	files := make([]skillsapi.SkillPackageFile, 0, 60)
	for i := 0; i < 60; i++ {
		files = append(files, skillsapi.SkillPackageFile{Path: fmt.Sprintf("notes/%02d.txt", i), Content: "ok\n"})
	}
	provider, _, _ := newProviderFixture(t, files)
	_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "missing.md"}, "ver-1"))
	te := requireToolAPIError(t, err, toolapi.ErrInvalid)
	want := "this skill version has 60 readable files; use skill.file.list (supports prefix/offset/limit) to browse"
	if !strings.Contains(te.Message, want) {
		t.Fatalf("hint = %q, want %q", te.Message, want)
	}
	if strings.Contains(te.Message, "notes/00.txt") || len(te.Message) > 220 {
		t.Fatalf("large-skill error should stay compact without dumping paths: len=%d msg=%q", len(te.Message), te.Message)
	}
}

func TestInvoke_RejectsBinaryControlCharacters(t *testing.T) {
	disallowed := make([]rune, 0, 32)
	for r := rune(0x00); r <= 0x08; r++ {
		disallowed = append(disallowed, r)
	}
	disallowed = append(disallowed, 0x0b, 0x0c)
	for r := rune(0x0e); r <= 0x1f; r++ {
		disallowed = append(disallowed, r)
	}
	disallowed = append(disallowed, 0x7f)
	for r := rune(0x80); r <= 0x9f; r++ {
		disallowed = append(disallowed, r)
	}
	for _, r := range disallowed {
		files := []skillsapi.SkillPackageFile{{Path: "data.txt", Content: "ok" + string(r) + "end"}}
		provider, _, _ := newProviderFixture(t, files)
		_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "data.txt"}, "ver-1"))
		te := requireToolAPIError(t, err, toolapi.ErrInvalid)
		if !strings.Contains(te.Message, "not readable text") {
			t.Fatalf("control U+%04X error = %q, want non-text classification", r, te.Message)
		}
	}
	allowed := []string{"\tok\n", "ok\n", "ok\r\n", "中文😀\t\r\n"}
	for i, content := range allowed {
		files := []skillsapi.SkillPackageFile{{Path: "data.txt", Content: content}}
		provider, _, _ := newProviderFixture(t, files)
		res, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "data.txt"}, "ver-1"))
		if err != nil {
			t.Fatalf("allowed content %d: %v", i, err)
		}
		if got := requireReadResult(t, res); got.Content != content {
			t.Fatalf("allowed content %d = %q, want %q", i, got.Content, content)
		}
	}
	// Invalid UTF-8 is binary even without control code points.
	provider, _, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "data.txt", Content: string([]byte{0xff, 0xfe, 'a'})}})
	_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "data.txt"}, "ver-1"))
	te := requireToolAPIError(t, err, toolapi.ErrInvalid)
	if !strings.Contains(te.Message, "not readable text") {
		t.Fatalf("invalid UTF-8 error = %q", te.Message)
	}
}

func TestInvoke_RequiresPinAndVerifiesPinnedSnapshot(t *testing.T) {
	provider, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
	args := map[string]any{"skill_id": "sk-1", "path": "SKILL.md"}
	for _, pin := range []string{"", "   ", strings.Repeat("v", maxVersionPinLength+1), "ver 1"} {
		_, err := provider.Invoke(context.Background(), fileReadCall(t, args, pin))
		requireToolAPIError(t, err, toolapi.ErrInvalid)
	}
	if reader.calls != 0 || principals.calls != 0 {
		t.Fatalf("missing pin reached principal/reader: %d/%d", principals.calls, reader.calls)
	}

	// A version pin in model args is rejected as an unknown field: the pin is
	// trusted-envelope-only.
	_, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{
		"skill_id": "sk-1", "path": "SKILL.md", "version_id": "ver-1",
	}, "ver-1"))
	requireToolAPIError(t, err, toolapi.ErrInvalid)
	if reader.calls != 0 {
		t.Fatal("pin in model args reached reader")
	}

	// A snapshot for another version or skill is rejected, never served.
	for name, mutate := range map[string]func(*skillsapi.SaveSkillFilesResult){
		"version_mismatch": func(res *skillsapi.SaveSkillFilesResult) { res.VersionID = "ver-2" },
		"skill_mismatch":   func(res *skillsapi.SaveSkillFilesResult) { res.SkillID = "sk-2" },
		"empty_version":    func(res *skillsapi.SaveSkillFilesResult) { res.VersionID = "" },
	} {
		t.Run(name, func(t *testing.T) {
			p, reader, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
			mutate(&reader.res)
			_, err := p.Invoke(context.Background(), fileReadCall(t, args, "ver-1"))
			requireToolAPIError(t, err, toolapi.ErrInternal)
			if reader.versionID != "ver-1" || reader.skillID != "sk-1" {
				t.Fatalf("reader received %q/%q, want sk-1/ver-1", reader.skillID, reader.versionID)
			}
		})
	}

	// The envelope pin is trimmed and then forwarded unchanged.
	reader.res.VersionID = "version-7_a"
	res, err := provider.Invoke(context.Background(), fileReadCall(t, args, " version-7_a "))
	if err != nil {
		t.Fatalf("Invoke trimmed pin: %v", err)
	}
	if reader.versionID != "version-7_a" {
		t.Fatalf("reader pin = %q, want version-7_a", reader.versionID)
	}
	if got := requireReadResult(t, res); got.VersionID != "version-7_a" {
		t.Fatalf("result version = %q", got.VersionID)
	}
}

func TestInvoke_CallerAndPrincipalFailures(t *testing.T) {
	provider, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
	call := fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "SKILL.md"}, "ver-1")

	emptyCaller := call
	emptyCaller.Caller.UserID = "   "
	_, err := provider.Invoke(context.Background(), emptyCaller)
	requireToolAPIError(t, err, toolapi.ErrDenied)
	if principals.calls != 0 || reader.calls != 0 {
		t.Fatal("empty caller reached principal/reader")
	}

	wrongName := call
	wrongName.Name = "skill.file.write"
	_, err = provider.Invoke(context.Background(), wrongName)
	requireToolAPIError(t, err, toolapi.ErrInvalid)

	cases := []struct {
		name      string
		err       error
		wantClass toolapi.ErrorClass
		retryable bool
	}{
		{"denied", identityapi.ErrDenied, toolapi.ErrDenied, false},
		{"unauthenticated", identityapi.ErrUnauthenticated, toolapi.ErrDenied, false},
		{"unavailable", identityapi.ErrUnavailable, toolapi.ErrUnavailable, true},
		{"deadline", context.DeadlineExceeded, toolapi.ErrUnavailable, true},
		{"canceled", context.Canceled, toolapi.ErrUnavailable, false},
		{"internal", errors.New("raw database secret dsn"), toolapi.ErrInternal, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
			principals.err = tc.err
			_, err := p.Invoke(context.Background(), call)
			te := requireToolAPIError(t, err, tc.wantClass)
			if te.Retryable != tc.retryable {
				t.Fatalf("retryable = %v, want %v", te.Retryable, tc.retryable)
			}
			if strings.Contains(te.Message, "raw database secret dsn") {
				t.Fatalf("error leaked raw dependency text: %q", te.Message)
			}
			if principals.calls != 1 || reader.calls != 0 {
				t.Fatalf("principal/reader calls = %d/%d, want 1/0", principals.calls, reader.calls)
			}
		})
	}

	for name, principal := range map[string]identity.Principal{
		"wrong_user": {UserID: "mallory", Status: "active"},
		"no_user":    {Status: "active"},
		"suspended":  {UserID: "alice", Status: "suspended"},
	} {
		t.Run(name, func(t *testing.T) {
			p, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
			principals.principal = principal
			_, err := p.Invoke(context.Background(), call)
			requireToolAPIError(t, err, toolapi.ErrDenied)
			if reader.calls != 0 {
				t.Fatal("invalid principal reached reader")
			}
		})
	}

	// A minimal test principal without an explicit status still resolves; the
	// directory is the live authority and the user id must match.
	t.Run("minimal_principal", func(t *testing.T) {
		p, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
		principals.principal = identity.Principal{UserID: "alice"}
		if _, err := p.Invoke(context.Background(), call); err != nil {
			t.Fatalf("Invoke with minimal principal: %v", err)
		}
		if reader.principal.UserID != "alice" {
			t.Fatalf("reader principal = %+v", reader.principal)
		}
	})

	// A canceled or expired context fails closed before any dependency read,
	// even when a fake dependency would otherwise return data.
	t.Run("canceled_context_blocks_before_io", func(t *testing.T) {
		p, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := p.Invoke(ctx, call)
		te := requireToolAPIError(t, err, toolapi.ErrUnavailable)
		if te.Retryable {
			t.Fatalf("canceled read marked retryable: %+v", te)
		}
		if principals.calls != 0 || reader.calls != 0 {
			t.Fatalf("canceled context reached principal/reader: %d/%d", principals.calls, reader.calls)
		}
	})
	t.Run("deadline_context_blocks_before_io", func(t *testing.T) {
		p, reader, principals := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
		ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
		defer cancel()
		_, err := p.Invoke(ctx, call)
		te := requireToolAPIError(t, err, toolapi.ErrUnavailable)
		if !te.Retryable {
			t.Fatalf("timed-out read not marked retryable: %+v", te)
		}
		if principals.calls != 0 || reader.calls != 0 {
			t.Fatalf("expired context reached principal/reader: %d/%d", principals.calls, reader.calls)
		}
	})
}

func TestInvoke_ReaderErrorClassification(t *testing.T) {
	call := fileReadCall(t, map[string]any{"skill_id": "sk-1", "path": "SKILL.md"}, "ver-1")
	cases := []struct {
		name      string
		err       error
		wantClass toolapi.ErrorClass
		retryable bool
		leak      string
	}{
		{"not_found", skillsapi.ErrNotFound, toolapi.ErrInvalid, false, "secret-skill-name"},
		{"wrapped_not_found", fmt.Errorf("lookup: %w", skillsapi.ErrNotFound), toolapi.ErrInvalid, false, "lookup"},
		{"forbidden", skillsapi.ErrForbidden, toolapi.ErrInvalid, false, "secret-skill-name"},
		{"unauthenticated", skillsapi.ErrUnauthenticated, toolapi.ErrInvalid, false, ""},
		{"invalid_request", skillsapi.ErrInvalidRequest, toolapi.ErrInvalid, false, ""},
		{"store_unavailable", fmt.Errorf("%w: connection refused", skillsapi.ErrStoreUnavailable), toolapi.ErrUnavailable, true, "connection refused"},
		{"deadline", context.DeadlineExceeded, toolapi.ErrUnavailable, true, ""},
		{"canceled", context.Canceled, toolapi.ErrUnavailable, false, ""},
		{"internal", errors.New("raw driver: secret-skill-name"), toolapi.ErrInternal, false, "raw driver"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, reader, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
			reader.err = tc.err
			_, err := p.Invoke(context.Background(), call)
			te := requireToolAPIError(t, err, tc.wantClass)
			if te.Retryable != tc.retryable {
				t.Fatalf("retryable = %v, want %v", te.Retryable, tc.retryable)
			}
			if tc.leak != "" && strings.Contains(te.Message, tc.leak) {
				t.Fatalf("error leaked raw detail %q: %q", tc.leak, te.Message)
			}
			if tc.wantClass == toolapi.ErrInvalid && strings.Contains(te.Message, "available readable files") {
				t.Fatalf("skill read failure disclosed files: %q", te.Message)
			}
		})
	}

	// A context already canceled maps through the same unavailable class even
	// when the store wrapper handed back a generic outage.
	t.Run("canceled_context_wins_over_wrapped_store_error", func(t *testing.T) {
		p, reader, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{{Path: "SKILL.md", Content: "# ok\n"}})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		reader.err = fmt.Errorf("%w: context canceled", skillsapi.ErrStoreUnavailable)
		_, err := p.Invoke(ctx, call)
		te := requireToolAPIError(t, err, toolapi.ErrUnavailable)
		if te.Retryable {
			t.Fatalf("canceled read marked retryable: %+v", te)
		}
	})
}

func TestInvoke_FileReadSoftNewlineSnapAndNextOffset(t *testing.T) {
	line1 := strings.Repeat("甲", 18) + "\n"
	line2 := strings.Repeat("乙", 18) + "\n"
	line3 := strings.Repeat("丙", 10)
	content := line1 + line2 + line3
	provider, _, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{
		{Path: "long.md", Content: content},
	})
	res, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{
		"skill_id": "sk-1", "path": "long.md", "offset": 0, "limit": 22,
	}, "ver-1"))
	if err != nil {
		t.Fatalf("Invoke: %v", err)
	}
	page1 := requireReadResult(t, res)
	if !page1.HasMore || page1.Content != line1 || page1.NextOffset != utf8.RuneCountInString(line1) {
		t.Fatalf("page1 = %+v, want snapped at newline after line1 (%d runes)", page1, utf8.RuneCountInString(line1))
	}
	res2, err := provider.Invoke(context.Background(), fileReadCall(t, map[string]any{
		"skill_id": "sk-1", "path": "long.md", "offset": page1.NextOffset, "limit": 100,
	}, "ver-1"))
	if err != nil {
		t.Fatalf("Invoke page2: %v", err)
	}
	page2 := requireReadResult(t, res2)
	if page2.HasMore || page2.NextOffset != 0 || page2.Content != line2+line3 {
		t.Fatalf("page2 = %+v", page2)
	}
	if page1.Content+page2.Content != content {
		t.Fatalf("concatenated pages differ from content")
	}
}

func TestInvoke_FileListPrefixPagingAndRunes(t *testing.T) {
	provider, _, _ := newProviderFixture(t, []skillsapi.SkillPackageFile{
		{Path: "SKILL.md", Content: "# 标题"},
		{Path: "references/combat/01.md", Content: "甲乙丙"},
		{Path: "references/combat/02.md", Content: "abcdef"},
		{Path: "references/combat/03.md", Content: "x"},
		{Path: "references/story/01.md", Content: "story"},
		{Path: "assets/logo.png", Content: "\x89PNG"},
		{Path: "credentials.json", Content: `{"k":"v"}`},
	})
	callList := func(args any, pin string) toolapi.Call {
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatalf("marshal list args: %v", err)
		}
		return toolapi.Call{
			Name:       ToolFileList,
			Run:        toolapi.RunRef{RunID: "run-1", LeaseID: "lease-1", Surface: "agent", ScopeID: "platform"},
			Caller:     toolapi.PrincipalView{UserID: "alice"},
			Args:       raw,
			VersionPin: pin,
		}
	}
	decodeList := func(res toolapi.Result) FileListResult {
		t.Helper()
		var out FileListResult
		if err := json.Unmarshal([]byte(res.Content[0].Text), &out); err != nil {
			t.Fatalf("decode list %q: %v", res.Content[0].Text, err)
		}
		return out
	}

	res, err := provider.Invoke(context.Background(), callList(map[string]any{
		"skill_id": "sk-1", "prefix": "references/combat", "limit": 2,
	}, "ver-1"))
	if err != nil {
		t.Fatalf("list invoke: %v", err)
	}
	page1 := decodeList(res)
	if page1.TotalFiles != 3 || !page1.HasMore || page1.NextOffset != 2 || page1.Prefix != "references/combat" {
		t.Fatalf("page1 = %+v", page1)
	}
	want1 := []FileListEntry{{Path: "references/combat/01.md", Runes: 3}, {Path: "references/combat/02.md", Runes: 6}}
	if !reflect.DeepEqual(page1.Files, want1) {
		t.Fatalf("page1 files = %+v, want %+v", page1.Files, want1)
	}

	res2, err := provider.Invoke(context.Background(), callList(map[string]any{
		"skill_id": "sk-1", "prefix": "references/combat", "offset": page1.NextOffset, "limit": 2,
	}, "ver-1"))
	if err != nil {
		t.Fatalf("list page2 invoke: %v", err)
	}
	page2 := decodeList(res2)
	if page2.TotalFiles != 3 || page2.HasMore || page2.NextOffset != 0 || len(page2.Files) != 1 || page2.Files[0].Path != "references/combat/03.md" {
		t.Fatalf("page2 = %+v", page2)
	}

	// Unfiltered listing excludes binary and secret files.
	allRes, err := provider.Invoke(context.Background(), callList(map[string]any{"skill_id": "sk-1"}, "ver-1"))
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	all := decodeList(allRes)
	if all.TotalFiles != 5 || all.HasMore {
		t.Fatalf("all = %+v, want 5 readable files", all)
	}

	// Invalid pin/args fail closed.
	_, err = provider.Invoke(context.Background(), callList(map[string]any{"skill_id": "sk-1"}, ""))
	requireToolAPIError(t, err, toolapi.ErrInvalid)
	_, err = provider.Invoke(context.Background(), callList(map[string]any{"skill_id": "sk-1", "limit": MaxListLimit + 1}, "ver-1"))
	requireToolAPIError(t, err, toolapi.ErrInvalid)
}

var _ toolapi.Provider = (*Provider)(nil)
