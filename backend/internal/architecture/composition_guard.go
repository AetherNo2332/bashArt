package architecture

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"path"
	"sort"
	"strconv"
	"strings"
)

var allowedHandlerSubpackages = map[string]bool{
	"internal/eventbus/frame": true,
}

var concreteServiceTypeNames = map[string]bool{
	"Service":     true,
	"Engine":      true,
	"Hub":         true,
	"Store":       true,
	"Coordinator": true,
}

var allowedHandlerNewHelpers = map[string]bool{
	"internal/creationplatform.NewError":   true,
	"internal/eventbus/frame.NewSSEWriter": true,
}

func isCmdServerSource(rel string) bool {
	return strings.HasPrefix(rel, "cmd/server/")
}

func isProtectedConsumerTargetRole(role string) bool {
	return role == roleCapability || role == roleBusinessDomain || role == roleAgent
}

func (s *scanner) compositionFindings(src *source) []Finding {
	if isCmdServerSource(src.path) {
		findings := s.cmdServerImportFindings(src)
		if isBootstrapSource(src.path) {
			findings = append(findings, s.cmdBoundaryFindings(src)...)
		}
		return findings
	}
	if layerOf(src.path) != roleHandler {
		return nil
	}
	findings := s.handlerSubpackageFindings(src)
	findings = append(findings, s.handlerConcreteServiceFindings(src)...)
	return findings
}

func (s *scanner) cmdServerImportFindings(src *source) []Finding {
	findings := []Finding{}
	appImport := s.module + "/internal/app"
	for _, spec := range src.file.Imports {
		imported, _ := strconv.Unquote(spec.Path.Value)
		if imported == appImport {
			findings = append(findings, Finding{
				ID:     src.path + ":import:" + imported,
				Rule:   "dependency",
				Value:  1,
				Detail: "cmd/server must not import internal/app directly",
			})
		}
	}
	return findings
}

func (s *scanner) handlerSubpackageFindings(src *source) []Finding {
	findings := []Finding{}
	for _, spec := range src.file.Imports {
		imported, _ := strconv.Unquote(spec.Path.Value)
		rest, ok := strings.CutPrefix(imported, s.module+"/")
		if !ok {
			continue
		}
		trimmed, inInternal := strings.CutPrefix(rest, "internal/")
		if !inInternal {
			continue
		}
		parts := strings.Split(trimmed, "/")
		if len(parts) <= 1 {
			continue
		}
		top := parts[0]
		if !isProtectedConsumerTargetRole(packageRoleOf(top)) || top == "access" || allowedHandlerSubpackages[rest] {
			continue
		}
		findings = append(findings, Finding{
			ID:     src.path + ":import:" + imported,
			Rule:   "dependency",
			Value:  1,
			Detail: "handler must not import internal subpackage " + rest + "; depend on top-level facade or narrow port",
		})
	}
	return findings
}

func (s *scanner) handlerConcreteServiceFindings(src *source) []Finding {
	seen := map[string]bool{}
	findings := []Finding{}
	addFinding := func(id, detail string) {
		if seen[id] {
			return
		}
		seen[id] = true
		findings = append(findings, Finding{ID: id, Rule: "dependency", Value: 1, Detail: detail})
	}
	for _, decl := range src.file.Decls {
		s.inspectHandlerConcreteDecl(src, decl, addFinding)
	}
	return findings
}

func (s *scanner) inspectHandlerConcreteDecl(src *source, decl ast.Decl, addFinding func(string, string)) {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		s.inspectHandlerConcreteExpr(src, typed.Type, false, addFinding)
		if typed.Body != nil {
			s.inspectHandlerConcreteExpr(src, typed.Body, true, addFinding)
		}
	case *ast.GenDecl:
		for _, spec := range typed.Specs {
			s.inspectHandlerConcreteSpec(src, spec, addFinding)
		}
	}
}

func (s *scanner) inspectHandlerConcreteSpec(src *source, spec ast.Spec, addFinding func(string, string)) {
	switch typed := spec.(type) {
	case *ast.TypeSpec:
		s.inspectHandlerConcreteExpr(src, typed.Type, false, addFinding)
	case *ast.ValueSpec:
		if typed.Type != nil {
			s.inspectHandlerConcreteExpr(src, typed.Type, false, addFinding)
		}
		for _, val := range typed.Values {
			s.inspectHandlerConcreteExpr(src, val, true, addFinding)
		}
	}
}

