package main

import (
	"strings"
	"testing"
)

// Every guard added by the capability-safety ruling is proven by MapFS
// fixtures: one deliberate violation that must be reported, plus the controls
// that must stay clean (exclusions, same-owner, benign shapes, test files).

func wantFindingCount(t *testing.T, got []Finding, want int) {
	t.Helper()
	if len(got) != want {
		t.Fatalf("expected %d findings, got %d: %v", want, len(got), got)
	}
}

func wantFindingAt(t *testing.T, got []Finding, path, contains string) {
	t.Helper()
	for _, f := range got {
		if f.Path == path && strings.Contains(f.Detail, contains) {
			return
		}
	}
	t.Fatalf("no finding at %s containing %q; got %v", path, contains, got)
}

func TestRules_RegisterCapabilitySafetyGuards(t *testing.T) {
	want := map[string]bool{
		"G2-outbound":      false,
		"G2-redact":        false,
		"G6-sql-owner":     false,
		"G8-error-hygiene": false,
	}
	for _, r := range rules() {
		if _, ok := want[r.ID]; ok {
			if r.Run == nil {
				t.Fatalf("rule %q is registered without a Run function", r.ID)
			}
			want[r.ID] = true
		}
	}
	for id, seen := range want {
		if !seen {
			t.Errorf("rule %q is not registered in rules()", id)
		}
	}
}

// --- G6-sql-owner ----------------------------------------------------------

func sqlOwnerBase() map[string]string {
	return map[string]string{
		"capability/audit/api/contract.go":   "package api\n\ntype Recorder interface{ Append() error }\n",
		"capability/billing/api/contract.go": "package api\n\ntype Quoter interface{ Quote() error }\n",
		"migrations/00001_audit.sql":         "CREATE TABLE IF NOT EXISTS admin_audit_events (id TEXT);\n",
		"migrations/00002_billing.sql":       "CREATE TABLE IF NOT EXISTS billing_orders (id TEXT);\nCREATE TABLE IF NOT EXISTS credit_accounts (id TEXT);\n",
		"migrations/ownership.txt":           "admin_audit_events audit\nbilling_orders billing\ncredit_accounts billing\n",
	}
}

func TestG6SQLOwner_FlagsCrossOwnerTable(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/store.go"] = "package store\n\nconst query = \"SELECT id FROM billing_orders WHERE id = ?\"\n"
	got := runRule(t, "G6-sql-owner", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "billing_orders")
	wantFinding(t, got, `"audit"`)
	wantFinding(t, got, `"billing"`)
	if got[0].Rule != "G6-sql-owner" {
		t.Fatalf("rule = %q", got[0].Rule)
	}
	if got[0].Line != 3 {
		t.Fatalf("line = %d, want 3", got[0].Line)
	}
	if got[0].Path != "capability/audit/store/store.go" {
		t.Fatalf("path = %q", got[0].Path)
	}
}

func TestG6SQLOwner_FlagsAliasesJoinsAndMultilineLiterals(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/store.go"] = "package store\n\n" +
		"const joined = `SELECT a.id\nFROM billing_orders AS a\nJOIN credit_accounts c ON c.id = a.id\nWHERE a.id = ?`\n" +
		"const single = \"SELECT * FROM billing_orders bo\"\n"
	got := runRule(t, "G6-sql-owner", files)
	wantFindingCount(t, got, 3)
	byLine := map[int]string{}
	for _, f := range got {
		byLine[f.Line] = f.Detail
	}
	if !strings.Contains(byLine[4], "billing_orders") {
		t.Fatalf("multiline FROM on line 4 not reported; got %v", got)
	}
	if !strings.Contains(byLine[5], "credit_accounts") {
		t.Fatalf("multiline JOIN on line 5 not reported; got %v", got)
	}
	if !strings.Contains(byLine[7], "billing_orders") {
		t.Fatalf("aliased single-line table on line 7 not reported; got %v", got)
	}
}

func TestG6SQLOwner_CoversInsertUpdateDeleteCommaListsAndSubqueries(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/store.go"] = "package store\n\n" +
		"const ins = `INSERT INTO billing_orders (id) VALUES (?)`\n" +
		"const upd = `UPDATE credit_accounts SET available = available - ? WHERE id = ?`\n" +
		"const del = `DELETE FROM billing_orders WHERE id = ?`\n" +
		"const list = `SELECT * FROM billing_orders o, credit_accounts c WHERE c.id = o.id`\n" +
		"const sub = `SELECT * FROM admin_audit_events WHERE id IN (SELECT id FROM billing_orders)`\n"
	got := runRule(t, "G6-sql-owner", files)
	wantFindingCount(t, got, 6)
}

