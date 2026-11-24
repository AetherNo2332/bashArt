package model

import "time"

// SiteTrafficEvent 与账号、请求日志隔离：只保存匿名摘要与服务端接收时刻，
// 不保存任意客户端属性（无 IP、无 UA、无完整 URL）。
type SiteTrafficEvent struct {
	ID              string `gorm:"size:36;primaryKey"`
	VisitorHash     string `gorm:"size:64;not null"`
	SessionHash     string `gorm:"size:64;not null"`
	ReceivedAtEpoch int64  `gorm:"not null;index:idx_site_traffic_received_at;index:idx_site_traffic_type_received_at,priority:2"`
	Type            string `gorm:"size:16;not null;index:idx_site_traffic_type_received_at,priority:1"`
	Page            string `gorm:"size:32;not null"`
	Action          string `gorm:"size:40;not null"`
}

func (SiteTrafficEvent) TableName() string { return "site_traffic_events" }

// CreationConversation 是创作页的会话历史（上游 v101）。主键是 (user_id, id)：
// 会话归属在键里，跨用户读取不可能靠改参数绕过。
type CreationConversation struct {
	UserID           string    `gorm:"primaryKey;size:64" json:"-"`
	ID               string    `gorm:"primaryKey;size:160" json:"id"`
	Title            string    `gorm:"size:480" json:"title"`
	CanvasID         string    `gorm:"size:160" json:"canvasId,omitempty"`
	Revision         int64     `json:"revision"`
	MetadataRevision int64     `json:"metadataRevision"`
	Deleted          bool      `json:"deleted"`
	UpdatedAt        time.Time `json:"updatedAt"`
}

func (CreationConversation) TableName() string { return "creation_conversations" }

type CreationConversationMessage struct {
	UserID         string `gorm:"primaryKey;size:64"`
	ConversationID string `gorm:"primaryKey;size:160"`
	ID             string `gorm:"primaryKey;size:160"`
	Revision       int64
	Deleted        bool
	Sequence       int64
	PayloadJSON    string `gorm:"type:text"`
	CreatedAt      time.Time
}

func (CreationConversationMessage) TableName() string { return "creation_conversation_messages" }

// CreationConversationResource 记录消息引用过的资源；ResourceID 单独建索引，
// 供「这个资源被哪些会话引用」的反查使用。
type CreationConversationResource struct {
	UserID         string `gorm:"primaryKey;size:64"`
	ConversationID string `gorm:"primaryKey;size:160"`
	MessageID      string `gorm:"primaryKey;size:160"`
	ResourceID     string `gorm:"primaryKey;size:160;index"`
}

func (CreationConversationResource) TableName() string { return "creation_conversation_resources" }
