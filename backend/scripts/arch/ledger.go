package main

import (
	"io/fs"
	"path"
	"strings"
)

// guardLedgerFile is the single sectioned guard ledger replacing the former
// per-guard txt files. It freezes stock entries only ("只禁新增", AGENTS.md §6
// 零 baseline): adding a new line requires an explicit PR with a reason.
const guardLedgerFile = "scripts/arch/guard-ledger.txt"

const ledgerSectionPrefix = "# === LEDGER: "

// readLedgerSection returns the data lines of one section of guardLedgerFile:
// everything between `# === LEDGER: <section> ===` and the next section
// marker, excluding blank lines and `#` comment lines. Callers own the
// section-specific parsing (e.g. stripping trailing inline `# owner:` notes).
//
// A missing file, missing section, or empty section yields an empty list,
// preserving each guard's original fail-closed / empty-ledger semantics when
// its standalone file was absent or contained only comments.
func readLedgerSection(p *Project, section string) []string {
	body, err := fs.ReadFile(p.FS, path.Join(p.Root, guardLedgerFile))
	if err != nil {
		return nil
	}
	marker := ledgerSectionPrefix + section + " ==="
	inSection := false
	var out []string
	for _, line := range strings.Split(string(body), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, ledgerSectionPrefix) {
			inSection = trimmed == marker
			continue
		}
		if !inSection || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}