func TestG6SQLOwner_AllowsSameOwnerAndUnknownTables(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/billing/store/store.go"] = "package store\n\n" +
		"const q = `SELECT o.id FROM billing_orders o JOIN credit_accounts c ON c.user_id = o.user_id JOIN some_unregistered_table u ON u.id = o.id`\n"
	wantClean(t, runRule(t, "G6-sql-owner", files))
}

func TestG6SQLOwner_IgnoresCommentsAndTestFiles(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/store.go"] = "package store\n\n// SELECT * FROM billing_orders\n/* JOIN credit_accounts ON true */\nconst ok = \"SELECT 1\"\n"
	files["capability/audit/store/store_test.go"] = "package store\n\nconst leaked = `SELECT * FROM billing_orders`\n"
	wantClean(t, runRule(t, "G6-sql-owner", files))
}

func TestG6SQLOwner_IgnoresProseQuotedValuesAndUpsertClauses(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/store.go"] = "package store\n\n" +
		"const msg = \"could not load from billing_orders\"\n" +
		"const sel = \"SELECT 'from billing_orders' AS note FROM admin_audit_events\"\n" +
		"const conflict = `INSERT INTO admin_audit_events (id) VALUES (?) ON CONFLICT (id) DO UPDATE SET id = excluded.id`\n" +
		"const lock = `SELECT id FROM admin_audit_events FOR UPDATE`\n"
	wantClean(t, runRule(t, "G6-sql-owner", files))
}

func TestG6SQLOwner_HandlesSchemaQualifiedQuotedAndConcatenatedLiterals(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/store.go"] = "package store\n\n" +
		"const schemaQualified = `SELECT * FROM public.billing_orders`\n" +
		"const doubleQuoted = `SELECT * FROM \"credit_accounts\"`\n" +
		"const backtickQuoted = \"SELECT * FROM `billing_orders`\"\n" +
		"const columns = \"id, user_id\"\n" +
		"const assembled = `SELECT ` + columns + ` FROM billing_orders`\n"
	got := runRule(t, "G6-sql-owner", files)
	wantFindingCount(t, got, 4)
	// The inner literals of the assembled query must not be reported twice.
	for _, f := range got {
		if f.Line < 3 || f.Line > 7 {
			t.Fatalf("unexpected line %d in %v", f.Line, got)
		}
	}
}

func TestG6SQLOwner_ModuleOwnersAreComparedByDomainName(t *testing.T) {
	files := map[string]string{
		"modules/project/api/contract.go": "package api\n\ntype Project struct{}\n",
		"modules/canvas/api/contract.go":  "package api\n\ntype Canvas struct{}\n",
		"migrations/00006_project.sql":    "CREATE TABLE IF NOT EXISTS project_projects (id TEXT);\n",
		"migrations/ownership.txt":        "project_projects project\n",
	}
	files["modules/canvas/store/store.go"] = "package store\n\nconst q = `SELECT * FROM project_projects`\n"
	got := runRule(t, "G6-sql-owner", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "project_projects")
	wantFinding(t, got, `"project"`)

	// The owner itself may query its own table.
	files["modules/canvas/store/store.go"] = "package store\n\nconst q = `SELECT 1`\n"
	files["modules/project/store/store.go"] = "package store\n\nconst q = `SELECT * FROM project_projects`\n"
	wantClean(t, runRule(t, "G6-sql-owner", files))
}

func TestG6SQLOwner_ResolvesCrossFileConstConcatenation(t *testing.T) {
	files := sqlOwnerBase()
	files["capability/audit/store/sql.go"] = "package store\n\nconst selectPrefix = `SELECT * FROM `\n"
	files["capability/audit/store/store.go"] = "package store\n\nconst query = selectPrefix + `billing_orders WHERE id = ?`\n"
	got := runRule(t, "G6-sql-owner", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "billing_orders")
	if got[0].Line != 3 {
		t.Fatalf("line = %d, want 3 (expression start)", got[0].Line)
	}
}

// --- G2-outbound -----------------------------------------------------------

