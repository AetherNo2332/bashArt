package architecture

import (
	"go/ast"
	"path"
	"slices"
	"strings"
)

const (
	mediaDeliveryRule = "media.deliver"
	mediaRewriteRule  = "media.url-rewrite"
)

func isMediaBoundaryRule(rule string) bool {
	return rule == mediaIngestRule || rule == mediaDeliveryRule || rule == mediaRewriteRule
}

func (s *scanner) appendMediaBoundaryFindings(findings []Finding) ([]Finding, error) {
	ingestCeilings, err := decodeMediaIngestCeilings(mediaIngestBaseline)
	if err != nil {
		return nil, err
	}
	for _, src := range s.files {
		findings = append(findings, s.mediaBoundaryFindings(src, ingestCeilings)...)
	}
	return findings, nil
}

func (s *scanner) mediaBoundaryFindings(src *source, ingestCeilings map[string]int) []Finding {
	switch path.Dir(src.path) {
	case "cmd/media-boundary-audit", "internal/architecture":
		return nil // The rule implementation and read-only inventory are not media consumers.
	}
	ingest, scoped := map[string]int{}, map[string]map[string]int{}
	fileID := "backend/" + src.path + ":"
	ast.PreorderStack(src.file, nil, func(node ast.Node, stack []ast.Node) bool {
		if id, ok := node.(*ast.Ident); ok && isS0IngestSymbol(id.Name) {
			// Match S0 exactly, including the legacy declarations and function values.
			ingest[fileID+mediaIngestRule+":"+id.Name]++
		}
		add := func(rule, symbol string) {
			id := fileID + rule + ":" + mediaDeclaration(stack) + ":" + symbol
			if scoped[rule] == nil {
				scoped[rule] = map[string]int{}
			}
			scoped[rule][id]++
		}
		if rule, symbol := s.scopedMediaTouchpoint(src, node); rule != "" {
			add(rule, symbol)
		}
		mediaURLRewrites(src, node, func(field string) { add(mediaRewriteRule, field) })
		return true
	})
	findings := mediaOverCeiling(ingest, ingestCeilings, mediaIngestRule, mediaBoundaryDetail(mediaIngestRule))
	for rule, counts := range scoped {
		findings = append(findings, mediaOverCeiling(counts, scopedMediaCeilings, rule, mediaBoundaryDetail(rule))...)
	}
	return findings
}

func (s *scanner) scopedMediaTouchpoint(src *source, node ast.Node) (string, string) {
	switch typed := node.(type) {
	case *ast.ImportSpec:
		if typed.Name != nil && typed.Name.Name == "." {
			switch mediaString(typed.Path) {
			case s.module + "/internal/storage", s.module + "/internal/assets":
				return mediaDeliveryRule, "dot-import"
			case s.module + "/internal/provider", s.module + "/internal/generation":
				return mediaIngestRule, "dot-import"
			}
		}
	case *ast.SelectorExpr:
		name := typed.Sel.Name
		if isAdditionalIngestSelector(s, src, typed) {
			return mediaIngestRule, name
		}
		if isDeliverySelector(s, src, typed) {
			return mediaDeliveryRule, name
		}
	case *ast.Ident:
		if typed.Name == "getProviderExternalBinary" || typed.Name == "downloadLegacyImage" {
			return mediaIngestRule, typed.Name
		}
		if path.Dir(src.path) != "internal/storage" && isLegacySigningAlias(typed.Name) {
			return mediaDeliveryRule, typed.Name
		}
	case *ast.CallExpr:
		if key := signedMediaQueryKey(typed); key != "" && path.Dir(src.path) != "internal/storage" {
			return mediaDeliveryRule, key
		}
	}
	return "", ""
}

func mediaDeclaration(stack []ast.Node) string {
	if len(stack) < 2 {
		return "package"
	}
	if fn, ok := stack[1].(*ast.FuncDecl); ok {
		return functionName(fn)
	}
	if len(stack) > 2 {
		if spec, ok := stack[2].(*ast.ValueSpec); ok && len(spec.Names) > 0 {
			return "var." + spec.Names[0].Name
		}
	}
	return "package"
}

func mediaOverCeiling(current, ceilings map[string]int, rule, detail string) []Finding {
	var findings []Finding
	for id, value := range current {
		if limit := ceilings[id]; value > limit {
			findings = append(findings, Finding{ID: id, Rule: rule, Value: value, Limit: limit, Detail: detail})
		}
	}
	slices.SortFunc(findings, func(a, b Finding) int { return strings.Compare(a.ID, b.ID) })
	return findings
}

func mediaBoundaryDetail(rule string) string {
	switch rule {
	case mediaIngestRule:
		return "route media ingestion through assets.MediaIngestor; legacy touchpoints cannot increase"
	case mediaDeliveryRule:
		return "route signing and delivery through the authorized resource access path and assets.ResolveAccess"
	default:
		return "use a media descriptor instead of copying a URL into dataUrl or previewUrl"
	}
}

func mediaImport(src *source, expr ast.Expr) string {
	if name, ok := expr.(*ast.Ident); ok && name.Obj == nil {
		return src.imports[name.Name]
	}
	return ""
}

func isAdditionalIngestSelector(s *scanner, src *source, expr *ast.SelectorExpr) bool {
	switch expr.Sel.Name {
	case "downloadTaskMedia", "ensureTaskMediaDownload", "persistLegacyGeneratedMediaResult",
		"persistGeneratedMediaResultMode", "persistGeneratedMediaValue", "persistGeneratedMediaValueMode":
		return true
	case "SameProviderOrigin", "ApplyProviderAuth":
		imported := mediaImport(src, expr.X)
		return imported == s.module+"/internal/provider" || imported == s.module+"/internal/generation"
	}
	return false
}
