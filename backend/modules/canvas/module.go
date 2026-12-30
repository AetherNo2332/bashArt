package canvas

import (
	"bashart/backend/modules/canvas/api"
	"bashart/backend/modules/canvas/lifecycle"
	"bashart/backend/modules/canvas/node"
	"bashart/backend/modules/canvas/read"
	"bashart/backend/modules/canvas/resourceref"
	"bashart/backend/modules/canvas/submission"
	"bashart/backend/modules/canvas/subscribe"
	"bashart/backend/modules/canvas/write"
	"bashart/backend/modules/canvas/writeback"
)

// Module 是 canvas 域的唯一装配结果。
//
// 它按消费方需要分别暴露窄门面（Read / Write / Lifecycle / Subscribe /
// Submission / Writeback / ResourceReferenceCheck），不提供"大 Service"：读面、
// 写核、订阅、提交视图、运行态回写与删除仲裁引用投影各守一条能力轴，消费方只取
// 自己用到的方法集。
type Module struct {
	api.Read
	api.Write
	api.Lifecycle
	api.Subscribe
	api.Submission
	api.Writeback
	api.ResourceReferenceCheck
}

// New 是域的唯一构造入口，也是唯一认识全世界的地方（装配层调用它）。
//
// 顺序即契约：先校验端口齐全（fail-closed，缺 Authorizer 就没有"放行所有人"的降级），
// 再校验字段声明表自身合法（声明是所有校验的前提，声明坏了就别启动）。
func New(d api.Deps) (*Module, error) {
	if err := d.Validate(); err != nil {
		return nil, err
	}
	if err := node.Check(); err != nil {
		return nil, err
	}
	r, err := read.New(read.Deps{Store: d.Store, Authorizer: d.Authorizer})
	if err != nil {
		return nil, err
	}
	w, err := write.New(write.Deps{Store: d.Store, Authorizer: d.Authorizer, ChangeSink: d.ChangeSink, Catalog: d.Catalog})
	if err != nil {
		return nil, err
	}
	lc, err := lifecycle.New(lifecycle.Deps{Directory: d.Directory, Authorizer: d.Authorizer, Now: d.Now})
	if err != nil {
		return nil, err
	}
	sub, err := subscribe.New(subscribe.Deps{Store: d.Store, Authorizer: d.Authorizer, Source: d.ChangeSource})
	if err != nil {
		return nil, err
	}
	sv, err := submission.New(submission.Deps{Store: d.Store, Authorizer: d.Authorizer})
	if err != nil {
		return nil, err
	}
	wb, err := writeback.New(writeback.Deps{Store: d.Store, Writer: w})
	if err != nil {
		return nil, err
	}
	rr, err := resourceref.New(resourceref.Deps{Source: d.References})
	if err != nil {
		return nil, err
	}
	return &Module{Read: r, Write: w, Lifecycle: lc, Subscribe: sub, Submission: sv, Writeback: wb,
		ResourceReferenceCheck: rr}, nil
}
