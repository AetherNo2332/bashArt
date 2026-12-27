// axis: identity.api.admin-directory | root: AdminDirectory

package api

import (
	"context"
	"time"
)

// AdminUserSummary is one row in the administrator user directory list.
type AdminUserSummary struct {
	UserID        string    `json:"user_id"`
	Username      string    `json:"username"`
	Email         string    `json:"email"`
	DisplayName   string    `json:"display_name"`
	Role          string    `json:"role"`
	Status        string    `json:"status"`
	UserGroup     string    `json:"user_group"`
	IsPromoter    bool      `json:"is_promoter"`
	EmailVerified bool      `json:"email_verified"`
	// Provider is the primary (first / oldest) federated binding's provider,
	// empty when the account has no federated binding.
	Provider    string    `json:"provider,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	LastLoginAt time.Time `json:"last_login_at"`
}

// AdminUserQuery filters the directory. An empty Search matches every account;
// Page is 1-based and PageSize is bounded by the caller's validation. A nil
// Promoter leaves the promoter flag unfiltered; true selects only promoters and
// false only non-promoters. The subject owns users.is_promoter, so this filter
// stays inside identity and never reads a second domain's tables.
// seam: identity/admin / 端口过滤参数（wire 由本地 adminUserPageWire），不出 wire
type AdminUserQuery struct {
	Search   string
	Role     string
	Status   string
	Group    string
	Promoter *bool
	Page     int
	PageSize int
}

// AdminUserPage is the paginated directory result.
// seam: identity/admin / 端口结果（投影到本地 adminUserPageWire），不出 wire
type AdminUserPage struct {
	Items    []AdminUserSummary
	Total    int
	Page     int
	PageSize int
}

// AdminUserDetail extends the list row with the provider bindings and phone.
// seam: identity/admin / 端口结果（投影到本地 wire），不出 wire
type AdminUserDetail struct {
	AdminUserSummary
	Phone      string
	Identities []Identity
}

// AdminUserCreateRequest creates a managed account. Status is optional: a nil
// or empty value defaults to active; an explicit value must be "active" or
// "disabled".
// seam: identity/admin / 端口入参（由本地 wire body 构造），不出 wire
type AdminUserCreateRequest struct {
	Username    string
	Email       string
	Phone       string
	Password    string
	DisplayName string
	Role        string
	Status      *string
	UserGroup   string
	IsPromoter  bool
}

// AdminUserUpdateRequest mutates a managed account. Every field is optional:
// nil leaves the stored value unchanged. DisplayName and UserGroup accept an
// explicit empty string to clear the stored value (a cleared DisplayName stays
// empty; reads do not substitute the username). Role and Status must be a valid
// non-empty value when present. IsPromoter accepts true or false.
// seam: identity/admin / 端口入参（由本地 wire body 构造），不出 wire
type AdminUserUpdateRequest struct {
	DisplayName *string
	Role        *string
	Status      *string
	UserGroup   *string
	IsPromoter  *bool
}

// BulkDisableResult reports which targets were disabled and which were skipped.
// seam: identity/admin / 端口结果（投影到本地 wire），不出 wire
type BulkDisableResult struct {
	Disabled []string
	Skipped  []string
}

// AdminDirectory is the administrator user directory write surface. Every method
// takes the acting account id resolved by the admin gate; a request field can
// never name the actor.
type AdminDirectory interface {
	List(ctx context.Context, query AdminUserQuery) (AdminUserPage, error)
	Detail(ctx context.Context, userID string) (AdminUserDetail, error)
	Create(ctx context.Context, actorID string, req AdminUserCreateRequest) (AdminUserDetail, error)
	Update(ctx context.Context, actorID string, userID string, req AdminUserUpdateRequest) error
	Disable(ctx context.Context, actorID string, userID string) error
	BulkDisable(ctx context.Context, actorID string, userIDs []string) (BulkDisableResult, error)
}
