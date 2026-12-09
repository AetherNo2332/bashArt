package model

import "time"

type CanvasDocumentEpoch struct {
	CanvasID  string `gorm:"primaryKey;size:80"`
	OwnerID   string `gorm:"index;size:36"`
	Epoch     string `gorm:"size:80"`
	EventSeq  int64  `gorm:"not null"`
	Deleted   bool   `gorm:"not null;default:false"`
	UpdatedAt time.Time
}
type CanvasEntityVersion struct {
	CanvasID   string `gorm:"primaryKey;size:80"`
	Epoch      string `gorm:"primaryKey;size:80"`
	EntityKey  string `gorm:"primaryKey;size:200"`
	Version    int64  `gorm:"not null"`
	Generation int64  `gorm:"not null;default:0"`
	Deleted    bool   `gorm:"not null;default:false"`
}

// CanvasEntity stores per-entity lifecycle, CAS version, and generation under an active epoch.
type CanvasEntity struct {
	CanvasID       string    `gorm:"primaryKey;size:80;index:idx_canvas_entities_visible,priority:1"`
	Epoch          string    `gorm:"primaryKey;size:80;index:idx_canvas_entities_visible,priority:2"`
	EntityKey      string    `gorm:"primaryKey;size:200"`
	Version        int64     `gorm:"not null"`
	Generation     int64     `gorm:"not null;default:0"`
	Deleted        bool      `gorm:"not null;default:false"`
	CommitRevision int64     `gorm:"not null;index:idx_canvas_entities_visible,priority:3"`
	UpdatedAt      time.Time `gorm:"not null"`
}

// CanvasField stores one canonical leaf field JSON value for an active canvas epoch.
type CanvasField struct {
	CanvasID       string `gorm:"primaryKey;size:80;index:idx_canvas_fields_visible,priority:1;index:idx_canvas_fields_entity,priority:1"`
	Epoch          string `gorm:"primaryKey;size:80;index:idx_canvas_fields_visible,priority:2;index:idx_canvas_fields_entity,priority:2"`
	EntityKey      string `gorm:"primaryKey;size:200;index:idx_canvas_fields_entity,priority:3"`
	Path           string `gorm:"primaryKey;size:512"`
	ValueJSON      string `gorm:"type:text;not null"`
	Deleted        bool   `gorm:"not null;default:false"`
	CommitRevision int64  `gorm:"not null;index:idx_canvas_fields_visible,priority:3"`
	OperationID    string `gorm:"size:128"`
}
type CanvasCommandReceipt struct {
	OwnerID       string `gorm:"primaryKey;size:36"`
	CanvasID      string `gorm:"primaryKey;size:80"`
	Epoch         string `gorm:"primaryKey;size:80"`
	ActorID       string `gorm:"primaryKey;size:80"`
	ClientID      string `gorm:"primaryKey;size:128"`
	OperationID   string `gorm:"primaryKey;size:128"`
	CanonicalJSON string `gorm:"type:text;not null"`
	ReceiptJSON   string `gorm:"type:text;not null"`
	CreatedAt     time.Time
}
type CanvasCommandEvent struct {
	CanvasID    string `gorm:"primaryKey;size:80"`
	Sequence    int64  `gorm:"primaryKey"`
	OwnerID     string `gorm:"index;size:36"`
	Epoch       string `gorm:"index;size:80"`
	OperationID string `gorm:"size:128"`
	EventJSON   string `gorm:"type:text;not null"`
	ActionJSON  string `gorm:"type:text"`
	CreatedAt   time.Time
}
type CanvasActorHistory struct {
	ID                   string `gorm:"primaryKey;size:80"`
	CanvasID             string `gorm:"index:idx_canvas_actor_history,priority:1;size:80"`
	Epoch                string `gorm:"index:idx_canvas_actor_history,priority:2;size:80"`
	OwnerID              string `gorm:"size:36"`
	ActorID              string `gorm:"index:idx_canvas_actor_history,priority:3;size:80"`
	ClientID             string `gorm:"index:idx_canvas_actor_history,priority:4;size:128"`
	OperationID          string `gorm:"size:128"`
	Sequence             int64  `gorm:"index:idx_canvas_actor_history,priority:5"`
	State                string `gorm:"size:20;not null"`
	ForwardJSON          string `gorm:"type:text;not null"`
	InverseJSON          string `gorm:"type:text;not null"`
	ExpectedVersionsJSON string `gorm:"type:text;not null"`
	CreatedAt            time.Time
}

// Protect current resources and those needed to undo retained command history.
type CanvasCommandResource struct {
	OwnerID     string `gorm:"index;size:36"`
	CanvasID    string `gorm:"primaryKey;size:80"`
	Epoch       string `gorm:"primaryKey;size:80"`
	OperationID string `gorm:"primaryKey;size:128"`
	Kind        string `gorm:"primaryKey;size:20"`
	ResourceID  string `gorm:"primaryKey;index;size:80"`
}
type CanvasCreateReceipt struct {
	OwnerID       string `gorm:"primaryKey;size:36"`
	ActorID       string `gorm:"primaryKey;size:80"`
	ClientID      string `gorm:"primaryKey;size:128"`
	OperationID   string `gorm:"primaryKey;size:128"`
	CanonicalJSON string `gorm:"type:text;not null"`
	CanvasID      string `gorm:"size:80"`
	SnapshotJSON  string `gorm:"type:text;not null"`
	CreatedAt     time.Time
}
