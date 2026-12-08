// Package scheduler owns the Agent control-plane scheduling rules shared by the
// Go service and Agent workers: capacity validation, worker availability and
// runtime phase acceptance. It has no persistence, transport or product-domain
// dependency; consumers adapt their own rows into the types below.
package scheduler

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

// WorkerOnlineWindow is how long a worker heartbeat stays fresh. It is shared
// with the admin status view so queue reasons and status pages cannot disagree.
const WorkerOnlineWindow = 45 * time.Second

const (
	maxOwnerRunes          = 80
	maxCapacity            = 64
	maxClaimReservations   = 16
	maxReadinessReasonSize = 512
	maxPhaseKindRunes      = 32
	maxPhaseWaitIDRunes    = 240
	maxPhaseReasonRunes    = 160
)

var (
	// ErrInvalidCapacity rejects worker capacity claims outside the supported bounds.
	ErrInvalidCapacity = errors.New("invalid agent capacity")
	// ErrInvalidPhase rejects unknown runtime phases or oversized wait references.
	ErrInvalidPhase = errors.New("invalid agent runtime phase")
)

// Settings is the scheduler configuration before it is bound to a stored row.
type Settings struct {
	DispatchConcurrency  int
	MaxResidentSessions  int
	MaxResidentPerUser   int
	MaxResidentPerCanvas int
}

// DefaultSettings derives the fallback configuration from deployment env. A
// missing, non-numeric or non-positive value keeps the built-in default; the
// per-canvas ceiling never exceeds the resident-session ceiling.
func DefaultSettings(lookup func(string) string) Settings {
	settings := Settings{DispatchConcurrency: 4, MaxResidentSessions: 64, MaxResidentPerUser: 32}
	if lookup == nil {
		lookup = func(string) string { return "" }
	}
	settings.DispatchConcurrency = positiveEnv(lookup, "CANVAS_AGENT_CONCURRENCY", settings.DispatchConcurrency)
	settings.MaxResidentSessions = positiveEnv(lookup, "CANVAS_AGENT_MAX_SESSIONS", settings.MaxResidentSessions)
	settings.MaxResidentPerUser = positiveEnv(lookup, "CANVAS_AGENT_MAX_SESSIONS_PER_USER", settings.MaxResidentPerUser)
	perCanvasFallback := min(16, settings.MaxResidentSessions)
	settings.MaxResidentPerCanvas = positiveEnv(lookup, "CANVAS_AGENT_MAX_SESSIONS_PER_CANVAS", perCanvasFallback)
	return settings
}

func positiveEnv(lookup func(string) string, key string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(lookup(key)))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

// CapacityReport is one worker's self-reported residency counters.
type CapacityReport struct {
	Active                int
	Capacity              int
	ClaimReservations     int
	DispatchActive        int
	ReadyQueued           int
	Draining              bool
	Readiness             string
	ReadinessReason       string
	AppliedConfigRevision int64
}

// ValidCapacityReport bounds every worker-reported counter and accepts only the
// known readiness states; a draining worker may exceed capacity.
func ValidCapacityReport(owner string, report CapacityReport) bool {
	if owner == "" || len(owner) > maxOwnerRunes || len(report.ReadinessReason) > maxReadinessReasonSize {
		return false
	}
	if report.Active < 0 || report.Active > maxCapacity || report.Capacity < 1 || report.Capacity > maxCapacity ||
		(report.Active > report.Capacity && !report.Draining) {
		return false
	}
	if report.ClaimReservations < 0 || report.ClaimReservations > maxClaimReservations ||
		report.DispatchActive < 0 || report.DispatchActive > maxClaimReservations ||
		report.ReadyQueued < 0 || report.AppliedConfigRevision < 0 {
		return false
	}
	switch report.Readiness {
	case "starting", "ready", "degraded", "draining":
		return true
	default:
		return false
	}
}

// ValidateClaimCapacity checks the compact capacity update reported by workers.
func ValidateClaimCapacity(owner string, active, capacity int) error {
	if owner == "" || len(owner) > maxOwnerRunes || active < 0 || capacity < 1 || capacity > maxCapacity || active > capacity {
		return ErrInvalidCapacity
	}
	return nil
}

// PhaseRequest is the runtime phase transition reported by a worker.
type PhaseRequest struct {
	Phase  string
	Kind   string
	WaitID string
	Reason string
}

// ValidatePhase rejects phases outside the runtime contract and bounds the wait
// reference carried with the phase.
func ValidatePhase(request PhaseRequest) error {
	switch request.Phase {
	case "ready", "advancing", "waiting_model", "waiting_tool", "waiting_approval",
		"waiting_compaction", "waiting_resource", "retry_delay":
	default:
		return ErrInvalidPhase
	}
	if len(request.Kind) > maxPhaseKindRunes || len(request.WaitID) > maxPhaseWaitIDRunes || len(request.Reason) > maxPhaseReasonRunes {
		return ErrInvalidPhase
	}
	return nil
}

// Instance is the subset of a worker heartbeat that drives availability.
type Instance struct {
	Readiness         string
	Draining          bool
	Active            int
	ClaimReservations int
	Capacity          int
	UpdatedAt         time.Time
}

// Availability answers whether a queued run can be dispatched right now.
type Availability struct {
	Configured   bool
	ReadyWorkers int
	QueueReason  string
	Reason       string
}

// Online reports whether a heartbeat happened inside WorkerOnlineWindow.
func Online(updatedAt, now time.Time) bool {
	return updatedAt.After(now.Add(-WorkerOnlineWindow))
}

// ComputeAvailability derives the queue reason from worker heartbeats. A worker
// is only ready when its readiness is "ready" and it is not draining.
func ComputeAvailability(configured bool, now time.Time, instances []Instance) Availability {
	status := Availability{Configured: configured}
	if !configured {
		status.QueueReason, status.Reason = "not_configured", "Agent 未配置：请设置 CANVAS_AGENT_INTERNAL_TOKEN 并部署 Worker"
		return status
	}
	online, free := 0, 0
	for _, instance := range instances {
		if !Online(instance.UpdatedAt, now) {
			continue
		}
		online++
		if instance.Readiness == "ready" && !instance.Draining {
			status.ReadyWorkers++
			if instance.Active+instance.ClaimReservations < instance.Capacity {
				free++
			}
		}
	}
	switch {
	case status.ReadyWorkers == 0 && online == 0:
		status.QueueReason, status.Reason = "worker_offline", "Agent Worker 离线；请检查容器、令牌和后端连接，任务将在限定时间内等待"
	case status.ReadyWorkers == 0:
		status.QueueReason, status.Reason = "worker_not_ready", "Agent Worker 在线但未就绪；请检查协议、Harness 和配置"
	case free == 0:
		status.QueueReason, status.Reason = "capacity", "Agent Worker 已满载，任务正在排队"
	}
	return status
}
