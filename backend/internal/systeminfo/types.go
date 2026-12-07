package systeminfo

import (
	"runtime"
	"time"

	"yingce/backend/internal/buildinfo"
	"yingce/backend/internal/observability"
	"yingce/backend/internal/repository"
)

// SystemPerformanceHost is the host identity section of the admin snapshot.
type SystemPerformanceHost struct {
	Hostname             string     `json:"hostname"`
	OS                   string     `json:"os"`
	Arch                 string     `json:"arch"`
	CPUCores             int        `json:"cpuCores"`
	GOMAXPROCS           int        `json:"gomaxprocs"`
	ProcessID            int        `json:"processId"`
	UptimeSeconds        int64      `json:"uptimeSeconds"`
	Goroutines           int        `json:"goroutines"`
	ActiveWorkerTasks    int64      `json:"activeWorkerTasks"`
	LoadAverage          [3]float64 `json:"loadAverage"`
	LoadAverageAvailable bool       `json:"loadAverageAvailable"`
}

type SystemPerformanceMemory struct {
	SystemAvailable bool       `json:"systemAvailable"`
	TotalBytes      uint64     `json:"totalBytes"`
	UsedBytes       uint64     `json:"usedBytes"`
	AvailableBytes  uint64     `json:"availableBytes"`
	UsagePercent    float64    `json:"usagePercent"`
	HeapAllocBytes  uint64     `json:"heapAllocBytes"`
	HeapSysBytes    uint64     `json:"heapSysBytes"`
	SysBytes        uint64     `json:"sysBytes"`
	HeapObjects     uint64     `json:"heapObjects"`
	GCCount         uint32     `json:"gcCount"`
	LastGCAt        *time.Time `json:"lastGCAt,omitempty"`
}

type SystemPerformanceDisk struct {
	Available    bool    `json:"available"`
	Writable     bool    `json:"writable"`
	TotalBytes   uint64  `json:"totalBytes"`
	UsedBytes    uint64  `json:"usedBytes"`
	FreeBytes    uint64  `json:"freeBytes"`
	UsagePercent float64 `json:"usagePercent"`
}

type SystemPerformanceRedisPool struct {
	Hits             uint32 `json:"hits"`
	Misses           uint32 `json:"misses"`
	Timeouts         uint32 `json:"timeouts"`
	TotalConnections uint32 `json:"totalConnections"`
	IdleConnections  uint32 `json:"idleConnections"`
	StaleConnections uint32 `json:"staleConnections"`
	PendingRequests  uint32 `json:"pendingRequests"`
}

type SystemPerformanceCacheGroup struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Keys      int64  `json:"keys"`
	Clearable bool   `json:"clearable"`
}

type SystemPerformanceRedis struct {
	Configured      bool                          `json:"configured"`
	Connected       bool                          `json:"connected"`
	Mode            string                        `json:"mode"`
	LatencyMs       int64                         `json:"latencyMs,omitempty"`
	Version         string                        `json:"version,omitempty"`
	UptimeSeconds   int64                         `json:"uptimeSeconds,omitempty"`
	UsedMemoryBytes int64                         `json:"usedMemoryBytes,omitempty"`
	PeakMemoryBytes int64                         `json:"peakMemoryBytes,omitempty"`
	MaxMemoryBytes  int64                         `json:"maxMemoryBytes,omitempty"`
	MaxMemoryPolicy string                        `json:"maxMemoryPolicy,omitempty"`
	Keys            int64                         `json:"keys,omitempty"`
	Clients         int64                         `json:"clients,omitempty"`
	BlockedClients  int64                         `json:"blockedClients,omitempty"`
	OpsPerSecond    int64                         `json:"opsPerSecond,omitempty"`
	HitRate         float64                       `json:"hitRate,omitempty"`
	ExpiredKeys     int64                         `json:"expiredKeys,omitempty"`
	EvictedKeys     int64                         `json:"evictedKeys,omitempty"`
	Pool            SystemPerformanceRedisPool    `json:"pool"`
	CacheGroups     []SystemPerformanceCacheGroup `json:"cacheGroups"`
	StatusMessage   string                        `json:"statusMessage,omitempty"`
}

// AdminSystemPerformance is the full read-only snapshot DTO. The Redis section
// is populated by internal/app because it depends on the Service coordinator.
type AdminSystemPerformance struct {
	CollectedAt time.Time                       `json:"collectedAt"`
	Status      string                          `json:"status"`
	Host        SystemPerformanceHost           `json:"host"`
	Memory      SystemPerformanceMemory         `json:"memory"`
	Disk        SystemPerformanceDisk           `json:"disk"`
	Database    repository.DatabaseRuntimeStats `json:"database"`
	Redis       SystemPerformanceRedis          `json:"redis"`
	Build       buildinfo.Info                  `json:"build"`
}

// CollectMemory merges Go runtime heap stats with the platform memory totals.
// Platforms without a reliable available-bytes reading report the heap only.
func CollectMemory() SystemPerformanceMemory {
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	total, available, ok := platformMemory()
	snapshot := observability.ProjectMemory(stats, total, available, ok)
	return SystemPerformanceMemory{
		SystemAvailable: snapshot.SystemAvailable,
		TotalBytes:      snapshot.TotalBytes,
		UsedBytes:       snapshot.UsedBytes,
		AvailableBytes:  snapshot.AvailableBytes,
		UsagePercent:    snapshot.UsagePercent,
		HeapAllocBytes:  snapshot.HeapAllocBytes,
		HeapSysBytes:    snapshot.HeapSysBytes,
		SysBytes:        snapshot.SysBytes,
		HeapObjects:     snapshot.HeapObjects,
		GCCount:         snapshot.GCCount,
		LastGCAt:        snapshot.LastGCAt,
	}
}