func (s *scanner) inspectHandlerConcreteExpr(src *source, root ast.Node, checkCalls bool, addFinding func(string, string)) {
	if root == nil {
		return
	}
	ast.Inspect(root, func(node ast.Node) bool {
		if star, ok := node.(*ast.StarExpr); ok {
			if sel, ok := star.X.(*ast.SelectorExpr); ok {
				s.checkConcreteServicePointer(src, sel, addFinding)
			}
			return true
		}
		if checkCalls {
			if call, ok := node.(*ast.CallExpr); ok {
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
					s.checkHandlerConstructorCall(src, sel, addFinding)
				}
			}
		}
		return true
	})
}

func (s *scanner) checkConcreteServicePointer(src *source, sel *ast.SelectorExpr, addFinding func(string, string)) {
	ident, ok := sel.X.(*ast.Ident)
	if !ok || !concreteServiceTypeNames[sel.Sel.Name] {
		return
	}
	rest, internalImport := s.importedInternalPath(src, ident.Name)
	if !internalImport {
		return
	}
	top := layerOf(rest)
	if !isProtectedConsumerTargetRole(packageRoleOf(top)) {
		return
	}
	sym := ident.Name + "." + sel.Sel.Name
	addFinding(
		src.path+":concrete_dep:"+rest+"."+sel.Sel.Name,
		"handler must not depend on concrete *"+sym+" from "+rest+"; define a narrow interface port",
	)
}

func (s *scanner) checkHandlerConstructorCall(src *source, sel *ast.SelectorExpr, addFinding func(string, string)) {
	ident, ok := sel.X.(*ast.Ident)
	if !ok || !strings.HasPrefix(sel.Sel.Name, "New") {
		return
	}
	rest, internalImport := s.importedInternalPath(src, ident.Name)
	if !internalImport || allowedHandlerNewHelpers[rest+"."+sel.Sel.Name] {
		return
	}
	if !isProtectedConsumerTargetRole(packageRoleOf(layerOf(rest))) {
		return
	}
	addFinding(
		src.path+":construct:"+rest+"."+sel.Sel.Name,
		"handler must not construct "+rest+"."+sel.Sel.Name+"; assemble services in cmd/server",
	)
}

func (s *scanner) importedInternalPath(src *source, alias string) (string, bool) {
	imported, ok := src.imports[alias]
	if !ok {
		return "", false
	}
	rest, ok := strings.CutPrefix(imported, s.module+"/")
	if !ok || !strings.HasPrefix(rest, "internal/") {
		return "", false
	}
	return rest, true
}

// HandlerServiceRatchet freezes existing handler declarations that still take
// *service.Service so new routes must use narrow interface ports instead.
type HandlerServiceRatchet struct {
	Version    int                             `json:"version"`
	Allowances []CapabilityDependencyAllowance `json:"allowances"`
}

func DecodeHandlerServiceRatchet(body []byte) (HandlerServiceRatchet, error) {
	var ratchet HandlerServiceRatchet
	if err := json.Unmarshal(body, &ratchet); err != nil {
		return ratchet, err
	}
	if ratchet.Version != 1 {
		return ratchet, fmt.Errorf("handler service ratchet version must be 1")
	}
	seen := make(map[string]bool, len(ratchet.Allowances))
	for _, row := range ratchet.Allowances {
		if err := validateHandlerRatchetID(row.ID); err != nil {
			return ratchet, err
		}
		if strings.TrimSpace(row.Reason) == "" || seen[row.ID] {
			return ratchet, fmt.Errorf("invalid or duplicate handler service ratchet %q", row.ID)
		}
		seen[row.ID] = true
	}
	return ratchet, nil
}

func validateHandlerRatchetID(id string) error {
	if id == "" || strings.ContainsAny(id, "*?[] \t") {
		return fmt.Errorf("invalid handler service ratchet %q", id)
	}
	file, symbol, ok := strings.Cut(id, ":")
	if !ok || !strings.HasPrefix(file, "internal/handler/") || path.Ext(file) != ".go" || path.Clean(file) != file || symbol == "" {
		return fmt.Errorf("invalid handler service ratchet %q", id)
	}
	return nil
}

func EncodeHandlerServiceRatchet(ratchet HandlerServiceRatchet) ([]byte, error) {
	allowances := make([]CapabilityDependencyAllowance, len(ratchet.Allowances))
	copy(allowances, ratchet.Allowances)
	sort.Slice(allowances, func(i, j int) bool { return allowances[i].ID < allowances[j].ID })
	if allowances == nil {
		allowances = []CapabilityDependencyAllowance{}
	}
	for _, row := range allowances {
		if err := validateHandlerRatchetID(row.ID); err != nil {
			return nil, err
		}
		if strings.TrimSpace(row.Reason) == "" {
			return nil, fmt.Errorf("handler service ratchet %q needs a reason", row.ID)
		}
	}
	return marshalIndentedJSON(HandlerServiceRatchet{Version: 1, Allowances: allowances})
}

