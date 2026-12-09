package adminstorage

import (
	"time"
	"yingce/backend/internal/model"
)

type AdminResourceFilter struct {
	Kind      string
	Status    string
	Provider  string
	UserQuery string
	Keyword   string
	Limit     int
	Offset    int
}

type ResourceKindStat struct {
	Kind          string `json:"kind"`
	Count         int64  `json:"count"`
	LogicalBytes  int64  `json:"logicalBytes"`
	PhysicalBytes int64  `json:"physicalBytes"`
}

type ResourceProviderStat struct {
	Provider      string `json:"provider"`
	Count         int64  `json:"count"`
	LogicalBytes  int64  `json:"logicalBytes"`
	PhysicalBytes int64  `json:"physicalBytes"`
}

type ResourceStorageSummary struct {
	ResourceCount int64 `json:"resourceCount"`
	ReadyCount    int64 `json:"readyCount"`
	LogicalBytes  int64 `json:"logicalBytes"`
	PhysicalBytes int64 `json:"physicalBytes"`
	LocalBytes    int64 `json:"localBytes"`
	RemoteBytes   int64 `json:"remoteBytes"`
}

type ResourceOffloadSummary struct {
	Pending       int64      `json:"pending"`
	PendingBytes  int64      `json:"pendingBytes"`
	Failed        int64      `json:"failed"`
	OldestPending *time.Time `json:"oldestPending,omitempty"`
	LastErrorCode string     `json:"lastErrorCode,omitempty"`
}

type ResourceReferenceDocument struct {
	Kind          string
	ID            string
	Title         string
	PrimaryJSON   string
	SecondaryJSON string
	TaskStatus    model.TaskStatus
}

type ResourceDirectReference struct {
	Kind       string
	ID         string
	Title      string
	ResourceID string
}

type ResourceReferenceSnapshot struct {
	Documents []ResourceReferenceDocument
	Direct    []ResourceDirectReference
}
