package agentprofiles

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/goccy/go-yaml"
)

//go:embed profiles/*.yaml fragments/*.md
var embeddedFiles embed.FS

// LoadDefault loads, validates, and compiles all embedded Business Agent Profiles.
func LoadDefault() (*Registry, error) {
	return LoadFromFS(embeddedFiles)
}

// LoadFromFS loads profiles/*.yaml and fragments/*.md from root, failing closed
// on any schema, fragment, or registry uniqueness violation.
func LoadFromFS(root fs.FS) (*Registry, error) {
	entries, err := fs.ReadDir(root, "profiles")
	if err != nil {
		return nil, fmt.Errorf("read profiles directory: %w", err)
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".yaml") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no profile YAML files found")
	}

	registry := &Registry{
		defaults: map[string]string{},
		latest:   map[string]CompiledProfile{},
		versions: map[profileVersionKey]CompiledProfile{},
	}
	for _, name := range files {
		compiled, err := loadCompiledProfile(root, path.Join("profiles", name))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if err := registry.add(compiled); err != nil {
			return nil, err
		}
	}
	for _, compiled := range registry.latest {
		if registry.defaults[compiled.Profile.BusinessType] == "" {
			return nil, fmt.Errorf("missing default profile for businessType %q", compiled.Profile.BusinessType)
		}
	}
	return registry, nil
}

func loadCompiledProfile(root fs.FS, filePath string) (CompiledProfile, error) {
	raw, err := fs.ReadFile(root, filePath)
	if err != nil {
		return CompiledProfile{}, fmt.Errorf("read profile: %w", err)
	}
	var profile Profile
	if err := yaml.UnmarshalWithOptions(raw, &profile, yaml.Strict()); err != nil {
		return CompiledProfile{}, fmt.Errorf("parse profile YAML: %w", err)
	}
	if err := ValidateProfile(profile, root); err != nil {
		return CompiledProfile{}, err
	}
	fragments, fragmentsHash, err := compileFragments(profile, root)
	if err != nil {
		return CompiledProfile{}, err
	}
	normalizedYAML := normalizeNewlines(string(raw))
	profileHash := sha256Hex(normalizedYAML + "\n--fragments--\n" + fragmentsHash)
	return CompiledProfile{
		Profile:       profile,
		Fragments:     fragments,
		FragmentsHash: fragmentsHash,
		ProfileHash:   profileHash,
	}, nil
}

func compileFragments(profile Profile, root fs.FS) ([]CompiledFragment, string, error) {
	out := make([]CompiledFragment, 0, len(profile.Prompts.SystemFragments))
	var digestInput strings.Builder
	for _, ref := range profile.Prompts.SystemFragments {
		clean, err := cleanFragmentPath(ref.Path)
		if err != nil {
			return nil, "", err
		}
		raw, err := fs.ReadFile(root, clean)
		if err != nil {
			return nil, "", err
		}
		text := strings.TrimSpace(normalizeNewlines(string(raw)))
		hash := sha256Hex(text)
		out = append(out, CompiledFragment{Ref: ref, Text: text, Hash: hash})
		digestInput.WriteString(ref.ID)
		digestInput.WriteByte(':')
		digestInput.WriteString(ref.Path)
		digestInput.WriteByte(':')
		digestInput.WriteString(hash)
		digestInput.WriteByte('\n')
	}
	return out, sha256Hex(digestInput.String()), nil
}

func (r *Registry) add(compiled CompiledProfile) error {
	p := compiled.Profile
	key := profileVersionKey{ID: p.ID, Version: p.Version}
	previous, hasPrevious := r.latest[p.ID]
	if _, exists := r.versions[key]; exists {
		return fmt.Errorf("duplicate profile %q v%d", p.ID, p.Version)
	}
	if hasPrevious && previous.Profile.BusinessType != p.BusinessType {
		return fmt.Errorf("conflicting businessType for profile %q: %q vs %q", p.ID, previous.Profile.BusinessType, p.BusinessType)
	}
	if p.IsDefault {
		if existing := r.defaults[p.BusinessType]; existing != "" && existing != p.ID {
			return fmt.Errorf("duplicate default profiles for businessType %q: %q and %q", p.BusinessType, existing, p.ID)
		}
		r.defaults[p.BusinessType] = p.ID
	}
	r.versions[key] = compiled
	if !hasPrevious || previous.Profile.Version < p.Version {
		r.latest[p.ID] = compiled
	}
	r.ordered = append(r.ordered, compiled)
	return nil
}

// Resolve returns the latest compiled profile for businessType and optional id.
// When id is empty, the default profile for businessType is returned.
func (r *Registry) Resolve(businessType, id string) (CompiledProfile, bool) {
	if r == nil {
		return CompiledProfile{}, false
	}
	if id == "" {
		id = r.defaults[businessType]
	}
	compiled, ok := r.latest[id]
	if !ok || compiled.Profile.BusinessType != businessType {
		return CompiledProfile{}, false
	}
	return compiled, true
}

// All returns all loaded profiles in deterministic filename order.
func (r *Registry) All() []CompiledProfile {
	if r == nil {
		return nil
	}
	return slices.Clone(r.ordered)
}

func normalizeNewlines(text string) string {
	return strings.ReplaceAll(text, "\r\n", "\n")
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