func ScanHandlerServiceRatchet(backendRoot string) ([]Finding, error) {
	s, err := loadSources(backendRoot)
	if err != nil {
		return nil, err
	}
	findings := []Finding{}
	for _, src := range s.files {
		if layerOf(src.path) != roleHandler {
			continue
		}
		findings = append(findings, s.handlerMonolithServiceFindings(src)...)
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings, nil
}

func (s *scanner) handlerMonolithServiceFindings(src *source) []Finding {
	serviceAlias := ""
	for alias, imported := range src.imports {
		if imported == s.module+"/internal/service" {
			serviceAlias = alias
			break
		}
	}
	if serviceAlias == "" {
		return nil
	}
	seen := map[string]bool{}
	findings := []Finding{}
	for _, decl := range src.file.Decls {
		id, matched := handlerDeclUsesMonolithService(src.path, decl, serviceAlias)
		if !matched || seen[id] {
			continue
		}
		seen[id] = true
		findings = append(findings, Finding{
			ID:     id,
			Rule:   "handler_monolith_service",
			Value:  1,
			Detail: "handler must not take *service.Service in new code; define a narrow interface port",
		})
	}
	return findings
}

func handlerDeclUsesMonolithService(filePath string, decl ast.Decl, serviceAlias string) (string, bool) {
	switch typed := decl.(type) {
	case *ast.FuncDecl:
		if !typeUsesMonolithService(typed.Type, serviceAlias) {
			return "", false
		}
		return filePath + ":" + functionName(typed), true
	case *ast.GenDecl:
		if typed.Tok != token.TYPE {
			return "", false
		}
		for _, spec := range typed.Specs {
			ts, ok := spec.(*ast.TypeSpec)
			if ok && typeUsesMonolithService(ts.Type, serviceAlias) {
				return filePath + ":type:" + ts.Name.Name, true
			}
		}
	}
	return "", false
}

func typeUsesMonolithService(node ast.Node, serviceAlias string) bool {
	if node == nil {
		return false
	}
	found := false
	ast.Inspect(node, func(n ast.Node) bool {
		if found {
			return false
		}
		star, ok := n.(*ast.StarExpr)
		if !ok {
			return true
		}
		sel, ok := star.X.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		ident, ok := sel.X.(*ast.Ident)
		if ok && ident.Name == serviceAlias && sel.Sel.Name == "Service" {
			found = true
			return false
		}
		return true
	})
	return found
}

func CheckHandlerServiceRatchet(backendRoot string, ratchet HandlerServiceRatchet) ([]Finding, error) {
	current, err := ScanHandlerServiceRatchet(backendRoot)
	if err != nil {
		return nil, err
	}
	return checkIDRatchet(current, ratchet.Allowances, "handler_service_ratchet_stale", "remove resolved handler *service.Service ratchet entry; coupling may only shrink"), nil
}

func CompareHandlerServiceRatchet(previous, current HandlerServiceRatchet) []Finding {
	return compareIDRatchets(previous.Allowances, current.Allowances, "handler_service_ratchet_new", "new handler *service.Service ratchet entry; use a narrow interface port")
}

func marshalIndentedJSON(value any) ([]byte, error) {
	var body strings.Builder
	encoder := json.NewEncoder(&body)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return []byte(body.String()), nil
}

func checkIDRatchet(current []Finding, allowances []CapabilityDependencyAllowance, staleRule, staleDetail string) []Finding {
	allowed := make(map[string]bool, len(allowances))
	for _, row := range allowances {
		allowed[row.ID] = true
	}
	seen := make(map[string]bool, len(current))
	findings := []Finding{}
	for _, finding := range current {
		seen[finding.ID] = true
		if !allowed[finding.ID] {
			findings = append(findings, finding)
		}
	}
	for _, row := range allowances {
		if !seen[row.ID] {
			findings = append(findings, Finding{ID: row.ID, Rule: staleRule, Value: 1, Detail: staleDetail})
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings
}

func compareIDRatchets(previous, current []CapabilityDependencyAllowance, newRule, newDetail string) []Finding {
	old := make(map[string]bool, len(previous))
	for _, row := range previous {
		old[row.ID] = true
	}
	findings := []Finding{}
	for _, row := range current {
		if !old[row.ID] {
			findings = append(findings, Finding{ID: row.ID, Rule: newRule, Value: 1, Detail: newDetail})
		}
	}
	sort.Slice(findings, func(i, j int) bool { return findings[i].ID < findings[j].ID })
	return findings
}
