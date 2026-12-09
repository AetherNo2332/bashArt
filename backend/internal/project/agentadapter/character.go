package agentadapter

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type CharacterRepresentationInput struct {
	Role       string          `json:"role"`
	ResourceID string          `json:"resourceId"`
	Metadata   json.RawMessage `json:"metadata"`
}

type CharacterRepresentationSummary struct {
	ID             string `json:"id"`
	ResourceID     string `json:"resourceId"`
	MediaType      string `json:"mediaType"`
	Role           string `json:"role"`
	SourceNodeID   string `json:"sourceNodeId,omitempty"`
	SourceCanvasID string `json:"sourceCanvasId,omitempty"`
	ReusedFromRole string `json:"reusedFromRole,omitempty"`
}

type VoiceProfileSummary struct {
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Provider         string   `json:"provider"`
	VoiceKey         string   `json:"voiceKey"`
	Language         string   `json:"language"`
	Timbre           string   `json:"timbre"`
	SampleResourceID string   `json:"sampleResourceId,omitempty"`
	CompatibleModels []string `json:"compatibleModels"`
	Status           string   `json:"status"`
}

type CharacterVoiceSummary struct {
	Profile      VoiceProfileSummary `json:"profile"`
	Instructions string              `json:"instructions"`
}

type CharacterCardSummary struct {
	VersionID       string                           `json:"versionId"`
	Version         int                              `json:"version"`
	Definition      json.RawMessage                  `json:"definition"`
	Representations []CharacterRepresentationSummary `json:"representations"`
	Voice           *CharacterVoiceSummary           `json:"voice,omitempty"`
	VisualStatus    string                           `json:"visualStatus"`
	VoiceStatus     string                           `json:"voiceStatus"`
}

type Character struct {
	AssetID       string
	Name          string
	VersionPolicy string
	Card          CharacterCardSummary
}
type Host interface {
	CardVersion(*repository.Repository, string, string) (CharacterCardSummary, error)
	Create(*repository.Repository, string, CreateRequest) (Created, error)
	VoiceSampleSupported(string) bool
}
type CreateRequest struct {
	Name            string
	Definition      json.RawMessage
	Representations []CharacterRepresentationInput
	AudioResourceID string
	VoiceName       string
}
type Created struct {
	AssetID   string
	Character CharacterCardSummary
}

var BadAuthRequest = kernel.BadAuthRequest
var truncateRunes = kernel.TruncateRunes

func stringValue(value any) string {
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func Resolve(repo *repository.Repository, userID string, raw json.RawMessage, host Host) (*Character, error) {
	var meta map[string]any
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, err
	}
	assetID := stringValue(meta["characterAssetId"])
	if assetID == "" {
		return nil, BadAuthRequest("角色卡未关联角色资产")
	}
	asset, err := repo.UserCharacterAsset(userID, assetID)
	if err != nil {
		return nil, BadAuthRequest("角色卡不存在或不可访问")
	}
	policy := stringValue(meta["characterVersionPolicy"])
	versionID := asset.PrimaryVersionID
	if policy == "pinned" {
		versionID = stringValue(meta["characterVersionId"])
		if versionID == "" {
			return nil, BadAuthRequest("角色卡固定版本不存在")
		}
	} else if policy != "" && policy != "current" {
		return nil, BadAuthRequest("角色卡版本策略无效")
	} else {
		policy = "current"
	}
	version, err := repo.AssetVersion(versionID)
	if err != nil || version.AssetID != asset.ID {
		return nil, BadAuthRequest("角色卡版本不存在或不属于当前角色")
	}
	card, err := host.CardVersion(repo, userID, version.ID)
	if err != nil {
		return nil, err
	}
	return &Character{AssetID: asset.ID, Name: asset.Title, VersionPolicy: policy, Card: card}, nil
}

var characterFields = []string{"role", "appearance", "physique", "clothing", "personality", "props", "consistencyPrompt", "multiViewPrompt", "voiceLanguage", "voiceAge", "voiceTimbre"}

func (character *Character) definition() map[string]any {
	definition := map[string]any{}
	for _, key := range characterFields {
		if value, ok := definitionFields(character.Card.Definition)[key].(string); ok && strings.TrimSpace(value) != "" {
			definition[key] = truncateRunes(value, 4000)
		}
	}
	if aliases, ok := definitionFields(character.Card.Definition)["aliases"].([]any); ok {
		values := []string{}
		for _, item := range aliases[:min(len(aliases), 16)] {
			if value, ok := item.(string); ok {
				values = append(values, truncateRunes(value, 100))
			}
		}
		if len(values) > 0 {
			definition["aliases"] = values
		}
	}
	return definition
}

