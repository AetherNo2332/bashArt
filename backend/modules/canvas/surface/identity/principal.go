// Package identity 是 canvas 的装配适配面：把认证边界铸造的账号身份投影成
// canvas 契约里的 Principal，并把带 TTL / version 失效的授权判定包装成
// api.Authorizer。它只认识 identity 的 api 形状与 canvas 的 api 形状，不 import
// 任何一方实现，由 assembly 在组合根把真实实现注入进来。
//
// 本包是"协议层对接"与"cookieCache + version 失效"两个模式在 canvas 侧的骨架：
//   - Project：把 identity.Principal（OIDC/JWT/JWKS 铸造结果）投影成
//     canvas.Principal{Subject=UserID, Scope=UserID}；
//   - ScopedAuthorizer：给 Authorizer 判定加一段有界 TTL 缓存，账号状态或权限
//     version 变更时按 scope 失效，避免每请求回读账号（对应 better-auth 的
//     cookieCache + version 失效、Zanzibar 的 consistency token 思路）。
//
// 本批只提供纯骨架与单测，不接 assembly 路由、不连真实 identity 实现。
package identity

import (
	"fmt"
	"time"

	identityapi "bashart/backend/capability/identity/api"
	canvasapi "bashart/backend/modules/canvas/api"
)

// Project 把认证边界铸造的账号身份投影成 canvas 主体的唯一入口。
//
// 归属语义（本仓库定稿）：owner scope = 账号 ID。因此 Subject 与 Scope 都取
// identity.Principal.UserID——canvas 的 Store 复合主键 (owner_scope, canvas_id)
// 里的 owner_scope 就是它。canvas 域不自己产生、不解释、不比对这个 scope。
//
// fail-closed 校验：空主体、非 active 状态、已过期或有效期非法都拒绝，绝不
// 投影出一个可用的 Principal。有效期以传入的 now 判定，时钟由调用方注入，
// 本包不读系统时间。
func Project(now time.Time, in identityapi.Principal) (canvasapi.Principal, error) {
	if in.UserID == "" {
		return canvasapi.Principal{}, fmt.Errorf("identity: 拒绝投影空账号主体（fail-closed）")
	}
	if in.Status != StatusActive {
		return canvasapi.Principal{}, fmt.Errorf("identity: 账号状态 %q 不活跃，拒绝投影", in.Status)
	}
	if in.IssuedAt.IsZero() || in.ExpiresAt.IsZero() {
		return canvasapi.Principal{}, fmt.Errorf("identity: 主体缺少有效期边界，拒绝投影")
	}
	if !now.Before(in.ExpiresAt) {
		return canvasapi.Principal{}, fmt.Errorf("identity: 主体已过期，拒绝投影")
	}
	if in.ExpiresAt.Sub(in.IssuedAt) <= 0 {
		return canvasapi.Principal{}, fmt.Errorf("identity: 主体有效期非法，拒绝投影")
	}
	return canvasapi.Principal{Subject: in.UserID, Scope: in.UserID}, nil
}

// StatusActive 与 identity 铸造的活跃状态同值。这里保留为常量而非从 identity
// 实现 import，是为了让本适配面只依赖 identity/api；装配时若 identity 改了状态
// 字面量，需同步此处并在契约测试里钉住（见 principal_test.go）。
const StatusActive = "active"
