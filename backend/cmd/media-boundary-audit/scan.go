package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"yingce/backend/internal/architecture"
)

const ingestCapability = "media.ingest"

var backendSymbols = map[string]string{
	"downloadRemoteResource":      ingestCapability,
	"persistGeneratedMediaResult": ingestCapability,
	"sameProviderOrigin":          ingestCapability,
	"applyProviderAuth":           ingestCapability,
	"dataUrl":                     "media.url-rewrite",
	"dataURL":                     "media.url-rewrite",
	"previewUrl":                  "media.url-rewrite",
	"previewURL":                  "media.url-rewrite",
	"b64_json":                    "media.url-rewrite",
	"imageDataURLs":               "media.url-rewrite",
	"ResolveAccess":               "media.deliver",
	"SignedOriginObjectURL":       "media.deliver",
	"SignCDNURL":                  "media.deliver",
	"DeliveryCDN":                 "media.deliver",
}

var frontendSymbols = []string{"primeResourceBlobCache", "getResourceBlob", "downloadResourceBlob"}

type touchpoint struct {
	Capability string `json:"capability"`
	Symbol     string `json:"symbol"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Owner      bool   `json:"owner"`
	InBaseline bool   `json:"inBaseline"`
}

func (p touchpoint) id() string {
	return p.File + ":" + p.Capability + ":" + p.Symbol
}

func scanBackend(root string) ([]touchpoint, error) {
	points := []touchpoint{}
	err := filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if skipBackendDir(rel, entry.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !architecture.InScope(rel) {
			return nil
		}
		filePoints, err := scanGoFile(file, "backend/"+rel)
		points = append(points, filePoints...)
		return err
	})
	return points, err
}

func skipBackendDir(rel, name string) bool {
	if rel == "." {
		return false
	}
	switch name {
	case "testdata", "third_party", "node_modules":
		return true
	}
	return strings.HasPrefix(name, ".") || rel == "cmd/media-boundary-audit"
}

func scanGoFile(file, reportPath string) ([]touchpoint, error) {
	fset := token.NewFileSet()
	source, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var points []touchpoint
	ast.Inspect(source, func(node ast.Node) bool {
		symbol := goSymbol(node)
		capability, found := backendSymbols[symbol]
		if found {
			points = append(points, touchpoint{
				Capability: capability,
				Symbol:     symbol,
				File:       reportPath,
				Line:       fset.PositionFor(node.Pos(), false).Line,
				Owner:      deliveryOwner(capability, reportPath),
			})
		}
		return true
	})
	return points, nil
}

func goSymbol(node ast.Node) string {
	switch node := node.(type) {
	case *ast.Ident:
		return node.Name
	case *ast.BasicLit:
		if node.Kind != token.STRING {
			return ""
		}
		value, err := strconv.Unquote(node.Value)
		if err != nil {
			return ""
		}
		if tag, ok := reflect.StructTag(value).Lookup("json"); ok {
			name, _, _ := strings.Cut(tag, ",")
			return name
		}
		// Raw JSON keys cover URL rewrite paths. Other capabilities are identifiers.
		if backendSymbols[value] == "media.url-rewrite" {
			return value
		}
	}
	return ""
}

func deliveryOwner(capability, file string) bool {
	return capability == "media.deliver" && (strings.HasPrefix(file, "backend/internal/assets/") ||
		strings.HasPrefix(file, "backend/internal/storage/") ||
		file == "backend/internal/handler/resource_delivery.go")
}

func scanFrontend(root string) ([]touchpoint, error) {
	script := filepath.Join(root, "backend/cmd/media-boundary-audit/scan-frontend.mjs")
	args := append([]string{script, root}, frontendSymbols...)
	command := exec.Command("node", args...)
	command.Dir = filepath.Join(root, "web")
	var stderr bytes.Buffer
	command.Stderr = &stderr
	body, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("scan web/src with the workspace Babel parser: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	var points []touchpoint
	if err := json.Unmarshal(body, &points); err != nil {
		return nil, fmt.Errorf("decode frontend touchpoints: %w", err)
	}
	return points, nil
}

func sortTouchpoints(points []touchpoint) {
	slices.SortStableFunc(points, func(a, b touchpoint) int {
		if order := strings.Compare(a.Capability, b.Capability); order != 0 {
			return order
		}
		if order := strings.Compare(a.File, b.File); order != 0 {
			return order
		}
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return strings.Compare(a.Symbol, b.Symbol)
	})
}
