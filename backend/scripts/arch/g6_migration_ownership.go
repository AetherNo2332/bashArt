package main

import (
	"go/token"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

const (
	ruleMigrationOwnership = "G6"
	ownershipManifest      = "migrations/ownership.txt"

	detailMigrationName  = "migration %q must be named NNNNN_<capability|domain>.sql and map to an existing package"
	detailMigrationOwner = "migration %q claims owner %q but neither capability/%s nor modules/%s exists"
	detailMigrationFK    = "migration %q contains %q at line %d: cross-domain foreign keys are banned (store owner ids as indexed values)"
	detailMigrationTable = "table %q in %q is not registered in migrations/ownership.txt"
	detailMigrationWrong = "table %q belongs to %q but is created in %q"
	detailManifestMiss   = "migrations/ownership.txt registers table %q but no migration creates it"
	detailManifestOwner  = "migrations/ownership.txt maps table %q to unknown package %q"
	detailManifestDup    = "migrations/ownership.txt registers table %q more than once"
)

// The pattern is matched on the whole file so `\n REFERENCES` (keyword pushed to
// the next line by formatting) cannot slip through.
var (
	reReferences = regexp.MustCompile(`(?i)\breferences\b`)
	reForeignKey = regexp.MustCompile(`(?i)\bforeign\s+key\b`)
)

// g6MigrationOwnership enforces R6: schema ownership is per capability, table
// prefixes match the owning package, and no foreign keys cross domains.
func g6MigrationOwnership(p *Project) []Finding {
	var out []Finding
	if len(p.Migrations) == 0 {
		return nil
	}

	owners, manifestFindings := readOwnership(p)
	out = append(out, manifestFindings...)

	created := map[string]string{}
	seenPrefix := map[string]bool{}

	rels := make([]string, 0, len(p.Migrations))
	for rel := range p.Migrations {
		rels = append(rels, rel)
	}
	for _, rel := range rels {
		body := p.Migrations[rel]
		name := path.Base(rel)
		prefix, owner, ok := splitMigrationName(name)
		if !ok {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Detail: fmtStr(detailMigrationName, name)})
			continue
		}
		if seenPrefix[prefix] {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Detail: fmtStr(detailMigrationName, name)})
		}
		seenPrefix[prefix] = true
		if !p.HasPackageUnder("capability/"+owner) && !p.HasPackageUnder("modules/"+owner) {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Detail: fmtStr(detailMigrationOwner, name, owner, owner, owner)})
			continue
		}
		for _, banned := range []struct {
			re    *regexp.Regexp
			label string
		}{
			{reReferences, "REFERENCES"},
			{reForeignKey, "FOREIGN KEY"},
		} {
			for _, loc := range banned.re.FindAllStringIndex(body, -1) {
				out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Line: lineAt(body, loc[0]),
					Detail: fmtStr(detailMigrationFK, name, banned.label, lineAt(body, loc[0]))})
			}
		}
		for i, line := range strings.Split(body, "\n") {
			table, ok := createTableName(strings.ToLower(line))
			if !ok {
				continue
			}
			if prev, dup := created[table]; dup {
				out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Line: i + 1,
					Detail: fmtStr(detailMigrationWrong, table, rel, prev)})
				continue
			}
			created[table] = rel
			want, registered := owners[table]
			switch {
			case !registered:
				out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Line: i + 1, Detail: fmtStr(detailMigrationTable, table, rel)})
			case want != owner:
				out = append(out, Finding{Rule: ruleMigrationOwnership, Path: rel, Line: i + 1, Detail: fmtStr(detailMigrationWrong, table, want, rel)})
			}
		}
	}
	for table := range owners {
		if _, ok := created[table]; !ok {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: ownershipManifest, Detail: fmtStr(detailManifestMiss, table)})
		}
	}
	return out
}

// lineAt converts a byte offset into a 1-based line number.
func lineAt(body string, offset int) int {
	if offset <= 0 {
		return 1
	}
	if offset > len(body) {
		offset = len(body)
	}
	return 1 + strings.Count(body[:offset], "\n")
}

// splitMigrationName parses "00001_audit.sql" into ("00001", "audit", true).
func splitMigrationName(name string) (prefix, owner string, ok bool) {
	base := strings.TrimSuffix(name, ".sql")
	idx := strings.IndexByte(base, '_')
	if idx <= 0 || idx == len(base)-1 {
		return "", "", false
	}
	prefix, owner = base[:idx], base[idx+1:]
	if len(prefix) != 5 {
		return "", "", false
	}
	for _, r := range prefix {
		if r < '0' || r > '9' {
			return "", "", false
		}
	}
	if owner != strings.ToLower(owner) || strings.Contains(owner, "/") {
		return "", "", false
	}
	return prefix, owner, true
}

