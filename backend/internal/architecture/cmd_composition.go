package architecture

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"path"
	"sort"
	"strconv"
	"strings"
)

const (
	cmdStructFieldLimit       = 10
	cmdReceiverMethodLimit    = 5
	cmdBootstrapHostMethodsID = "cmd/server/bootstrap:receiver:Host:cmd_receiver_methods"
)

// DecodeCmdCompositionBaseline uses the numeric Baseline format for the separate
// cmd_composition_ratchet.json. Host stays frozen even at zero methods until its
// declaration disappears; only that entry may have a zero maximum.
func DecodeCmdCompositionBaseline(body []byte) (Baseline, error) {
	var baseline Baseline
	if err := json.Unmarshal(body, &baseline); err != nil {
		return baseline, err
	}
	if baseline.Version != 1 {
		return baseline, fmt.Errorf("cmd composition baseline version must be 1")
	}
	seen := map[string]bool{}
	for _, row := range baseline.Allowances {
		validMax := row.Max > 0 || row.Max == 0 && row.ID == cmdBootstrapHostMethodsID
		if !strings.HasPrefix(row.ID, "cmd/server/") || !validMax || strings.ContainsAny(row.ID, "*?") || strings.TrimSpace(row.Reason) == "" || seen[row.ID] {
			return baseline, fmt.Errorf("invalid or duplicate cmd composition allowance %q", row.ID)
		}
		seen[row.ID] = true
	}
	if err := validateCmdCompositionMoves(baseline.Moves); err != nil {
		return baseline, err
	}
	return baseline, nil
}

func validateCmdCompositionMoves(moves []BaselineMove) error {
	froms, tos := make(map[string]bool, len(moves)), make(map[string]bool, len(moves))
	for _, move := range moves {
		target := strings.SplitN(move.To, ":", 2)[0]
		if move.From == "" || move.To == "" || move.From == move.To || strings.TrimSpace(move.Reason) == "" ||
			!isCmdBootstrapTarget(target) || cmdBootstrapStepFile.MatchString(path.Base(target)) {
			return fmt.Errorf("invalid cmd composition move %q -> %q", move.From, move.To)
		}
		if froms[move.From] || tos[move.To] {
			return fmt.Errorf("duplicate cmd composition move %q -> %q", move.From, move.To)
		}
		froms[move.From], tos[move.To] = true, true
	}
	for from := range froms {
		if tos[from] {
			return fmt.Errorf("chained cmd composition move source %q", from)
		}
	}
	return nil
}

// ScanCmdComposition returns G6/G7 metrics without applying allowances. Size and
// complexity remain the responsibility of the existing universal scanner.
func ScanCmdComposition(backendRoot string) ([]Finding, error) {
	s, err := loadSources(backendRoot)
	if err != nil {
		return nil, err
	}
	return s.cmdCompositionFindings(), nil
}

// CheckCmdComposition requires exact frozen values: improvements must lower or
// remove allowances, while unlisted debt and increases are rejected.
func CheckCmdComposition(backendRoot string, baseline Baseline) ([]Finding, error) {
	all, err := Scan(backendRoot)
	if err != nil {
		return nil, err
	}
	current := []Finding{}
	for _, metric := range all {
		if isCmdCompositionMetric(metric) {
			current = append(current, metric)
		}
	}
	return checkCmdRatchetFindings(current, baseline), nil
}

func isCmdCompositionMetric(f Finding) bool {
	if !isCmdServerSource(f.ID) {
		return false
	}
	switch f.Rule {
	case "cmd_god_struct", "cmd_receiver_methods", "cmd_persistence_boundary", "cmd_mixed_domains":
		return true
	case "untyped_protocol_map":
		return isBootstrapSource(f.ID)
	}
	return false
}