func TestG2Outbound_FlagsHandWrittenURLInspection(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import \"net/url\"\n\n" +
			"func target(raw string) string {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\"\n\t}\n" +
			"\tif u.Scheme != \"https\" || u.User != nil || u.Hostname() == \"\" {\n\t\treturn \"\"\n\t}\n" +
			"\treturn u.Host\n}\n",
	}
	got := runRule(t, "G2-outbound", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "url.Parse")
	wantFinding(t, got, "foundation/outbound")
	wantFinding(t, got, "target")
	wantFinding(t, got, "Scheme")
	if got[0].Path != "capability/audit/journal/journal.go" {
		t.Fatalf("path = %q", got[0].Path)
	}
}

func TestG2Outbound_FlagsParseRequestURIInModules(t *testing.T) {
	files := map[string]string{
		"modules/canvas/refs/refs.go": "package refs\n\n" +
			"import u \"net/url\"\n\n" +
			"func host(raw string) string {\n" +
			"\tparsed, err := u.ParseRequestURI(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\"\n\t}\n" +
			"\treturn parsed.Hostname()\n}\n",
	}
	got := runRule(t, "G2-outbound", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "ParseRequestURI")
	wantFinding(t, got, "Hostname()")
}

func TestG2Outbound_FoundationOutboundImportWhitelistsThePackage(t *testing.T) {
	base := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import \"net/url\"\n\n" +
			"func target(raw string) string {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\"\n\t}\n" +
			"\treturn u.Scheme\n}\n",
	}
	wantFinding(t, runRule(t, "G2-outbound", base), "foundation/outbound")

	// The import may live in any production file of the same package.
	base["capability/audit/journal/egress.go"] = "package journal\n\nimport \"example.test/backend/foundation/outbound\"\n\nvar check = outbound.CheckURL\n"
	wantClean(t, runRule(t, "G2-outbound", base))
}

func TestG2Outbound_TestImportDoesNotWhitelistProduction(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import \"net/url\"\n\n" +
			"func target(raw string) string {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\"\n\t}\n" +
			"\treturn u.Scheme\n}\n",
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"example.test/backend/foundation/outbound\"\n\nvar _ = outbound.CheckURL\n",
	}
	got := runRule(t, "G2-outbound", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "foundation/outbound")
}

func TestG2Outbound_RequiresParseAndInspectionInSameFunction(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import \"net/url\"\n\n" +
			"type target struct{ Scheme string }\n\n" +
			"func parseOnly(raw string) bool {\n\t_, err := url.Parse(raw)\n\treturn err == nil\n}\n\n" +
			"func schemeOnly(t target) string { return t.Scheme }\n\n" +
			"func parseAndIgnore(raw string) string {\n\tu, err := url.Parse(raw)\n\tif err != nil {\n\t\treturn \"\"\n\t}\n\treturn u.Path\n}\n",
	}
	wantClean(t, runRule(t, "G2-outbound", files))
}

func TestG2Outbound_ExcludesOnlyHTTPSurface(t *testing.T) {
	files := map[string]string{
		"capability/audit/surface/http/handler.go": "package http\n\n" +
			"import \"net/url\"\n\n" +
			"func redirect(raw string) string {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\"\n\t}\n" +
			"\treturn u.Scheme + u.Hostname()\n}\n",
	}
	wantClean(t, runRule(t, "G2-outbound", files))

	// Other surface subtrees are not inbound HTTP handlers and stay in scope.
	files["capability/audit/surface/agent/worker.go"] = "package agent\n\n" +
		"import \"net/url\"\n\n" +
		"func redirect(raw string) string {\n" +
		"\tu, err := url.Parse(raw)\n" +
		"\tif err != nil {\n\t\treturn \"\"\n\t}\n" +
		"\treturn u.Scheme\n}\n"
	got := runRule(t, "G2-outbound", files)
	wantFindingCount(t, got, 1)
	wantFindingAt(t, got, "capability/audit/surface/agent/worker.go", "foundation/outbound")
}

func TestG2Outbound_FlagsEachViolatingFunctionOnly(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import \"net/url\"\n\n" +
			"func bad(raw string) string {\n\tu, _ := url.Parse(raw)\n\treturn u.Scheme\n}\n\n" +
			"func good(raw string) string { return raw }\n",
	}
	got := runRule(t, "G2-outbound", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "bad")
}

