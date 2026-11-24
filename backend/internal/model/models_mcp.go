package model

import "time"

// MCP 接入层来自上游 v100/v103。目录里的模板只包含参数定义，绝不包含已安装的凭据。

// MCPServerTemplate 是可安装的配置模板，不是预授权服务：连接必须自己配置、检测并授权工具后才能用。
type MCPServerTemplate struct {
	ID         string `gorm:"primaryKey;size:36"`
	Definition string `gorm:"type:text;not null"`
	Published  bool   `gorm:"index;not null;default:false"`
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

func (MCPServerTemplate) TableName() string { return "mcp_server_templates" }

type MCPConnection struct {
	ID                   string `gorm:"primaryKey;size:36"`
	UserID               string `gorm:"size:36;index;not null"`
	Scope                string `gorm:"size:16;index;not null"`
	TemplateID           string `gorm:"size:36;index"`
	Name                 string `gorm:"size:100;not null"`
	Transport            string `gorm:"size:24;not null"`
	ServerURL            string `gorm:"type:text;not null"`
	ParametersCiphertext string `gorm:"type:text;not null" json:"-"`
	Enabled              bool   `gorm:"index;not null;default:false"`
	ToolsJSON            string `gorm:"type:text;not null;default:'[]'"`
	ToolsSummaryJSON     string `gorm:"type:text;not null;default:'[]'"`
	AllowedToolsJSON     string `gorm:"type:text;not null;default:'[]'"`
	AllowedUserIDsJSON   string `gorm:"type:text;not null;default:'[]'"`
	ToolPoliciesJSON     string `gorm:"type:text;not null;default:'{}'"`
	Revision             int64  `gorm:"not null;default:1"`
	LastTestAt           *time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

func (MCPConnection) TableName() string { return "mcp_connections" }

// MCPConnectionGrant 表示平台凭据只能被显式授权的用户使用。
// 管理权限不等于可以用平台凭据执行：两者是分开的授权。
type MCPConnectionGrant struct {
	ConnectionID string `gorm:"primaryKey;size:36"`
	UserID       string `gorm:"primaryKey;size:36;index"`
}

func (MCPConnectionGrant) TableName() string { return "mcp_connection_grants" }

type MCPStorageUsage struct {
	UserID string `gorm:"primaryKey;size:36"`
	Bytes  int64  `gorm:"not null;default:0"`
}

func (MCPStorageUsage) TableName() string { return "mcp_storage_usages" }

// MCPToolExecution 是外部调用回执：在发起 IO 之前先占位，中断的调用**不会**自动重发，
// 因为远端可能已经执行过。它只用于对账与人工判断。
type MCPToolExecution struct {
	ID           string `gorm:"primaryKey;size:64"`
	UserID       string `gorm:"size:36;index;not null"`
	RunID        string `gorm:"size:80;index;not null"`
	ConnectionID string `gorm:"size:36;index;not null"`
	Fingerprint  string `gorm:"size:64;not null"`
	Status       string `gorm:"size:20;not null"`
	ResultJSON   string `gorm:"type:text"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (MCPToolExecution) TableName() string { return "mcp_tool_executions" }
