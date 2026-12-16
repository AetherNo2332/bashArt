package identity

import (
	"context"
	"errors"
	"testing"
	"time"

	canvasapi "bashart/backend/modules/canvas/api"
)

// stubAuthorizer 记录 Inner 被调用次数，验证缓存是否命中。
type stubAuthorizer struct {
	calls  int
	grant  canvasapi.Grant
	err    error
	denied bool
}

func (s *stubAuthorizer) Authorize(context.Context, canvasapi.Principal, canvasapi.Action, canvasapi.TargetRef) (canvasapi.Grant, error) {
	s.calls++
	if s.err != nil {
		return canvasapi.Grant{}, s.err
	}
	return canvasapi.Grant{Allowed: !s.denied}, nil
}

// stubVersions 持有可变版本号与可控错误。
type stubVersions struct {
	version int64
	err     error
}

func (s *stubVersions) Version(context.Context, string) (int64, error) {
	if s.err != nil {
		return 0, s.err
	}
	return s.version, nil
}

func newTestClock() (*time.Time, func() time.Time) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	return &now, func() time.Time { return now }
}

func testPrincipal(scope string) canvasapi.Principal {
	return canvasapi.Principal{Subject: "u-1", Scope: scope}
}

var testTarget = canvasapi.TargetRef{Kind: canvasapi.TargetCanvas, ID: "c-1"}

func mustCached(t *testing.T, inner canvasapi.Authorizer, versions VersionSource, now func() time.Time, ttl time.Duration) *Cached {
	t.Helper()
	c, err := New(Deps{Inner: inner, Versions: versions, Now: now, TTL: ttl})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

func TestNewRejectsMissingPorts(t *testing.T) {
	_, now := newTestClock()
	inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
	versions := &stubVersions{version: 1}
	if _, err := New(Deps{}); err == nil {
		t.Fatal("缺端口必须 fail-closed")
	}
	if _, err := New(Deps{Inner: inner, Now: now}); err == nil {
		t.Fatal("缺 Versions 必须报错")
	}
	if _, err := New(Deps{Inner: inner, Versions: versions}); err == nil {
		t.Fatal("缺 Now 必须报错")
	}
}

func TestCacheHitWithinTTL(t *testing.T) {
	_, now := newTestClock()
	inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
	c := mustCached(t, inner, &stubVersions{version: 1}, now, time.Minute)

	for i := 0; i < 3; i++ {
		grant, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget)
		if err != nil || !grant.Allowed {
			t.Fatalf("第 %d 次判定 = %+v/%v，期望允许", i+1, grant, err)
		}
	}
	if inner.calls != 1 {
		t.Fatalf("TTL 内 Inner 调用次数 = %d，期望 1（后两次命中缓存）", inner.calls)
	}
	if c.entryCount() != 1 {
		t.Fatalf("缓存条目 = %d，期望 1", c.entryCount())
	}
}

func TestCacheSeparatesScopes(t *testing.T) {
	_, now := newTestClock()
	inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
	c := mustCached(t, inner, &stubVersions{version: 1}, now, time.Minute)

	for _, scope := range []string{"alice", "bob"} {
		if _, err := c.Authorize(context.Background(), testPrincipal(scope), canvasapi.ActionWrite, testTarget); err != nil {
			t.Fatalf("scope %s: %v", scope, err)
		}
	}
	if inner.calls != 2 {
		t.Fatalf("不同 scope 不得复用结论，Inner 调用 = %d，期望 2", inner.calls)
	}
	if c.entryCount() != 2 {
		t.Fatalf("缓存条目 = %d，期望 2", c.entryCount())
	}
}

func TestCacheVersionBumpInvalidates(t *testing.T) {
	_, now := newTestClock()
	inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
	versions := &stubVersions{version: 1}
	c := mustCached(t, inner, versions, now, time.Minute)

	if _, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget); err != nil {
		t.Fatalf("首次判定: %v", err)
	}
	versions.version = 2 // 账号状态/权限变更，装配层 bump 版本
	if _, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget); err != nil {
		t.Fatalf("版本变更后判定: %v", err)
	}
	if inner.calls != 2 {
		t.Fatalf("版本变更后必须穿透，Inner 调用 = %d，期望 2", inner.calls)
	}
}

func TestCacheInvalidateScope(t *testing.T) {
	_, now := newTestClock()
	inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
	c := mustCached(t, inner, &stubVersions{version: 1}, now, time.Minute)

	for _, scope := range []string{"alice", "bob"} {
		if _, err := c.Authorize(context.Background(), testPrincipal(scope), canvasapi.ActionRead, testTarget); err != nil {
			t.Fatalf("scope %s: %v", scope, err)
		}
	}
	c.InvalidateScope("alice")
	if got := c.entryCount(); got != 1 {
		t.Fatalf("失效 alice 后缓存条目 = %d，期望 1", got)
	}
	if _, err := c.Authorize(context.Background(), testPrincipal("alice"), canvasapi.ActionRead, testTarget); err != nil {
		t.Fatalf("失效后重判: %v", err)
	}
	if inner.calls != 3 {
		t.Fatalf("失效后须穿透，Inner 调用 = %d，期望 3", inner.calls)
	}
}

func TestCacheExpiresAfterTTL(t *testing.T) {
	clock, now := newTestClock()
	inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
	c := mustCached(t, inner, &stubVersions{version: 1}, now, time.Minute)

	if _, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget); err != nil {
		t.Fatalf("首次判定: %v", err)
	}
	*clock = clock.Add(2 * time.Minute)
	if _, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget); err != nil {
		t.Fatalf("TTL 后判定: %v", err)
	}
	if inner.calls != 2 {
		t.Fatalf("TTL 到期须穿透，Inner 调用 = %d，期望 2", inner.calls)
	}
}

func TestCacheFailsClosed(t *testing.T) {
	_, now := newTestClock()
	boom := errors.New("authz down")

	t.Run("版本读取失败不放行", func(t *testing.T) {
		inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
		c := mustCached(t, inner, &stubVersions{err: boom}, now, time.Minute)
		if _, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget); err == nil {
			t.Fatal("版本读取失败必须拒绝")
		}
		if inner.calls != 0 {
			t.Fatalf("版本失败时不得调 Inner，调用 = %d", inner.calls)
		}
	})

	t.Run("判定失败不缓存", func(t *testing.T) {
		inner := &stubAuthorizer{err: boom}
		c := mustCached(t, inner, &stubVersions{version: 1}, now, time.Minute)
		for i := 0; i < 2; i++ {
			if _, err := c.Authorize(context.Background(), testPrincipal("scope-a"), canvasapi.ActionRead, testTarget); err == nil {
				t.Fatal("判定失败必须拒绝")
			}
		}
		if inner.calls != 2 {
			t.Fatalf("失败不得入缓存，Inner 调用 = %d，期望 2", inner.calls)
		}
	})

	t.Run("空 scope 拒绝", func(t *testing.T) {
		inner := &stubAuthorizer{grant: canvasapi.Grant{Allowed: true}}
		c := mustCached(t, inner, &stubVersions{version: 1}, now, time.Minute)
		if _, err := c.Authorize(context.Background(), testPrincipal(""), canvasapi.ActionRead, testTarget); err == nil {
			t.Fatal("空 scope 必须拒绝")
		}
	})
}
