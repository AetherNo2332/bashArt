// axis: canvas.lifecycle | root: Service

// Package lifecycle 是 canvas 的目录 / 生命周期门面实现：列出、创建、重命名、删除画布。
//
// 它只做授权接线、标题校验、id / 时间戳生成与错误口径翻译；画布行的持久化经
// api.Directory 端口注入。不承载节点内容写入——内容仍只经 write.Apply。
package lifecycle

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
)

// Deps 是生命周期门面的外部能力清单：目录持久化、授权与业务时钟各一条能力轴。
type Deps struct {
	Directory  api.Directory
	Authorizer api.Authorizer
	// Now 是业务时钟注入：目录行时间戳由域内经本端口生成，不在方法内直调 time.Now。
	Now func() time.Time
}

// Service 是 api.Lifecycle 的实现；无跨请求状态，字段只持有注入端口。
type Service struct {
	directory  api.Directory
	authorizer api.Authorizer
	now        func() time.Time
}

// New 是唯一构造入口（fail-closed）：缺任一端口即拒绝构造。
func New(d Deps) (*Service, error) {
	if d.Directory == nil {
		return nil, errors.New("canvas/lifecycle: Deps.Directory 未注入")
	}
	if d.Authorizer == nil {
		return nil, errors.New("canvas/lifecycle: Deps.Authorizer 未注入（授权必须 fail-closed）")
	}
	if d.Now == nil {
		return nil, errors.New("canvas/lifecycle: Deps.Now 未注入（业务时钟必须 fail-closed）")
	}
	return &Service{directory: d.Directory, authorizer: d.Authorizer, now: d.Now}, nil
}

// List 列出当前账号下未删除的画布摘要。授权端口任何 error 都算拒绝。
func (s *Service) List(ctx context.Context, p api.Principal) ([]api.CanvasSummary, error) {
	if err := s.authorize(ctx, p, identity.CapRead, ""); err != nil {
		return nil, err
	}
	items, err := s.directory.List(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("canvas/lifecycle: 列出画布失败: %w", err)
	}
	if items == nil {
		items = []api.CanvasSummary{}
	}
	return items, nil
}

// Create 为当前账号新建一块空画布。标题 trim 后不得为空。
func (s *Service) Create(ctx context.Context, p api.Principal, title string) (api.CanvasCreated, error) {
	if err := s.authorize(ctx, p, identity.CapWrite, ""); err != nil {
		return api.CanvasCreated{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return api.CanvasCreated{}, api.NewError(api.ReasonInvalidCommand, "画布标题不能为空")
	}
	canvasID, err := newCanvasID()
	if err != nil {
		return api.CanvasCreated{}, err
	}
	summary, err := s.directory.Create(ctx, p.UserID, canvasID, title, s.nowStamp())
	if err != nil {
		return api.CanvasCreated{}, fmt.Errorf("canvas/lifecycle: 创建画布失败: %w", err)
	}
	return api.CanvasCreated{CanvasID: summary.ID, Revision: 0}, nil
}

// Rename 重命名当前账号下的一块画布。目标不存在或已删统一返回 entity_deleted。
func (s *Service) Rename(ctx context.Context, p api.Principal, canvasID, title string) (api.CanvasSummary, error) {
	if err := s.authorize(ctx, p, identity.CapWrite, canvasID); err != nil {
		return api.CanvasSummary{}, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return api.CanvasSummary{}, api.NewError(api.ReasonInvalidCommand, "画布标题不能为空")
	}
	summary, err := s.directory.Rename(ctx, p.UserID, canvasID, title, s.nowStamp())
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.CanvasSummary{}, api.ErrEntityDeleted.Wrap(err)
		}
		return api.CanvasSummary{}, fmt.Errorf("canvas/lifecycle: 重命名画布失败: %w", err)
	}
	return summary, nil
}

// Delete 删除（软删）当前账号下的一块画布。目标不存在或已删统一返回 entity_deleted。
func (s *Service) Delete(ctx context.Context, p api.Principal, canvasID string) error {
	if err := s.authorize(ctx, p, identity.CapWrite, canvasID); err != nil {
		return err
	}
	if err := s.directory.Delete(ctx, p.UserID, canvasID, s.nowStamp()); err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.ErrEntityDeleted.Wrap(err)
		}
		return fmt.Errorf("canvas/lifecycle: 删除画布失败: %w", err)
	}
	return nil
}

// SummariesByIDs 按 ID 批量取当前账号下未软删画布摘要。读授权与 List 同一 fail-closed
// 口径；失配 / 已软删的 ID 由持久口在归属范围内过滤，不回写、不泄露存在性。
func (s *Service) SummariesByIDs(ctx context.Context, p api.Principal, canvasIDs []string) ([]api.CanvasSummary, error) {
	if err := s.authorizeRead(ctx, p); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(canvasIDs))
	for _, id := range canvasIDs {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return []api.CanvasSummary{}, nil
	}
	items, err := s.directory.SummariesByIDs(ctx, p.UserID, ids)
	if err != nil {
		return nil, fmt.Errorf("canvas/lifecycle: 批量取画布摘要失败: %w", err)
	}
	if items == nil {
		items = []api.CanvasSummary{}
	}
	return items, nil
}

// authorize 是生命周期授权的唯一口径：任何 error（含账号状态不可读）都算拒绝，统一 unauthorized。
func (s *Service) authorize(ctx context.Context, p api.Principal, capability identity.Capability, canvasID string) error {
	req := identity.AccessRequest{
		Kind:       api.TargetCanvas,
		Capability: capability,
		Owners:     []string{p.UserID},
		TargetID:   canvasID,
	}
	if err := s.authorizer.Authorize(ctx, p, req); err != nil {
		return api.ErrUnauthorized.Wrap(err)
	}
	return nil
}

// authorizeRead 是读授权口径：任何 error（含账号状态不可读）都算拒绝，统一映射
// entity_deleted——读面越权与不存在同口径，避免存在性侧信道（与 read 门面一致）。
func (s *Service) authorizeRead(ctx context.Context, p api.Principal) error {
	req := identity.AccessRequest{
		Kind:       api.TargetCanvas,
		Capability: identity.CapRead,
		Owners:     []string{p.UserID},
	}
	if err := s.authorizer.Authorize(ctx, p, req); err != nil {
		return api.ErrEntityDeleted.Wrap(err)
	}
	return nil
}

// nowStamp 生成目录行业务时间戳（RFC3339Nano，UTC）；时钟来自注入端口，
// 不在方法内直调 time.Now，测试可用固定时钟复现。
func (s *Service) nowStamp() string {
	return s.now().UTC().Format(time.RFC3339Nano)
}

func newCanvasID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("canvas/lifecycle: 生成画布 id 失败: %w", err)
	}
	return "c_" + hex.EncodeToString(buf[:]), nil
}
