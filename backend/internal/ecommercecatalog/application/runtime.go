package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/ecommercecatalog"
	"yingce/backend/internal/ecommerceknowledge"
	"yingce/backend/internal/ecommerceskills"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/model"
)

var ErrUnavailable = kernel.NewAppError(503, "电商目录服务未配置")
var ErrNotFound = errors.New("ecommerce catalog record not found")
var ErrRoundConflict = errors.New("ecommerce catalog round conflict")
var ErrProjectSelectionChanged = errors.New("ecommerce project selection changed")

type Dependencies struct {
	Store       Store
	Tx          TxRunner
	BootstrapTx ecommerceknowledge.BootstrapTxRunner
	Knowledge   *ecommerceknowledge.Service
	Host        Host
	DataDir     string
}

type Runtime struct {
	repo          Store
	tx            TxRunner
	bootstrapTx   ecommerceknowledge.BootstrapTxRunner
	knowledge     *ecommerceknowledge.Service
	downloads     *ecommercecatalog.AssetDownloads
	host          Host
	dataDir       string
	workerMu      sync.Mutex
	workerStarted bool
}

func portNil(value any) bool {
	if value == nil {
		return true
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return v.IsNil()
	default:
		return false
	}
}

func New(deps Dependencies) (*Runtime, error) {
	runtime := &Runtime{repo: deps.Store, tx: deps.Tx, bootstrapTx: deps.BootstrapTx, knowledge: deps.Knowledge, host: deps.Host, dataDir: deps.DataDir}
	if err := runtime.Ready(); err != nil {
		return nil, err
	}
	runtime.downloads = ecommercecatalog.NewAssetDownloads(deps.Store, deps.Host.OpenResource)
	return runtime, nil
}

func (s *Runtime) Ready() error {
	if s == nil || portNil(s.repo) || s.tx == nil || s.bootstrapTx == nil || s.knowledge == nil {
		return ErrUnavailable
	}
	h := s.host
	if h.RequireFeature == nil || h.RequireAdmin == nil || h.NewID == nil || h.OpenResource == nil || portNil(h.Skills) || h.RetrieveKnowledge == nil || h.NewAudit == nil || h.RunLoop == nil {
		return ErrUnavailable
	}
	return nil
}
func (s *Runtime) requireFeature() error {
	if err := s.Ready(); err != nil {
		return err
	}
	return s.host.RequireFeature()
}
func (s *Runtime) requireAdmin(actor *model.User) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if err := s.host.RequireAdmin(actor); err != nil {
		return err
	}
	if actor == nil {
		return kernel.Unauthorized("请先登录")
	}
	return nil
}
func conflict(message string) error {
	return &kernel.AppError{Status: 409, Code: 409, Message: message}
}
func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}

func (s *Runtime) retrieveEcommerceKnowledge(req ecommerceagent.DirectionsRequest) (*KnowledgeRetrieval, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	result, err := s.host.RetrieveKnowledge(raw)
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, fmt.Errorf("电商知识检索返回空结果: %w", ErrUnavailable)
	}
	return result, nil
}

func (s *Runtime) ManagedSkillPolicy() ([]ecommerceagent.CreativeSkillPolicy, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	policy, err := s.ecommerceManagedSkillPolicy()
	if err != nil {
		return nil, err
	}
	rows := make([]ecommerceagent.CreativeSkillPolicy, 0, len(policy))
	for id, enabled := range policy {
		rows = append(rows, ecommerceagent.CreativeSkillPolicy{ID: id, Enabled: enabled})
	}
	return rows, nil
}
func (s *Runtime) ManagedSkillBlock(draft ecommercecatalog.Draft, raw json.RawMessage) (string, []ecommerceskills.ManagedInvocation, error) {
	if err := s.Ready(); err != nil {
		return "", nil, err
	}
	var strategy map[string]any
	if len(raw) > 0 {
		if err := decodeCatalogJSON(raw, &strategy); err != nil {
			return "", nil, err
		}
	}
	return s.ecommerceManagedSkillBlock(draft, strategy)
}
func (s *Runtime) BuiltinKnowledgeFallback(sources []model.EcommerceKnowledgeSource) []model.EcommerceKnowledgeEntry {
	return BuiltinKnowledgeFallback(sources)
}
func (s *Runtime) ValidateEcommercePlan(userID string, plan *model.EcommercePlan) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if plan == nil {
		return kernel.BadAuthRequest("策划图片不能为空")
	}
	return s.validateEcommercePlan(userID, plan)
}
func (s *Runtime) ValidateEcommerceReferencePlan(userID string, draft ecommercecatalog.Draft, plan *model.EcommercePlan) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if plan == nil {
		return kernel.BadAuthRequest("策划图片不能为空")
	}
	return s.validateEcommerceReferencePlan(userID, draft, plan)
}
func (s *Runtime) ValidateEcommerceReferenceDraft(userID string, draft *ecommercecatalog.Draft, hasPlan bool) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if draft == nil {
		return kernel.BadAuthRequest("商品参数不能为空")
	}
	return s.validateEcommerceReferenceDraft(userID, draft, hasPlan)
}
func (s *Runtime) RecommendCreativeDirections(userID string, req ecommerceagent.DirectionsRequest) (json.RawMessage, error) {
	result, err := s.RecommendEcommerceCreativeDirections(userID, req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}
func (s *Runtime) SelectCreativeDirection(userID, id, direction string) (json.RawMessage, error) {
	result, err := s.SelectEcommerceCreativeDirection(userID, id, direction)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func RecommendationSignature(req ecommerceagent.DirectionsRequest) string {
	return ecommerceRecommendationSignature(req)
}
func (s *Runtime) InstalledSkills() ([]ecommerceskills.InstalledSkill, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	return s.ecommerceInstalledSkills()
}
func (s *Runtime) UpdateInstalledSkill(id string, change func(*ecommerceskills.InstalledSkill)) error {
	if err := s.Ready(); err != nil {
		return err
	}
	if change == nil {
		return ErrUnavailable
	}
	return s.updateEcommerceInstalledSkill(id, change)
}