// joinURL is the URL-builder shape: it parses a base URL, rewrites Path /
// RawPath / RawQuery / Fragment and returns base.String(). It reads .Scheme to
// check the pair is absolute, but that is not an SSRF validation decision; the
// guard must not flag this shape (and does not key on any file or function name:
// this fixture lives in an unrelated package).
func TestG2Outbound_AllowsURLConstructionShape(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import (\n\t\"net/url\"\n\t\"strings\"\n)\n\n" +
			"func joinURL(baseURL, path string, query map[string][]string) (string, error) {\n" +
			"\tbase, err := url.Parse(strings.TrimSpace(baseURL))\n" +
			"\tif err != nil || base.Scheme == \"\" || base.Host == \"\" {\n\t\treturn \"\", err\n\t}\n" +
			"\trelative, err := url.Parse(path)\n" +
			"\tif err != nil || relative.IsAbs() || strings.HasPrefix(path, \"//\") {\n\t\treturn \"\", err\n\t}\n" +
			"\tbase.Path = strings.TrimSuffix(base.Path, \"/\") + \"/\" + strings.TrimPrefix(relative.Path, \"/\")\n" +
			"\tbase.RawPath = \"\"\n" +
			"\tbase.RawQuery = \"\"\n" +
			"\tbase.Fragment = \"\"\n" +
			"\tvalues := base.Query()\n" +
			"\tfor key, items := range query {\n\t\tfor _, item := range items {\n\t\t\tvalues.Add(key, item)\n\t\t}\n\t}\n" +
			"\tbase.RawQuery = values.Encode()\n" +
			"\treturn base.String(), nil\n}\n",
	}
	wantClean(t, runRule(t, "G2-outbound", files))
}

// validateBaseURL is the hand-written validation shape: it only reads
// .Scheme / .User / .Hostname() to accept or reject and never rewrites or
// stringifies the parsed URL, with no foundation/outbound import.
func TestG2Outbound_FlagsValidationShapeWithoutOutboundImport(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import (\n\t\"errors\"\n\t\"net/url\"\n\t\"strings\"\n)\n\n" +
			"func validateBaseURL(raw string) error {\n" +
			"\tu, err := url.Parse(strings.TrimSpace(raw))\n" +
			"\tif err != nil || u.Host == \"\" || u.Hostname() == \"\" || u.User != nil {\n\t\treturn errors.New(\"bad url\")\n\t}\n" +
			"\tif strings.ToLower(u.Scheme) != \"https\" {\n\t\treturn errors.New(\"https required\")\n\t}\n" +
			"\treturn nil\n}\n",
	}
	got := runRule(t, "G2-outbound", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "validateBaseURL")
	wantFinding(t, got, "Hostname()")
}

// The construction exclusion is narrow: it needs both a mutation of the parsed
// URL and a stringification/return of that same value.
func TestG2Outbound_ConstructionExclusionNeedsMutationAndStringification(t *testing.T) {
	// Mutates the parsed URL but never stringifies it: still validation-shaped.
	mutateOnly := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import (\n\t\"errors\"\n\t\"net/url\"\n)\n\n" +
			"func inspect(raw string) error {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn err\n\t}\n" +
			"\tu.Path = \"/x\"\n" +
			"\tif u.Scheme != \"https\" || u.User != nil {\n\t\treturn errors.New(\"bad\")\n\t}\n" +
			"\treturn nil\n}\n",
	}
	wantFindingCount(t, runRule(t, "G2-outbound", mutateOnly), 1)

	// Stringifies the parsed URL but never mutates it: still validation-shaped.
	stringifyOnly := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import (\n\t\"errors\"\n\t\"net/url\"\n)\n\n" +
			"func canonical(raw string) (string, error) {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\", err\n\t}\n" +
			"\tif u.Scheme != \"https\" || u.User != nil {\n\t\treturn \"\", errors.New(\"bad\")\n\t}\n" +
			"\treturn u.String(), nil\n}\n",
	}
	wantFindingCount(t, runRule(t, "G2-outbound", stringifyOnly), 1)

	// Mutating a copy while stringifying the parsed value is not construction.
	copyMutated := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import (\n\t\"errors\"\n\t\"net/url\"\n)\n\n" +
			"func copyAndPrint(raw string) (string, error) {\n" +
			"\tu, err := url.Parse(raw)\n" +
			"\tif err != nil {\n\t\treturn \"\", err\n\t}\n" +
			"\tother := *u\n" +
			"\tother.Path = \"/x\"\n" +
			"\tif u.Scheme != \"https\" || u.User != nil {\n\t\treturn \"\", errors.New(\"bad\")\n\t}\n" +
			"\treturn u.String(), nil\n}\n",
	}
	wantFindingCount(t, runRule(t, "G2-outbound", copyMutated), 1)
}

