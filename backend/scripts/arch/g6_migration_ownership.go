package main

import (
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
