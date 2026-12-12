package agent

import (
	"context"
	"encoding/json"
	"time"
)

// Scope 是 Agent 记录的最小归属身份：账号、业务类型与业务容器。业务包拥有
// BusinessType/BusinessID 的取值语义，根包只要求它们原样携带、不得为空。
type Scope struct {
	OwnerID      string
	BusinessType string
	BusinessID   string
}

// Record 是一份带版本号的 Agent 载荷。Payload 必须在序列化边界保持不透明，
// 由拥有该记录的域包解释，根包不拆字段。
type Record struct {
	Scope    Scope
	Revision int64
	Payload  json.RawMessage
}

// Store 是 Agent 记录持久化端口。实现留在消费者或 repository 适配器，
// 根包不 import 持久化实现；返回错误必须由调用方按 fail-closed 处理。
type Store interface {
	Load(ctx context.Context, scope Scope) (Record, error)
	Save(ctx context.Context, record Record) error
}

// Clock 是 Agent 包的唯一时间来源，便于测试冻结时间。
type Clock interface {
	Now() time.Time
}

// Policy 是 Agent 动作的 fail-closed 授权端口。实现必须从服务端上下文解析
// actor/owner，不能信任客户端传入的 Scope；空 Scope、未注册或超时都返回错误。
type Policy interface {
	Allow(ctx context.Context, scope Scope, action string) error
}
