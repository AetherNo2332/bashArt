package systeminfo

import (
	"context"
	"os"
	"runtime"
	"time"
	"yingce/backend/internal/buildinfo"
	"yingce/backend/internal/model"
	"yingce/backend/internal/observability"
)

var systemProcessStartedAt = time.Now()

func (s *AdminService) AdminSystemPerformance(ctx context.Context, actor *model.User) (*AdminSystemPerformance, error) {
	if err := s.authorize(actor); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	hostname, _ := os.Hostname()
	load, loadAvailable := LoadAverage()
	memory := CollectMemory()
	disk := CollectDisk(s.deps.DataDir)
	databaseStats, databaseErr := s.deps.Store.DatabaseRuntimeStats(ctx)
	redisStats := s.deps.Coordinator.Snapshot(ctx)
	statusInputs := observability.HealthSignals{
		DatabaseError:     databaseErr != nil,
		DatabaseConnected: databaseStats.Connected,
		DiskAvailable:     disk.Available,
		DiskWritable:      disk.Writable,
		RedisConfigured:   redisStats.Configured,
		RedisConnected:    redisStats.Connected,
	}
	if !statusInputs.DatabaseError && statusInputs.DatabaseConnected && statusInputs.DiskAvailable && statusInputs.DiskWritable {
		statusInputs.RuntimeValid = s.deps.Host.ValidateRuntime() == nil
	}
	status := observability.OverallStatus(statusInputs)
	return &AdminSystemPerformance{
		CollectedAt: time.Now(), Status: status,
		Host:   SystemPerformanceHost{Hostname: hostname, OS: runtime.GOOS, Arch: runtime.GOARCH, CPUCores: runtime.NumCPU(), GOMAXPROCS: runtime.GOMAXPROCS(0), ProcessID: os.Getpid(), UptimeSeconds: int64(time.Since(systemProcessStartedAt).Seconds()), Goroutines: runtime.NumGoroutine(), ActiveWorkerTasks: s.deps.Host.ActiveWorkerTasks(), LoadAverage: load, LoadAverageAvailable: loadAvailable},
		Memory: memory, Disk: disk, Database: databaseStats, Redis: redisStats, Build: buildinfo.Current(),
	}, nil
}
