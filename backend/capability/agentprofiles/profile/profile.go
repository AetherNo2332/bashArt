// Package profile is the one invariant subpackage of capability/agentprofiles:
// it validates versioned skill/profile declarations against the registered tool
// catalog and the operator-granted tool ceiling, resolves one exact profile
// version into a frozen run snapshot, and verifies that snapshot on recovery.
//
// The facade exposes New + two operations (Resolve, Verify) and five classified
// error sentinels; it never reads the environment, a database or the network.
package profile

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"bashart/backend/capability/agentprofiles/api"
	"bashart/backend/foundation/toolapi"
)

// Classified declaration/snapshot failures.
var (
	ErrInvalid            = errors.New("agentprofiles: invalid declaration")
	ErrUnknownProfile     = errors.New("agentprofiles: unknown profile version")
	ErrUnregisteredTool   = errors.New("agentprofiles: tool is not registered")
	ErrOverCeiling        = errors.New("agentprofiles: declaration exceeds the authorized tool ceiling")
	ErrDefinitionMismatch = errors.New("agentprofiles: frozen snapshot does not match the current definition or catalog")
)

// Deps is the complete immutable input: the registered tool catalog (the
// output of capability/agent/route), the operator-granted tool ceiling, the
// skill versions and the profile versions. Nothing else is read.
type Deps struct {
	Catalog  []toolapi.Spec
	Ceiling  []string
	Profiles []api.Profile
	Skills   []api.Skill
}

// T is the immutable declaration set.
type T struct {
	catalog  map[string]toolapi.Spec
	ceiling  map[string]bool
	profiles map[string]api.Profile
	skills   map[string]api.Skill
}

func skillKey(id string, version int) string {
	return id + "@v" + strconv.Itoa(version)
}

func profileKey(id string, version int) string {
	return id + "@v" + strconv.Itoa(version)
}

func cloneSpec(s toolapi.Spec) toolapi.Spec {
	out := s
	if s.Surfaces != nil {
		out.Surfaces = append([]string(nil), s.Surfaces...)
	}
	if s.Scopes != nil {
		out.Scopes = append([]string(nil), s.Scopes...)
	}
	if s.InputSchema != nil {
		out.InputSchema = append(json.RawMessage(nil), s.InputSchema...)
	}
	if s.OutputSchema != nil {
		out.OutputSchema = append(json.RawMessage(nil), s.OutputSchema...)
	}
	return out
}

func cloneSkill(s api.Skill) api.Skill {
	out := s
	if s.Tools != nil {
		out.Tools = append([]string(nil), s.Tools...)
	}
	return out
}

func cloneProfile(p api.Profile) api.Profile {
	out := p
	if p.AllowedTools != nil {
		out.AllowedTools = append([]string(nil), p.AllowedTools...)
	}
	if p.SkillIDs != nil {
		out.SkillIDs = append([]string(nil), p.SkillIDs...)
	}
	return out
}

// New validates every declaration and returns the immutable set. A duplicate
// name/version, an unregistered tool, a tool outside the ceiling or a skill
// whose tool is not allowed by its profile all fail closed here.
func New(deps Deps) (*T, error) {
	t := &T{
		catalog:  make(map[string]toolapi.Spec, len(deps.Catalog)),
		ceiling:  make(map[string]bool, len(deps.Ceiling)),
		profiles: make(map[string]api.Profile, len(deps.Profiles)),
		skills:   make(map[string]api.Skill, len(deps.Skills)),
	}
	for _, raw := range deps.Catalog {
		name := string(raw.Name)
		if strings.TrimSpace(name) == "" || raw.Version < 1 {
			return nil, fmt.Errorf("%w: invalid tool spec %q", ErrInvalid, name)
		}
		if _, exists := t.catalog[name]; exists {
			return nil, fmt.Errorf("%w: duplicate tool %q", ErrInvalid, name)
		}
		t.catalog[name] = cloneSpec(raw)
	}
	for _, name := range deps.Ceiling {
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("%w: empty ceiling entry", ErrInvalid)
		}
		if _, ok := t.catalog[name]; !ok {
			return nil, fmt.Errorf("%w: ceiling tool %q", ErrUnregisteredTool, name)
		}
		if t.ceiling[name] {
			return nil, fmt.Errorf("%w: duplicate ceiling entry %q", ErrInvalid, name)
		}
		t.ceiling[name] = true
	}
	for _, raw := range deps.Skills {
		if strings.TrimSpace(raw.ID) == "" || raw.Version < 1 || strings.TrimSpace(raw.ContentHash) == "" {
			return nil, fmt.Errorf("%w: skill id/version/content_hash is required", ErrInvalid)
		}
		k := skillKey(raw.ID, raw.Version)
		if _, exists := t.skills[k]; exists {
			return nil, fmt.Errorf("%w: duplicate skill %s", ErrInvalid, k)
		}
		sk := cloneSkill(raw)
		seen := map[string]bool{}
		for _, toolName := range sk.Tools {
			if seen[toolName] {
				return nil, fmt.Errorf("%w: duplicate tool %q in skill %s", ErrInvalid, toolName, k)
			}
			seen[toolName] = true
			if _, ok := t.catalog[toolName]; !ok {
				return nil, fmt.Errorf("%w: skill %s declares %q", ErrUnregisteredTool, k, toolName)
			}
			if !t.ceiling[toolName] {
				return nil, fmt.Errorf("%w: skill %s tool %q", ErrOverCeiling, k, toolName)
			}
		}
		t.skills[k] = sk
	}
	for _, raw := range deps.Profiles {
		if strings.TrimSpace(raw.ID) == "" || raw.Version < 1 || strings.TrimSpace(raw.ModelID) == "" ||
			strings.TrimSpace(raw.PermissionMode) == "" {
			return nil, fmt.Errorf("%w: profile id/version/model/permission_mode is required", ErrInvalid)
		}
		if raw.MaxSteps < 1 || raw.MaxOutputTokens < 1 || raw.MaxCostMicrocredits < 0 {
			return nil, fmt.Errorf("%w: profile %s@v%d has invalid limits", ErrInvalid, raw.ID, raw.Version)
		}
		k := profileKey(raw.ID, raw.Version)
		if _, exists := t.profiles[k]; exists {
			return nil, fmt.Errorf("%w: duplicate profile %s", ErrInvalid, k)
		}
		p := cloneProfile(raw)
		allowed := map[string]bool{}
		for _, toolName := range p.AllowedTools {
			if allowed[toolName] {
				return nil, fmt.Errorf("%w: duplicate tool %q in profile %s", ErrInvalid, toolName, k)
			}
			allowed[toolName] = true
			if _, ok := t.catalog[toolName]; !ok {
				return nil, fmt.Errorf("%w: profile %s declares %q", ErrUnregisteredTool, k, toolName)
			}
			if !t.ceiling[toolName] {
				return nil, fmt.Errorf("%w: profile %s tool %q", ErrOverCeiling, k, toolName)
			}
		}
		seenSkill := map[string]bool{}
		for _, ref := range p.SkillIDs {
			if seenSkill[ref] {
				return nil, fmt.Errorf("%w: duplicate skill %q in profile %s", ErrInvalid, ref, k)
			}
			seenSkill[ref] = true
			sk, ok := t.skills[ref]
			if !ok {
				return nil, fmt.Errorf("%w: profile %s references unknown skill %q", ErrInvalid, k, ref)
			}
			for _, toolName := range sk.Tools {
				if !allowed[toolName] {
					return nil, fmt.Errorf("%w: profile %s skill %s tool %q is not allowed by the profile", ErrOverCeiling, k, ref, toolName)
				}
			}
		}
		t.profiles[k] = p
	}
	return t, nil
}

