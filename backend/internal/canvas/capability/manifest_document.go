package capability

import "encoding/json"

// ManifestDocumentContract is the first-paint projection of Manifest.
//
// 前端首屏（登录态 user-data-sync 计算 SERVER_OPTIONAL_OPERATION_FIELDS）只需要顶层的
// documentFields / taskContract，不需要 21 个节点类型的字段表（约 537KB）。两者与 types
// 同源：都由同一个 BuildManifest 值投影，不重新构建 registry，所以这里不存在第二份声明，
// 只是同一真相源的第二份导出投影。
type ManifestDocumentContract struct {
	SchemaVersion  string                   `json:"schemaVersion"`
	Hash           string                   `json:"hash"`
	DocumentFields map[string]ManifestField `json:"documentFields"`
	TaskContract   ManifestTaskContract     `json:"taskContract"`
}

// DocumentContractOf projects the first-paint subset out of an already built
// Manifest. 调用方必须传入同一个 Manifest 值，避免 documentFields/taskContract
// 与全量导出各自独立构建后漂移。
func DocumentContractOf(manifest Manifest) ManifestDocumentContract {
	return ManifestDocumentContract{
		SchemaVersion:  manifest.SchemaVersion,
		Hash:           manifest.Hash,
		DocumentFields: manifest.DocumentFields,
		TaskContract:   manifest.TaskContract,
	}
}

// MarshalDocumentContract serializes the subset with the same struct order and
// sorted map keys as MarshalManifest.
func MarshalDocumentContract(manifest Manifest) ([]byte, error) {
	return json.Marshal(DocumentContractOf(manifest))
}
