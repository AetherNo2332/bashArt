// axis: canvas.read | root: Reader

// Package read 是 canvas 读门面实现：授权 fail-closed → 调 view 装配视图 / 回放历史。
//
// 本包不认识节点语义：字段裁剪、域分组、节点排序全部在 view 完成；
// 这里只做授权判定接线、错误口径翻译（越权 / 不存在统一 entity_deleted）与历史分页。
// 不缓存跨请求状态，字段只持有外部端口，不持兄弟包具名类型的实例。
package read

import (
	"context"
	"errors"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/view"
)

// historyPageSize 是历史分页的固定页大小。游标不透明，分页边界由 store 按 revision 切。
const historyPageSize = 100

// Deps 是读门面的外部能力清单：一条能力轴一个端口，字段数 = 真实外部能力条数。
type Deps struct {
	Store      api.Store
	Authorizer api.Authorizer
}

// Reader 是 api.Read 的实现。字段只能是这两个端口；view 只在方法函数内临时调用，
// 其返回值与类型不存成字段。
type Reader struct {
	store      api.Store
	authorizer api.Authorizer
}

// New 是唯一构造入口（S5）：缺端口即 fail-closed 返回错误，
// 不存在"放行所有人"或"先跑起来再说"的降级路径。
func New(d Deps) (*Reader, error) {
	if d.Store == nil {
		return nil, errors.New("read: Deps.Store 未注入")
	}
	if d.Authorizer == nil {
		return nil, errors.New("read: Deps.Authorizer 未注入（授权必须 fail-closed）")
	}
	return &Reader{store: d.Store, authorizer: d.Authorizer}, nil
}

// Canvas 装配整块画布的 user 面视图。越权、授权端口报错、画布不存在都统一返回
// reason=entity_deleted：不用 403，避免通过响应差异探测画布是否存在（存在性侧信道）。
func (r *Reader) Canvas(ctx context.Context, p api.Principal, canvasID string) (api.View, error) {
	if err := r.authorizeRead(ctx, p, canvasID); err != nil {
		return api.View{}, err
	}
	// 读面固定装配 user 面全集；agent 面视图随 agent 批次经独立入口接入。
	// p.UserID 是 identity 铸造的归属账号，作为定位维度透传给 Store，不在域内比对。
	v, err := view.Assemble(ctx, r.store, p.UserID, canvasID, api.SurfaceUser)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.View{}, api.ErrEntityDeleted.Wrap(err)
		}
		return api.View{}, err
	}
	return v, nil
}

// History 按 revision 升序分页回放已应用命令。Head 原样来自 store：
// 零事件不等于已追平，客户端必须核对权威 Head，不能把空页当追平。
func (r *Reader) History(ctx context.Context, p api.Principal, canvasID string, cur api.Cursor) (api.Page, error) {
	if err := r.authorizeRead(ctx, p, canvasID); err != nil {
		return api.Page{}, err
	}
	if _, err := api.ParseCursor(cur); err != nil {
		return api.Page{}, api.NewError(api.ReasonInvalidCommand, "游标不可解析或已失效").Wrap(err)
	}
	page, err := r.store.History(ctx, p.UserID, canvasID, cur, historyPageSize)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.Page{}, api.ErrEntityDeleted.Wrap(err)
		}
		return api.Page{}, err
	}
	if page.Items == nil {
		page.Items = []api.HistoryItem{}
	}
	return page, nil
}

// authorizeRead 是读授权的唯一口径：授权端口的任何 error 都算拒绝（fail-closed），
// 统一映射成 entity_deleted。主体、owner 判定与账号状态回读都在 identity 授权器里，
// 这里只按读语义构造 AccessRequest，不反推 owner / scope。
func (r *Reader) authorizeRead(ctx context.Context, p api.Principal, canvasID string) error {
	req := identity.AccessRequest{
		Kind:       api.TargetCanvas,
		Capability: identity.CapRead,
		Owners:     []string{p.UserID},
		TargetID:   canvasID,
	}
	if err := r.authorizer.Authorize(ctx, p, req); err != nil {
		return api.ErrEntityDeleted.Wrap(err)
	}
	return nil
}
