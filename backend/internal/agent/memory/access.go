package memory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	agent "yingce/backend/internal/agent"
)

const (
	ActionRead  = "memory.read"
	ActionWrite = "memory.write"
)

var (
	// ErrStoreRequired 表示没有注入记忆存储端口。
	ErrStoreRequired = errors.New("agent memory store is required")
	// ErrPolicyRequired 表示没有注入记忆授权端口。
	ErrPolicyRequired = errors.New("agent memory policy is required")
	// ErrScopeRequired 表示记忆作用域缺少账号或业务身份。
	ErrScopeRequired = errors.New("agent memory scope is required")
	// ErrScopeMismatch 表示待保存载荷与请求作用域不一致。
	ErrScopeMismatch = errors.New("agent memory scope does not match record")
	// ErrRevisionInvalid 表示记忆版本号不合法。
	ErrRevisionInvalid = errors.New("agent memory revision is invalid")
	// ErrPayloadInvalid 表示记忆载荷不是合法 JSON。
	ErrPayloadInvalid = errors.New("agent memory payload is invalid")
	// ErrRecordScopeMismatch 表示存储返回了其他作用域的记录。
	ErrRecordScopeMismatch = errors.New("agent memory record scope does not match")
)

// Access 是记忆读写的窄端口组合。任何端口缺失、作用域为空或授权失败都必须
// fail closed；不得默认放行或退回进程内缓存。
type Access struct {
	Store  agent.Store
	Policy agent.Policy
}

// Load 读取指定作用域的记忆记录；未授权、端口缺失或作用域为空都返回错误。
func (a Access) Load(ctx context.Context, scope agent.Scope) (agent.Record, error) {
	if err := a.allow(ctx, scope, ActionRead); err != nil {
		return agent.Record{}, err
	}
	record, err := a.Store.Load(ctx, scope)
	if err != nil {
		return agent.Record{}, err
	}
	if record.Scope != scope {
		return agent.Record{}, ErrRecordScopeMismatch
	}
	return record, nil
}

// Save 写入指定作用域的记忆记录。载荷作用域必须与请求一致，版本不能为负，
// 非空载荷必须是合法 JSON；授权失败时不得调用存储。
func (a Access) Save(ctx context.Context, scope agent.Scope, record agent.Record) error {
	if err := a.allow(ctx, scope, ActionWrite); err != nil {
		return err
	}
	if record.Scope != scope {
		return ErrScopeMismatch
	}
	if record.Revision < 0 {
		return ErrRevisionInvalid
	}
	if len(record.Payload) > 0 && !json.Valid(record.Payload) {
		return ErrPayloadInvalid
	}
	return a.Store.Save(ctx, record)
}

func (a Access) allow(ctx context.Context, scope agent.Scope, action string) error {
	if a.Store == nil {
		return ErrStoreRequired
	}
	if a.Policy == nil {
		return ErrPolicyRequired
	}
	if err := ValidateScope(scope); err != nil {
		return err
	}
	if err := a.Policy.Allow(ctx, scope, action); err != nil {
		return err
	}
	return nil
}

// ValidateScope 要求账号、业务类型与业务容器全部非空。
func ValidateScope(scope agent.Scope) error {
	if strings.TrimSpace(scope.OwnerID) == "" ||
		strings.TrimSpace(scope.BusinessType) == "" ||
		strings.TrimSpace(scope.BusinessID) == "" {
		return ErrScopeRequired
	}
	return nil
}