func catalogHash(tools []toolapi.Spec) string {
	sorted := make([]toolapi.Spec, len(tools))
	copy(sorted, tools)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	body, _ := json.Marshal(sorted)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func snapshotHash(s api.Snapshot) string {
	s.DefinitionHash = ""
	body, _ := json.Marshal(s)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Resolve freezes exactly the requested profile version: its prompt, model,
// limits, the resolved tool specs (name-sorted) and the ordered skill versions.
// It never chooses "the latest" version.
func (t *T) Resolve(req api.Request) (api.Snapshot, error) {
	if t == nil || strings.TrimSpace(req.ProfileID) == "" || req.Version < 1 {
		return api.Snapshot{}, fmt.Errorf("%w: profile id and version are required", ErrInvalid)
	}
	p, ok := t.profiles[profileKey(req.ProfileID, req.Version)]
	if !ok {
		return api.Snapshot{}, fmt.Errorf("%w: %s@v%d", ErrUnknownProfile, req.ProfileID, req.Version)
	}
	tools := make([]toolapi.Spec, 0, len(p.AllowedTools))
	for _, name := range p.AllowedTools {
		tools = append(tools, cloneSpec(t.catalog[name]))
	}
	sort.Slice(tools, func(i, j int) bool { return tools[i].Name < tools[j].Name })
	skills := make([]api.Skill, 0, len(p.SkillIDs))
	for _, ref := range p.SkillIDs {
		skills = append(skills, cloneSkill(t.skills[ref]))
	}
	snapshot := api.Snapshot{
		DefinitionID:        p.ID,
		DefinitionVersion:   p.Version,
		SystemPrompt:        p.SystemPrompt,
		ModelID:             p.ModelID,
		PermissionMode:      p.PermissionMode,
		MaxSteps:            p.MaxSteps,
		MaxCostMicrocredits: p.MaxCostMicrocredits,
		MaxOutputTokens:     p.MaxOutputTokens,
		Tools:               tools,
		Skills:              skills,
		CatalogHash:         catalogHash(tools),
	}
	snapshot.DefinitionHash = snapshotHash(snapshot)
	return snapshot, nil
}

// Verify checks a frozen snapshot against the current declarations and catalog.
// Any drift (new tool version/schema, changed profile details, removed profile
// version, skill/version mismatch or a tampered snapshot) is a stop error; it
// never falls back to another profile or the latest catalog.
func (t *T) Verify(frozen api.Snapshot) error {
	if t == nil || strings.TrimSpace(frozen.DefinitionID) == "" || frozen.DefinitionVersion < 1 {
		return fmt.Errorf("%w: snapshot identity is required", ErrInvalid)
	}
	fresh, err := t.Resolve(api.Request{ProfileID: frozen.DefinitionID, Version: frozen.DefinitionVersion})
	if err != nil {
		if errors.Is(err, ErrUnknownProfile) {
			return fmt.Errorf("%w: %v", ErrDefinitionMismatch, err)
		}
		return err
	}
	if frozen.CatalogHash == "" || frozen.DefinitionHash == "" ||
		fresh.CatalogHash != frozen.CatalogHash || fresh.DefinitionHash != frozen.DefinitionHash {
		return fmt.Errorf("%w: %s@v%d drifted from the frozen snapshot", ErrDefinitionMismatch, frozen.DefinitionID, frozen.DefinitionVersion)
	}
	if catalogHash(frozen.Tools) != frozen.CatalogHash || snapshotHash(frozen) != frozen.DefinitionHash {
		return fmt.Errorf("%w: frozen snapshot content does not match its own hashes", ErrDefinitionMismatch)
	}
	return nil
}