// createTableName extracts the table of a `create table [if not exists] x (` line.
func createTableName(lowerLine string) (string, bool) {
	const marker = "create table"
	idx := strings.Index(lowerLine, marker)
	if idx < 0 {
		return "", false
	}
	rest := strings.TrimSpace(lowerLine[idx+len(marker):])
	rest = strings.TrimPrefix(rest, "if not exists")
	rest = strings.TrimSpace(rest)
	end := strings.IndexAny(rest, " (\t\r")
	if end < 0 {
		return "", false
	}
	table := strings.Trim(rest[:end], "`\"[];")
	if table == "" {
		return "", false
	}
	return table, true
}

// readOwnership reads migrations/ownership.txt (one `table owner` pair per line).
func readOwnership(p *Project) (map[string]string, []Finding) {
	owners := map[string]string{}
	body, err := fs.ReadFile(p.FS, path.Join(p.Root, ownershipManifest))
	if err != nil {
		return owners, []Finding{{Rule: ruleMigrationOwnership, Path: ownershipManifest,
			Detail: "missing ownership manifest: every table must declare its owning capability"}}
	}
	var out []Finding
	for i, line := range strings.Split(string(body), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: ownershipManifest, Line: i + 1,
				Detail: "ownership lines are exactly <table> <capability>"})
			continue
		}
		table, owner := fields[0], fields[1]
		if _, dup := owners[table]; dup {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: ownershipManifest, Line: i + 1, Detail: fmtStr(detailManifestDup, table)})
			continue
		}
		if !p.HasPackageUnder("capability/"+owner) && !p.HasPackageUnder("modules/"+owner) {
			out = append(out, Finding{Rule: ruleMigrationOwnership, Path: ownershipManifest, Line: i + 1, Detail: fmtStr(detailManifestOwner, table, owner)})
			continue
		}
		owners[table] = owner
	}
	return owners, out
}

// --- G6-sql-owner ---------------------------------------------------------
//
// R6 is not only a migration-file property: a domain must not read or write a
// table owned by another domain. The ownership registry is the single source
// of truth for "who owns which table"; SQL string constants in production code
// are tokenized to find table references after FROM / JOIN / INTO / UPDATE.
// Unknown table names are ignored (they are not registered, so no ownership
// claim exists), comments and test files are never scanned, and the tokenizer
// skips quoted string values so an error message that merely mentions a table
// name is not mistaken for a query.

const (
	ruleSQLOwner = "G6-sql-owner"

	detailSQLOwner = "SQL in %q touches table %q owned by %q: a domain may only query tables it owns (R6; route through the owner's api/ port instead)"
)

// g6SQLOwner flags production SQL that names a table registered to another
// owner in migrations/ownership.txt.
func g6SQLOwner(p *Project) []Finding {
	owners, _ := readOwnership(p)
	if len(owners) == 0 {
		return nil
	}
	var out []Finding
	for _, pkg := range p.Packages {
		if ClassOf(pkg.Rel) != ClassCapability && ClassOf(pkg.Rel) != ClassModules {
			continue
		}
		own := path.Base(DomainRoot(pkg.Rel))
		consts := packageStringConsts(pkg)
		for _, sf := range pkg.Files { // production files only
			out = append(out, sqlOwnerFindings(sf, own, owners, consts)...)
		}
	}
	return out
}

func sqlOwnerFindings(sf *SourceFile, own string, owners map[string]string, consts map[string]string) []Finding {
	var out []Finding
	seen := map[string]bool{}
	walkConstStrings(sf.AST, consts, func(value string, pos token.Pos, singleLiteral bool) {
		for _, ref := range sqlTableRefs(value) {
			owner, registered := owners[ref.name]
			if !registered || owner == own {
				continue
			}
			line := sf.Fset.Position(pos).Line
			if singleLiteral {
				line += strings.Count(value[:ref.offset], "\n")
			}
			key := ref.name + ":" + itoa(line)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, Finding{Rule: ruleSQLOwner, Path: sf.Rel, Line: line,
				Detail: fmtStr(detailSQLOwner, own, ref.name, owner)})
		}
	})
	return out
}

type sqlTokenKind int

