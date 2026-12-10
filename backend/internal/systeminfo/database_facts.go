package systeminfo

import "time"

type SchemaStatus struct {
	Current  int64 `json:"current"`
	Expected int64 `json:"expected"`
	Ready    bool  `json:"ready"`
}
type DatabasePoolStats struct {
	MaxOpenConnections int           `json:"maxOpenConnections"`
	OpenConnections    int           `json:"openConnections"`
	InUse              int           `json:"inUse"`
	Idle               int           `json:"idle"`
	WaitCount          int64         `json:"waitCount"`
	WaitDuration       time.Duration `json:"-"`
	WaitDurationMs     int64         `json:"waitDurationMs"`
	MaxIdleClosed      int64         `json:"maxIdleClosed"`
	MaxLifetimeClosed  int64         `json:"maxLifetimeClosed"`
}

type PostgresRuntimeStats struct {
	ServerVersion  string  `json:"serverVersion,omitempty"`
	DatabaseBytes  int64   `json:"databaseBytes,omitempty"`
	Connections    int64   `json:"connections,omitempty"`
	MaxConnections int64   `json:"maxConnections,omitempty"`
	Transactions   int64   `json:"transactions,omitempty"`
	Rollbacks      int64   `json:"rollbacks,omitempty"`
	CacheHitRate   float64 `json:"cacheHitRate,omitempty"`
	TempFiles      int64   `json:"tempFiles,omitempty"`
	TempBytes      int64   `json:"tempBytes,omitempty"`
	Deadlocks      int64   `json:"deadlocks,omitempty"`
}

type DatabaseRuntimeStats struct {
	Driver        string                `json:"driver"`
	Connected     bool                  `json:"connected"`
	LatencyMs     int64                 `json:"latencyMs"`
	DatabaseBytes int64                 `json:"databaseBytes,omitempty"`
	Schema        SchemaStatus          `json:"schema"`
	Pool          DatabasePoolStats     `json:"pool"`
	Postgres      *PostgresRuntimeStats `json:"postgres,omitempty"`
}