// checkCmdRatchetFindings also accepts the integrator's scoped G8 metrics so all
// cmd debt can share one reviewed baseline without expanding baseline.json.
func checkCmdRatchetFindings(current []Finding, baseline Baseline) []Finding {
	allowed := allowanceIndex(baseline)
	findings := []Finding{}
	for _, metric := range current {
		row, ok := allowed[metric.ID]
		delete(allowed, metric.ID)
		switch {
		case !ok:
			findings = append(findings, metric)
		case metric.Value > row.Max:
			metric.Limit = row.Max
			findings = append(findings, metric)
		case metric.Value < row.Max:
			findings = append(findings, Finding{ID: metric.ID, Rule: "stale_baseline", Value: metric.Value, Limit: row.Max, Detail: "lower the cmd composition allowance to the improved value"})
		}
	}
	for id, row := range allowed {
		findings = append(findings, Finding{ID: id, Rule: "stale_baseline", Limit: row.Max, Detail: "remove resolved cmd composition allowance"})
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings
}

// CompareCmdCompositionBaselines also checks a trusted revision so code and its
// allowance cannot grow together. Moves must be explicit, one-to-one, preserve
// the rule kind, and may only point at a non-step bootstrap path.
func CompareCmdCompositionBaselines(previous, current Baseline) []Finding {
	if previous.Version != 1 || current.Version != 1 {
		return []Finding{baselineFinding("baseline", "both baseline versions must be 1", 0, 1)}
	}
	out := []Finding{}
	old, next := allowanceIndex(previous), allowanceIndex(current)
	mapped := map[string]Allowance{}
	sources, targets := map[string]bool{}, map[string]bool{}
	seenFrom, seenTo := map[string]bool{}, map[string]bool{}
	// Moves are one-shot evidence: a pair already recorded by the previous
	// baseline is history and grants no allowance here. Only pairs new to this
	// revision are validated and may relocate a debt ID.
	previousMoves := make(map[[2]string]bool, len(previous.Moves))
	for _, move := range previous.Moves {
		previousMoves[[2]string{move.From, move.To}] = true
	}
	for _, move := range current.Moves {
		if previousMoves[[2]string{move.From, move.To}] {
			continue
		}
		if validCmdCompositionMove(move, old, next, sources, targets, seenFrom, seenTo) {
			mapped[move.To] = old[move.From]
		} else {
			out = append(out, baselineFinding(move.To, "invalid composition move from "+move.From+": one-to-one, same rule kind, no growth, source removed, non-step target", next[move.To].Max, old[move.From].Max))
		}
		sources[move.From], targets[move.To] = true, true
		seenFrom[move.From], seenTo[move.To] = true, true
	}
	return append(out, cmdCompositionAllowanceFindings(current, old, mapped)...)
}

func validCmdCompositionMove(move BaselineMove, old, next map[string]Allowance, sources, targets, seenFrom, seenTo map[string]bool) bool {
	source, sourceOK := old[move.From]
	target, targetOK := next[move.To]
	_, sourceRemains := next[move.From]
	_, targetExisted := old[move.To]
	targetPath := strings.SplitN(move.To, ":", 2)[0]
	return sourceOK && targetOK && !sourceRemains && !targetExisted &&
		!seenFrom[move.From] && !seenTo[move.To] && !sources[move.To] && !targets[move.From] &&
		strings.TrimSpace(move.Reason) != "" && move.From != move.To &&
		ruleKind(move.From) == ruleKind(move.To) && ruleKind(move.To) != "dependency" &&
		target.Max <= source.Max &&
		isCmdBootstrapTarget(targetPath) &&
		!cmdBootstrapStepFile.MatchString(path.Base(targetPath))
}

// isCmdBootstrapTarget accepts the bootstrap package itself for package-level
// receiver IDs and concrete files beneath it for path-scoped debt.
func isCmdBootstrapTarget(target string) bool {
	return target == cmdBootstrapShrinkDir || strings.HasPrefix(target, cmdBootstrapShrinkDir+"/")
}

func cmdCompositionAllowanceFindings(current Baseline, old, mapped map[string]Allowance) []Finding {
	out := []Finding{}
	for _, allowance := range current.Allowances {
		source, ok := old[allowance.ID]
		if !ok {
			source, ok = mapped[allowance.ID]
		}
		if !ok || allowance.Max > source.Max {
			out = append(out, baselineFinding(allowance.ID, "new or increased allowance", allowance.Max, source.Max))
		}
	}
	return out
}

// ruleKind collapses a cmd debt ID to its guarded rule class so a reviewed
// semantic rename may change the symbol name but never the rule or debt kind.
func ruleKind(id string) string {
	switch {
	case strings.Contains(id, ":signature:"):
		return "untyped_protocol_map"
	case strings.Contains(id, ":import:"):
		return "dependency"
	case strings.Contains(id, ":boundary:"):
		return "boundary"
	case strings.Contains(id, ":type:"):
		return "god_struct"
	case strings.Contains(id, ":receiver:"):
		return "receiver_methods"
	case strings.HasSuffix(id, ":cmd_mixed_domains"):
		return "mixed_domains"
	default:
		return ruleSuffix(id)
	}
}

// cmdCompositionFindings is package-wide: invoke it once per scan, rather than
// once per source through compositionFindings, to avoid duplicate method totals.
func (s *scanner) cmdCompositionFindings() []Finding {
	findings := []Finding{}
	type receiverKey struct{ pkg, name string }
	methods := map[receiverKey]int{}
	aliases := s.cmdBootstrapReceiverAliases()
	hostDeclared := false
	for _, src := range s.files {
		if !isCmdServerSource(src.path) {
			continue
		}
		findings = append(findings, cmdStructFindings(src)...)
		if !isBootstrapSource(src.path) {
			continue
		}
		pkg := path.Dir(src.path)
		packageAliases := aliases[pkg]
		for _, decl := range src.file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv != nil && len(fn.Recv.List) > 0 {
				name := receiverName(fn.Recv.List[0].Type)
				seen := map[string]bool{}
				for packageAliases[name] != "" && !seen[name] {
					seen[name] = true
					name = packageAliases[name]
				}
				methods[receiverKey{pkg, name}]++
			}
			if gen, ok := decl.(*ast.GenDecl); ok {
				for _, spec := range gen.Specs {
					if typed, ok := spec.(*ast.TypeSpec); ok && typed.Name.Name == "Host" && pkg == "cmd/server/bootstrap" {
						hostDeclared = true
					}
				}
			}
		}
	}
	if hostDeclared {
		// Keep the key even when every Host method has been removed.
		methods[receiverKey{"cmd/server/bootstrap", "Host"}] += 0
	}
	for receiver, count := range methods {
		id := receiver.pkg + ":receiver:" + receiver.name + ":cmd_receiver_methods"
		if count <= cmdReceiverMethodLimit && id != cmdBootstrapHostMethodsID {
			continue
		}
		findings = append(findings, Finding{
			ID:   id,
			Rule: "cmd_receiver_methods", Value: count, Limit: cmdReceiverMethodLimit,
			Detail: "bootstrap receiver methods must shrink; use narrow composition adapters",
		})
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings
}

func (s *scanner) cmdBootstrapReceiverAliases() map[string]map[string]string {
	aliases := map[string]map[string]string{}
	for _, src := range s.files {
		if !isBootstrapSource(src.path) {
			continue
		}
		pkg := path.Dir(src.path)
		if aliases[pkg] == nil {
			aliases[pkg] = map[string]string{}
		}
		for _, decl := range src.file.Decls {
			gen, ok := decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				typed, ok := spec.(*ast.TypeSpec)
				if !ok || !typed.Assign.IsValid() {
					continue
				}
				if name := receiverName(typed.Type); name != "receiver" {
					aliases[pkg][typed.Name.Name] = name
				}
			}
		}
	}
	return aliases
}