// --- G2-redact -------------------------------------------------------------

func TestG2Redact_FlagsEverySensitiveWordInRegexpLiterals(t *testing.T) {
	for _, word := range []string{"bearer", "api_key", "client_secret", "secret_key", "api_secret", "session_token", "id_token", "password"} {
		t.Run(word, func(t *testing.T) {
			files := map[string]string{
				"capability/audit/journal/journal.go": "package journal\n\nimport \"regexp\"\n\nvar pattern = regexp.MustCompile(`(?i)" + word + "`)\n",
			}
			got := runRule(t, "G2-redact", files)
			wantFindingCount(t, got, 1)
			wantFinding(t, got, word)
			wantFinding(t, got, "foundation/redact")
			if got[0].Rule != "G2-redact" {
				t.Fatalf("rule = %q", got[0].Rule)
			}
		})
	}
}

func TestG2Redact_FlagsRegexpCompileCaseInsensitively(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\nimport \"regexp\"\n\n" +
			"func compile() (*regexp.Regexp, error) {\n\treturn regexp.Compile(\"(?i)API_KEY|Password\")\n}\n",
	}
	got := runRule(t, "G2-redact", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "api_key")
}

func TestG2Redact_ResolvesAliasedImportAndPackageConst(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\nimport re \"regexp\"\n\nconst pattern = `(?i)id_token`\n\nvar compiled = re.MustCompile(pattern)\n",
	}
	got := runRule(t, "G2-redact", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "id_token")
}

func TestG2Redact_IgnoresNonCompileTextAndBenignPatterns(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal.go": "package journal\n\n" +
			"import (\n\t\"errors\"\n\t\"regexp\"\n\t\"strings\"\n)\n\n" +
			"type secretPolicy struct {\n\tPassword string\n\tBearer   string\n}\n\n" +
			"var errMissing = errors.New(\"password or bearer token is required\")\n\n" +
			"var benign = regexp.MustCompile(`^[a-z0-9_-]+$`)\n\n" +
			"func mentions(s string) bool { return strings.Contains(s, \"api_key\") || strings.ToLower(s) == \"secret_key\" }\n",
	}
	wantClean(t, runRule(t, "G2-redact", files))
}

func TestG2Redact_ScopesProductionCapabilityAndModuleCode(t *testing.T) {
	files := map[string]string{
		"capability/audit/journal/journal_test.go": "package journal\n\nimport \"regexp\"\n\nvar pattern = regexp.MustCompile(`password`)\n",
		"foundation/redact/redact.go":              "package redact\n\nimport \"regexp\"\n\nvar pattern = regexp.MustCompile(`password`)\n",
		"modules/critique/review/review.go":        "package review\n\nimport \"regexp\"\n\nvar pattern = regexp.MustCompile(`session_token`)\n",
	}
	got := runRule(t, "G2-redact", files)
	wantFindingCount(t, got, 1)
	wantFindingAt(t, got, "modules/critique/review/review.go", "session_token")
}

// --- G8-error-hygiene ------------------------------------------------------

func TestG8ErrorHygiene_RejectsStringMatchingOnErrorText(t *testing.T) {
	cases := []struct{ name, expr string }{
		{"Contains", `strings.Contains(err.Error(), "unique")`},
		{"HasPrefix", `strings.HasPrefix(err.Error(), "UNIQUE")`},
		{"HasSuffix", `strings.HasSuffix(err.Error(), "23505")`},
		{"ToLower", `strings.ToLower(err.Error())`},
		{"Nested", `strings.Contains(strings.ToLower(err.Error()), "unique")`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"capability/audit/store/store.go": "package store\n\nimport \"strings\"\n\nfunc classify(err error) string {\n\treturn " + tc.expr + "\n}\n",
			}
			got := runRule(t, "G8-error-hygiene", files)
			wantFindingCount(t, got, 1)
			wantFinding(t, got, "is applied to error text in classify")
		})
	}
}

