package canvasruntime

import (
	"encoding/json"
	projectagent "yingce/backend/internal/project/agentadapter"
	"yingce/backend/internal/shortplay"
)

// ModelSchemaPort supplies the only schemas not owned by the canvas session.
type ModelSchemaPort interface {
	ModelListDescription() string
	ModelListSchema() json.RawMessage
}

// SessionSchemas replaces the bootstrap schema registry. Composition needs only
// model discovery; canvas, director, project and workflow contracts live here.
type SessionSchemas struct{ ModelSchemaPort }

func (SessionSchemas) DirectorToolSchema(readOnly bool) json.RawMessage {
	return DirectorToolSchema(readOnly)
}

func (SessionSchemas) DirectorContracts(schema json.RawMessage) json.RawMessage {
	raw, err := DirectorContracts(schema)
	if err != nil {
		panic(err)
	}
	return raw
}

func (SessionSchemas) ShortplayAssetSchema() json.RawMessage {
	raw, err := json.Marshal(shortplay.AssetToolSchema())
	if err != nil {
		panic(err)
	}
	return raw
}

func (SessionSchemas) CharacterCreateSchema() json.RawMessage { return projectagent.CreateSchema() }
func (SessionSchemas) BatchTablePatchSchema() json.RawMessage { return BatchTablePatchSchema() }
func (SessionSchemas) PatchSchema() json.RawMessage           { return canvasRuleJSON(cloudAgentPatchSchema()) }
func (SessionSchemas) BatchProductionTools() json.RawMessage  { return BatchProductionTools() }

var _ SchemaHost = SessionSchemas{}
