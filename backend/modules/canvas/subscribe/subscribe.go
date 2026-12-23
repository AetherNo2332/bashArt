// axis: canvas.subscribe | root: Subscriber

// Package subscribe 是 canvas 订阅门面实现（api.Subscribe）。
//
// 不变量：订阅事件的唯一权威是命令日志（Store.History），ChangeSource 只负责唤醒。
// 每次被唤醒（包括首次订阅）都从游标回命令日志追平，不信任唤醒载荷、不在内存里存事件。
//
// 语义：
//   - 空游标 = 从当前 head 起只看新变更（不静默从头重放整条历史）；非空游标 = 从该游标之后续读；
//   - 游标不可解析或超前 head → invalid_command + subcode=cursor_invalid（显式报错，
//     由调用方决定"从 Read.Canvas 冷启动"），服务端不替他决定；
//   - 追平到 head 发一帧空 Ops 的水位帧（Revision=Head、Cursor=rev:Head、Final=true）：
//     零事件 ≠ 已追平，客户端核对水位帧的 revision 即权威 head；
//   - 一帧 = 一条已应用命令（Final 恒为 true）；ctx 结束或日志不可读时关闭返回的 channel。
package subscribe

import (
	"context"
	"errors"
	"fmt"

	"bashart/backend/foundation/identity"
	"bashart/backend/modules/canvas/api"
)

// pageSize 是追平命令日志时的分页大小。
const pageSize = 200

// Deps 是订阅门面的外部能力清单：日志读取、授权、唤醒源各一条能力轴。
type Deps struct {
	Store      api.Store
	Authorizer api.Authorizer
	Source     api.ChangeSource
}

// Subscriber 是 api.Subscribe 的实现。无跨请求状态：事件只活在单个订阅的 channel 里。
type Subscriber struct {
	store      api.Store
	authorizer api.Authorizer
	source     api.ChangeSource
}

// New 是唯一构造入口（S5），缺端口即 fail-closed。
func New(d Deps) (*Subscriber, error) {
	if d.Store == nil {
		return nil, errors.New("subscribe: Deps.Store 未注入")
	}
	if d.Authorizer == nil {
		return nil, errors.New("subscribe: Deps.Authorizer 未注入（授权必须 fail-closed）")
	}
	if d.Source == nil {
		return nil, errors.New("subscribe: Deps.Source 未注入")
	}
	return &Subscriber{store: d.Store, authorizer: d.Authorizer, source: d.Source}, nil
}

// Changes 订阅一块画布的已应用变更。返回的 channel 由后台 goroutine 驱动，
// 在 ctx 取消或日志不可读时关闭。
func (s *Subscriber) Changes(ctx context.Context, p api.Principal, canvasID string, cur api.Cursor) (<-chan api.Change, error) {
	if err := s.authorizeRead(ctx, p, canvasID); err != nil {
		return nil, err
	}
	afterRev, err := api.ParseCursor(cur)
	if err != nil {
		return nil, api.NewError(api.ReasonInvalidCommand, "订阅游标不可解析").WithSubcode(api.SubcodeCursorInvalid).Wrap(err)
	}
	// 探测权威 head（同时验证画布存在）。
	probe, err := s.store.History(ctx, p.UserID, canvasID, "", 1)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return nil, api.ErrEntityDeleted.Wrap(err)
		}
		return nil, fmt.Errorf("canvas/subscribe: 读取画布水位失败: %w", err)
	}
	if cur == "" {
		// 空游标：只看新变更，从当前 head 起追平。
		afterRev = probe.Head
		cur = api.NewCursor(probe.Head)
	} else if afterRev > probe.Head {
		return nil, api.NewError(api.ReasonInvalidCommand,
			"订阅游标超前当前 head（游标 %d，head %d）：请从快照冷启动", afterRev, probe.Head).
			WithSubcode(api.SubcodeCursorInvalid)
	}
	// 先登记唤醒、再开始回放：回放期间提交的写入不会丢唤醒（唤醒 channel 合并，最多补一轮）。
	wake, err := s.source.Watch(ctx, canvasID)
	if err != nil {
		return nil, api.NewError(api.ReasonNotSupported, "订阅唤醒源不可用").Wrap(err)
	}
	out := make(chan api.Change)
	go func() {
		defer close(out)
		s.run(ctx, p.UserID, canvasID, cur, wake, out)
	}()
	return out, nil
}

// run 是追平循环：回放日志 → 发水位帧 → 等唤醒。
func (s *Subscriber) run(ctx context.Context, ownerScope, canvasID string, cur api.Cursor, wake <-chan struct{}, out chan<- api.Change) {
	lastWatermark := int64(-1)
	emit := func(ch api.Change) bool {
		select {
		case out <- ch:
			return true
		case <-ctx.Done():
			return false
		}
	}
	for {
		head := int64(0)
		for {
			page, err := s.store.History(ctx, ownerScope, canvasID, cur, pageSize)
			if err != nil {
				return // 流中断由连接层感知（通道关闭 → 客户端重连并核对 head）
			}
			head = page.Head
			for _, item := range page.Items {
				ch := api.Change{
					Cursor: api.NewCursor(item.Revision), Revision: item.Revision,
					Final: true, Surface: item.Surface, Ops: item.Ops,
				}
				if !emit(ch) {
					return
				}
				cur = api.NewCursor(item.Revision)
			}
			if page.NextCursor == "" {
				break
			}
			cur = page.NextCursor
		}
		// 已追平到 head：发一帧空 Ops 的水位帧（同一 head 只发一次，避免伪唤醒刷屏）。
		if head != lastWatermark {
			watermark := api.Change{
				Cursor: api.NewCursor(head), Revision: head, Final: true, Ops: []api.ChangeOp{},
			}
			if !emit(watermark) {
				return
			}
			lastWatermark = head
		}
		select {
		case <-ctx.Done():
			return
		case _, ok := <-wake:
			if !ok {
				return
			}
		}
	}
}

func (s *Subscriber) authorizeRead(ctx context.Context, p api.Principal, canvasID string) error {
	req := identity.AccessRequest{
		Kind:       api.TargetCanvas,
		Capability: identity.CapRead,
		Owners:     []string{p.UserID},
		TargetID:   canvasID,
	}
	if err := s.authorizer.Authorize(ctx, p, req); err != nil {
		return api.ErrEntityDeleted.Wrap(err)
	}
	return nil
}