func (character *Character) read(precise bool) map[string]any {
	result := map[string]any{
		"assetId": character.AssetID, "name": character.Name,
		"versionId": character.Card.VersionID, "version": character.Card.Version,
		"versionPolicy": character.VersionPolicy, "visualStatus": character.Card.VisualStatus,
		"voiceStatus": character.Card.VoiceStatus, "hasDefinition": len(character.definition()) > 0,
	}
	selected := character.ImageRepresentation()
	if selected != nil {
		result["resolvedImage"] = representationView(*selected)
	}
	if !precise {
		return result
	}
	result["definition"] = character.definition()
	roles := []string{}
	representations := []map[string]any{}
	for _, representation := range character.Card.Representations {
		roles = append(roles, representation.Role)
		representations = append(representations, representationView(representation))
	}
	result["representationRoles"] = roles
	result["representations"] = representations
	primary, turnaround := "", ""
	for _, representation := range character.Card.Representations {
		if representation.Role == "primary" {
			primary = representation.ResourceID
		}
		if representation.Role == "turnaround_sheet" {
			turnaround = representation.ResourceID
		}
	}
	result["primaryReusesTurnaround"] = primary != "" && primary == turnaround
	if character.Card.Voice != nil {
		profile := character.Card.Voice.Profile
		result["voice"] = map[string]any{"profileId": profile.ID, "name": profile.Name, "voiceKey": profile.VoiceKey, "language": profile.Language, "timbre": profile.Timbre, "sampleResourceId": profile.SampleResourceID, "instructions": truncateRunes(character.Card.Voice.Instructions, 1000)}
	}
	return result
}

