package drama

import (
	"encoding/json"
	"errors"
	"strings"

	"yingce/backend/internal/channeladmin"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/logicalmodel"
	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
)

// ModelStatePort is the logical-model owner's lossless state wire. The codec
// stays in logicalmodel; this port only moves raw state between owners.
type ModelStatePort interface {
	ModelCatalogStateRaw(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	PublicLogicalModelsStateRaw(*logicalmodel.Access, json.RawMessage) (json.RawMessage, error)
	ResolveTaskLogicalModelStateRaw(*logicalmodel.Access, string, json.RawMessage, *logicalmodel.PinnedRoute) (json.RawMessage, error)
	RouteCatalogStateRaw() (json.RawMessage, error)
	QuoteLogicalModelRaw(string, string, json.RawMessage) (json.RawMessage, error)
	QuoteChannelModelRaw(string, json.RawMessage) (json.RawMessage, error)
	NormalizedChannelModelCapabilityRaw(json.RawMessage) (json.RawMessage, error)
}

// ModelSkillFile is the text content of one skill package file. Binary files
// and empty text are rejected by WritingSkill, so only these fields cross the
// skill-owner boundary.
type ModelSkillFile struct {
	Content string
	Binary  bool
}

// ModelAdapterOptions binds the drama model port to the model owner, the
// channel catalog and the skill owner without exposing either service.
type ModelAdapterOptions struct {
	UserAccess     func(string) (*logicalmodel.Access, error)
	State          ModelStatePort
	ChannelModel   func(string, string) (*model.ChannelModel, error)
	SkillFile      func(string, string, string) (ModelSkillFile, error)
	FrontendModels func() (bool, error)
}

// ModelAdapter implements ModelPort over the narrow options above.
type ModelAdapter struct{ options ModelAdapterOptions }

func NewModelAdapter(options ModelAdapterOptions) *ModelAdapter {
	return &ModelAdapter{options: options}
}

var _ ModelPort = (*ModelAdapter)(nil)

func (m *ModelAdapter) UserAccess(userID string) (*logicalmodel.Access, error) {
	return m.options.UserAccess(userID)
}

func (m *ModelAdapter) ModelCatalogStateRaw(a *logicalmodel.Access, raw json.RawMessage) (json.RawMessage, error) {
	return m.options.State.ModelCatalogStateRaw(a, raw)
}

func (m *ModelAdapter) PublicLogicalModelsStateRaw(a *logicalmodel.Access, raw json.RawMessage) (json.RawMessage, error) {
	return m.options.State.PublicLogicalModelsStateRaw(a, raw)
}

func (m *ModelAdapter) ResolveTaskLogicalModelStateRaw(a *logicalmodel.Access, id string, raw json.RawMessage, pinned *logicalmodel.PinnedRoute) (json.RawMessage, error) {
	return m.options.State.ResolveTaskLogicalModelStateRaw(a, id, raw, pinned)
}

func (m *ModelAdapter) RouteCatalogStateRaw() (json.RawMessage, error) {
	return m.options.State.RouteCatalogStateRaw()
}

func (m *ModelAdapter) QuoteLogicalModelRaw(userID, id string, raw json.RawMessage) (json.RawMessage, error) {
	return m.options.State.QuoteLogicalModelRaw(userID, id, raw)
}

func (m *ModelAdapter) QuoteChannelModelRaw(userID string, raw json.RawMessage) (json.RawMessage, error) {
	return m.options.State.QuoteChannelModelRaw(userID, raw)
}

func (m *ModelAdapter) FrontendModelsEnabled() (bool, error) {
	return m.options.FrontendModels()
}

func (m *ModelAdapter) CapabilityRaw(choice ModelChoice) (json.RawMessage, error) {
	row, err := m.capabilityModel(choice)
	if err != nil {
		return nil, err
	}
	state, err := channeladmin.EncodeCatalogModel(*row)
	if err != nil {
		return nil, err
	}
	// runtimeState uses the model owner's full-state wire, including price and
	// capability fields intentionally excluded from public JSON.
	raw, err := json.Marshal(struct {
		RuntimeState json.RawMessage `json:"runtimeState"`
	}{state})
	if err != nil {
		return nil, err
	}
	return m.options.State.NormalizedChannelModelCapabilityRaw(raw)
}

func (m *ModelAdapter) capabilityModel(choice ModelChoice) (*model.ChannelModel, error) {
	if choice.LogicalModelID == "" {
		if choice.ChannelID == "" || choice.ModelKey == "" {
			return nil, errors.New("请选择视频模型")
		}
		return m.options.ChannelModel(choice.ChannelID, choice.ModelKey)
	}
	intent := logicalmodel.Intent{Capability: "video"}
	raw, err := json.Marshal(intent)
	if err != nil {
		return nil, err
	}
	raw, err = m.options.State.ResolveTaskLogicalModelStateRaw(nil, choice.LogicalModelID, raw, nil)
	if err != nil {
		intent.Inputs = map[string]int{"image": 1}
		raw, err = json.Marshal(intent)
		if err != nil {
			return nil, err
		}
		raw, err = m.options.State.ResolveTaskLogicalModelStateRaw(nil, choice.LogicalModelID, raw, nil)
	}
	if err != nil {
		return nil, err
	}
	selected, err := logicalmodel.DecodeRoutedState(raw)
	if err != nil {
		return nil, err
	}
	if selected == nil {
		return nil, errors.New("视频模型路由不存在")
	}
	return &selected.ChannelModel, nil
}

func (m *ModelAdapter) WritingSkill(userID string, ref *SkillRef, label string) (*production.WritingSkill, error) {
	if ref == nil {
		return nil, nil
	}
	file, err := m.options.SkillFile(userID, ref.SkillID, ref.Path)
	if err != nil {
		return nil, kernel.BadAuthRequest(label + "技能「" + kernel.FirstNonEmpty(ref.SkillName, ref.SkillID) + "」不可用：" + err.Error())
	}
	if file.Binary || strings.TrimSpace(file.Content) == "" {
		return nil, kernel.BadAuthRequest(label + "技能文件 " + ref.Path + " 不是文本或为空")
	}
	return &production.WritingSkill{Name: kernel.FirstNonEmpty(ref.SkillName, ref.SkillID), Path: ref.Path, Content: file.Content}, nil
}
