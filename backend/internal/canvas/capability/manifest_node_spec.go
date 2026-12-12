package capability

import "encoding/json"

// ManifestNodeSpec is the per-node slice the first-paint module graph needs:
// display label, default box size, the input kind and the connection policy.
// It intentionally drops fields, patchFields and summary/detail lists — those
// are the 540KB part that only canvas editing surfaces read.
//
// Connection 进入小表的原因：参考字段三张表（REFERENCE_SOURCE_POLICIES /
// REFERENCE_INPUT_KINDS_BY_TYPE / REFERENCE_TARGET_POLICIES）只读 inputKind 与
// connection，却被首屏的 canvas-reference-fields.ts 消费。只要它们仍从全量
// golden 读，首屏就切不掉字段表；投影到小表后这些访问器可以改读这里。
type ManifestNodeSpec struct {
	Label       string             `json:"label"`
	DefaultSize ManifestSize       `json:"defaultSize"`
	InputKind   string             `json:"inputKind"`
	Connection  ManifestConnection `json:"connection"`
}

// ManifestNodeSpecTable is the third projection of Manifest.
//
// web/src/constant/canvas.ts 只消费 label / defaultSize 来构造 NODE_DEFAULT_SIZE，
// 却曾经为了这两个字段静态拉入 21 个类型的完整字段表（约 540KB）。这里把同一次
// BuildManifest 的结果投影成键 -> 规格的小表，让常量层不必依赖全量 golden。
// Nodes 以 type 为键：registry 的 type 在 List() 中唯一（variant 条目有自己的 type，
// 如 character），因此不会互相覆盖。
type ManifestNodeSpecTable struct {
	SchemaVersion string                      `json:"schemaVersion"`
	Hash          string                      `json:"hash"`
	Nodes         map[string]ManifestNodeSpec `json:"nodes"`
}

// NodeSpecTableOf projects the label/size/inputKind subset out of an already
// built Manifest. 调用方必须传入同一个 Manifest 值，避免小表与全量 golden 各自
// 构建后漂移；这里不重新构建 registry。
func NodeSpecTableOf(manifest Manifest) ManifestNodeSpecTable {
	nodes := make(map[string]ManifestNodeSpec, len(manifest.Types))
	for _, entry := range manifest.Types {
		nodes[entry.Type] = ManifestNodeSpec{
			Label:       entry.Label,
			DefaultSize: entry.DefaultSize,
			InputKind:   entry.InputKind,
			Connection:  entry.Connection,
		}
	}
	return ManifestNodeSpecTable{
		SchemaVersion: manifest.SchemaVersion,
		Hash:          manifest.Hash,
		Nodes:         nodes,
	}
}

// MarshalNodeSpecTable serializes the subset with sorted map keys, matching
// the other two exporters.
func MarshalNodeSpecTable(manifest Manifest) ([]byte, error) {
	return json.Marshal(NodeSpecTableOf(manifest))
}