func TestG8ErrorHygiene_RejectsStringMatchingOnAssignedErrorText(t *testing.T) {
	files := map[string]string{
		"capability/billing/store/store.go": "package store\n\nimport \"strings\"\n\n" +
			"func isUniqueViolation(err error) bool {\n\tmsg := err.Error()\n\treturn strings.Contains(msg, \"UNIQUE constraint failed\")\n}\n",
	}
	got := runRule(t, "G8-error-hygiene", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "strings.Contains")
	wantFinding(t, got, "isUniqueViolation")
	if got[0].Line != 7 {
		t.Fatalf("line = %d, want 7", got[0].Line)
	}
}

func TestG8ErrorHygiene_FollowsDerivedErrorTextVariable(t *testing.T) {
	files := map[string]string{
		"capability/audit/store/store.go": "package store\n\nimport \"strings\"\n\n" +
			"func conflict(err error) bool {\n" +
			"\tmessage := strings.ToLower(err.Error())\n" +
			"\tfor _, hint := range []string{\"unique\", \"duplicate\"} {\n" +
			"\t\tif strings.Contains(message, hint) {\n" +
			"\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\n",
	}
	got := runRule(t, "G8-error-hygiene", files)
	wantFindingCount(t, got, 2)
	wantFinding(t, got, "strings.ToLower")
	wantFinding(t, got, "strings.Contains")
}