const (
	sqlIdent  sqlTokenKind = iota // bare identifier or keyword
	sqlQuoted                     // quoted identifier ("x", `x`, [x])
	sqlPunct
	sqlOther
)

type sqlToken struct {
	kind   sqlTokenKind
	text   string // lower-cased for identifiers
	offset int    // byte offset in the folded string (for the finding line)
}

type sqlTableRef struct {
	name   string
	offset int
}

func sqlIsIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func sqlIsIdentPart(c byte) bool {
	return sqlIsIdentStart(c) || (c >= '0' && c <= '9') || c == '$'
}

// tokenizeSQL is a deliberately small SQL lexer: it understands whitespace,
// -- and /* */ comments, single-quoted string values, quoted identifiers and
// placeholders. It is not a SQL parser; it only separates tokens well enough
// that keywords inside string values or comments are never read as clauses.
func tokenizeSQL(sql string) []sqlToken {
	var toks []sqlToken
	for i := 0; i < len(sql); {
		c := sql[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v':
			i++
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-':
			i += 2
			for i < len(sql) && sql[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*':
			i += 2
			for i+1 < len(sql) && !(sql[i] == '*' && sql[i+1] == '/') {
				i++
			}
			if i+1 < len(sql) {
				i += 2
			} else {
				i = len(sql)
			}
		case c == '\'':
			start := i
			i++
			for i < len(sql) {
				if sql[i] == '\'' {
					if i+1 < len(sql) && sql[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			toks = append(toks, sqlToken{kind: sqlOther, text: sql[start:i], offset: start})
		case c == '"' || c == '`' || c == '[':
			closeByte := c
			if c == '[' {
				closeByte = ']'
			}
			start := i
			i++
			for i < len(sql) && sql[i] != closeByte {
				i++
			}
			if i < len(sql) {
				i++
			}
			name := strings.Trim(sql[start:i], "\"`[]")
			toks = append(toks, sqlToken{kind: sqlQuoted, text: strings.ToLower(name), offset: start})
		case sqlIsIdentStart(c):
			start := i
			for i < len(sql) && sqlIsIdentPart(sql[i]) {
				i++
			}
			toks = append(toks, sqlToken{kind: sqlIdent, text: strings.ToLower(sql[start:i]), offset: start})
		case c == '?' || c == '$' || c == ':' || c == '@':
			start := i
			i++
			for i < len(sql) && (sqlIsIdentPart(sql[i]) || sql[i] == '?') {
				i++
			}
			toks = append(toks, sqlToken{kind: sqlOther, text: sql[start:i], offset: start})
		default:
			toks = append(toks, sqlToken{kind: sqlPunct, text: string(c), offset: i})
			i++
		}
	}
	return toks
}

// sqlLooksLikeSQL gates the table scan to statements/fragments. Prose such as
// "could not load from billing_orders" has no statement keyword and is skipped;
// a clause fragment that starts with FROM / JOIN / INTO is accepted because
// SQL is often assembled by concatenating a projection with its table clause.
func sqlLooksLikeSQL(toks []sqlToken) bool {
	i := 0
	for i < len(toks) && toks[i].kind == sqlPunct && (toks[i].text == "(" || toks[i].text == ";") {
		i++
	}
	if i >= len(toks) || toks[i].kind != sqlIdent {
		return false
	}
	switch toks[i].text {
	case "select", "insert", "update", "delete", "with", "merge", "replace",
		"create", "alter", "drop", "truncate", "explain", "pragma",
		"from", "join", "left", "right", "inner", "outer", "cross", "full", "natural",
		"into", "where", "set", "values", "on", "order", "group", "having", "limit", "returning":
		return true
	}
	return false
}

// sqlClauseKeywords end a table reference: the next token is not a bare alias.
var sqlClauseKeywords = map[string]bool{
	"where": true, "group": true, "order": true, "having": true, "limit": true,
	"offset": true, "union": true, "except": true, "intersect": true, "on": true,
	"using": true, "join": true, "left": true, "right": true, "inner": true,
	"outer": true, "cross": true, "full": true, "natural": true, "window": true,
	"for": true, "returning": true, "set": true, "values": true, "do": true,
	"conflict": true, "and": true, "or": true, "when": true, "then": true,
	"else": true, "end": true, "fetch": true,
}

// sqlTableRefs returns the table names referenced after FROM / JOIN / INTO /
// UPDATE. Only registered-looking identifiers are returned; the caller decides
// which ones exist in the ownership manifest.
func sqlTableRefs(sql string) []sqlTableRef {
	toks := tokenizeSQL(sql)
	if !sqlLooksLikeSQL(toks) {
		return nil
	}
	var refs []sqlTableRef
	fromContext := false
	insertContext := false
	if len(toks) > 0 && toks[0].kind == sqlIdent {
		switch toks[0].text {
		case "from", "join", "left", "right", "inner", "outer", "cross", "full", "natural":
			fromContext = true
		case "into":
			insertContext = true
		}
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t.kind == sqlPunct && t.text == ";" {
			fromContext, insertContext = false, false
			continue
		}
		if t.kind != sqlIdent {
			continue
		}
		switch t.text {
		case "select", "delete":
			fromContext = true
		case "insert", "replace", "merge":
			insertContext = true
		case "from":
			if !fromContext {
				continue
			}
			i = collectFromList(toks, i+1, &refs) - 1
		case "join":
			if !fromContext {
				continue
			}
			if ref, next, ok := readTableRef(toks, i+1); ok {
				refs = append(refs, ref)
				i = next - 1
			}
		case "into":
			if !insertContext {
				continue
			}
			if ref, next, ok := readTableRef(toks, i+1); ok {
				refs = append(refs, ref)
				i = next - 1
			}
		case "update":
			if !isUpdateStatement(toks, i) {
				continue
			}
			fromContext = true
			if ref, next, ok := readTableRef(toks, i+1); ok {
				refs = append(refs, ref)
				i = next - 1
			}
		}
	}
	return refs
}

// isUpdateStatement distinguishes `UPDATE <table> SET ...` from `FOR UPDATE`
// and `ON CONFLICT ... DO UPDATE SET ...`.
func isUpdateStatement(toks []sqlToken, i int) bool {
	if i+1 < len(toks) && toks[i+1].kind == sqlIdent {
		switch toks[i+1].text {
		case "set", "of", "nowait", "skip", "locked":
			return false
		}
	}
	if i == 0 {
		return true
	}
	prev := toks[i-1]
	return prev.kind == sqlPunct && (prev.text == ";" || prev.text == ")" || prev.text == "(")
}

// collectFromList reads `table [AS alias] [, table [AS alias]]...` and stops
// at the first clause keyword, JOIN, or `(` (a subquery is left for the outer
// scan so its own FROM clauses are still inspected).
func collectFromList(toks []sqlToken, j int, refs *[]sqlTableRef) int {
	for j < len(toks) {
		if toks[j].kind == sqlPunct && toks[j].text == "(" {
			return j
		}
		ref, next, ok := readTableRef(toks, j)
		if !ok {
			return j
		}
		*refs = append(*refs, ref)
		j = skipTableAlias(toks, next)
		if j < len(toks) && toks[j].kind == sqlPunct && toks[j].text == "," {
			j++
			continue
		}
		return j
	}
	return j
}

// readTableRef reads [ONLY|LATERAL] [schema.]table and returns the next token
// index. A subquery (`(`) or anything that is not a name is not a table ref.
func readTableRef(toks []sqlToken, j int) (sqlTableRef, int, bool) {
	for j < len(toks) && toks[j].kind == sqlIdent && (toks[j].text == "only" || toks[j].text == "lateral") {
		j++
	}
	if j >= len(toks) || (toks[j].kind != sqlIdent && toks[j].kind != sqlQuoted) {
		return sqlTableRef{}, j, false
	}
	ref := sqlTableRef{name: toks[j].text, offset: toks[j].offset}
	next := j + 1
	if next+1 < len(toks) && toks[next].kind == sqlPunct && toks[next].text == "." &&
		(toks[next+1].kind == sqlIdent || toks[next+1].kind == sqlQuoted) {
		ref = sqlTableRef{name: toks[next+1].text, offset: toks[next+1].offset}
		next += 2
	}
	return ref, next, true
}

// skipTableAlias consumes `AS alias` or a bare alias, but never a clause
// keyword, punctuation or the end of the statement.
func skipTableAlias(toks []sqlToken, j int) int {
	if j >= len(toks) {
		return j
	}
	if toks[j].kind == sqlIdent && toks[j].text == "as" {
		j++
		if j < len(toks) && (toks[j].kind == sqlIdent || toks[j].kind == sqlQuoted) {
			j++
		}
		return j
	}
	if toks[j].kind == sqlQuoted {
		return j + 1
	}
	if toks[j].kind == sqlIdent && !sqlClauseKeywords[toks[j].text] {
		return j + 1
	}
	return j
}
