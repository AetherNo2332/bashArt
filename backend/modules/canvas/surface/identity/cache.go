package identity

import (
	"context"
	"fmt"
	"sync"
	"time"

	canvasapi "bashart/backend/modules/canvas/api"
)

// VersionSource 是授权版本的读取端口：scope（= 账号 ID）→ 当前版本号。
// 账号状态变更、权限撤销等事件由装配层 bump 这个版本，缓存里的旧结论随即失效。
// 读取失败必须当失败处理（fail-closed），不得退化成"版本没变"。
type VersionSource interface {
	Version(ctx context.Context, scope string) (int64, error)
}

// Deps 是 Cached 的完整依赖，一条能力轴一个端口。
type Deps struct {
	// Inner 是被包装的真实判定器（装配层注入，通常是 identity 的 scopeauthz）。
	Inner canvasapi.Authorizer
	// Versions 提供按 scope 的版本号；nil 时构造失败。
	Versions VersionSource
	// Now 注入决策时钟，禁止读系统时间。
	Now func() time.Time
	// TTL 是一条结论的缓存上限（默认 DefaultTTL）。
	TTL time.Duration
}

// DefaultTTL 是缺省缓存窗口，与 scopeauthz 的 5 分钟决策窗口同量级。
const DefaultTTL = 5 * time.Minute

type cacheKey struct {
	scope    string
	subject  string
	action   string
	kind     string
	targetID string
}

type cacheEntry struct {
	allowed   bool
	version   int64
	expiresAt time.Time
}

// Cached 是 api.Authorizer 的 TTL + version 缓存包装器骨架。它把"每请求回读
// 账号状态"降成"TTL 内命中本地结论 + 一次版本号读取"，账号/权限变化时按 scope
// 失效。构造后不可变字段固定，entries 由 mu 保护，可并发使用。
type Cached struct {
	inner    canvasapi.Authorizer
	versions VersionSource
	now      func() time.Time
	ttl      time.Duration

	mu      sync.Mutex
	entries map[cacheKey]cacheEntry
}

// New 以 fail-closed 方式构造：任一端口缺失即拒绝，不存在"无缓存放行"的路径。
func New(deps Deps) (*Cached, error) {
	if deps.Inner == nil {
		return nil, fmt.Errorf("identity: Cached 需要 Inner 判定器（fail-closed）")
	}
	if deps.Versions == nil {
		return nil, fmt.Errorf("identity: Cached 需要 Versions 版本源（fail-closed）")
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("identity: Cached 需要 Now 时钟")
	}
	ttl := deps.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Cached{
		inner:    deps.Inner,
		versions: deps.Versions,
		now:      deps.Now,
		ttl:      ttl,
		entries:  make(map[cacheKey]cacheEntry),
	}, nil
}

// Authorize 实现 api.Authorizer：命中本地缓存（版本一致且未过期）即返回，
// 否则调用 Inner 并写入缓存。scope 进入缓存键，跨账号绝不复用同一条结论；
// 内部判定报错时不缓存、原样返回，交给上层 fail-closed。
func (c *Cached) Authorize(ctx context.Context, p canvasapi.Principal, action canvasapi.Action, target canvasapi.TargetRef) (canvasapi.Grant, error) {
	if err := ctx.Err(); err != nil {
		return canvasapi.Grant{}, err
	}
	if p.Scope == "" {
		return canvasapi.Grant{}, fmt.Errorf("identity: 主体缺 scope，拒绝授权（fail-closed）")
	}
	version, err := c.versions.Version(ctx, p.Scope)
	if err != nil {
		return canvasapi.Grant{}, fmt.Errorf("identity: 版本读取失败，拒绝授权: %w", err)
	}

	key := cacheKey{scope: p.Scope, subject: p.Subject, action: string(action), kind: string(target.Kind), targetID: target.ID}
	now := c.now().UTC()
	c.mu.Lock()
	if hit, ok := c.entries[key]; ok && hit.version == version && now.Before(hit.expiresAt) {
		c.mu.Unlock()
		return canvasapi.Grant{Allowed: hit.allowed}, nil
	}
	c.mu.Unlock()

	grant, err := c.inner.Authorize(ctx, p, action, target)
	if err != nil {
		// 判定失败不入缓存：下一次必须重新判定，避免把短暂故障固化成结论。
		return canvasapi.Grant{}, err
	}

	c.mu.Lock()
	c.entries[key] = cacheEntry{allowed: grant.Allowed, version: version, expiresAt: now.Add(c.ttl)}
	c.mu.Unlock()
	return grant, nil
}

// InvalidateScope 按 scope 主动清空缓存：装配层在账号状态变更 / 权限撤销时调用，
// 让该账号的下一次判定必然穿透到 Inner。它是 version 失效之外的显式失效钩子。
func (c *Cached) InvalidateScope(scope string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.entries {
		if k.scope == scope {
			delete(c.entries, k)
		}
	}
}

// entryCount 供同包单测断言缓存命中/失效行为，不导出以免扩大适配面。
func (c *Cached) entryCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}
