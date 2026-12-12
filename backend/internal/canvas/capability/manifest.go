// Package capability owns the server-side canvas node contract.
//
// The manifest below is the serializable export surface for front-end
// consumers. It deliberately excludes closure factories (Descriptor.CreateMetadata
// and Field.Seed/Read/Store/Normalize), runtime state, auth and ChangeSet
// semantics; those stay server-side and must not become a second source of truth.
//
//go:generate go run ./cmd/export-canvas-capability-schema -output ../web/src/lib/canvas/canvas-capability.generated.json
package capability

import "encoding/json"

// ManifestSchemaVersion identifies the exported contract shape. It tracks the
// registry set version so consumers can compare it with the hash below.
const ManifestSchemaVersion = SetVersion

// Manifest is the top-level document. Struct fields define the stable key
// order; all maps are emitted with sorted keys by encoding/json.
type Manifest struct {
	SchemaVersion  string                   `json:"schemaVersion"`
	Hash           string                   `json:"hash"`
	AgentTypes     []string                 `json:"agentTypes"`
	DocumentFields map[string]ManifestField `json:"documentFields"`
	TaskContract   ManifestTaskContract     `json:"taskContract"`
	Types          []ManifestType           `json:"types"`
}

// ManifestTaskContract is the data-only projection of TaskContract plus the
// Field declarations that select its merge policies.
type ManifestTaskContract struct {
	MetadataPrefix       string      `json:"metadataPrefix"`
	FencePath            string      `json:"fencePath"`
	TimestampPath        string      `json:"timestampPath"`
	Prefix               string      `json:"prefix"`
	ResultKeys           []string    `json:"resultKeys"`
	ProgressPath         string      `json:"progressPath"`
	TimestampMergePolicy MergePolicy `json:"timestampMergePolicy"`
	ResultMergePolicy    MergePolicy `json:"resultMergePolicy"`
	FenceFieldPath       string      `json:"fenceFieldPath"`
}

// ManifestType is one descriptor's serializable face. VisualOnly is exported
// for the full editor-facing table, while agentTypes carries only the agent
// subset. Variant is the workflowKind used by the front-end nodeKey mapping
// ("character" for text + workflowKind=character); BaseType names the
// underlying node type. Variants are discoverable but never createable via
// add_node, so they stay separate entries instead of being flattened into
// Registry.Types().
type ManifestType struct {
	Type           string                    `json:"type"`
	Version        string                    `json:"version"`
	Label          string                    `json:"label"`
	VisualOnly     bool                      `json:"visualOnly"`
	Variant        string                    `json:"variant"`
	BaseType       string                    `json:"baseType,omitempty"`
	InputKind      string                    `json:"inputKind"`
	GenerationMode string                    `json:"generationMode"`
	Connection     ManifestConnection        `json:"connection"`
	DefaultSize    ManifestSize              `json:"defaultSize"`
	SummaryFields  []string                  `json:"summaryFields"`
	DetailFields   []string                  `json:"detailFields"`
	PatchFields    map[string]map[string]any `json:"patchFields"`
	Fields         map[string]ManifestField  `json:"fields"`
	Createable     bool                      `json:"createable"`
}

// ManifestConnection is the data-only projection of ConnectionPolicy.
type ManifestConnection struct {
	CanGraphSource     bool     `json:"canGraphSource"`
	CanGraphTarget     bool     `json:"canGraphTarget"`
	CanSource          bool     `json:"canSource"`
	CanTarget          bool     `json:"canTarget"`
	CanReference       bool     `json:"canReference"`
	AcceptedInputKinds []string `json:"acceptedInputKinds"`
	RejectedInputKinds []string `json:"rejectedInputKinds"`
	MaxInputCount      int      `json:"maxInputCount"`
}