func (character *Character) Prompt() string {
	parts := []string{}
	for _, key := range []string{"role", "appearance", "physique", "clothing", "personality", "props", "consistencyPrompt"} {
		if value, ok := definitionFields(character.Card.Definition)[key].(string); ok && strings.TrimSpace(value) != "" {
			parts = append(parts, strings.TrimSpace(value))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return fmt.Sprintf("【角色卡：%s（第%d版）】\n%s", character.Name, character.Card.Version, strings.Join(parts, "\n"))
}

func (character *Character) ImageRepresentation() *CharacterRepresentationSummary {
	for _, role := range []string{"turnaround_sheet", "primary", "front"} {
		for _, representation := range character.Card.Representations {
			if representation.Role == role && strings.HasPrefix(representation.MediaType, "image") && representation.ResourceID != "" {
				return &representation
			}
		}
	}
	return nil
}

func representationView(representation CharacterRepresentationSummary) map[string]any {
	view := map[string]any{"id": representation.ID, "role": representation.Role, "mediaType": representation.MediaType, "resourceId": representation.ResourceID, "sourceStatus": "unrecorded", "sourceNodeId": nil}
	if representation.SourceNodeID != "" {
		view["sourceNodeId"], view["sourceCanvasId"], view["sourceStatus"] = representation.SourceNodeID, representation.SourceCanvasID, "recorded"
	}
	if representation.ReusedFromRole != "" {
		view["reusedFromRole"] = representation.ReusedFromRole
	}
	return view
}

func imageReference(repo *repository.Repository, userID, nodeID string, character *Character) (map[string]any, error) {
	if representation := character.ImageRepresentation(); representation != nil {
		resource, err := repo.ResourceForUser(userID, representation.ResourceID)
		if err != nil || resource.Status != model.ResourceStatusReady || !strings.HasPrefix(strings.ToLower(resource.MimeType), "image/") {
			return nil, BadAuthRequest("角色卡三视图资源不存在、未就绪或不可访问")
		}
		return map[string]any{
			"id": nodeID, "name": character.Name, "storageKey": "resource:" + resource.ID,
			"canvasReferenceKind": "character",
			"type":                resource.MimeType, "mimeType": resource.MimeType, "bytes": resource.Size,
			"width": resource.Width, "height": resource.Height, "inputKind": "image",
		}, nil
	}
	return nil, BadAuthRequest("角色卡尚未绑定可用的三视图图片")
}

func audioReference(repo *repository.Repository, userID, nodeID string, character *Character) (map[string]any, error) {
	if character.Card.Voice == nil || strings.TrimSpace(character.Card.Voice.Profile.VoiceKey) == "" {
		return nil, BadAuthRequest("角色卡尚未绑定可用的声音档案")
	}
	return map[string]any{
		"id": nodeID, "name": character.Name, "voiceProfileId": character.Card.Voice.Profile.ID,
		"voiceKey": character.Card.Voice.Profile.VoiceKey, "language": character.Card.Voice.Profile.Language,
		"timbre": character.Card.Voice.Profile.Timbre, "instructions": character.Card.Voice.Instructions,
	}, nil
}

type DefinitionArgs struct {
	Role              string   `json:"role,omitempty"`
	Aliases           []string `json:"aliases,omitempty"`
	Appearance        string   `json:"appearance,omitempty"`
	Physique          string   `json:"physique,omitempty"`
	Clothing          string   `json:"clothing,omitempty"`
	Personality       string   `json:"personality,omitempty"`
	Props             string   `json:"props,omitempty"`
	ConsistencyPrompt string   `json:"consistencyPrompt,omitempty"`
	MultiViewPrompt   string   `json:"multiViewPrompt,omitempty"`
	VoiceLanguage     string   `json:"voiceLanguage,omitempty"`
	VoiceAge          string   `json:"voiceAge,omitempty"`
	VoiceTimbre       string   `json:"voiceTimbre,omitempty"`
}

func Text(value string, limit int) (string, error) {
	value = strings.TrimSpace(value)
	if utf8.RuneCountInString(value) > limit {
		return "", BadAuthRequest(fmt.Sprintf("角色设定单项不能超过 %d 字", limit))
	}
	return value, nil
}

func (d DefinitionArgs) normalized() (map[string]any, error) {
	result := map[string]any{}
	for key, value := range map[string]string{
		"role": d.Role, "appearance": d.Appearance, "physique": d.Physique, "clothing": d.Clothing,
		"personality": d.Personality, "props": d.Props, "consistencyPrompt": d.ConsistencyPrompt,
		"multiViewPrompt": d.MultiViewPrompt, "voiceLanguage": d.VoiceLanguage, "voiceAge": d.VoiceAge, "voiceTimbre": d.VoiceTimbre,
	} {
		text, err := Text(value, 4000)
		if err != nil {
			return nil, err
		}
		if text != "" {
			result[key] = text
		}
	}
	if len(d.Aliases) > 16 {
		return nil, BadAuthRequest("角色别名最多 16 个")
	}
	aliases := []string{}
	for _, alias := range d.Aliases {
		text, err := Text(alias, 100)
		if err != nil {
			return nil, err
		}
		if text != "" {
			aliases = append(aliases, text)
		}
	}
	result["aliases"] = aliases
	return result, nil
}

func createSchema() map[string]any {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	// definition 的每个键都显式声明：本包 schema 契约要求 object 必须列出 properties，
	// 且解码时 DisallowUnknownFields 也会拒绝未声明的键。
	definitionProperties := map[string]any{}
	for key, description := range map[string]string{
		"role": "剧中身份与阵营", "appearance": "年龄感、脸型、发型等外观锚点", "physique": "身高体型",
		"clothing": "基础服装与配饰", "personality": "性格与神态", "props": "固定随身物",
		"consistencyPrompt": "不可漂移的一致性锚点短句", "multiViewPrompt": "生成三视图所用提示词",
		"voiceLanguage": "音色语言", "voiceAge": "音色年龄感", "voiceTimbre": "音色音质",
	} {
		definitionProperties[key] = str(description)
	}
	definitionProperties["aliases"] = map[string]any{"type": "array", "maxItems": 16, "items": str("别称或称号")}
	return map[string]any{
		"nodeId": str("可选新节点 ID，省略由系统分配"), "name": str("角色名"), "imageNodeId": str("单图模式：同一图片用于三视图和主图；与两个分视角字段互斥"),
		"primaryImageNodeId":    str("定妆主图节点ID；可与 turnaroundImageNodeId 分别指定，缺一个时明确复用"),
		"turnaroundImageNodeId": str("三视图节点ID；与主图分别保存来源"), "audioNodeId": str("可选，就绪的声音音频节点ID"),
		"definition": map[string]any{"type": "object", "description": "可选角色设定；只填有依据的字段，未知项留空", "properties": definitionProperties, "additionalProperties": false},
		"x":          map[string]any{"type": "number"}, "y": map[string]any{"type": "number"},
	}
}

func referencePrompt(name string, definition map[string]any) string {
	parts := []string{"【角色卡：" + name + "】"}
	for _, key := range []string{"role", "appearance", "physique", "clothing", "personality", "props", "consistencyPrompt"} {
		if value := strings.TrimSpace(stringValue(definition[key])); value != "" {
			parts = append(parts, value)
		}
	}
	return strings.Join(parts, "\n")
}

func rawValue(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}
func definitionFields(raw json.RawMessage) map[string]any {
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		panic(err)
	}
	return fields
}
func (character *Character) Definition() json.RawMessage { return rawValue(character.definition()) }
func (character *Character) Read(precise bool) json.RawMessage {
	return rawValue(character.read(precise))
}
func RepresentationView(representation CharacterRepresentationSummary) json.RawMessage {
	return rawValue(representationView(representation))
}
func ImageReference(repo *repository.Repository, userID, nodeID string, character *Character) (json.RawMessage, error) {
	value, err := imageReference(repo, userID, nodeID, character)
	if err != nil {
		return nil, err
	}
	return rawValue(value), nil
}
func AudioReference(repo *repository.Repository, userID, nodeID string, character *Character) (json.RawMessage, error) {
	value, err := audioReference(repo, userID, nodeID, character)
	if err != nil {
		return nil, err
	}
	return rawValue(value), nil
}
func (d DefinitionArgs) Normalized() (json.RawMessage, error) {
	value, err := d.normalized()
	if err != nil {
		return nil, err
	}
	return rawValue(value), nil
}
func CreateSchema() json.RawMessage { return rawValue(createSchema()) }
func ReferencePrompt(name string, raw json.RawMessage) string {
	return referencePrompt(name, definitionFields(raw))
}