func cmdStructFindings(src *source) []Finding {
	findings := []Finding{}
	visitor := &cmdStructVisitor{file: src.path, ordinals: map[string]int{}, findings: &findings}
	ast.Walk(visitor, src.file)
	return findings
}

// Declaration names and per-declaration ordinals keep IDs independent of line
// numbers. Every struct literal is visited, including aliases, local types,
// function signatures, composite literals and nested anonymous fields.
type cmdStructVisitor struct {
	file     string
	owner    string
	ordinals map[string]int
	findings *[]Finding
}

func (v *cmdStructVisitor) Visit(node ast.Node) ast.Visitor {
	if node == nil {
		return nil
	}
	next := *v
	switch typed := node.(type) {
	case *ast.FuncDecl:
		next.owner = "func:" + functionName(typed)
	case *ast.TypeSpec:
		next.owner = v.childOwner("type:" + typed.Name.Name)
	case *ast.ValueSpec:
		if len(typed.Names) > 0 {
			next.owner = v.childOwner("var:" + typed.Names[0].Name)
		}
	case *ast.StructType:
		v.ordinals[v.owner]++
		count := 0
		for _, field := range typed.Fields.List {
			if len(field.Names) == 0 {
				count++
			} else {
				count += len(field.Names)
			}
		}
		if count > cmdStructFieldLimit {
			*v.findings = append(*v.findings, Finding{
				ID:   v.file + ":" + v.owner + ":struct:" + strconv.Itoa(v.ordinals[v.owner]) + ":cmd_god_struct",
				Rule: "cmd_god_struct", Value: count, Limit: cmdStructFieldLimit,
				Detail: "cmd/server struct exceeds 10 fields; split composition responsibilities",
			})
		}
	}
	return &next
}

func (v *cmdStructVisitor) childOwner(name string) string {
	if v.owner == "" {
		return name
	}
	return v.owner + ":" + name
}