type ManifestSize struct {
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// ManifestField is the data plane of Field. Seed/Read/Store/Normalize are
// intentionally absent: they are executable closures, not contract data.
type ManifestField struct {
	Path          string                   `json:"path"`
	Kind          string                   `json:"kind"`
	Label         string                   `json:"label"`
	Description   string                   `json:"description,omitempty"`
	Order         int                      `json:"order"`
	AddressName   string                   `json:"addressName,omitempty"`
	MaxRunes      int                      `json:"maxRunes,omitempty"`
	Bounds        *ManifestNumberBounds    `json:"bounds,omitempty"`
	MaxItems      int                      `json:"maxItems,omitempty"`
	Enum          []string                 `json:"enum,omitempty"`
	Element       map[string]ManifestField `json:"element,omitempty"`
	MergePolicy   MergePolicy              `json:"mergePolicy,omitempty"`
	Optional      bool                     `json:"optional,omitempty"`
	FencePath     string                   `json:"fencePath,omitempty"`
	TimestampPath string                   `json:"timestampPath,omitempty"`
	Writable      bool                     `json:"writable"`
	Editable      bool                     `json:"editable"`
	Duplicable    bool                     `json:"duplicable"`
	Projected     bool                     `json:"projected"`
	Summary       bool                     `json:"summary"`
	Searchable    bool                     `json:"searchable"`
	Secret        bool                     `json:"secret"`
	Reference     bool                     `json:"reference"`
	Wrap          bool                     `json:"wrap"`
	Default       any                      `json:"default,omitempty"`
}

type ManifestNumberBounds struct {
	Min          float64 `json:"min"`
	Max          float64 `json:"max"`
	ExclusiveMin bool    `json:"exclusiveMin"`
}

// BuildManifest builds the export DTO from the builtin registry snapshot.
//
// Hash 口径：直接复用 Registry.Hash()，覆盖 registry.go 的 hashRegistry：
// registryHashItems 列明的 descriptor 字段（Type/Version/Label/Purpose/
// GoodFor/NotIdealFor/Tradeoffs/Actions/尺寸/InputKind/GenerationMode/
// Connection/CanUpdate/SummaryFields/DetailFields/ProjectionKind/
// ProjectionField/PatchFields/DeclaredFields/Variant），加上顶层
// DocumentFields、TaskContract 与声明的 MergePolicy/Optional/fence/timestamp。
// 不含 VisualOnly、AddressField、CreateMetadata 或任何运行时状态；
// 不要把它当成全量字段哈希。
func BuildManifest(registry *Registry) Manifest {
	items := registry.List()
	manifest := Manifest{
		SchemaVersion:  ManifestSchemaVersion,
		Hash:           registry.Hash(),
		AgentTypes:     manifestAgentTypes(registry),
		DocumentFields: manifestFieldsOf(DocumentFields()),
		TaskContract:   manifestTaskContractOf(),
		Types:          make([]ManifestType, 0, len(items)),
	}
	for _, item := range items {
		manifest.Types = append(manifest.Types, manifestTypeOf(item))
	}
	return manifest
}

// MarshalManifest serializes with stable struct order and sorted map keys.
// The caller owns indentation and the trailing newline (see the exporter cmd).
func MarshalManifest(manifest Manifest) ([]byte, error) {
	return json.Marshal(manifest)
}

// manifestAgentTypes derives the agent subset from AgentList (which already
// drops VisualOnly types). Variants are referenceable but cannot be created
// through add_node, so they are excluded here as well.
func manifestAgentTypes(registry *Registry) []string {
	items := registry.AgentList()
	out := make([]string, 0, len(items))
	for _, item := range items {
		if item.Variant == nil {
			out = append(out, item.Type)
		}
	}
	return out
}

func manifestTypeOf(descriptor Descriptor) ManifestType {
	variant, baseType := "", ""
	if descriptor.Variant != nil {
		variant = descriptor.Variant.WorkflowKind
		baseType = descriptor.Variant.BaseType
	}
	return ManifestType{
		Type:           descriptor.Type,
		Version:        descriptor.Version,
		Label:          descriptor.Label,
		VisualOnly:     descriptor.VisualOnly,
		Variant:        variant,
		BaseType:       baseType,
		InputKind:      descriptor.InputKind,
		GenerationMode: descriptor.GenerationMode,
		Connection:     manifestConnectionOf(descriptor.Connection),
		DefaultSize:    ManifestSize{Width: descriptor.DefaultWidth, Height: descriptor.DefaultHeight},
		SummaryFields:  manifestStrings(descriptor.SummaryFields),
		DetailFields:   manifestStrings(descriptor.DetailFields),
		PatchFields:    manifestPatchFieldsOf(descriptor.PatchFields),
		Fields:         manifestFieldsOf(descriptor.Fields),
		Createable:     !descriptor.VisualOnly && descriptor.Variant == nil,
	}
}

func manifestConnectionOf(policy ConnectionPolicy) ManifestConnection {
	return ManifestConnection{
		CanGraphSource:     policy.CanGraphSource,
		CanGraphTarget:     policy.CanGraphTarget,
		CanSource:          policy.CanSource,
		CanTarget:          policy.CanTarget,
		CanReference:       policy.CanReference,
		AcceptedInputKinds: manifestStrings(policy.AcceptedInputKinds),
		RejectedInputKinds: manifestStrings(policy.RejectedInputKinds),
		MaxInputCount:      policy.MaxInputCount,
	}
}

func manifestTaskContractOf() ManifestTaskContract {
	contract := TaskRules()
	timestamp := TaskTimestampField()
	result := TaskResultField()
	return ManifestTaskContract{
		MetadataPrefix:       contract.MetadataPrefix,
		FencePath:            contract.FencePath,
		TimestampPath:        contract.TimestampPath,
		Prefix:               contract.Prefix,
		ResultKeys:           append([]string(nil), contract.ResultKeys...),
		ProgressPath:         contract.ProgressPath,
		TimestampMergePolicy: timestamp.MergePolicy,
		ResultMergePolicy:    result.MergePolicy,
		FenceFieldPath:       timestamp.FencePath,
	}
}

func manifestStrings(values []string) []string {
	out := make([]string, 0, len(values))
	out = append(out, values...)
	return out
}

func manifestPatchFieldsOf(fields map[string]PatchField) map[string]map[string]any {
	out := make(map[string]map[string]any, len(fields))
	for key, field := range fields {
		// 暴露面只认扁平业务 key；generationSettings 是门面背后的代码侧域路径，
		// 不再通过 manifest.patchFields 教前端/agent 写两层对象。
		if key == "generationSettings" {
			continue
		}
		out[key] = field.JSONSchema()
	}
	return out
}

func manifestFieldsOf(fields Fields) map[string]ManifestField {
	out := make(map[string]ManifestField, len(fields))
	for key, field := range fields {
		out[key] = manifestFieldOf(field)
	}
	return out
}

func manifestFieldOf(field Field) ManifestField {
	out := ManifestField{
		Path:          field.Path,
		Kind:          field.Kind,
		Label:         field.Label,
		Description:   field.Description,
		Order:         field.Order,
		AddressName:   field.AddressName,
		MaxRunes:      field.MaxRunes,
		MaxItems:      field.MaxItems,
		Enum:          manifestStrings(field.Enum),
		MergePolicy:   field.MergePolicy,
		Optional:      field.Optional,
		FencePath:     field.FencePath,
		TimestampPath: field.TimestampPath,
		Writable:      field.Writable,
		Editable:      field.Editable,
		Duplicable:    field.Duplicable,
		Projected:     field.Projected,
		Summary:       field.Summary,
		Searchable:    field.Searchable,
		Secret:        field.Secret,
		Reference:     field.Reference,
		Wrap:          field.Wrap,
		Default:       field.Default,
	}
	if field.Bounds != nil {
		bounds := *field.Bounds
		out.Bounds = &ManifestNumberBounds{Min: bounds.Min, Max: bounds.Max, ExclusiveMin: bounds.ExclusiveMin}
	}
	if len(field.Element) > 0 {
		out.Element = manifestFieldsOf(field.Element)
	}
	return out
}
