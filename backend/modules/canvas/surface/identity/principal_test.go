package identity

import (
	"testing"
	"time"

	identityapi "bashart/backend/capability/identity/api"
)

func activePrincipal() identityapi.Principal {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	return identityapi.Principal{
		UserID:    "u-123",
		Status:    StatusActive,
		IssuedAt:  now.Add(-time.Minute),
		ExpiresAt: now.Add(4 * time.Minute),
	}
}

func TestProjectMapsUserIDToSubjectAndScope(t *testing.T) {
	p, err := Project(time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC), activePrincipal())
	if err != nil {
		t.Fatalf("Project: %v", err)
	}
	if p.Subject != "u-123" || p.Scope != "u-123" {
		t.Fatalf("投影 = %+v，期望 Subject/Scope 都为账号 ID u-123", p)
	}
}

func TestProjectFailsClosed(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		mutate func(*identityapi.Principal)
	}{
		{"空账号", func(p *identityapi.Principal) { p.UserID = "" }},
		{"非活跃状态", func(p *identityapi.Principal) { p.Status = "suspended" }},
		{"缺签发时间", func(p *identityapi.Principal) { p.IssuedAt = time.Time{} }},
		{"缺过期时间", func(p *identityapi.Principal) { p.ExpiresAt = time.Time{} }},
		{"已过期", func(p *identityapi.Principal) { p.ExpiresAt = now.Add(-time.Second) }},
		{"有效期反序", func(p *identityapi.Principal) { p.ExpiresAt = p.IssuedAt }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := activePrincipal()
			tc.mutate(&in)
			if got, err := Project(now, in); err == nil {
				t.Fatalf("%s 应被拒绝，实际投影出 %+v", tc.name, got)
			}
		})
	}
}
