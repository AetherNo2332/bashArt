package model

import "time"

type User struct {
	ID              string     `json:"id" gorm:"primaryKey;size:36"`
	Username        string     `json:"username" gorm:"uniqueIndex;size:80"`
	Email           string     `json:"email,omitempty" gorm:"size:160"`
	Phone           string     `json:"phone,omitempty" gorm:"size:24"`
	EmailVerifiedAt *time.Time `json:"emailVerifiedAt,omitempty"`
	PhoneVerifiedAt *time.Time `json:"phoneVerifiedAt,omitempty"`
	DisplayName     string     `json:"displayName" gorm:"size:80"`
	AvatarMode      string     `json:"avatarMode" gorm:"size:16"`
	AvatarPreset    string     `json:"avatarPreset,omitempty" gorm:"size:16"`
	AvatarVersion   string     `json:"-" gorm:"size:36"`
	Role            UserRole   `json:"role" gorm:"index;size:24"`
	Status          UserStatus `json:"status" gorm:"index;size:24"`
	IsPromoter      bool       `json:"isPromoter" gorm:"not null;default:false;index"`
	// UserGroup 是用户分组编码；空串归入 default 分组。
	UserGroup string `json:"userGroup" gorm:"size:40;not null;default:'';index"`
	// PricingTier 是特邀计费档位（standard|special_invited），由邀请码或后台设置写入。
	PricingTier  string     `json:"pricingTier" gorm:"size:32;not null;default:standard;index"`
	PasswordHash string     `json:"-"`
	LastLoginAt  *time.Time `json:"lastLoginAt"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

type AuthSession struct {
	ReauthenticatedAt *time.Time `json:"-"`
	ID                string     `json:"id" gorm:"primaryKey;size:36"`
	UserID            string     `json:"userId" gorm:"index;size:36"`
	TokenHash         string     `json:"-"`
	ExpiresAt         time.Time  `json:"expiresAt" gorm:"index"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
}

type UserIdentity struct {
	ID               string    `json:"id" gorm:"primaryKey;size:36"`
	UserID           string    `json:"userId" gorm:"index;size:36"`
	Provider         string    `json:"provider" gorm:"size:32;uniqueIndex:idx_user_identity_provider_subject,priority:1"`
	Subject          string    `json:"subject" gorm:"size:160;uniqueIndex:idx_user_identity_provider_subject,priority:2"`
	ProviderUsername string    `json:"providerUsername" gorm:"size:160"`
	AvatarURL        string    `json:"avatarUrl"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

type OAuthState struct {
	// Purpose 区分登录、绑定与再认证；ClientID/ProfileJSON 记录发起方与回调资料，
	// 三者都是上游 v102 加的列，历史行为 NULL（当时没有这些信息），不回填空串。
	Purpose         string     `json:"-" gorm:"size:16"`
	ClientID        string     `json:"-" gorm:"size:80"`
	ProfileJSON     string     `json:"-"`
	ReauthUserID    string     `json:"-" gorm:"size:36"`
	ReauthSessionID string     `json:"-" gorm:"size:36"`
	ID              string     `json:"id" gorm:"primaryKey;size:36"`
	Provider        string     `json:"provider" gorm:"index;size:32"`
	StateHash       string     `json:"-" gorm:"uniqueIndex;size:64"`
	CodeVerifier    string     `json:"-" gorm:"size:160"`
	NextPath        string     `json:"nextPath"`
	AcceptedTerms   bool       `json:"acceptedTerms" gorm:"not null;default:false"`
	ExpiresAt       time.Time  `json:"expiresAt" gorm:"index"`
	UsedAt          *time.Time `json:"usedAt" gorm:"index"`
	CreatedAt       time.Time  `json:"createdAt"`
}

type EmailVerificationCode struct {
	Attempts  int        `json:"-"`
	ID        string     `json:"id" gorm:"primaryKey;size:36"`
	Email     string     `json:"email" gorm:"index;size:160"`
	CodeHash  string     `json:"-" gorm:"size:64"`
	Purpose   string     `json:"purpose" gorm:"index;size:32"`
	ExpiresAt time.Time  `json:"expiresAt" gorm:"index"`
	UsedAt    *time.Time `json:"usedAt" gorm:"index"`
	CreatedAt time.Time  `json:"createdAt" gorm:"index"`
}
