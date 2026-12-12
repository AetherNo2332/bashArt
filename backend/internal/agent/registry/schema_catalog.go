package registry

import (
	"encoding/json"
	"strings"
	agentruntime "yingce/backend/internal/agent/runtime"
)

// CatalogCompiler supplies business schemas without exposing executors or host state.
type CatalogCompiler func(agentruntime.CloudAgentRequest) ([]json.RawMessage, error)

type SchemaArtifact struct {
	SchemaVersion string            `json:"schemaVersion"`
	Tools         []json.RawMessage `json:"tools"`
}

// Catalog is an immutable, fully compiled schema snapshot. Its compiler is not
// retained; readers cannot observe installation half way through compilation.
type Catalog struct {
	artifact  json.RawMessage
	count     int
	supported []string
}

func NewCatalog(compile CatalogCompiler, native json.RawMessage) (*Catalog, error) {
	artifact, err := CompileSchemaArtifact(compile, native)
	if err != nil {
		return nil, err
	}
	supported, err := compileSupportedToolNames(compile, native)
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(artifact)
	if err != nil {
		return nil, err
	}
	return &Catalog{artifact: raw, count: len(artifact.Tools), supported: supported}, nil
}

func (c *Catalog) Artifact() (json.RawMessage, error) {
	if c == nil || len(c.artifact) == 0 {
		return nil, ErrUnavailable
	}
	return append(json.RawMessage(nil), c.artifact...), nil
}

func (c *Catalog) Count() int {
	if c == nil || len(c.artifact) == 0 {
		panic(ErrUnavailable)
	}
	return c.count
}

func (c *Catalog) SupportedToolNames() []string {
	if c == nil || len(c.artifact) == 0 {
		panic(ErrUnavailable)
	}
	return append([]string(nil), c.supported...)
}

func CompileSchemaArtifact(compile CatalogCompiler, native json.RawMessage) (SchemaArtifact, error) {
	result := SchemaArtifact{SchemaVersion: ToolSchemaVersion, Tools: []json.RawMessage{}}
	if compile == nil || !json.Valid(native) {
		return result, ErrUnavailable
	}
	seen := map[string]bool{}
	for _, request := range ArtifactRequests() {
		schemas, err := compile(request)
		if err != nil {
			return SchemaArtifact{}, err
		}
		for _, raw := range schemas {
			name, err := catalogSchemaName(raw)
			if err != nil {
				return SchemaArtifact{}, err
			}
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			result.Tools = append(result.Tools, append(json.RawMessage(nil), raw...))
		}
	}
	result.Tools = append(result.Tools, append(json.RawMessage(nil), native...))
	return result, nil
}

func catalogSchemaName(raw json.RawMessage) (string, error) {
	var schema struct {
		Name     string `json:"name"`
		Function *struct {
			Name string `json:"name"`
		} `json:"function"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return "", err
	}
	if schema.Function != nil {
		return strings.TrimSpace(schema.Function.Name), nil
	}
	return strings.TrimSpace(schema.Name), nil
}

func compileSupportedToolNames(compile CatalogCompiler, native json.RawMessage) ([]string, error) {
	if compile == nil || !json.Valid(native) {
		return nil, ErrUnavailable
	}
	names := []string{}
	seen := map[string]bool{}
	for _, request := range ArtifactRequests() {
		request.Budget.MaxGenerationTasks = 1
		schemas, err := compile(request)
		if err != nil {
			return nil, err
		}
		for _, schema := range append(append([]json.RawMessage(nil), schemas...), native) {
			name, err := catalogSchemaName(schema)
			if err != nil {
				return nil, err
			}
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
	}
	return names, nil
}