func TestG8ErrorHygiene_AllowsErrorTextOutsideStringClassification(t *testing.T) {
	files := map[string]string{
		"capability/audit/store/store.go": "package store\n\n" +
			"import (\n\t\"fmt\"\n\t\"strings\"\n)\n\n" +
			"func wrap(err error) error {\n\tmsg := err.Error()\n\treturn fmt.Errorf(\"store failed: %s\", msg)\n}\n\n" +
			"func label(s string) bool { return strings.Contains(strings.ToLower(s), \"unique\") }\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_IgnoresTestFilesAndContractScaffolding(t *testing.T) {
	files := map[string]string{
		"capability/audit/store/store_test.go":              "package store\n\nimport \"strings\"\n\nfunc check(err error) bool { return strings.Contains(err.Error(), \"x\") }\n",
		"capability/audit/api/contracttest/contracttest.go": "package contracttest\n\nimport \"strings\"\n\nfunc check(err error) bool { return strings.Contains(err.Error(), \"x\") }\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_LeavesInfrastructureShellsAlone(t *testing.T) {
	// G8 guards capability/domain error classification; the module shell
	// (migrations/, assembly/, cmd/) classifies driver errors itself.
	files := map[string]string{
		"migrations/migrations.go": "package migrations\n\nimport \"strings\"\n\nfunc isDuplicateColumn(err error) bool { return strings.Contains(err.Error(), \"duplicate column name\") }\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_RejectsDirectErrSentinelComparison(t *testing.T) {
	cases := []struct{ name, cond string }{
		{"eq-sentinel", "err == api.ErrNotFound"},
		{"ne-sentinel", "err != api.ErrNotFound"},
		{"eq-reversed", "api.ErrNotFound == err"},
		{"ne-reversed", "ErrNotFound != err"},
		{"parenthesized", "(err) == (ErrNotFound)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"capability/audit/store/store.go": "package store\n\nfunc check(err error) {\n\tif " + tc.cond + " {\n\t\treturn\n\t}\n}\n",
			}
			got := runRule(t, "G8-error-hygiene", files)
			wantFindingCount(t, got, 1)
			wantFinding(t, got, "use errors.Is instead")
			wantFinding(t, got, "in check")
		})
	}
}

func TestG8ErrorHygiene_AllowsErrorsIsNilAndNonSentinelComparisons(t *testing.T) {
	files := map[string]string{
		"capability/audit/store/store.go": "package store\n\nimport \"errors\"\n\n" +
			"func check(err error, other error) bool {\n" +
			"\tif err == nil || err != nil {\n\t\treturn false\n\t}\n" +
			"\tif errors.Is(err, api.ErrNotFound) || errors.Is(api.ErrNotFound, err) {\n\t\treturn true\n\t}\n" +
			"\tif err == other {\n\t\treturn false\n\t}\n" +
			"\tif err == context.Canceled {\n\t\treturn false\n\t}\n" +
			"\treturn false\n}\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_IgnoresSentinelComparisonInTests(t *testing.T) {
	files := map[string]string{
		"capability/audit/store/store_test.go": "package store\n\nfunc check(err error) bool { return err == api.ErrNotFound }\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func errclassHTTPHandler() string {
	return "package http\n\nimport \"example.test/backend/foundation/errclass\"\n\nfunc status(err error) string {\n\treturn errclass.Code(err)\n}\n"
}

func TestG8ErrorHygiene_RequiresErrclassSentinelsWhenSurfaceCallsCode(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/http/handler.go": errclassHTTPHandler(),
		"capability/billing/api/errors.go": "package api\n\nimport \"errors\"\n\nvar (\n" +
			"\tErrInvalidRequest   = errors.New(\"billing: invalid request\")\n" +
			"\tErrStoreUnavailable = errors.New(\"billing: store unavailable\")\n)\n",
	}
	got := runRule(t, "G8-error-hygiene", files)
	wantFindingCount(t, got, 2)
	wantFinding(t, got, "ErrInvalidRequest")
	wantFinding(t, got, "ErrStoreUnavailable")
	wantFinding(t, got, "errors.New")
	wantFinding(t, got, "errclass.*")
	for _, f := range got {
		if f.Path != "capability/billing/api/errors.go" {
			t.Fatalf("finding path = %q, want api/errors.go", f.Path)
		}
	}
}

func TestG8ErrorHygiene_ModuleSurfaceCallingCodeRequiresErrclassSentinels(t *testing.T) {
	// Rule 3 is symmetric: a modules/* surface that adopts errclass.Code must
	// build its sentinels through errclass.* just like a capability surface.
	files := map[string]string{
		"modules/canvas/surface/http/handler.go": errclassHTTPHandler(),
		"modules/canvas/api/errors.go": "package api\n\nimport \"errors\"\n\nvar (\n" +
			"\tErrBad = errors.New(\"canvas: bad\")\n" +
			"\tErrGone = errors.New(\"canvas: gone\")\n)\n",
	}
	got := runRule(t, "G8-error-hygiene", files)
	wantFindingCount(t, got, 2)
	wantFinding(t, got, "ErrBad")
	wantFinding(t, got, "ErrGone")
	for _, f := range got {
		if f.Path != "modules/canvas/api/errors.go" {
			t.Fatalf("finding path = %q, want modules/canvas/api/errors.go", f.Path)
		}
	}
}

func TestG8ErrorHygiene_ModuleWithoutErrclassCodeStaysClean(t *testing.T) {
	// Module errors.go using bare errors.New is fine as long as no module
	// surface calls errclass.Code (the trigger). Widening rule 3 to modules
	// must not flag today's modules, which classify errors themselves.
	files := map[string]string{
		"modules/drama/surface/http/handler.go": "package http\n\nimport \"errors\"\n\nfunc status(err error) error { return errors.New(\"drama\") }\n",
		"modules/drama/api/errors.go":            "package api\n\nimport \"errors\"\n\nvar ErrNotFound = errors.New(\"drama: not found\")\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_AllowsErrclassBuiltSentinels(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/http/handler.go": errclassHTTPHandler(),
		"capability/billing/api/errors.go": "package api\n\nimport \"example.test/backend/foundation/errclass\"\n\nvar (\n" +
			"\tErrInvalidRequest   = errclass.NewError(errclass.ClassInvalid, \"billing.invalid\", \"billing: invalid request\")\n" +
			"\tErrStoreUnavailable = errclass.Wrap(errclass.ClassUnavailable, \"billing.unavailable\", \"billing: store unavailable\", nil)\n)\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_ErrclassRuleTriggersOnlyWhenSurfaceCallsCode(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/http/handler.go": "package http\n\nimport \"example.test/backend/foundation/errclass\"\n\n" +
			"func status(err error) string {\n\treturn errclass.ClassOf(err).String()\n}\n",
		"capability/billing/api/errors.go": "package api\n\nimport \"errors\"\n\nvar ErrInvalidRequest = errors.New(\"billing: invalid request\")\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_TestOnlyErrclassCodeCallDoesNotTrigger(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/http/handler_test.go": errclassHTTPHandler(),
		"capability/billing/api/errors.go":                "package api\n\nimport \"errors\"\n\nvar ErrInvalidRequest = errors.New(\"billing: invalid request\")\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_ChecksEveryErrSentinelConstructor(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/http/handler.go": errclassHTTPHandler(),
		"capability/billing/api/errors.go": "package api\n\n" +
			"import (\n\t\"errors\"\n\t\"fmt\"\n\t\"example.test/backend/foundation/errclass\"\n)\n\n" +
			"var ErrInvalidRequest = fmt.Errorf(\"billing: invalid request\")\n" +
			"var ErrTyped error = errors.New(\"billing: typed\")\n" +
			"var ErrGood = errclass.NewError(errclass.ClassInternal, \"billing.good\", \"ok\")\n" +
			"var ErrNoInit error\n" +
			"var note = errors.New(\"not an Err* sentinel\")\n",
	}
	got := runRule(t, "G8-error-hygiene", files)
	wantFindingCount(t, got, 3)
	wantFinding(t, got, "ErrInvalidRequest")
	wantFinding(t, got, "fmt.Errorf")
	wantFinding(t, got, "ErrTyped")
	wantFinding(t, got, "ErrNoInit")
	wantFinding(t, got, "no initializer")
	for _, f := range got {
		if strings.Contains(f.Detail, "ErrGood") || strings.Contains(f.Detail, "var note") {
			t.Fatalf("unexpected finding: %v", f)
		}
	}
}

func TestG8ErrorHygiene_ResolvesAliasedErrclassImport(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/http/handler.go": "package http\n\n" +
			"import ec \"example.test/backend/foundation/errclass\"\n\n" +
			"func status(err error) string { return ec.Code(err) }\n",
		"capability/billing/api/errors.go": "package api\n\n" +
			"import ec \"example.test/backend/foundation/errclass\"\n\n" +
			"var ErrInvalidRequest = ec.NewError(ec.ClassInvalid, \"billing.invalid\", \"billing: invalid request\")\n",
	}
	wantClean(t, runRule(t, "G8-error-hygiene", files))
}

func TestG8ErrorHygiene_AnySurfaceSubtreeTriggersErrclassRule(t *testing.T) {
	files := map[string]string{
		"capability/billing/surface/agent/tools.go": "package agent\n\n" +
			"import \"example.test/backend/foundation/errclass\"\n\n" +
			"func status(err error) string { return errclass.Code(err) }\n",
		"capability/billing/api/errors.go": "package api\n\nimport \"errors\"\n\nvar ErrInvalidRequest = errors.New(\"billing: invalid request\")\n",
	}
	got := runRule(t, "G8-error-hygiene", files)
	wantFindingCount(t, got, 1)
	wantFinding(t, got, "ErrInvalidRequest")
}

// --- G4 sentinel allowlist (required by the errclass sentinels G8 demands) --

func TestG4_AllowsErrclassSentinelConstructors(t *testing.T) {
	files := map[string]string{
		"capability/billing/api/errors.go": "package api\n\nimport \"example.test/backend/foundation/errclass\"\n\n" +
			"var (\n" +
			"\tErrInvalidRequest   = errclass.NewError(errclass.ClassInvalid, \"billing.invalid\", \"billing: invalid request\")\n" +
			"\tErrStoreUnavailable = errclass.Wrap(errclass.ClassUnavailable, \"billing.unavailable\", \"billing: store unavailable\", nil)\n" +
			")\n",
	}
	wantClean(t, runRule(t, "G4", files))
}

func TestG4_AllowsAliasedErrclassSentinelConstructor(t *testing.T) {
	files := map[string]string{
		"capability/billing/api/errors.go": "package api\n\nimport ec \"example.test/backend/foundation/errclass\"\n\n" +
			"var ErrInvalidRequest = ec.NewError(ec.ClassInvalid, \"billing.invalid\", \"billing: invalid request\")\n",
	}
	wantClean(t, runRule(t, "G4", files))
}

func TestG4_StillRejectsArbitraryCapabilityPackageVar(t *testing.T) {
	files := map[string]string{
		"capability/billing/api/errors.go": "package api\n\nvar ErrInvalidRequest = otherpkg.Build()\n",
	}
	wantFinding(t, runRule(t, "G4", files), "package-level mutable var")

	// A non-Err constructor from a non-errclass package stays rejected even if
	// it happens to be named like a constructor.
	files["capability/billing/api/errors.go"] = "package api\n\nimport \"example.test/backend/foundation/errclass\"\n\nvar ErrInvalidRequest = otherpkg.NewError()\n"
	wantFinding(t, runRule(t, "G4", files), "package-level mutable var")
}
