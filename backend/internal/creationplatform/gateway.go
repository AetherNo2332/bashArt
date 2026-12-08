package creationplatform

import (
	"context"
	"strings"
)

// GenerationGateway 是 Submit、Quote 与 Models 在组合根的实现端口。
//
// 平台负责合同校验、幂等作用域、回放与快照读取；组合根负责模型解析、准入、
// 计价和落库。端口返回的错误必须先收敛为合同错误，调用方才能按稳定错误码分支。
type GenerationGateway interface {
	// PrepareSubmission 完成准入、计价、费用授权与提交事务，返回落库后的任务 ID。
	PrepareSubmission(caller Caller, application string, req GenerationRequest) (taskID string, err error)
	// QuoteFor 用与提交相同的模型解析和计价口径生成报价，不冻结、不派发。
	QuoteFor(caller Caller, req GenerationRequest) (Quote, error)
	// ModelCatalogFor 返回调用者分组可见、当前能力可直接提交的模型选择。
	ModelCatalogFor(caller Caller, capability Capability) (ModelCatalog, error)
}

// Submit 校验合同与业务归属，命中幂等记录时回放，否则经生成网关创建任务。
func (s *Service) Submit(_ context.Context, caller Caller, req GenerationRequest) (SubmitReceipt, error) {
	if err := RequireCaller(caller); err != nil {
		return SubmitReceipt{}, err
	}
	if err := req.Validate(); err != nil {
		return SubmitReceipt{}, err
	}
	application, err := NormalizeApplication(req.Business.Application)
	if err != nil {
		return SubmitReceipt{}, err
	}
	lookup := func() (*SubmitReceipt, error) {
		return s.ExistingSubmission(caller.UserID, application, req.IdempotencyKey, req.Fingerprint())
	}
	if replay, err := lookup(); replay != nil || err != nil {
		return derefReceipt(replay), err
	}
	if s.generation == nil {
		return SubmitReceipt{}, NewError(CodeUnavailable, "创作平台未装配生成网关")
	}
	taskID, err := s.generation.PrepareSubmission(caller, application, req)
	if err != nil {
		replay, lookupErr := replayAfterConflict(lookup, err)
		return derefReceipt(replay), lookupErr
	}
	snapshot, err := s.snapshot(caller.UserID, strings.TrimSpace(taskID))
	if err != nil {
		return SubmitReceipt{}, err
	}
	return SubmitReceipt{Snapshot: snapshot}, nil
}

// Quote 复用提交的合同校验，但不进入幂等记录：报价不落库、不冻结、不派发。
func (s *Service) Quote(_ context.Context, caller Caller, req GenerationRequest) (Quote, error) {
	if err := RequireCaller(caller); err != nil {
		return Quote{}, err
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		req.IdempotencyKey = "quote"
	}
	if err := req.Validate(); err != nil {
		return Quote{}, err
	}
	if _, err := NormalizeApplication(req.Business.Application); err != nil {
		return Quote{}, err
	}
	if s.generation == nil {
		return Quote{}, NewError(CodeUnavailable, "创作平台未装配生成网关")
	}
	return s.generation.QuoteFor(caller, req)
}

// Models 只校验调用者与能力，目录可见性由生成网关按用户分组决定。
func (s *Service) Models(_ context.Context, caller Caller, capability Capability) (ModelCatalog, error) {
	if err := RequireCaller(caller); err != nil {
		return ModelCatalog{}, err
	}
	if !capability.Valid() {
		return ModelCatalog{}, NewError(CodeInvalidRequest, "生成能力无效")
	}
	if s.generation == nil {
		return ModelCatalog{}, NewError(CodeUnavailable, "创作平台未装配生成网关")
	}
	return s.generation.ModelCatalogFor(caller, capability)
}

// replayAfterConflict 处理查过幂等记录之后的失败：同键的并发请求可能已经成功提交。
// 内容不同时回放返回冲突；没有赢家才原样返回生成网关已收敛的合同错误。
func replayAfterConflict(lookup func() (*SubmitReceipt, error), cause error) (*SubmitReceipt, error) {
	if replay, err := lookup(); replay != nil || err != nil {
		return replay, err
	}
	return nil, cause
}

func derefReceipt(receipt *SubmitReceipt) SubmitReceipt {
	if receipt == nil {
		return SubmitReceipt{}
	}
	return *receipt
}

var _ Platform = (*Service)(nil)
